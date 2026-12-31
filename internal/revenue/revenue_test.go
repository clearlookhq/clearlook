package revenue

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func db(t *testing.T) *sql.DB {
	t.Helper()
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	return meta.DB()
}

func pv(device string, at time.Time, channel, ref, path string) store.Event {
	return store.Event{Event: "$pageview", DeviceID: device, Timestamp: at.UnixMilli(), Channel: channel, ReferrerDomain: ref, Properties: map[string]any{"$pathname": path}}
}

// a person who came from Hacker News on their laptop, came back direct, later via a newsletter on
// their phone, signed up, and paid three weeks later: first touch is Hacker News, last non-direct
// touch is the newsletter; batches arriving out of order change nothing
func TestTouchesAcrossDevices(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	day := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	later := []store.Event{
		pv("laptop", day.Add(48*time.Hour), "Direct", "", "/pricing"),
		pv("phone", day.Add(96*time.Hour), "Email", "", "/blog/launch"),
		{Event: "$pageview", DeviceID: "bot", Timestamp: day.UnixMilli(), Channel: "Referral", IsBot: true},
	}
	if err := RecordTouches(ctx, d, 1, "production", later); err != nil {
		t.Fatal(err)
	}
	// the earliest visit arrives last
	if err := RecordTouches(ctx, d, 1, "production", []store.Event{pv("laptop", day, "Referral", "news.ycombinator.com", "/")}); err != nil {
		t.Fatal(err)
	}
	d.Exec(`INSERT INTO device_user_links (project_id, environment, device_id, user_id, linked_at) VALUES (1, 'production', 'laptop', 'u42', '2026-11-03'), (1, 'production', 'phone', 'u42', '2026-11-06')`)

	first, err := TouchFor(ctx, d, 1, "production", "", "u42", FirstTouch)
	if err != nil || first.Referrer != "news.ycombinator.com" || first.Page != "/" {
		t.Fatalf("first touch %+v %v", first, err)
	}
	last, err := TouchFor(ctx, d, 1, "production", "", "u42", LastTouch)
	if err != nil || last.Channel != "Email" || last.Page != "/blog/launch" {
		t.Fatalf("last touch %+v %v", last, err)
	}
	// a visitor who only ever came direct: the last non-direct touch falls back to the first
	RecordTouches(ctx, d, 1, "production", []store.Event{pv("solo", day, "Direct", "", "/")})
	if l, err := TouchFor(ctx, d, 1, "production", "solo", "", LastTouch); err != nil || l.Channel != "Direct" {
		t.Fatalf("direct only %+v %v", l, err)
	}
	// nobody to credit: Unattributed, never a guess
	if _, err := TouchFor(ctx, d, 1, "production", "", "stranger", FirstTouch); err != ErrUnattributed {
		t.Fatalf("stranger: %v", err)
	}
	var n int
	d.QueryRow(`SELECT count(*) FROM visitor_touches WHERE device_id = 'bot'`).Scan(&n)
	if n != 0 {
		t.Fatal("a bot got a touch")
	}
}

// a webhook sent twice counts once; a refund report updates the same payment, never its amount
func TestPaymentsOnce(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	p := Payment{ProjectID: 1, Provider: "paystack", ExternalID: "T123", AmountMinor: 4200000, Currency: "ngn", VisitorID: "laptop", PaidAt: time.Now()}
	for i := 0; i < 2; i++ {
		if err := Record(ctx, d, p); err != nil {
			t.Fatal(err)
		}
	}
	p.RefundedMinor, p.Status, p.AmountMinor = 1000000, "partially_refunded", 1
	if err := Record(ctx, d, p); err != nil {
		t.Fatal(err)
	}
	var n int
	var amount, refunded int64
	var cur, status string
	d.QueryRow(`SELECT count(*), max(amount_minor), max(refunded_minor), max(currency), max(status) FROM payments`).Scan(&n, &amount, &refunded, &cur, &status)
	if n != 1 || amount != 4200000 || refunded != 1000000 || cur != "NGN" || status != "partially_refunded" {
		t.Fatalf("payments: %d %d %d %s %s", n, amount, refunded, cur, status)
	}
	if Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", AmountMinor: 1, Currency: "NGN"}) == nil {
		t.Fatal("a payment with no id was taken")
	}
	if CustomerHash("s", " Ada@Example.com ") != CustomerHash("s", "ada@example.com") || CustomerHash("s", "a") == CustomerHash("t", "a") {
		t.Fatal("customer hash")
	}
}

// naira to dollars and back through stored daily rates; the day used is reported; zero-decimal
// currencies are whole units
func TestConvert(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"result":"success","rates":{"USD":1,"NGN":1600,"GHS":15,"KES":129,"ZAR":18,"JPY":150,"EUR":0.92}}`))
	}))
	defer src.Close()
	RatesURL = src.URL
	if err := RefreshRates(ctx, d, src.Client()); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC()
	usd, used, err := Convert(ctx, d, 4200000, "NGN", "USD", today) // ₦42,000
	if err != nil || usd != 26.25 || used != today.Format("2006-01-02") {
		t.Fatalf("NGN→USD %v %s %v", usd, used, err)
	}
	if v, _, _ := Convert(ctx, d, 1500, "JPY", "USD", today); v != 10 {
		t.Fatalf("JPY %v", v)
	}
	if v, _, _ := Convert(ctx, d, 1000, "USD", "GHS", today.AddDate(0, 0, -400)); v != 150 {
		t.Fatalf("an old payment uses the earliest rates: %v", v)
	}
	if _, _, err := Convert(ctx, d, 100, "XYZ", "USD", today); err != ErrNoRate {
		t.Fatalf("unknown currency: %v", err)
	}
}

func TestSourceName(t *testing.T) {
	for in, want := range map[Touch]string{
		{Referrer: "t.co"}:                          "X",
		{Referrer: "x.com"}:                         "X",
		{Referrer: "l.instagram.com"}:               "Instagram",
		{Referrer: "lm.facebook.com"}:               "Facebook",
		{Referrer: "wa.me"}:                         "WhatsApp",
		{Referrer: "www.google.com.ng"}:             "Google",
		{Source: "IG", Referrer: "l.instagram.com"}: "Instagram",
		{Source: "whatsapp-status"}:                 "whatsapp-status",
		{Source: "whatsapp"}:                        "WhatsApp",
		{Referrer: "news.ycombinator.com"}:          "Hacker News",
		{Referrer: "someblog.ng"}:                   "someblog.ng",
		{}:                                          Unknown,
		{Channel: "Direct"}:                         Unknown,
	} {
		if got := SourceName(in); got != want {
			t.Errorf("%+v → %s, want %s", in, got, want)
		}
	}
}

func TestCredit(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	paid := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	// came from an X thread 10 days before paying, back through Instagram 2 days before
	RecordTouches(ctx, d, 1, "production", []store.Event{
		pv("buyer", paid.Add(-10*24*time.Hour), "Organic Social", "t.co", "/"),
		pv("buyer", paid.Add(-2*24*time.Hour), "Organic Social", "l.instagram.com", "/pricing"),
		pv("old", paid.Add(-120*24*time.Hour), "Organic Social", "t.co", "/"), // outside the 90 days
	})
	get := func(id string) (fs, ls, status string, amount int64) {
		d.QueryRow(`SELECT first_source, last_source, status, amount_minor FROM payments WHERE external_id = ?`, id).Scan(&fs, &ls, &status, &amount)
		return
	}
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "P1", AmountMinor: 7500000, Currency: "NGN", Kind: "first_payment", CustomerHash: "c1", VisitorID: "buyer", PaidAt: paid})
	Credit(ctx, d, 1, "paystack", "P1")
	if fs, ls, _, _ := get("P1"); fs != "X" || ls != "Instagram" {
		t.Fatalf("P1 credit: first %s, last %s", fs, ls)
	}
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "P2", AmountMinor: 100, Currency: "NGN", VisitorID: "old", PaidAt: paid})
	Credit(ctx, d, 1, "paystack", "P2")
	if fs, _, _, _ := get("P2"); fs != Unknown {
		t.Fatalf("a touch 120 days before took the credit: %s", fs)
	}
	// a renewal a month later, from a phone that came straight in: still X / Instagram
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "P3", AmountMinor: 7500000, Currency: "NGN", Kind: "renewal", CustomerHash: "c1", VisitorID: "phone", PaidAt: paid.AddDate(0, 1, 0)})
	Credit(ctx, d, 1, "paystack", "P3")
	if fs, ls, _, _ := get("P3"); fs != "X" || ls != "Instagram" {
		t.Fatalf("renewal credit: %s %s", fs, ls)
	}
	// seen on the page (with the page's amount), then confirmed by the provider with its own
	RecordPaymentRefs(ctx, d, 1, "production", []store.Event{{Event: "$payment", DeviceID: "buyer", Timestamp: paid.UnixMilli(),
		Properties: map[string]any{"provider": "paystack", "reference": "P4", "amount": float64(999), "currency": "NGN"}}})
	if _, _, status, amount := get("P4"); status != "seen" || amount != 999 {
		t.Fatalf("seen: %s %d", status, amount)
	}
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "P4", AmountMinor: 500000, Currency: "NGN", PaidAt: paid})
	if fs, _, status, amount := get("P4"); status != "paid" || amount != 500000 || fs != "X" {
		t.Fatalf("confirmed: %s %d %s", status, amount, fs)
	}
	// and a page event after confirmation never turns it back into "seen"
	RecordPaymentRefs(ctx, d, 1, "production", []store.Event{{Event: "$payment", DeviceID: "buyer", Timestamp: paid.UnixMilli(),
		Properties: map[string]any{"provider": "paystack", "reference": "P4", "amount": float64(1), "currency": "NGN"}}})
	if _, _, status, amount := get("P4"); status != "paid" || amount != 500000 {
		t.Fatalf("a page event changed a confirmed payment: %s %d", status, amount)
	}
}

// the page's numbers: by source under each model, net of refunds, seen kept apart, no-sale sources
func TestReport(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	a := &API{DB: d}
	paid := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	RecordTouches(ctx, d, 1, "production", []store.Event{
		pv("a", paid.Add(-5*24*time.Hour), "Organic Social", "t.co", "/"),
		pv("a", paid.Add(-1*24*time.Hour), "Organic Social", "l.instagram.com", "/shoes"),
		pv("b", paid.Add(-3*24*time.Hour), "Organic Social", "t.co", "/"),
		pv("c", paid.Add(-3*24*time.Hour), "Referral", "news.ycombinator.com", "/"),
		pv("d", paid.Add(-2*24*time.Hour), "Direct", "", "/"),
	})
	for _, p := range []Payment{
		{ExternalID: "1", AmountMinor: 4200000, VisitorID: "a", CustomerHash: "ca"},
		{ExternalID: "2", AmountMinor: 1000000, VisitorID: "d", CustomerHash: "cd"},
		{ExternalID: "3", AmountMinor: 500000, VisitorID: "b", CustomerHash: "cb", Status: "seen"},
	} {
		p.ProjectID, p.Provider, p.Currency, p.PaidAt = 1, "paystack", "NGN", paid
		Record(ctx, d, p)
		Credit(ctx, d, 1, "paystack", p.ExternalID)
	}
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "1", AmountMinor: 4200000, Currency: "NGN", RefundedMinor: 200000, Status: "partially_refunded", PaidAt: paid})
	q := ReportQuery{From: paid.AddDate(0, 0, -30), To: paid.Add(time.Hour), Net: true}
	rep, err := BuildReport(ctx, a, 1, q)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Currency != "NGN" || rep.Revenue != 50000 || rep.Customers != 2 || rep.Seen != 5000 || rep.Visitors != 4 {
		t.Fatalf("totals: %+v", rep)
	}
	if len(rep.Sources) != 2 || rep.Sources[0].Source != "X" || rep.Sources[0].Revenue != 40000 || rep.Sources[0].Visitors != 2 || *rep.Sources[0].Conversion != 0.5 || rep.Sources[0].PaidVia["paystack"] != 1 {
		t.Fatalf("X row: %+v", rep.Sources)
	}
	if rep.Sources[1].Source != Unknown || rep.Sources[1].Revenue != 10000 || rep.Sources[1].Conversion != nil {
		t.Fatalf("Unknown row: %+v", rep.Sources[1])
	}
	if len(rep.NoSales) != 1 || rep.NoSales[0].Source != "Hacker News" {
		t.Fatalf("no sales: %+v", rep.NoSales)
	}
	// the charts' days: every day of the range, the money and the new customers on the day they paid
	var dayRev float64
	var dayCust int
	for _, d := range rep.Days {
		dayRev += d.Revenue
		dayCust += d.Customers
	}
	if len(rep.Days) < 31 || dayRev != rep.Revenue || dayCust != rep.Customers || rep.Days[len(rep.Days)-1].Date < paid.UTC().Format("2006-01-02") {
		t.Fatalf("days: %d days, %v revenue, %d customers", len(rep.Days), dayRev, dayCust)
	}
	q.Model, q.Net = LastTouch, false
	rep, _ = BuildReport(ctx, a, 1, q)
	if rep.Sources[0].Source != "Instagram" || rep.Sources[0].Revenue != 42000 || rep.Sources[0].TopPage != "/shoes" {
		t.Fatalf("last touch, gross: %+v", rep.Sources)
	}
}

// Paystack's export: successful rows in the last 90 days, matched by reference; twice = once
func TestImportPaystack(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	a := &API{DB: d}
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	RecordPaymentRefs(ctx, d, 1, "production", []store.Event{{Event: "$payment", DeviceID: "dev-1", Timestamp: now.UnixMilli(), Properties: map[string]any{"provider": "paystack", "reference": "R1"}}})
	csvText := "\uFEFFTransaction Date,Reference,Status,Amount,Currency,Customer Email\n" +
		"2026-11-20 10:00:00,R1,success,\"5,000.00\",NGN,a@x.com\n" +
		"2026-11-21 10:00:00,R2,success,12000,NGN,b@x.com\n" +
		"2026-11-22 10:00:00,R3,failed,9000,NGN,c@x.com\n" +
		"2026-05-01 10:00:00,R4,success,9000,NGN,d@x.com\n"
	for i := 0; i < 2; i++ {
		res, err := ImportPaystack(ctx, a, 1, strings.NewReader(csvText), now)
		if err != nil || res.Imported != 2 || res.Matched != 1 || res.Skipped != 1 || res.TooOld != 1 {
			t.Fatalf("import %d: %+v %v", i, res, err)
		}
	}
	var n int
	var sum int64
	var vid string
	d.QueryRow(`SELECT count(*), sum(amount_minor), max(visitor_id) FROM payments`).Scan(&n, &sum, &vid)
	if n != 2 || sum != 1700000 || vid != "dev-1" {
		t.Fatalf("payments: %d %d %s", n, sum, vid)
	}
	if _, err := ImportPaystack(ctx, a, 1, strings.NewReader("name,age\nx,1\n"), now); err != errBadExport {
		t.Fatalf("a wrong file: %v", err)
	}
}

func TestDrill(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	a := &API{DB: d}
	paid := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	RecordTouches(ctx, d, 1, "production", []store.Event{
		{Event: "$pageview", DeviceID: "a", Timestamp: paid.Add(-48 * time.Hour).UnixMilli(), ReferrerDomain: "t.co", UTMCampaign: "nov20-thread", Properties: map[string]any{"$pathname": "/"}},
		pv("a", paid.Add(-2*time.Hour), "Organic Search", "www.google.com", "/pricing"),
	})
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "1", AmountMinor: 7500000, Currency: "NGN", Kind: "first_payment", CustomerHash: "ca", VisitorID: "a", PaidAt: paid})
	Credit(ctx, d, 1, "paystack", "1")
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "2", AmountMinor: 7500000, RefundedMinor: 500000, Status: "partially_refunded", Currency: "NGN", Kind: "renewal", CustomerHash: "ca", PaidAt: paid.AddDate(0, 0, 5)})
	Credit(ctx, d, 1, "paystack", "2")
	dr, err := BuildDrill(ctx, a, 1, "X", ReportQuery{From: paid.AddDate(0, 0, -30), To: paid.AddDate(0, 0, 10), Net: true}, "NGN")
	if err != nil || len(dr.Customers) != 1 || len(dr.Campaigns) != 1 || dr.Campaigns[0].Name != "nov20-thread" || dr.Customers[0].Revenue != 145000 {
		t.Fatalf("drill: %+v %v", dr, err)
	}
	kinds := []string{}
	for _, s := range dr.Customers[0].Path {
		kinds = append(kinds, s.Kind)
	}
	if strings.Join(kinds, ",") != "arrived,came_back,paid,renewed,refunded" {
		t.Fatalf("path: %v", kinds)
	}
}

// answers are grouped and land beside the source the payment was credited to
func TestSurvey(t *testing.T) {
	for in, want := range map[string]string{"X": "X", "saw a tweet": "X", "my sister told me": "A friend", "IG reels": "Instagram", "whatsapp status": "WhatsApp", "a podcast": "Other", "A friend": "A friend"} {
		if got := Group(in, DefaultOptions); got != want {
			t.Errorf("%q → %s, want %s", in, got, want)
		}
	}
	ctx := context.Background()
	d := db(t)
	a := &API{DB: d}
	now := time.Now()
	Record(ctx, d, Payment{ProjectID: 1, Provider: "paystack", ExternalID: "P1", AmountMinor: 100000, Currency: "NGN", VisitorID: "v", PaidAt: now})
	Credit(ctx, d, 1, "paystack", "P1")
	for i := 0; i < 2; i++ {
		RecordSurvey(ctx, d, 1, "production", []store.Event{{Event: "$payment_survey", DeviceID: "v", Timestamp: now.UnixMilli(), Properties: map[string]any{"provider": "paystack", "reference": "P1", "answer": "my friend"}}})
	}
	rep, _ := BuildReport(ctx, a, 1, ReportQuery{From: now.Add(-time.Hour), To: now.Add(time.Hour), Net: true})
	if rep.Answers != 1 || len(rep.Sources) != 1 || rep.Sources[0].Source != Unknown || rep.Sources[0].Said["A friend"] != 1 {
		t.Fatalf("said: %+v", rep)
	}
}

// a full t.co referrer names the post; a cut one ("https://t.co/") doesn't
func TestTcoPost(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	at := time.Now()
	RecordTouches(ctx, d, 1, "production", []store.Event{
		{Event: "$pageview", DeviceID: "a", Timestamp: at.UnixMilli(), ReferrerDomain: "t.co", Properties: map[string]any{"$pathname": "/", "$referrer": "https://t.co/AbCd1234Xy"}},
		{Event: "$pageview", DeviceID: "b", Timestamp: at.UnixMilli(), ReferrerDomain: "t.co", Properties: map[string]any{"$pathname": "/", "$referrer": "https://t.co/"}},
	})
	var a, b string
	d.QueryRow(`SELECT first_campaign FROM visitor_touches WHERE device_id = 'a'`).Scan(&a)
	d.QueryRow(`SELECT first_campaign FROM visitor_touches WHERE device_id = 'b'`).Scan(&b)
	if a != "t.co/AbCd1234Xy" || b != "" {
		t.Fatalf("t.co: %q %q", a, b)
	}
}

// a cookieless page's checkout token is swapped for the visit it was handed out on
func TestCheckoutToken(t *testing.T) {
	ctx := context.Background()
	d := db(t)
	now := time.Now()
	RecordPaymentRefs(ctx, d, 1, "production", []store.Event{
		{Event: "$checkout", DeviceID: "hashed-visit", Timestamp: now.UnixMilli(), Properties: map[string]any{"provider": "checkout", "reference": "ct_abc123"}},
		{Event: "$checkout", DeviceID: "x", Timestamp: now.UnixMilli(), Properties: map[string]any{"provider": "paystack", "reference": "ref-1"}}, // refused
	})
	Record(ctx, d, Payment{ProjectID: 1, Provider: "stripe", ExternalID: "pi_1", AmountMinor: 100, Currency: "USD", VisitorID: "ct_abc123", PaidAt: now})
	Record(ctx, d, Payment{ProjectID: 1, Provider: "stripe", ExternalID: "pi_2", AmountMinor: 100, Currency: "USD", VisitorID: "ct_unknown", PaidAt: now})
	var v1, v2 string
	var refs int
	d.QueryRow(`SELECT visitor_id FROM payments WHERE external_id = 'pi_1'`).Scan(&v1)
	d.QueryRow(`SELECT visitor_id FROM payments WHERE external_id = 'pi_2'`).Scan(&v2)
	d.QueryRow(`SELECT count(*) FROM payment_refs WHERE reference = 'ref-1'`).Scan(&refs)
	if v1 != "hashed-visit" || v2 != "" || refs != 0 {
		t.Fatalf("token: %q %q %d", v1, v2, refs)
	}
}
