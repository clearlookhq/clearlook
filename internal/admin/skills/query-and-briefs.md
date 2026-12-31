---
name: clearlook-query-and-briefs
description: Asking Clearlook questions from an AI app over MCP.
---

# Questions over MCP

- **Server:** `{{BASE}}/mcp`, signed in with OAuth when the app connects; each call names its project.
- **Start:** `list_projects`, then `get_overview` for a week at a glance.
- **Numbers:** `list_metrics` and `query_metric` use the governed metrics, the same definitions as the dashboard; `query_analysis` covers funnels, retention and breakdowns. Each answer carries what it counts, what it leaves out and how complete it is. `get_schema` lists events and properties; `get_tracking_health` says why numbers may look off.
- **SQL:** `query` is read-only, 200 rows and 10 seconds, and only when the connection was given SQL. Its results are exploratory, not governed: `NOT is_bot` matches the dashboard.
- **Errors, uptime, links:** `list_errors`, `get_error`, `list_incidents`, `list_links`.
- **Why nobody comes:** `diagnose_site` gives one verdict, `list_issues` what to fix, `get_issue` the fix. After the fix is live, `verify_issue` looks again. Say how sure it is, and never make up a score.
