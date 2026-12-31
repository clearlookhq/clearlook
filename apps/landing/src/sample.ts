/* ─────────────────────────────────────────────────────────
 * THE SAMPLE SITE behind the landing page's app window.
 * The window renders the app's real Sidebar and Web page; their
 * questions to /api are answered here, in the page, from a made-up
 * site (example.com). Nothing leaves the browser. Only /api calls
 * are caught; everything else goes out as usual.
 * ───────────────────────────────────────────────────────── */

type Filter = { dimension?: string; op?: string; value?: string | string[] }
type Body = { filters?: Filter[]; kind?: string; range?: { from: string; to: string }; compare?: { from: string; to: string }; interval?: string; dimension?: string; limit?: number }

const TOTAL = { visitors: 17240, visits: 21980, pageviews: 48910, bounce_rate: 41.2, visit_duration: 134, views_per_visit: 2.23 }
const BEFORE = { visitors: 14610, visits: 18890, pageviews: 43620, bounce_rate: 44.8, visit_duration: 122, views_per_visit: 2.31 }

const ROWS: Record<string, [string, number][]> = {
  channel: [
    ['Organic Search', 6120],
    ['Direct', 4380],
    ['AI Assistants', 1840],
    ['Organic Social', 1630],
    ['Referral', 1210],
    ['Email', 980],
  ],
  referrer_domain: [
    ['google.com', 5480],
    ['chatgpt.com', 1520],
    ['x.com', 1210],
    ['news.ycombinator.com', 860],
    ['linkedin.com', 420],
    ['perplexity.ai', 320],
  ],
  utm_source: [
    ['newsletter', 980],
    ['launch', 640],
    ['x', 310],
    ['partner', 180],
  ],
  utm_campaign: [
    ['november-launch', 720],
    ['weekly-digest', 540],
    ['black-friday', 260],
  ],
  pathname: [
    ['/', 7020],
    ['/pricing', 3110],
    ['/blog/launch', 2440],
    ['/docs', 1380],
    ['/signup', 1120],
    ['/changelog', 640],
  ],
  entry_page: [
    ['/', 6210],
    ['/blog/launch', 2380],
    ['/pricing', 1410],
    ['/docs', 980],
  ],
  exit_page: [
    ['/pricing', 2610],
    ['/', 2330],
    ['/signup', 1210],
    ['/docs', 860],
  ],
  country_code: [
    ['US', 5120],
    ['GB', 2210],
    ['NG', 1840],
    ['DE', 1460],
    ['IN', 1320],
    ['CA', 860],
  ],
  region_code: [
    ['US-CA', 1610],
    ['GB-ENG', 1980],
    ['NG-LA', 1240],
    ['US-NY', 1120],
  ],
  city: [
    ['London', 1610],
    ['Lagos', 1240],
    ['New York', 1120],
    ['San Francisco', 980],
    ['Berlin', 760],
  ],
  device_type: [
    ['desktop', 10420],
    ['mobile', 6280],
    ['tablet', 540],
  ],
  browser: [
    ['Chrome', 9810],
    ['Safari', 4720],
    ['Firefox', 1310],
    ['Edge', 960],
    ['Arc', 440],
  ],
  os: [
    ['macOS', 6820],
    ['Windows', 4710],
    ['iOS', 3640],
    ['Android', 1820],
    ['Linux', 250],
  ],
  event: [
    ['Signed up', 412],
    ['Started trial', 208],
    ['Upgraded', 64],
    ['Invited teammate', 51],
  ],
}

const STEP: Record<string, number> = { minute: 60_000, hour: 3_600_000, day: 86_400_000, week: 7 * 86_400_000, month: 30 * 86_400_000 }

/** a believable day: quiet nights, a working-day hump, a little noise, growing week on week */
function shape(t: number, scale: number, seed: number) {
  const h = new Date(t).getUTCHours() + new Date(t).getUTCMinutes() / 60
  const day = 0.35 + 0.65 * Math.max(0, Math.sin(((h - 6) / 18) * Math.PI))
  // days differ: weekends dip, a launch day spikes, the rest wander
  const d = Math.floor(t / 86_400_000)
  const dow = new Date(t).getUTCDay()
  const weekday = dow === 0 || dow === 6 ? 0.72 : 1
  const wander = 1 + 0.18 * Math.sin(d * 1.31 + seed) + 0.1 * Math.sin(d * 2.87)
  const launch = d % 9 === 4 ? 1.55 : 1
  const noise = 0.88 + 0.24 * Math.abs(Math.sin((t / 3_600_000) * 1.7 + seed))
  return scale * day * weekday * wander * launch * noise
}

function buckets(range: { from: string; to: string }, interval: string, scale: number, seed: number) {
  const step = STEP[interval] ?? STEP.hour
  const from = Math.floor(Date.parse(range.from) / step) * step
  const to = Date.parse(range.to)
  const out = []
  for (let t = from; t <= to && out.length < 2000; t += step) {
    const v = Math.max(1, Math.round(shape(t, scale * (step / 3_600_000), seed)))
    out.push({
      t: new Date(t).toISOString(),
      visitors: v,
      visits: Math.round(v * 1.27),
      pageviews: Math.round(v * 2.84),
      bounce_rate: 38 + 8 * Math.abs(Math.sin(t / 7e6 + seed)),
      visit_duration: 110 + Math.round(40 * Math.abs(Math.sin(t / 9e6))),
      views_per_visit: 2.1 + 0.3 * Math.abs(Math.sin(t / 5e6)),
    })
  }
  return out
}

/** a filter narrows everything to that row's share of the site, so clicking "ChatGPT" really narrows */
function share(filters: Filter[] | undefined) {
  let k = 1
  for (const f of filters ?? []) {
    const v = Array.isArray(f.value) ? f.value[0] : f.value
    const row = (ROWS[f.dimension ?? ''] ?? []).find(([key]) => key === v)
    const part = row ? row[1] / TOTAL.visitors : 0.3
    k *= f.op === 'is_not' || f.op === 'not' ? 1 - part : part
  }
  return k
}

const scaled = <T extends Record<string, number>>(o: T, k: number) => Object.fromEntries(Object.entries(o).map(([key, v]) => [key, /rate|duration|per_visit/.test(key) ? v : Math.max(0, Math.round(v * k))])) as T

function answer(b: Body): unknown {
  const k = share(b.filters)
  switch (b.kind) {
    case 'web_overview':
      return b.compare ? [[scaled(TOTAL, k)], [scaled(BEFORE, k)]] : [[scaled(TOTAL, k)]]
    case 'web_buckets': {
      const r = b.range ?? { from: new Date(Date.now() - 7 * 86_400_000).toISOString(), to: new Date().toISOString() }
      const cur = buckets(r, b.interval ?? 'hour', 100 * k, 1)
      return b.compare ? [cur, buckets(b.compare, b.interval ?? 'hour', 84 * k, 2)] : [cur]
    }
    case 'web_breakdown':
      return [(ROWS[b.dimension ?? ''] ?? []).slice(0, b.limit ?? 6).map(([key, visitors]) => ({ key, visitors: Math.max(1, Math.round(visitors * k)) }))]
    case 'web_live': {
      const now = Date.now()
      const live = [5, 6, 4, 7, 9, 8, 6, 7, 10, 12, 9, 8, 11, 13, 12, 10, 9, 11, 14, 16, 13, 12, 15, 17, 14, 16, 19, 18, 21, 24]
      return [[{ visitors: 24 }], [], [], [], live.map((value, i) => ({ t: new Date(now - (29 - i) * 60_000).toISOString(), value }))]
    }
    case 'web_vitals': {
      // the site, then its slowest pages, at the 75th percentile
      const site = { loads: Math.round(41200 * k), lcp: 1840, inp: 120, cls: 0.04, fcp: 1020, ttfb: 310 }
      const pages = [
        { key: '/blog/launch', loads: Math.round(6100 * k), lcp: 3120, inp: 180, cls: 0.12, fcp: 1610, ttfb: 420 },
        { key: '/pricing', loads: Math.round(8900 * k), lcp: 2210, inp: 140, cls: 0.06, fcp: 1180, ttfb: 330 },
        { key: '/', loads: Math.round(17400 * k), lcp: 1690, inp: 110, cls: 0.03, fcp: 960, ttfb: 290 },
        { key: '/signup', loads: Math.round(2900 * k), lcp: 1480, inp: 90, cls: 0.02, fcp: 880, ttfb: 270 },
      ]
      return [[site], pages]
    }
    case 'web_goals': {
      const rows = [
        { id: 'g1', uniques: Math.round(1380 * k), total: Math.round(1460 * k), revenue: null },
        { id: 'g2', uniques: Math.round(412 * k), total: Math.round(431 * k), revenue: Math.round(26700 * k) },
        { id: 'g3', uniques: Math.round(2210 * k), total: Math.round(2790 * k), revenue: null },
      ]
      return [rows, [{ visitors: Math.round(TOTAL.visitors * k) }]]
    }
    default:
      return [[]]
  }
}

const GOALS = [
  { id: 'g1', name: 'Signed up', kind: 'path', match: '/welcome' },
  { id: 'g2', name: 'Upgraded', kind: 'event', match: 'plan_upgraded', revenue_prop: 'amount', currency: 'USD' },
  { id: 'g3', name: 'Read the docs', kind: 'path', match: '/docs*' },
]

const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200, headers: { 'Content-Type': 'application/json' } })

export function serveSample() {
  const real = window.fetch.bind(window)
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.pathname : input.url
    const path = url.replace(location.origin, '')
    if (!path.startsWith('/api/')) return real(input, init)
    if (/\/query$/.test(path)) {
      let body: Body = {}
      try {
        body = JSON.parse(String(init?.body ?? '{}'))
      } catch {
        /* no body */
      }
      return json({ results: answer(body), ms: 12 })
    }
    // the app sends questions asked together as one batch (lib/api.ts askQuery)
    if (/\/query\/batch$/.test(path)) {
      let qs: Body[] = []
      try {
        qs = JSON.parse(String(init?.body ?? '{}')).queries ?? []
      } catch {
        /* no body */
      }
      return json({ answers: qs.map((q) => ({ status: 200, body: { results: answer(q), ms: 12 } })) })
    }
    if (path.endsWith('/goals')) return json({ goals: GOALS })
    if (path.endsWith('/web-funnels')) return json({ funnels: [] })
    return json({})
  }
}
