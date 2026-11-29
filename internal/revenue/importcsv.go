package revenue

import (
	"context"
	"encoding/csv"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

/* Past payments (revenue PRD 4.4): the seller uploads Paystack's transactions export
 * (Transactions, Export). Successful rows from the last 90 days become payments, matched to a
 * visitor by the reference the page saw, else Unknown. Columns are found by name, so a reordered
 * or longer export still reads. Uploading the same file again changes nothing. */

var importWindow = 90 * 24 * time.Hour

type ImportResult struct {
	Rows     int `json:"rows"`
	Imported int `json:"imported"`
	Matched  int `json:"matched"`
	Skipped  int `json:"skipped"`
	TooOld   int `json:"too_old"`
}

func col(head []string, names ...string) int {
	for _, n := range names {
		for i, h := range head {
			if strings.EqualFold(strings.TrimSpace(strings.Trim(h, "\uFEFF")), n) {
				return i
			}
		}
	}
	return -1
}

// parseMajor reads "₦5,000.00", "5000" or "NGN 5,000.50" as a number of major units
func parseMajor(s string) (float64, bool) {
	s = strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return -1
	}, s)
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && v > 0
}

func parseWhen(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z", "2006-01-02 15:04:05", "2006-01-02T15:04:05", "02 Jan 2006, 15:04", "Jan 2, 2006 3:04 PM", "2006-01-02", "02/01/2006 15:04", "02/01/2006"} {
		if t, err := time.Parse(f, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// ImportPaystack reads a Paystack transactions export
func ImportPaystack(ctx context.Context, a *API, project int64, r io.Reader, now time.Time) (ImportResult, error) {
	var res ImportResult
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	head, err := cr.Read()
	if err != nil {
		return res, err
	}
	ref := col(head, "Reference", "Transaction Reference", "reference")
	amt := col(head, "Amount", "Amount Paid", "amount")
	cur := col(head, "Currency", "currency")
	st := col(head, "Status", "status")
	when := col(head, "Paid At", "Transaction Date", "Date", "Created At", "paid_at", "createdAt")
	email := col(head, "Customer Email", "Email", "customer_email")
	code := col(head, "Customer Code", "customer_code")
	if ref < 0 || amt < 0 || when < 0 {
		return res, errBadExport
	}
	salt := ""
	if a.Salt != nil {
		salt = a.Salt(project)
	}
	at := func(rec []string, i int) string {
		if i < 0 || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return res, err
		}
		res.Rows++
		if res.Rows > 100000 {
			break
		}
		if s := strings.ToLower(at(rec, st)); s != "" && s != "success" && s != "successful" {
			res.Skipped++
			continue
		}
		reference := at(rec, ref)
		major, ok := parseMajor(at(rec, amt))
		paid, okT := parseWhen(at(rec, when))
		if reference == "" || !ok || !okT {
			res.Skipped++
			continue
		}
		if now.Sub(paid) > importWindow {
			res.TooOld++
			continue
		}
		c := strings.ToUpper(at(rec, cur))
		if len(c) != 3 {
			c = "NGN"
		}
		minor := int64(math.Round(major * 100))
		if noMinor[c] {
			minor = int64(math.Round(major))
		}
		who := at(rec, code)
		if who == "" {
			who = at(rec, email)
		}
		hash := ""
		if who != "" {
			hash = CustomerHash(salt, who)
		}
		var vid, uid string
		a.DB.QueryRowContext(ctx, `SELECT device_id, user_id FROM payment_refs WHERE project_id = ? AND provider = 'paystack' AND reference = ?`, project, reference).Scan(&vid, &uid)
		if err := Record(ctx, a.DB, Payment{ProjectID: project, Provider: "paystack", ExternalID: reference, AmountMinor: minor, Currency: c, CustomerHash: hash, VisitorID: vid, UserID: uid, PaidAt: paid}); err != nil {
			res.Skipped++
			continue
		}
		Credit(ctx, a.DB, project, "paystack", reference)
		res.Imported++
		if vid != "" || uid != "" {
			res.Matched++
		}
	}
	return res, nil
}

type importErr string

func (e importErr) Error() string { return string(e) }

const errBadExport = importErr("That isn't a Paystack transactions export: it needs Reference, Amount and a date column.")

func (a *API) importPaystack(w http.ResponseWriter, r *http.Request) {
	body := io.LimitReader(r.Body, 20<<20)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		f, _, err := r.FormFile("file")
		if err != nil {
			send(w, 400, problem("invalid_body", "Send the CSV file as file."))
			return
		}
		defer f.Close()
		body = io.LimitReader(f, 20<<20)
	}
	res, err := ImportPaystack(r.Context(), a, pid(r), body, a.now())
	if err != nil {
		msg := "The file could not be read as CSV."
		if err == errBadExport {
			msg = err.Error()
		}
		send(w, 400, problem("invalid_file", msg))
		return
	}
	send(w, 200, res)
}
