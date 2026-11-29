import { evaluate, sampled, type Flag, type Result, type Ruleset } from './eval'

/* f.js: loaded by the core script only on sites with active flags. The core hands it a bridge (the
 * first rules fetch, already under way; a way to fetch again; capture; the visitor's context) and
 * forwards flag(), onFlags() and the rest here. Last values live in memory only: a failed fetch
 * keeps them, never empty, never all off (FF-23). Reading a flag sends one $flag_exposure per flag
 * and variant per page visit (FF-32), sampled for plain flags, never for experiments (FF-33).
 * Only the server knows two things: which cohort groups (FX-6) the visitor is in, and their country.
 * When the rules use either, the module asks /v1/flags/groups once, again after identify.
 * device.new_visitor: first seen on this device in the last 30 minutes; known only in identified
 * mode, where storage is allowed (consent-free stores nothing, so nobody is new there). */

type Raw = { ids: { device_id?: string; user_id?: string }; groups?: Record<string, string>; traits?: Record<string, unknown>; account?: Record<string, unknown>; base: Record<string, unknown> }
type Bridge = { first: Promise<Response | null>; get: (etag?: string) => Promise<Response>; capture: (e: string, p: Record<string, unknown>) => void; boot: () => Record<string, unknown>; ctx: () => Raw }

/** the context rules read: the person (identify traits), the account (group traits), the device */
function context() {
  const r = b!.ctx()
  return {
    device_id: r.ids.device_id,
    user_id: r.ids.user_id,
    account_id: r.groups ? Object.values(r.groups)[0] : undefined,
    properties: {
      person: { ...(r.traits ?? {}), ...(r.ids.user_id ? { id: r.ids.user_id } : {}) },
      account: r.account ?? {},
      device: { language: navigator.language, screen_width: r.base.$screen_width, pathname: location.pathname, host: location.host, referrer: r.base.$referrer, ...(country ? { country } : {}), ...fresh(r.ids.device_id) },
    },
  }
}

let b: Bridge | null = null
let rs: Ruleset | null = null
let etag: string | undefined
let at = 0
let values: Record<string, Result> = {}
let url = ''
let member: string[] = []
let country = ''
let first = 0

/** new_visitor, from a first-seen time kept only where storage is allowed (a device id exists) */
function fresh(device?: string): { new_visitor?: boolean } {
  if (!device) return {}
  if (!first)
    try {
      first = Number(localStorage.getItem('_pf_f')) || 0
      if (!first) localStorage.setItem('_pf_f', String((first = Date.now())))
    } catch {
      return {}
    }
  return { new_visitor: Date.now() - first < 1_800_000 }
}

/** do the rules read something only the server knows: a cohort group, or the country? */
function serverFacts(): boolean {
  const conds = [...Object.values(rs?.flags ?? {}).flatMap((f) => (f.rules ?? []).flatMap((r) => r.conditions ?? [])), ...Object.values(rs?.groups ?? {}).flatMap((g) => (g.cohort ? [{ scope: 'group' } as { scope: string; property?: string }] : (g.conditions ?? [])))]
  return conds.some((c) => c.scope === 'group' ? Object.values(rs?.groups ?? {}).some((g) => g.cohort) : c.scope === 'device' && c.property === 'country')
}
let asked: string | null = null
let done = () => {}
const ready = new Promise<void>((r) => (done = r))
const subs = new Set<(v: Record<string, unknown>) => void>()
const seen = new Set<string>()

const take = (r: Response | null) => {
  at = Date.now()
  if (r?.url) url = r.url
  if (!r || r.status === 304 || !r.ok) return
  etag = r.headers.get('ETag') ?? undefined
  return r.json().then((j: Ruleset) => void (rs = j))
}

/** the cohort groups this visitor is in, asked once per person (user id, else device id) */
function groups(ctx: { device_id?: string; user_id?: string }): boolean {
  const who = ctx.user_id || ctx.device_id || ''
  if (!url || who === asked || !serverFacts()) return false
  asked = who
  const q = new URL(url)
  q.pathname += '/groups'
  q.searchParams.set('u', ctx.user_id ?? '')
  q.searchParams.set('d', ctx.device_id ?? '')
  void fetch(q, { credentials: 'omit' })
    .then((r) => (r.ok ? r.json() : null))
    .then((j: { groups?: string[]; country?: string } | null) => {
      if (asked === who && j) (member = j.groups ?? []), (country = (j as { country?: string }).country ?? ''), recompute()
    })
    .catch(() => {})
    .finally(() => done())
  return true
}

function recompute() {
  if (!b || !rs) return done()
  const ctx = { ...context(), groups: member }
  if (groups(ctx)) return // ready waits for the answer (the snippet's ready timeout still applies)
  const next: Record<string, Result> = {}
  for (const k of Object.keys(rs.flags)) next[k] = evaluate(rs, k, ctx)
  const changed = JSON.stringify(next) !== JSON.stringify(values)
  values = next
  done()
  if (changed) for (const cb of subs) try { cb(all()) } catch { /* a listener's error stays its own */ }
}

function all(): Record<string, unknown> {
  const out: Record<string, unknown> = { ...(b?.boot() ?? {}) }
  for (const [k, r] of Object.entries(values)) out[k] = r.value
  return out
}

function exposure(key: string, r: Result) {
  if (!b || r.reason === 'FLAG_NOT_FOUND' || seen.has(key + '\u0000' + r.variant)) return
  seen.add(key + '\u0000' + r.variant)
  const f: Flag | undefined = rs?.flags[key]
  const unit = context().device_id ?? ''
  if (f && unit && !sampled(f, unit)) return
  b.capture('$flag_exposure', { $flag: key, $variant: r.variant, $flag_reason: r.reason, $flag_rule: r.ruleId, $flag_version: rs?.version })
}

const refresh = () => (b ? b.get(etag).then(take, () => {}).then(recompute) : Promise.resolve())

;(window as unknown as { clearlookFlags?: unknown }).clearlookFlags = {
  start(bridge: Bridge) {
    if (b) return
    b = bridge
    void b.first.then(take).catch(() => {}).then(recompute)
    // a tab left open picks up changes when it's looked at again, at most every 5 minutes
    document.addEventListener('visibilitychange', () => document.visibilityState === 'visible' && Date.now() - at > 300_000 && void refresh())
  },
  flag(key: string, fallback?: unknown) {
    const r = values[key]
    if (r) {
      try { exposure(key, r) } catch { /* never break the page */ }
      return r.value
    }
    const boot = b?.boot() ?? {}
    return key in boot ? boot[key] : fallback
  },
  payload(key: string) {
    const r = values[key]
    if (r) try { exposure(key, r) } catch { /* never break the page */ }
    return r?.payload
  },
  all,
  ready: (ms: number) => Promise.race([ready, new Promise<void>((r) => setTimeout(r, ms))]),
  on(cb: (v: Record<string, unknown>) => void) {
    subs.add(cb)
    void ready.then(() => subs.has(cb) && cb(all()))
    return () => void subs.delete(cb)
  },
  refresh,
  recompute,
}
