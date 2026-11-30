package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// a small store: pricing, sign up (in a route group), checkout with Stripe, a thank-you page;
// PostHog and GA calls from before, one Clearlook call
func demoStore(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"package.json":               `{"dependencies":{"next":"15.0.0","@stripe/stripe-js":"4.0.0","posthog-js":"1.0.0"}}`,
		"app/layout.tsx":             `export default function L({children}){return <html><head></head><body>{children}</body></html>}`,
		"app/page.tsx":               `export default function Home(){return <a href="/pricing">Pricing</a>}`,
		"app/pricing/page.tsx":       `export default function P(){ return <button onClick={() => posthog.capture('pricing_viewed')}>Go</button> }`,
		"app/(auth)/signup/page.tsx": "export default function S(){ const done = () => { posthog.capture(\"signed_up\", {plan}); gtag('event', 'sign_up') } }",
		"app/checkout/page.tsx":      "import { loadStripe } from '@stripe/stripe-js'\nexport default function C(){ window.clearlook?.capture('checkout_started') }",
		"app/thank-you/page.tsx":     `export default function T(){ return <p>Thanks</p> }`,
		"app/api/webhook/route.ts":   `export async function POST(){}`,
		"node_modules/x/index.js":    `posthog.capture('should_not_count')`,
		"components/Upgrade.tsx":     `analytics.track('upgrade_clicked')`,
	}
	for p, body := range files {
		full := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestScanDemoStore(t *testing.T) {
	dir := demoStore(t)
	p, _, err := ScanDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Framework != "Next.js (App Router)" {
		t.Fatalf("framework %q", p.Framework)
	}
	ev := map[string]PlanEvent{}
	for _, e := range p.Events {
		ev[e.Name] = e
	}
	if ev["checkout_started"].Status != "tracked" || ev["checkout_started"].Where[0] != "app/checkout/page.tsx:2" {
		t.Fatalf("clearlook call %+v", ev["checkout_started"])
	}
	if ev["signed_up"].Status != "suggested" || !strings.Contains(ev["signed_up"].Why, "posthog") {
		t.Fatalf("posthog event %+v", ev["signed_up"])
	}
	if _, ok := ev["should_not_count"]; ok {
		t.Fatal("node_modules was read")
	}
	goals := map[string]PlanGoal{}
	for _, g := range p.Goals {
		goals[g.Name] = g
	}
	want := map[string]string{"Saw pricing": "/pricing", "Reached sign up": "/signup", "Started checkout": "/checkout", "Finished": "/thank-you"}
	for name, path := range want {
		if goals[name].Kind != "path" || goals[name].Match != path {
			t.Fatalf("goal %s = %+v (all %+v)", name, goals[name], p.Goals)
		}
	}
	if goals["signed_up"].Kind != "event" || goals["Paid"].Kind != "payment" {
		t.Fatalf("event and payment goals %+v", p.Goals)
	}
	if len(p.Funnels) != 1 || strings.Join(p.Funnels[0].Steps, ">") != "Saw pricing>Reached sign up>Started checkout>Finished>Paid" {
		t.Fatalf("funnel %+v", p.Funnels)
	}
	tools := map[string]OtherTool{}
	for _, o := range p.Other {
		tools[o.Tool] = o
	}
	if tools["posthog"].Calls != 2 || tools["posthog"].Switch != "https://clearlook.dev/switch/posthog" || tools["google-analytics"].Calls != 1 || tools["segment"].Calls != 1 {
		t.Fatalf("other tools %+v", p.Other)
	}
	if strings.Join(p.Payments, ",") != "Stripe" {
		t.Fatalf("payments %v", p.Payments)
	}
}

// --check: a tracked call that disappears fails; a person's goals and hand-added events survive a rescan
func TestScanCheckAndMerge(t *testing.T) {
	dir := demoStore(t)
	if err := Scan([]string{"--dir", dir, "--write"}, "test"); err != nil {
		t.Fatal(err)
	}
	// the person edits the plan: their own goal and an event they plan to add
	var p Plan
	b, _ := os.ReadFile(filepath.Join(dir, PlanFile))
	json.Unmarshal(b, &p)
	p.Goals = append(p.Goals, PlanGoal{Name: "Read the docs", Kind: "path", Match: "/docs/*"})
	p.Events = append(p.Events, PlanEvent{Name: "invite_sent", Status: "suggested", Why: "added by hand"})
	b, _ = json.MarshalIndent(p, "", "  ")
	os.WriteFile(filepath.Join(dir, PlanFile), b, 0o644)

	if err := Scan([]string{"--dir", dir, "--check"}, "test"); err != nil {
		t.Fatalf("check should pass: %v", err)
	}
	// the Clearlook call is removed from checkout
	os.WriteFile(filepath.Join(dir, "app/checkout/page.tsx"), []byte("export default function C(){}"), 0o644)
	if err := Scan([]string{"--dir", dir, "--check"}, "test"); err == nil {
		t.Fatal("check passed with a removed tracked event")
	}
	// a rescan keeps the person's goal and event, and marks the removed one
	if err := Scan([]string{"--dir", dir, "--write"}, "test"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, PlanFile))
	var q Plan
	json.Unmarshal(b, &q)
	var docs, invite bool
	status := ""
	for _, g := range q.Goals {
		docs = docs || g.Name == "Read the docs"
	}
	for _, e := range q.Events {
		invite = invite || e.Name == "invite_sent"
		if e.Name == "checkout_started" {
			status = e.Status
		}
	}
	if !docs || !invite || status != "missing" {
		t.Fatalf("merge lost edits or kept status: docs=%v invite=%v checkout_started=%q", docs, invite, status)
	}
}
