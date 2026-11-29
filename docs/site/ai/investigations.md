---
title: Investigations
description: How Clearlook answers "why did this drop?" with evidence, and when it refuses to name a cause.
icon: search-check
order: 12
---

# How investigations work

Ask your AI app "why did signups drop yesterday?" and it calls `investigate`. The analysis runs on Clearlook's server with SQL and simple statistics; your AI only explains the result.

## The steps

1. **Is it real?** The window is compared with the same window 1 to 4 weeks back. Inside that range, the answer is "normal". Fewer than 30 on both sides, it is "not enough data". Neither names a cause.
2. **Where?** Every browser, operating system, device type, country, channel, referring site and campaign is ranked by its share of the change. A slice that collapsed (10 or more before, a quarter or less after) counts even when the total looks normal.
3. **When?** The moment the change started, from that slice's hourly series (5-minute steps for windows under 6 hours).
4. **What changed then?** Production releases, error groups that are new or spiking (and how much of each sits in the slice), uptime outages and campaigns that ended. A brand-new error that first fires within 2 hours after a deploy is tied to that deploy.
5. **The broken step.** For the top error: the conversion rate of visits that hit it against the rest.
6. **Replays** of visits that hit it, when the app has the Replays permission.
7. **Ruled out.** Traffic volume, uptime, traffic sources and tracking are always reported, so you know what was checked.

## The evidence

Every answer ends with a numbered evidence list. Each item has its kind, the claim, the numbers, the window, a link to that exact view, and a confidence (high, medium or low) with the reason. Likely causes point at evidence numbers. The rule your AI follows: quote numbers only from the evidence, and name no cause without an evidence item.

## Asking well

- For conversions, name the goal: "investigate Sign up since yesterday's deploy".
- Exact times work: a window from `2026-11-24T14:00:00Z` to now.
- Releases make the answers much better: see [Releases](/releases).
