---
title: The free server's limits
description: What the free server at app.clearlook.dev allows per site and per team.
icon: gauge
order: 40
---

# The free server's limits

Clearlook at app.clearlook.dev is free. To keep it that way, each site and each team has these limits. Self-host, or use your own Cloudflare, for none. The live numbers are always at [app.clearlook.dev/v1/limits](https://app.clearlook.dev/v1/limits).

| Per site | |
|---|---|
| Events a month | 100,000 |
| Errors a month | 10,000 |
| Replays a month | 1,000, kept 14 days |
| Uptime monitors | 5, each checked every 5 minutes |
| Experiments running | 10 |
| Feature flags | Unlimited |

| Per team | |
|---|---|
| Sites | 3, and at most 3 new ones a day |
| Status pages | 3 |
| Short links | 1,000 |
| Members | 10, counting open invitations |

Teams that already had more sites before a limit came in keep them. The limit only stops new ones.

The free server keeps full detail for the last 30 days, and daily totals for 13 months, so your charts, sources and pages go back a year. Filtering or following one person over days older than 30 needs the detail: connect your own copy and everything is kept there in full, and read back when you ask about older days.

At 80% of a monthly limit the team is told once. At 100%, detail stops and daily totals carry on for 7 more days, then that feature pauses for the site until the month ends. Nothing already collected is deleted.
