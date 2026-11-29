# Edge intake and "Your Cloudflare"

Status: design, not built. 26 Nov 2026. Free Cloudflare plan only: no paid Workers plan unless
we are over the free limits for a week. The decision behind it: storage is cheap (about 13 bytes an
event in a columnar store), so the free server's cost is receiving events and answering questions.
Two pieces move that cost: a Worker in front of intake, and a mode where a team's data lives in
its own Cloudflare account. Hosted free and self-hosting stay as they are.

## 1. Edge intake (our Cloudflare account)

**What it is.** A Worker on its own host, `in.clearlook.dev`, that every new script version sends
to. `app.clearlook.dev` stays a plain origin (not proxied), so nothing else about the app changes.

**What it does, in order, per request**

1. Cheap refusals, without touching the origin: wrong method, body over the limit, a key that
   isn't the shape of a write key, a user agent on the bot list (the same list the server uses).
2. Per-project limits: the Workers Rate Limiting binding, keyed by write key, for requests a
   minute; a daily event count in a Durable Object per project, so the 100,000-a-month free cap
   is enforced at the edge and an over-cap site costs us one Worker request, not a server write.
3. Forward to the origin with three headers the origin trusts only with the edge secret:
   `X-Clearlook-Edge` (shared secret), `X-Clearlook-IP` (for the country lookup, never stored)
   and `X-Clearlook-Country` (`request.cf.country`).
4. Launch spikes: when the origin answers 429 or 503, or is slow, the Worker puts the batch on a
   Cloudflare Queue and answers 202. A consumer drains the queue at the rate the origin takes.
   Events keep their own timestamps, so a late batch lands on the right minute. Many requests'
   events are packed into one message (up to 64 KB, one operation), never one message per event.

**Free-plan limits (our account), and what happens at each**

| Limit (free plan) | Per day | At 70% | At 100% |
|---|---|---|---|
| Worker requests | 100,000 | alert to the owner | the route **fails open**: requests go straight to the origin, as before the edge existed |
| Queue operations | 10,000 (about 3,300 messages: write, read, delete) | alert | the Worker stops queueing and forwards straight to the origin |
| Queue message retention | 24 hours | | a message not drained in 24 hours would be lost, so the consumer drains continuously and alerts if the backlog is older than 1 hour |

Events are never dropped for an edge limit: the route is set to fail open, and the script falls
back to `app.clearlook.dev` itself if `in.clearlook.dev` doesn't answer. The counts come from
Cloudflare's GraphQL analytics for the Worker and the queue, read by our server every 5 minutes;
70% raises an alert to the instance owner (the same channels as other alerts).

The 100,000 requests are shared by every hosted site, so the script sends as few as it can:
**one request per page view**, not per event. It holds a page's events (pageview, custom events,
page speed and click-map clicks) and sends them together when the page is hidden, or at 30
seconds or 100 events on a long page, whichever comes first. On a single-page app, one request
per route change at most. At about 1.2 requests per page view, the free edge carries roughly
80,000 page views a day for all sites together; above that the fail-open route sends the rest
straight to the origin, which is today's path. Buying Workers Paid ($5, 10 million requests a
month) is the step when that happens for a week.

**Origin changes.** Accept the edge headers only with the right secret (otherwise the client IP as
today). The script's `data-host` default moves to `in.clearlook.dev` in a new script version; old
versions keep sending straight to the origin, which keeps working.

**Cost.** Nothing on the free plan. Queues have been on Workers Free since February 2026 (10,000
operations a day, messages kept 24 hours). Workers Paid ($5 a month, 10 million requests) only if
the free limits are passed for a week.

**Not in the Worker.** Parsing events, sessions, bot scoring beyond the user-agent list: the
origin keeps doing those, so there is one source of truth.

## 2. "Your Cloudflare": a team's data in its own account

**What the team does.** On Connect your site, a "Deploy to Cloudflare" button (a template repo,
`deploy.workers.cloudflare.com/?url=…`). It creates, in their account: a collector Worker, an
Analytics Engine dataset, and an R2 bucket. Then they create one API token with **Account
Analytics: Read** and **R2: Read** for that bucket, and paste it into Clearlook (or we walk them
through the token page with the right permissions filled in).

**Where events go.** Their script sends to their collector (`<name>.<account>.workers.dev` or their
own domain). The collector:

- writes a summary data point per event to Analytics Engine (index: the project; text fields: path,
  referrer host, channel, country, device type, browser, event name, release; numbers: duration,
  revenue);
- appends the full events to R2 as compressed NDJSON, one file per few minutes, in the same layout
  "Store a copy in your own space" already writes, so the read-back code can read it;
- writes recordings to the same R2 bucket.

**How Clearlook answers questions (the query path)**

| Question | Read from |
|---|---|
| Overview, chart over time, top pages, sources, countries, devices | Analytics Engine SQL API: fast, a few queries per page view |
| Unique visitors | R2 (exact), cached per day as the daily totals we already make; Analytics Engine counts only pageviews and events, because it samples at high volume and can't count distinct people exactly |
| Funnels, people, cohorts, filters on any property, AI investigations | R2 files, read back through the existing read-back path (DuckDB over the fetched files, local cache) |
| Errors, uptime, links | Our server, as today: small, and needed for alerts |

One store interface in the query layer picks the source per question, so pages, alerts and the AI
tools don't change.

**Token storage.** Sealed with the instance key, like Vercel and copy tokens; never sent to the
browser; read-only permissions only, checked when pasted (a token that can write is refused).
Revoking it in Cloudflare stops Clearlook reading at once; the data stays theirs.

**Limits on their free plan** (from Cloudflare's docs, Nov 2026)

- Workers: 100,000 requests a day. The collector gets one request per page view (see above).
- Analytics Engine: 100,000 data points written and 10,000 read queries a day; data kept 3 months;
  at most 20 text fields and 20 numbers per data point, 250 data points per request.
- R2: 10 GB stored free a month.

About 3 million events a month free per team. Over 3 months, history comes from R2 (exact) and the
daily totals.

**Trade-offs**

- A team needs a Cloudflare account; the button makes setup a couple of clicks plus one token.
- Analytics Engine samples heavily written indexes, so its numbers are weighted
  (`SUM(_sample_interval)`) and shown as approximate past a threshold; exact answers come from R2.
- Alerts that need fresh data (a traffic drop) read Analytics Engine every few minutes: about 300
  read queries a day per alert, well inside 10,000.

## 3. Order

1. Script: one request per page view (a new script version; older versions keep working).
2. Edge intake: Worker on `in.clearlook.dev` with fail-open route, per-project limits and daily
   cap, origin trust headers, Queues for spikes with packed messages, the 70% alerts.
3. "Your Cloudflare": template repo and collector, token paste and check, the store interface with
   Analytics Engine for charts and R2 for the rest, Connect your site option.
4. Once real traffic needs it: a bigger server.

## Open questions

- The collector's own domain: `workers.dev` is blocked by some ad blockers; offer a custom domain
  route on the team's own zone.
- Whether daily unique visitors should be computed in their account (a scheduled Worker writing a
  sketch to R2) rather than by us reading R2.
