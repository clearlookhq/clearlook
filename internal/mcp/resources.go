package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/clearlookhq/clearlook/internal/sqlq"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* ─────────────────────────────────────────────────────────
 * Resources and prompts (PRD 41.7.4), v0.2:
 *   platform://schemas/trust-envelope/v1   the envelope's JSON Schema
 *   platform://docs/metrics                governed metric definitions
 *   platform://docs/sql                    the views query can read
 *   setup_tracking                         a prompt that installs and checks tracking
 * ───────────────────────────────────────────────────────── */

const envelopeSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "platform://schemas/trust-envelope/v1",
  "type": "object",
  "required": ["project","definition","window","data_state","completeness","traffic","sampling","source","query","dashboard_url","computed_at"],
  "properties": {
    "project": {"type":"object","required":["id","name","environment"],
      "properties":{"id":{"type":"string"},"name":{"type":"string"},"environment":{"type":"string"}}},
    "definition": {"type":"object","required":["metric","version","unit","description"],
      "properties":{"metric":{"type":"string"},"version":{"type":"integer"},"unit":{"type":"string"},
        "description":{"type":"string"},"matched_from":{"type":"string","description":"word the caller used, e.g. 'users'"}}},
    "window": {"type":"object","required":["from","to","timezone","boundaries"],
      "properties":{"from":{"type":"string","format":"date-time"},"to":{"type":"string","format":"date-time"},
        "timezone":{"type":"string"},"boundaries":{"enum":["from_inclusive_to_exclusive"]},
        "resolved_from":{"type":"string","description":"e.g. 'last_week'"},
        "still_filling":{"type":"boolean"},
        "compare_to":{"type":["object","null"]}}},
    "filters": {"type":"array","items":{"type":"string"}},
    "data_state": {"enum":["ok","no_data","empty_window","partial"]},
    "completeness": {"type":"object","required":["rows_returned","rows_total","truncated","records_failed","ingestion_lag_s"],
      "properties":{"rows_returned":{"type":"integer"},"rows_total":{"type":"integer","description":"-1 when more rows exist than were counted"},"truncated":{"type":"boolean"},
        "records_failed":{"type":"integer"},"ingestion_lag_s":{"type":"integer"},
        "late_events_possible_until":{"type":"string","format":"date-time"}}},
    "traffic": {"type":"object","required":["bots_excluded_share","ai_agents_excluded_share"],
      "properties":{"bots_excluded_share":{"type":"number"},"ai_agents_excluded_share":{"type":"number"},
        "consent_mode":{"enum":["consent_free","identified_after_consent","mixed"]}}},
    "sampling": {"type":"object","required":["exact"],"properties":{"exact":{"type":"boolean"}}},
    "source": {"enum":["governed_metric","analysis","exploratory_sql","rollup"]},
    "signals_available": {"type":"object","additionalProperties":{"type":"boolean"}},
    "untrusted_fields": {"type":"array","items":{"type":"string"}},
    "query": {"type":"string"},
    "dashboard_url": {"type":"string","format":"uri"},
    "computed_at": {"type":"string","format":"date-time"},
    "caveats": {"type":"array","items":{"type":"string"},"maxItems":5}
  }
}`

func metricsDoc() string {
	var b strings.Builder
	b.WriteString("# Governed metrics\n\nThese are the numbers query_metric answers. They come from the dashboard's own queries, so the chat answer and the chart agree. Bots are left out of all of them.\n\n| metric | unit | version | breakdowns | means | also called |\n|---|---|---|---|---|---|\n")
	for _, m := range metricList {
		fmt.Fprintf(&b, "| %s | %s | %d | %v | %s | %s |\n", m.Name, m.Unit, m.Version, m.Breaks, m.Says, strings.Join(m.Synonyms, ", "))
	}
	b.WriteString("\nWindows are [from, to) at the project's day boundaries; a date-only `to` means through the end of that day. Presets: today, yesterday, last_7_complete_days, last_30_complete_days, last_90_complete_days, this_week, last_week, this_month, last_month.\n")
	return b.String()
}

func sqlDoc() string {
	var b strings.Builder
	b.WriteString("# SQL views (query)\n\nOne read-only SELECT (or WITH … SELECT) over these views of one project's production data. 200 rows, 10 seconds. No other tables, files, schemas or system functions. Results are exploratory, not governed metrics: filter `NOT is_bot` yourself to match the dashboard.\n")
	for _, v := range sqlq.Views() {
		fmt.Fprintf(&b, "\n## %s\n%s\n\n| column | type | means |\n|---|---|---|\n", v.Name, v.Says)
		for _, c := range v.Columns {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", c.Name, strings.ToLower(c.Type), c.Says)
		}
	}
	b.WriteString("\nExample: `SELECT pathname, count(DISTINCT person) AS people FROM events WHERE event = '$pageview' AND NOT is_bot AND timestamp > now() - INTERVAL 7 DAY GROUP BY 1 ORDER BY 2 DESC LIMIT 20`\n")
	return b.String()
}

const setupPrompt = `Set up tracking for this project, end to end:
1. Call list_projects, pick the project, then get_install_config for it.
2. Add the snippet to the <head> of every page of the site (in a framework, the root layout or index.html), exactly as given. Do not add packages.
3. If the app reports errors, point a Sentry-compatible SDK at the error DSN, or leave it for later.
4. After it is deployed, open the site once, then call verify_install with wait_s: 60 and fix whatever fails.
5. Report what you changed and what verify_install said.`

func (s *Service) resources(srv *sdk.Server, c *caller) {
	static := func(uri, name, title, mime, body string) {
		srv.AddResource(&sdk.Resource{URI: uri, Name: name, Title: title, MIMEType: mime}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: mime, Text: body}}}, nil
		})
	}
	static("platform://schemas/trust-envelope/v1", "trust-envelope", "Trust envelope schema", "application/schema+json", envelopeSchema)
	static("platform://docs/metrics", "metrics", "Governed metrics", "text/markdown", metricsDoc())
	if c.grants["query:sql"] {
		static("platform://docs/sql", "sql", "SQL views", "text/markdown", sqlDoc())
	}
	srv.AddPrompt(&sdk.Prompt{Name: "setup_tracking", Title: "Set up tracking", Description: "Install tracking on a site and check that data arrives."},
		func(ctx context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
			return &sdk.GetPromptResult{Description: "Set up tracking", Messages: []*sdk.PromptMessage{{Role: "user", Content: &sdk.TextContent{Text: setupPrompt}}}}, nil
		})
}
