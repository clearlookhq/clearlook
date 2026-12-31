---
title: AI tools
description: Every tool Clearlook's MCP server offers, and the permission each needs.
icon: wrench
order: 11
---

# What your AI app can do

Every answer starts with its limits ("Note: …") and carries the project, the window and links back into Clearlook. Text that came from the public internet (page titles, error messages) is marked as untrusted data.

## Setting up

| Tool | What it does |
|---|---|
| `list_projects` | The projects this connection can see |
| `get_install_config` | The write key, snippet and error DSN for a project |
| `verify_install` | Waits for data and says exactly what to fix if none arrives |
| `get_tracking_health` | Whether events are arriving, and from which script versions |
| `create_project` | Adds a site (asks you first) |

## Questions

| Tool | What it does |
|---|---|
| `get_overview` | Visitors, visits, bounce rate and the top pages and sources |
| `get_timeseries` | One metric over time, with chart notes in the window |
| `breakdown` | A metric split by page, source, campaign, country, device, browser and more |
| `compare_periods` | Two periods side by side, by default the same weekdays a week earlier |
| `get_funnel` | Conversion through a list of steps |
| `query_metric`, `query_analysis`, `list_metrics`, `get_schema` | Lower-level questions over the governed metrics |
| `query` | Read-only SQL (needs the SQL permission) |
| `get_web_vitals` | Says honestly that page speed isn't measured yet |

## Why aren't people coming?

| Tool | What it does |
|---|---|
| `diagnose_site` | One verdict on why a website gets few visitors, and the four stages behind it, why visits fell, and what your fixes did. See [Diagnosis](/diagnosis) |
| `list_issues` | What to fix, most important first |
| `list_milestones` | Round numbers the site passed in the last 7 days that have no [share card](/share-cards) yet |
| `get_issue` | One problem: evidence, steps, and a prompt that says what to change and how to check it |
| `verify_issue` | Looks at the live site again: `fixed`, `still_there` or `cant_tell`. Once fixed, it also says what is left before the fix is proven |
| `mark_fixed` | Notes that you fixed it (needs the Make changes permission; changes nothing on your site) |

## Why did it change?

| Tool | What it does |
|---|---|
| `investigate` | The whole analysis on the server, with evidence. See [Investigations](/ai/investigations) |
| `list_anomalies` | Unusual changes Clearlook flagged by itself |
| `list_releases` | Production deploys and when they went live |
| `compare_release` | Before and after one release: visitors, errors, new error groups |
| `list_errors`, `get_error`, `get_error_impact` | Errors, one error in detail, and whether visits that hit it converted less |
| `list_replays`, `get_replay_summary` | Recordings, and one as text (needs the Replays permission) |
| `list_incidents`, `list_links` | Uptime incidents, short links |
| `revenue_by_source`, `revenue_by_post` | Confirmed revenue per source, and per campaign, post or short link ("which post made the most money?") |

## Changes (need the Make changes permission, and your yes)

`create_goal`, `create_alert`, `create_monitor`, `create_short_link`, `create_share_card`, `delete_goal`, `delete_alert`, `pause_monitor`, and `annotate` (a chart note, which needs no confirmation and can be undone). Removals are only offered to apps that can ask you.

## Long jobs

`investigate` can take a while. Apps that support MCP tasks run it in the background; others get a job id and the `get_job` and `cancel_job` tools.

## Skills

Five skills come with the server: `investigate-a-drop`, `weekly-site-check-up`, `check-a-release`, `triage-errors` and `set-up-clearlook`. Apps that support skills over MCP load them directly; others get them as prompts and through `get_playbook`.
