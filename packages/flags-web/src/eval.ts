/* The flag evaluator, a line-for-line port of internal/flags/eval.go (main PRD 12.4). Both run the
 * shared vector file and the same cases in CI, so a browser and the server always agree. */

export type Variant = { key: string; weight: number; payload?: unknown }
export type Condition = { scope: 'person' | 'device' | 'account' | 'group'; property: string; op: string; value?: unknown; ignoreCase?: boolean }
export type Rule = { id: string; conditions: Condition[]; rollout: number; variant?: string; startsAt?: string; endsAt?: string }
export type Flag = {
  key: string
  salt: string
  kind: 'boolean' | 'multivariate' | 'config'
  enabled: boolean
  variants: Variant[]
  defaultVariant: string
  bucketBy: 'device' | 'account'
  rules: Rule[] | null
  prerequisites?: { flag: string; variant: string }[]
  sampleRate?: number
  experiment?: boolean
}
export type Group = { conditions?: Condition[]; cohort?: boolean }
export type Ruleset = { version: number; hashVersion: number; flags: Record<string, Flag>; groups?: Record<string, Group> }
export type Context = { device_id?: string; user_id?: string; account_id?: string; properties?: Record<string, Record<string, unknown>>; groups?: string[]; now?: number }
export type Result = { variant: string; value: unknown; payload?: unknown; reason: string; ruleId?: string; bucket?: number; missingProperties?: string[] }

const enc = new TextEncoder()

/** MurmurHash3 x86 32-bit over UTF-8 bytes */
export function murmur3(s: string, seed: number): number {
  const d = enc.encode(s)
  const n = d.length >> 2
  let h = seed >>> 0
  const c1 = 0xcc9e2d51
  const c2 = 0x1b873593
  let k = 0
  for (let i = 0; i < n; i++) {
    const j = i << 2
    k = d[j] | (d[j + 1] << 8) | (d[j + 2] << 16) | (d[j + 3] << 24)
    k = Math.imul(k, c1)
    k = (k << 15) | (k >>> 17)
    k = Math.imul(k, c2)
    h ^= k
    h = (h << 13) | (h >>> 19)
    h = (Math.imul(h, 5) + 0xe6546b64) | 0
  }
  k = 0
  const t = n << 2
  switch (d.length & 3) {
    case 3:
      k ^= d[t + 2] << 16
    // falls through
    case 2:
      k ^= d[t + 1] << 8
    // falls through
    case 1:
      k ^= d[t]
      k = Math.imul(k, c1)
      k = (k << 15) | (k >>> 17)
      k = Math.imul(k, c2)
      h ^= k
  }
  h ^= d.length
  h ^= h >>> 16
  h = Math.imul(h, 0x85ebca6b)
  h ^= h >>> 13
  h = Math.imul(h, 0xc2b2ae35)
  h ^= h >>> 16
  return h >>> 0
}

export const bucket = (salt: string, unit: string, seed: number) => murmur3(salt + ':' + unit, seed) % 10000

const str = (v: unknown): string => (v == null ? '' : typeof v === 'string' ? v : String(v))

function serve(f: Flag, variant: string, reason: string, ruleId?: string, b?: number, missing?: string[]): Result {
  const v = f.variants.find((x) => x.key === variant)
  const r: Result = { variant, value: f.kind === 'boolean' ? variant === 'true' : variant, reason }
  if (v?.payload !== undefined) r.payload = v.payload
  if (ruleId) r.ruleId = ruleId
  if (b) r.bucket = b
  if (missing?.length) r.missingProperties = [...new Set(missing)].sort()
  return r
}

function pick(vs: Variant[], b: number): string {
  let cum = 0
  for (const v of vs) {
    cum += v.weight
    if (b < cum) return v.key
  }
  return vs.length ? vs[vs.length - 1].key : ''
}

const semver = (s: string): number[] | null => {
  const p = s.trim().replace(/^v/, '').split(/[-+]/)[0].split('.')
  if (!p.length || p.length > 3) return null
  const out = [0, 0, 0]
  for (let i = 0; i < p.length; i++) {
    if (!/^\d+$/.test(p[i])) return null
    out[i] = Number(p[i])
  }
  return out
}
const cmpN = (a: number, b: number) => (a < b ? -1 : a > b ? 1 : 0)
const cmpOp = (op: string, c: number) => (op === 'gt' ? c > 0 : op === 'gte' ? c >= 0 : op === 'lt' ? c < 0 : op === 'lte' ? c <= 0 : false)
/** only what the server reads: a day (2026-11-27) or RFC 3339; Date.parse alone takes "9" as a year */
const when = (s: string) => {
  const t = /^\d{4}-\d{2}-\d{2}$/.test(s) ? Date.parse(s + 'T00:00:00Z') : /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/.test(s) ? Date.parse(s) : NaN
  return isNaN(t) ? null : t
}
const res: Record<string, RegExp | null> = {}

/** [holds, property was missing] */
function match(c: Condition, ctx: Context): [boolean, boolean] {
  const v = ctx.properties?.[c.scope]?.[c.property]
  if (v == null) return [c.op === 'is_not_set', c.op !== 'is_not_set' && c.op !== 'is_set']
  if (c.op === 'is_set') return [true, false]
  if (c.op === 'is_not_set') return [false, false]
  const s = str(v)
  const norm = (x: string) => (c.ignoreCase ? x.toLowerCase() : x)
  const want = norm(str(c.value))
  switch (c.op) {
    case 'equals':
      return [norm(s) === want, false]
    case 'not_equals':
      return [norm(s) !== want, false]
    case 'in':
    case 'not_in': {
      const list = Array.isArray(c.value) ? c.value.map(str) : [str(c.value)]
      return [list.some((x) => norm(x) === norm(s)) === (c.op === 'in'), false]
    }
    case 'contains':
      return [norm(s).includes(want), false]
    case 'not_contains':
      return [!norm(s).includes(want), false]
    case 'starts_with':
      return [norm(s).startsWith(want), false]
    case 'ends_with':
      return [norm(s).endsWith(want), false]
    case 'regex': {
      const k = (c.ignoreCase ? 'i:' : ':') + str(c.value)
      if (!(k in res)) {
        try {
          res[k] = new RegExp(str(c.value), c.ignoreCase ? 'i' : '')
        } catch {
          res[k] = null
        }
      }
      return [!!res[k]?.test(s), false]
    }
    case 'gt':
    case 'gte':
    case 'lt':
    case 'lte': {
      // plain decimal numbers only, as the server reads them
      const num = /^-?\d+(\.\d+)?([eE][+-]?\d+)?$/
      if (!num.test(s) || !num.test(str(c.value))) return [false, false]
      const a = Number(s)
      const b = Number(str(c.value))
      return [cmpOp(c.op, cmpN(a, b)), false]
    }
    case 'before':
    case 'after': {
      const a = when(s)
      const b = when(str(c.value))
      if (a == null || b == null) return [false, false]
      return [c.op === 'before' ? a < b : a > b, false]
    }
    case 'semver_gt':
    case 'semver_gte':
    case 'semver_lt':
    case 'semver_lte': {
      const a = semver(s)
      const b = semver(str(c.value))
      if (!a || !b) return [false, false]
      let r = 0
      for (let i = 0; i < 3 && !r; i++) r = cmpN(a[i], b[i])
      return [cmpOp(c.op.slice(7), r), false]
    }
  }
  return [false, false]
}

/** a condition, target groups included (Go: matchIn) */
function matchIn(rs: Ruleset, c: Condition, ctx: Context): [boolean, string[]] {
  if (c.scope !== 'group') {
    const [m, miss] = match(c, ctx)
    return [m, miss ? [c.scope + '.' + c.property] : []]
  }
  const [inside, missing] = member(rs, c.property, ctx)
  return [c.op === 'not_in_group' ? !inside : inside, missing]
}

/** a cohort group asks the context (the server's answer); a rules group needs all its conditions */
function member(rs: Ruleset, id: string, ctx: Context): [boolean, string[]] {
  const g = rs.groups?.[id]
  if (!g) return [false, []]
  if (g.cohort) return [(ctx.groups ?? []).includes(id), []]
  const missing: string[] = []
  for (const c of g.conditions ?? []) {
    const [m, miss] = match(c, ctx)
    if (miss) missing.push(c.scope + '.' + c.property)
    if (!m) return [false, missing]
  }
  return [true, missing]
}

export function evaluate(rs: Ruleset, key: string, ctx: Context, depth = 0): Result {
  const f = rs.flags[key]
  if (!f) return { variant: '', value: undefined, reason: 'FLAG_NOT_FOUND' }
  if (!f.enabled) return serve(f, f.defaultVariant, 'DISABLED')
  if (depth > 5) return serve(f, f.defaultVariant, 'PREREQUISITE_FAILED')
  for (const p of f.prerequisites ?? []) if (evaluate(rs, p.flag, ctx, depth + 1).variant !== p.variant) return serve(f, f.defaultVariant, 'PREREQUISITE_FAILED')
  const unit = (f.bucketBy === 'account' ? ctx.account_id : ctx.device_id) ?? ''
  const now = ctx.now ?? Date.now()
  const missing: string[] = []
  for (const r of f.rules ?? []) {
    if ((r.startsAt && now < Date.parse(r.startsAt)) || (r.endsAt && now >= Date.parse(r.endsAt))) continue
    let ok = true
    for (const c of r.conditions ?? []) {
      const [m, miss] = matchIn(rs, c, ctx)
      missing.push(...miss)
      if (!m) {
        ok = false
        break
      }
    }
    if (!ok) continue
    if ((r.rollout < 10000 || !r.variant) && !unit) return serve(f, f.defaultVariant, 'TARGETING_KEY_MISSING', r.id, 0, missing)
    let b = 0
    if (r.rollout < 10000) {
      b = bucket(f.salt, unit, 0)
      if (b >= r.rollout) continue
    }
    if (r.variant) return serve(f, r.variant, 'TARGETING_MATCH', r.id, b, missing)
    const vb = bucket(f.salt, unit, 1)
    return serve(f, pick(f.variants, vb), 'SPLIT', r.id, vb, missing)
  }
  return serve(f, f.defaultVariant, 'DEFAULT', undefined, 0, missing)
}

/** plain-flag exposures are sampled by unit at the flag's rate; experiments always send (FF-33) */
export function sampled(f: Flag, unit: string): boolean {
  if (f.experiment || f.sampleRate == null || f.sampleRate >= 1) return true
  return bucket(f.salt, unit, 2) < f.sampleRate * 10000
}
