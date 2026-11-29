/* Sends realistic sample traffic through the real capture endpoint.
 *   npx tsx scripts/seed.ts [--days 30] [--key pk_live_…] [--live 10]
 * --live N keeps sending current visits for N minutes (for the live view).
 * --users N sends N signed-in product users over --days, who come back with a
 *   realistic decay (for retention); paid sign-ups fade faster than organic.
 * Needs the server running with TRUST_GEO_HEADER=X-Country for countries. */
import { readFileSync } from 'node:fs'
import { v7 as uuidv7 } from 'uuid'

const arg = (n: string, d?: string) => {
  const i = process.argv.indexOf(`--${n}`)
  return i > -1 ? process.argv[i + 1] : d
}
const HOST = arg('host', 'http://localhost:8000')!
const KEY = arg('key') ?? readFileSync(new URL('../../../.data/dev-write-key', import.meta.url), 'utf8').trim()
const DAYS = Number(arg('days', '30'))
const LIVE = Number(arg('live', '0'))
const USERS = Number(arg('users', '0'))
const SITE = 'https://acme.dev'

const pick = <T>(xs: readonly (readonly [T, number])[]): T => {
  const total = xs.reduce((a, [, w]) => a + w, 0)
  let r = Math.random() * total
  for (const [v, w] of xs) if ((r -= w) <= 0) return v
  return xs[0][0]
}

const SOURCES: [{ ref: string; q?: string }, number][] = [
  [{ ref: '' }, 30],
  [{ ref: 'https://www.google.com/' }, 26],
  [{ ref: 'https://news.ycombinator.com/item?id=4821' }, 9],
  [{ ref: 'https://github.com/acme/platform' }, 8],
  [{ ref: 'https://www.reddit.com/r/selfhosted/' }, 6],
  [{ ref: 'https://x.com/' }, 5],
  [{ ref: 'https://duckduckgo.com/' }, 4],
  [{ ref: '', q: '?utm_source=newsletter&utm_medium=email&utm_campaign=november' }, 7],
  [{ ref: 'https://www.bing.com/', q: '?gclid=abc123' }, 3],
  [{ ref: 'https://dev.to/some-post' }, 2],
]

const COUNTRIES: [string, number][] = [['NG', 24], ['US', 22], ['GB', 10], ['DE', 8], ['IN', 8], ['KE', 6], ['FR', 5], ['BR', 4], ['CA', 4], ['NL', 3], ['GH', 3], ['ZA', 3]]

const AGENTS: [string, number][] = [
  ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36', 30],
  ['Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36', 22],
  ['Mozilla/5.0 (Macintosh; Intel Mac OS X 14_1) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15', 12],
  ['Mozilla/5.0 (X11; Linux x86_64; rv:132.0) Gecko/20100101 Firefox/132.0', 8],
  ['Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1', 16],
  ['Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36', 12],
]

const LANDING: [string, number][] = [['/', 40], ['/docs/self-host', 14], ['/blog/posthog-alternative', 12], ['/pricing', 10], ['/docs', 9], ['/changelog', 5], ['/blog/clickhouse-on-4gb', 6], ['/compare/posthog', 4]]
const NEXT: Record<string, [string, number][]> = {
  '/': [['/docs', 30], ['/pricing', 30], ['/docs/self-host', 20], ['/blog/posthog-alternative', 10], ['/changelog', 10]],
  '/docs': [['/docs/self-host', 40], ['/docs/sdk', 30], ['/docs/install', 30]],
  '/docs/self-host': [['/docs/install', 50], ['/pricing', 20], ['/signup', 30]],
  '/pricing': [['/signup', 45], ['/docs', 30], ['/compare/posthog', 25]],
  '/signup': [['/welcome', 70], ['/pricing', 30]],
}

function visit(at: number) {
  const src = pick(SOURCES)
  const country = pick(COUNTRIES)
  const ua = pick(AGENTS)
  const ip = `${10 + Math.floor(Math.random() * 200)}.${Math.floor(Math.random() * 255)}.${Math.floor(Math.random() * 255)}.${Math.floor(Math.random() * 255)}`
  const events: unknown[] = []
  let path = pick(LANDING)
  let t = at
  const pages = Math.random() < 0.42 ? 1 : 1 + Math.ceil(Math.random() * 5)
  for (let i = 0; i < pages; i++) {
    const url = SITE + path + (i === 0 && src.q ? src.q : '')
    events.push({
      id: uuidv7(),
      event: '$pageview',
      timestamp: new Date(t).toISOString(),
      properties: { $current_url: url, $pathname: path, ...(i === 0 && src.ref ? { $referrer: src.ref } : { $referrer: i ? SITE + '/' : '' }), $screen_width: ua.includes('Mobile') ? 390 : 1512 },
    })
    if (path === '/docs/install' && Math.random() < 0.5)
      events.push({ id: uuidv7(), event: 'docs_command_copied', timestamp: new Date(t + 9000).toISOString(), properties: { $current_url: url, command: 'docker compose up -d' } })
    if (path === '/pricing' && Math.random() < 0.35)
      events.push({ id: uuidv7(), event: 'plan_selected', timestamp: new Date(t + 12000).toISOString(), properties: { $current_url: url, plan: pick<string>([['cloud', 6], ['scale', 2], ['self-host', 8]]) } })
    if (path === '/signup') events.push({ id: uuidv7(), event: 'signup_started', timestamp: new Date(t + 5000).toISOString(), properties: { $current_url: url } })
    if (path === '/welcome') events.push({ id: uuidv7(), event: 'signup_completed', timestamp: new Date(t + 2000).toISOString(), properties: { $current_url: url } })
    const next = NEXT[path]
    if (!next) break
    path = pick(next)
    t += 15_000 + Math.random() * 150_000
  }
  return { events, ua, ip, country }
}

async function send(v: ReturnType<typeof visit>, historical: boolean) {
  // the dev server restarts on every code change: wait it out instead of dying
  for (let attempt = 0; ; attempt++) {
    try {
      const r = await fetch(`${HOST}/v1/b?key=${KEY}`, {
        method: 'POST',
        headers: { 'Content-Type': 'text/plain', 'User-Agent': v.ua, 'X-Forwarded-For': v.ip, 'X-Country': v.country },
        body: JSON.stringify({ sent_at: new Date().toISOString(), historical, lib: { name: 'seed', version: '1' }, events: v.events }),
      })
      if (!r.ok) console.error(r.status, await r.text())
      return
    } catch (e) {
      if (attempt >= 30) throw e
      await new Promise((r) => setTimeout(r, 1000))
    }
  }
}

async function pool<T>(items: T[], n: number, fn: (x: T) => Promise<void>) {
  let i = 0
  await Promise.all(Array.from({ length: n }, async () => {
    while (i < items.length) await fn(items[i++])
  }))
}

/* ── signed-in product users ──────────────────────────────
 * Anonymous on their device until they sign up, then identify with
 * traits; each belongs to a company (group) with plan, MRR and seats.
 * A few sign up twice with the same email, a few share a device,
 * and a few send the junk id "anonymous", to exercise identity.
 * ───────────────────────────────────────────────────────── */

const FIRST = ['Ada', 'Tunde', 'Zainab', 'Kemi', 'Liam', 'Maya', 'Noah', 'Amara', 'Chidi', 'Sofia', 'Ravi', 'Ife', 'Lena', 'Omar', 'Yuki', 'Kwame', 'Nia', 'Ezra', 'Ana', 'Jonas']
const LAST = ['Okafor', 'Adeyemi', 'Smith', 'Mensah', 'Garcia', 'Patel', 'Bello', 'Muller', 'Kim', 'Ndlovu', 'Rossi', 'Ibrahim', 'Silva', 'Chen', 'Owusu']
const COMPANY_WORDS = ['Lagoon', 'Northwind', 'Kora', 'Baobab', 'Tidal', 'Copper', 'Savanna', 'Harbor', 'Pebble', 'Orbit', 'Juniper', 'Atlas', 'Cedar', 'Nimbus', 'Delta']
const COMPANY_KIND = ['Labs', 'Pay', 'Health', 'Logistics', 'Studio', 'Cloud', 'Foods', 'Bank', 'Works', 'AI']
const companies = Array.from({ length: 150 }, (_, i) => {
  // deterministic, so company traits can be resent alone (--groups) and still match
  const plan = i % 33 === 0 ? 'enterprise' : i % 8 === 0 ? 'business' : i % 3 === 0 ? 'team' : 'free'
  const seats = plan === 'free' ? 1 + (i % 3) : plan === 'team' ? 3 + (i % 10) : plan === 'business' ? 10 + (i % 40) : 50 + (i % 200)
  const mrr = { free: 0, team: 25 * seats, business: 45 * seats, enterprise: 60 * seats }[plan]
  return { key: `co_${(4000 + i).toString(36)}`, name: `${COMPANY_WORDS[i % COMPANY_WORDS.length]} ${COMPANY_KIND[(i * 7) % COMPANY_KIND.length]}`, plan, seats, mrr }
})

function productUser(n: number, now: number, shared?: { device: string; ua: string; ip: string; country: string }) {
  const src = pick(SOURCES)
  const paid = src.ref.includes('bing') || (src.q ?? '').includes('gclid')
  const organic = src.ref.includes('google') || src.ref.includes('duckduckgo') || src.ref.includes('github')
  const country = shared?.country ?? pick(COUNTRIES)
  const ua = shared?.ua ?? pick(AGENTS)
  const ip = shared?.ip ?? `${10 + (n % 200)}.${Math.floor(Math.random() * 255)}.${Math.floor(Math.random() * 255)}.${n % 255}`
  const device = shared?.device ?? uuidv7()
  const first = FIRST[n % FIRST.length]
  const last = LAST[(n * 7) % LAST.length]
  const user = `user_${(1000 + n).toString(36)}@acme-customer.test`
  const email = `${first}.${last}${n}@example.test`.toLowerCase()
  const co = companies[(n * 13) % companies.length]
  const signup = now - Math.floor(Math.random() * DAYS) * 86_400_000 - Math.floor(Math.random() * 10) * 3_600_000
  const keep = paid ? 0.55 : organic ? 0.82 : 0.72
  const batches: ReturnType<typeof visit>[] = []
  const session = (at: number, events: { event: string; path: string; anon?: boolean; props?: Record<string, unknown> }[], firstVisit = false) => {
    const sid = uuidv7()
    let t = at
    batches.push({
      ua,
      ip,
      country,
      events: events.map((e, i) => {
        t += i ? 20_000 + Math.random() * 240_000 : 0
        return {
          id: uuidv7(),
          event: e.event,
          timestamp: new Date(t).toISOString(),
          device_id: device,
          ...(e.anon ? {} : { user_id: user, groups: { company: co.key } }),
          session_id: sid,
          properties: {
            $current_url: 'https://app.acme.dev' + e.path + (firstVisit && i === 0 && src.q ? src.q : ''),
            $pathname: e.path,
            $referrer: firstVisit && i === 0 ? src.ref : 'https://app.acme.dev/',
            ...e.props,
          },
        }
      }),
    })
  }
  // anonymous until signup, then identify (links the device), then the company's traits
  session(
    signup,
    [
      { event: '$pageview', path: '/signup', anon: true },
      { event: '$identify', path: '/signup', props: { $set: { email, name: `${first} ${last}`, plan: co.plan, role: pick<string>([['founder', 2], ['engineer', 5], ['product', 3], ['growth', 2]]) } } },
      { event: '$groupidentify', path: '/signup', props: { $group_type: 'company', $group_key: co.key, $group_set: { name: co.name, plan: co.plan, mrr: co.mrr, seats: co.seats } } },
      { event: 'signup_completed', path: '/welcome' },
      { event: 'project_created', path: '/projects/new' },
    ],
    true,
  )
  for (let d = 1; signup + d * 86_400_000 < now; d++) {
    const week = d / 7
    // daily odds; compounded over a week this gives roughly 55% back in week 1 fading to a loyal 10%
    const p = 0.02 + 0.14 * Math.pow(keep, week)
    if (Math.random() > p * (d % 7 === 5 || d % 7 === 6 ? 0.5 : 1)) continue
    const at = signup + d * 86_400_000 + (Math.random() - 0.5) * 6 * 3_600_000
    if (at >= now) break
    const acts: { event: string; path: string }[] = [{ event: '$pageview', path: '/dashboard' }, { event: 'dashboard_viewed', path: '/dashboard' }]
    if (Math.random() < 0.45) acts.push({ event: 'insight_created', path: '/insights/new' })
    if (Math.random() < 0.12) acts.push({ event: 'invite_sent', path: '/settings/team' })
    session(at, acts)
  }
  return { batches, device, ua, ip, country, email, user }
}

/** The same person signing up again with another user id and the same email. */
function duplicateOf(u: ReturnType<typeof productUser>, n: number, now: number) {
  const at = now - Math.floor(Math.random() * 20) * 86_400_000
  const id = `user_${(9000 + n).toString(36)}@acme-customer.test`
  return {
    ua: u.ua,
    ip: u.ip,
    country: u.country,
    events: [
      { id: uuidv7(), event: '$identify', timestamp: new Date(at).toISOString(), device_id: uuidv7(), user_id: id, properties: { $current_url: 'https://app.acme.dev/signup', $pathname: '/signup', $set: { email: u.email, name: 'Second account' } } },
      { id: uuidv7(), event: 'signup_completed', timestamp: new Date(at + 4000).toISOString(), user_id: id, properties: { $current_url: 'https://app.acme.dev/welcome', $pathname: '/welcome' } },
    ],
  }
}

if (process.argv.includes('--groups')) {
  // resend every company's traits (name, plan, MRR, seats)
  const now = new Date().toISOString()
  const batch = {
    ua: AGENTS[0][0],
    ip: '10.0.0.1',
    country: 'NG',
    // sent by one real member of each company, as an app would after sign-in
    events: companies.map((co, i) => ({
      id: uuidv7(),
      event: '$groupidentify',
      timestamp: now,
      user_id: `user_${(1000 + Array.from({ length: 150 }, (_, n) => n).find((n) => (n * 13) % 150 === i)!).toString(36)}@acme-customer.test`,
      groups: { company: co.key },
      properties: { $group_type: 'company', $group_key: co.key, $group_set: { name: co.name, plan: co.plan, mrr: co.mrr, seats: co.seats } },
    })),
  }
  await send(batch, false)
  console.log(`sent traits for ${companies.length} companies`)
} else if (USERS) {
  const now = Date.now()
  const users = Array.from({ length: USERS }, (_, i) => productUser(i, now))
  // a few devices used by two people (the second signs in on the first one's device)
  const sharers = users.slice(0, 6).map((u, i) => productUser(USERS + i, now, { device: u.device, ua: u.ua, ip: u.ip, country: u.country }))
  const dupes = users.slice(10, 22).map((u, i) => duplicateOf(u, i, now))
  const junk = Array.from({ length: 8 }, () => ({ ...visit(now - Math.random() * 3 * 86_400_000), events: [{ id: uuidv7(), event: 'dashboard_viewed', timestamp: new Date(now - 3_600_000).toISOString(), user_id: 'anonymous', device_id: uuidv7(), properties: { $current_url: 'https://app.acme.dev/dashboard', $pathname: '/dashboard' } }] }))
  const all = [...users, ...sharers].flatMap((u) => u.batches).concat(dupes, junk)
  console.log(`sending ${USERS} product users in ${all.length} visits`)
  const t0 = Date.now()
  await pool(all, 16, (v) => send(v, true))
  console.log(`done in ${((Date.now() - t0) / 1000).toFixed(1)} s`)
} else if (LIVE) {
  console.log(`sending live visits for ${LIVE} minutes`)
  const end = Date.now() + LIVE * 60_000
  while (Date.now() < end) {
    // send each event at its own moment, so nothing is stamped in the future
    const v = visit(Date.now())
    for (const e of v.events as { timestamp: string }[]) {
      const wait = Date.parse(e.timestamp) - Date.now()
      setTimeout(() => {
        e.timestamp = new Date().toISOString()
        void send({ ...v, events: [e] }, false)
      }, Math.max(0, wait))
    }
    await new Promise((r) => setTimeout(r, 1500 + Math.random() * 6000))
  }
} else {
  const visits: ReturnType<typeof visit>[] = []
  const now = Date.now()
  for (let d = DAYS; d >= 0; d--) {
    const day = new Date(now - d * 86_400_000)
    const weekday = day.getUTCDay()
    const growth = 1 + (DAYS - d) / DAYS // traffic grows over the month
    const base = (weekday === 0 || weekday === 6 ? 70 : 130) * growth * (d === 18 ? 3.2 : 1) // a Hacker News day
    for (let i = 0; i < base; i++) {
      const hour = pick<number>([[7, 2], [9, 5], [11, 7], [13, 8], [15, 8], [17, 6], [19, 5], [21, 3], [23, 1], [2, 1]])
      const at = Date.UTC(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate(), hour, Math.floor(Math.random() * 60), Math.floor(Math.random() * 60))
      if (at < now) visits.push(visit(at))
    }
    // a few crawlers, counted apart
    for (let i = 0; i < 8; i++) visits.push({ ...visit(now - d * 86_400_000), ua: 'Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)' })
  }
  console.log(`sending ${visits.length} visits`)
  const t0 = Date.now()
  await pool(visits, 16, (v) => send(v, true))
  console.log(`done in ${((Date.now() - t0) / 1000).toFixed(1)} s`)
}
