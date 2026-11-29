package revenue

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// three payments: Ada came from Hacker News then a newsletter and paid twice (one partly refunded);
// Bo came from Google; a third payment has no visitor. Split by channel under both credit models,
// by country through the visitor lookup, and by day.
func TestByDimension(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	day := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	RecordTouches(ctx, d, 1, "production", []store.Event{
		pv("ada", day, "Referral", "news.ycombinator.com", "/"),
		pv("ada", day.Add(24*time.Hour), "Email", "", "/blog/launch"),
		pv("bo", day, "Organic search", "google.com", "/pricing"),
	})
	pay := func(id, vid string, minor, refunded int64, at time.Time) {
		if err := Record(ctx, d, Payment{ProjectID: 1, Environment: "production", Provider: "manual", ExternalID: id, AmountMinor: minor, Currency: "USD", RefundedMinor: refunded, VisitorID: vid, PaidAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	pay("p1", "ada", 10000, 0, day.Add(48*time.Hour))
	pay("p2", "ada", 5000, 2000, day.Add(72*time.Hour))
	pay("p3", "bo", 2000, 0, day.Add(72*time.Hour))
	pay("p4", "", 1000, 0, day.Add(72*time.Hour))

	a := &API{DB: d, Visitors: func(_ context.Context, _ int64, ids []string, dim string) (map[string]string, error) {
		if dim != "country_code" {
			t.Fatalf("dim %s", dim)
		}
		return map[string]string{"ada": "NG", "bo": "GB"}, nil
	}}
	q := ReportQuery{From: day, To: day.AddDate(0, 0, 10), Net: true, Currency: "USD"}
	get := func(dim string, m Model) map[string]DimRow {
		q.Model = m
		r, err := BuildByDimension(ctx, a, 1, dim, q, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		if r.Revenue != 160 || r.Customers != 3 || r.Payments != 4 {
			t.Fatalf("%s totals %+v", dim, r)
		}
		out := map[string]DimRow{}
		for _, x := range r.Rows {
			out[x.Key] = x
		}
		return out
	}

	first := get("channel", FirstTouch)
	if first["Referral"].Revenue != 130 || first["Referral"].Customers != 1 || first["Referral"].Payments != 2 {
		t.Fatalf("first touch %+v", first)
	}
	if first["Organic search"].Revenue != 20 || first[Unattributed].Revenue != 10 {
		t.Fatalf("first touch %+v", first)
	}
	last := get("channel", LastTouch)
	if last["Email"].Revenue != 130 {
		t.Fatalf("last touch %+v", last)
	}
	pages := get("entry_page", FirstTouch)
	if pages["/"].Revenue != 130 || pages["/pricing"].Revenue != 20 {
		t.Fatalf("pages %+v", pages)
	}
	country := get("country_code", FirstTouch)
	if country["NG"].Revenue != 130 || country["GB"].Revenue != 20 || country[Unattributed].Revenue != 10 {
		t.Fatalf("country %+v", country)
	}
	days := get("day", FirstTouch)
	if days["2026-11-04"].Revenue != 100 || days["2026-11-05"].Revenue != 60 {
		t.Fatalf("days %+v", days)
	}
	if !SupportsDimension("browser") || SupportsDimension("event") {
		t.Fatal("supported dimensions")
	}
}

// a $payment event is written once per payment: not while it is only seen on the page, not
// before its visitor is known, never twice for a webhook sent twice
func TestPaidEventOnce(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	var got []PaidEvent
	OnPaid = func(_ context.Context, e PaidEvent) { got = append(got, e) }
	defer func() { OnPaid = nil }()
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	rec := func(p Payment) {
		t.Helper()
		p.ProjectID, p.Environment, p.Currency, p.AmountMinor, p.PaidAt = 1, "production", "NGN", 500000, at
		if err := Record(ctx, d, p); err != nil {
			t.Fatal(err)
		}
	}
	rec(Payment{Provider: "paystack", ExternalID: "a", Status: "seen", VisitorID: "v1"})
	if len(got) != 0 {
		t.Fatalf("seen payment wrote an event: %+v", got)
	}
	rec(Payment{Provider: "paystack", ExternalID: "a", VisitorID: "v1"}) // confirmed
	rec(Payment{Provider: "paystack", ExternalID: "a", VisitorID: "v1"}) // the same webhook again
	if len(got) != 1 || got[0].VisitorID != "v1" || got[0].AmountMinor != 500000 || got[0].Currency != "NGN" {
		t.Fatalf("confirmed twice: %+v", got)
	}
	rec(Payment{Provider: "stripe", ExternalID: "b"}) // no visitor yet
	if len(got) != 1 {
		t.Fatalf("no-visitor payment wrote an event: %+v", got)
	}
	rec(Payment{Provider: "stripe", ExternalID: "b", UserID: "u9"}) // the person is learned later
	if len(got) != 2 || got[1].UserID != "u9" {
		t.Fatalf("late visitor: %+v", got)
	}
}
