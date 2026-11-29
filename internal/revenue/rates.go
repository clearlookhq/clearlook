package revenue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"
)

// RatesURL is a free daily source of rates per US dollar that covers NGN, GHS, KES and ZAR
// (ExchangeRate-API's open endpoint; its terms ask for "Rates by Exchange Rate API" near the
// figures). Tests point it at a fake.
var RatesURL = "https://open.er-api.com/v6/latest/USD"

// RatesSource is the credit shown wherever converted amounts are
const RatesSource = "Rates by Exchange Rate API"

// zero-decimal currencies: their minor unit is the unit itself
var noMinor = map[string]bool{"JPY": true, "KRW": true, "VND": true, "CLP": true, "UGX": true, "XOF": true, "XAF": true, "RWF": true, "PYG": true, "ISK": true, "BIF": true, "DJF": true, "GNF": true, "KMF": true, "MGA": true, "VUV": true, "XPF": true}

// Major turns an amount in a currency's smallest unit into whole units (kobo to naira)
func Major(minor int64, currency string) float64 {
	if noMinor[strings.ToUpper(currency)] {
		return float64(minor)
	}
	return float64(minor) / 100
}

// RefreshRates stores today's rates once a day (UTC); a day already stored is left alone
func RefreshRates(ctx context.Context, db *sql.DB, client *http.Client) error {
	day := time.Now().UTC().Format("2006-01-02")
	var have int
	db.QueryRowContext(ctx, `SELECT count(*) FROM fx_rates WHERE day = ?`, day).Scan(&have)
	if have > 0 {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", RatesURL, nil)
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var out struct {
		Result string             `json:"result"`
		Rates  map[string]float64 `json:"rates"`
	}
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&out) != nil || out.Result != "success" || len(out.Rates) == 0 {
		return fmt.Errorf("rates: the source answered %d", res.StatusCode)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for c, r := range out.Rates {
		if len(c) == 3 && r > 0 {
			tx.ExecContext(ctx, `INSERT INTO fx_rates (day, currency, per_usd, source) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, day, strings.ToUpper(c), r, "open.er-api.com")
		}
	}
	return tx.Commit()
}

// RunRates refreshes the rates now and then every 6 hours (a missed day is caught up soon after)
func RunRates(ctx context.Context, db *sql.DB) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		if err := RefreshRates(ctx, db, nil); err != nil {
			slog.Warn("revenue: exchange rates not refreshed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ErrNoRate: no rate stored for a currency on or before the day
var ErrNoRate = errors.New("no exchange rate")

// Convert turns an amount in one currency's smallest unit into whole units of another, using
// the latest rates on or before the day. It gives the day whose rates it used.
func Convert(ctx context.Context, db *sql.DB, minor int64, from, to string, day time.Time) (float64, string, error) {
	from, to = strings.ToUpper(from), strings.ToUpper(to)
	v := Major(minor, from)
	if from == to {
		return v, "", nil
	}
	d := day.UTC().Format("2006-01-02")
	rate := func(c string) (float64, string, error) {
		if c == "USD" {
			return 1, "", nil
		}
		var r float64
		var used string
		err := db.QueryRowContext(ctx, `SELECT per_usd, day FROM fx_rates WHERE currency = ? AND day <= ? ORDER BY day DESC LIMIT 1`, c, d).Scan(&r, &used)
		if errors.Is(err, sql.ErrNoRows) {
			// a payment older than our first stored day: the earliest rates we have
			err = db.QueryRowContext(ctx, `SELECT per_usd, day FROM fx_rates WHERE currency = ? ORDER BY day LIMIT 1`, c).Scan(&r, &used)
		}
		if errors.Is(err, sql.ErrNoRows) || r <= 0 {
			return 0, "", ErrNoRate
		}
		return r, used, err
	}
	rf, df, err := rate(from)
	if err != nil {
		return 0, "", err
	}
	rt, dt, err := rate(to)
	if err != nil {
		return 0, "", err
	}
	used := df
	if dt > used {
		used = dt
	}
	return math.Round(v/rf*rt*100) / 100, used, nil
}
