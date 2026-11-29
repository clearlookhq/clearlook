/* ─────────────────────────────────────────────────────────
 * SAVED INSIGHTS (PRD 10.11): from a saved definition to a query
 * A saved insight keeps the Insights page's own settings ("def")
 * with a relative date range. The page, the dashboard tiles and
 * the subscription sender all turn a def into a query here, so
 * the three always ask the same question.
 * ───────────────────────────────────────────────────────── */
import type { Dimension, Filter, FunnelOrder, Interval, QuerySpec, Range } from './index'

/** a relative range, or a fixed one written as custom:YYYY-MM-DD:YYYY-MM-DD (both days included) */
export type Preset = 'today' | 'yesterday' | '24h' | '7d' | '30d' | '90d' | 'mtd' | '12mo' | '30m' | `custom:${string}`

export const customDays = (p: string) => {
  const m = /^custom:(\d{4}-\d{2}-\d{2}):(\d{4}-\d{2}-\d{2})$/.exec(p)
  return m && m[1] <= m[2] ? { from: m[1], to: m[2] } : null
}
export type InsightKind = 'trends' | 'funnels' | 'retention' | 'paths'

/* ── relative ranges, in a timezone ── */

function offset(d: Date, tz: string) {
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', { timeZone: tz, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' })
      .formatToParts(d)
      .map((p) => [p.type, p.value]),
  )
  const asUtc = Date.UTC(+parts.year, +parts.month - 1, +parts.day, +parts.hour, +parts.minute, +parts.second)
  return asUtc - Math.floor(d.getTime() / 1000) * 1000
}

/** Midnight of the day containing `d`, in `tz`, as a real instant. */
function startOfDay(d: Date, tz: string, addDays = 0) {
  const local = new Date(d.getTime() + offset(d, tz))
  const mid = Date.UTC(local.getUTCFullYear(), local.getUTCMonth(), local.getUTCDate() + addDays)
  return new Date(mid - offset(new Date(mid), tz))
}

export function rangeFor(p: Preset, tz: string, now = new Date()): Range {
  const day = (n: number) => startOfDay(now, tz, n).toISOString()
  const c = customDays(p)
  // noon UTC of a calendar day is that same day in every zone within twelve hours
  if (c) return { from: startOfDay(new Date(`${c.from}T12:00:00Z`), tz).toISOString(), to: startOfDay(new Date(`${c.to}T12:00:00Z`), tz, 1).toISOString(), timezone: tz }
  switch (p) {
    case '30m':
      return { from: new Date(now.getTime() - 30 * 60_000).toISOString(), to: new Date(now.getTime() + 60_000).toISOString(), timezone: tz }
    case '24h': {
      // the last 24 whole hours and this one
      const h = Math.floor(now.getTime() / 3_600_000) * 3_600_000
      return { from: new Date(h - 23 * 3_600_000).toISOString(), to: new Date(h + 3_600_000).toISOString(), timezone: tz }
    }
    case 'today':
      return { from: day(0), to: day(1), timezone: tz }
    case 'yesterday':
      return { from: day(-1), to: day(0), timezone: tz }
    case '7d':
      return { from: day(-6), to: day(1), timezone: tz }
    case '30d':
      return { from: day(-29), to: day(1), timezone: tz }
    case '90d':
      return { from: day(-89), to: day(1), timezone: tz }
    case 'mtd': {
      const local = new Date(now.getTime() + offset(now, tz))
      return { from: day(1 - local.getUTCDate()), to: day(1), timezone: tz }
    }
    case '12mo':
      return { from: day(-364), to: day(1), timezone: tz }
    default:
      return { from: day(-29), to: day(1), timezone: tz }
  }
}

/* ── cohorts as a filter: "" (everyone), "in:<id>" or "not_in:<id>" ── */

export const cohortFilters = (people?: string) => {
  const m = /^(in|not_in):(\d+)$/.exec(people ?? '')
  // the server reads dimension "cohort" (op in / not_in); the web filter type does not list it
  return m ? ([{ dimension: 'cohort', op: m[1], value: m[2] }] as unknown as Filter[]) : undefined
}

/* ── trends ── */

export type TrendMath = 'total' | 'unique_users' | 'unique_sessions'
export type TrendSeries = { event: string; math: TrendMath }
export type TrendDef = { series: TrendSeries[]; preset: Preset; interval: Interval; breakdown: Dimension | 'none'; viz?: 'line' | 'bar'; stack?: boolean; compare?: boolean; people?: string }
export const TREND_DEFAULT: TrendDef = { series: [{ event: '$pageview', math: 'unique_users' }], preset: '30d', interval: 'day', breakdown: 'none' }
export const trendSpec = (d: TrendDef, range: Range) => ({
  kind: 'trends' as const,
  range,
  interval: d.interval,
  series: d.series,
  breakdown: d.breakdown === 'none' ? undefined : d.breakdown,
  filters: cohortFilters(d.people),
})

/* ── funnels ── */

export type FunnelStep = { events: string[] }
export type FunnelExclusion = { events: string[]; from: number; to: number }
export type FunnelDef = { steps: FunnelStep[]; preset: Preset; win: string; order: FunnelOrder; unit: string; breakdown: Dimension | 'none'; view: 'steps' | 'trend' | 'time' | 'table'; exclusions: FunnelExclusion[]; conversions: 'first' | 'every'; people?: string }
export const FUNNEL_DEFAULT: FunnelDef = { steps: [{ events: ['$pageview'] }, { events: ['signup_started'] }, { events: ['signup_completed'] }], preset: '30d', win: '14d', order: 'sequential', unit: 'person', breakdown: 'none', view: 'steps', exclusions: [], conversions: 'first' }
export const FUNNEL_WINDOWS: Record<string, number> = { '1h': 3600, '1d': 86400, '7d': 7 * 86400, '14d': 14 * 86400, '30d': 30 * 86400, '90d': 90 * 86400 }
export function funnelSpec(d: FunnelDef, range: Range) {
  const accountType = d.unit.startsWith('account:') ? d.unit.slice(8) : undefined
  return {
    kind: 'funnel' as const,
    range,
    steps: d.steps,
    window: FUNNEL_WINDOWS[d.win] ?? FUNNEL_WINDOWS['14d'],
    order: d.order,
    unit: (accountType ? 'account' : d.unit) as 'person' | 'session' | 'account',
    accountType,
    breakdown: d.breakdown === 'none' ? undefined : d.breakdown,
    // only exclusions that still point at two existing steps
    exclusions: d.exclusions.filter((e) => e.to <= d.steps.length && e.from < e.to),
    conversions: d.order === 'sequential' ? d.conversions : ('first' as const),
    filters: cohortFilters(d.people),
  }
}

/* ── retention ── */

export const RETENTION_ANY = '__any__'
export type RetentionPeriod = 'day' | 'week' | 'month'
export type RetentionDef = { start: string; back: string; entry: 'first' | 'recurring'; period: RetentionPeriod; count: string; mode: 'bounded' | 'unbounded'; breakdown: Dimension | 'none'; preset: Preset; view: 'grid' | 'curve'; unit: string; people?: string }
export const RETENTION_DEFAULT: RetentionDef = { start: 'signup_completed', back: RETENTION_ANY, entry: 'first', period: 'week', count: '8', mode: 'bounded', breakdown: 'none', preset: '90d', view: 'grid', unit: 'person' }
export function retentionSpec(d: RetentionDef, range: Range) {
  const accountType = d.unit.startsWith('account:') ? d.unit.slice(8) : undefined
  return {
    kind: 'retention' as const,
    range,
    start: { events: [d.start] },
    back: { events: d.back === RETENTION_ANY ? [] : [d.back] },
    period: d.period,
    periods: Number(d.count),
    entry: d.entry,
    mode: d.mode,
    breakdown: d.breakdown === 'none' ? undefined : d.breakdown,
    unit: accountType ? ('account' as const) : ('person' as const),
    accountType,
    filters: cohortFilters(d.people),
  }
}

/* ── paths ── */

export type PathsDef = { preset: Preset; unit: 'page' | 'event'; startAt: string; endAt: string; length: string; exclude: string[]; people?: string }
export const PATHS_DEFAULT: PathsDef = { preset: '30d', unit: 'page', startAt: '', endAt: '', length: '5', exclude: [] }
export const pathsSpec = (d: PathsDef, range: Range) => ({
  kind: 'paths' as const,
  range,
  pathUnit: d.unit,
  startAt: d.startAt || undefined,
  endAt: d.startAt ? undefined : d.endAt || undefined,
  length: Number(d.length) || 5,
  exclude: d.exclude.length ? d.exclude : undefined,
  filters: cohortFilters(d.people),
})

/** the most travelled route: from the busiest first step, follow the busiest next step each time */
export function topRoute(rows: { step: number; node: string; next: string; visits: number }[]): { nodes: string[]; visits: number } {
  const first = new Map<string, number>()
  for (const r of rows) if (Number(r.step) === 1) first.set(r.node, (first.get(r.node) ?? 0) + Number(r.visits))
  let node = [...first.entries()].sort((a, b) => b[1] - a[1])[0]?.[0]
  if (node == null) return { nodes: [], visits: 0 }
  const nodes = [node]
  let visits = first.get(node) ?? 0
  for (let step = 1; step < 10; step++) {
    const best = rows.filter((r) => Number(r.step) === step && r.node === node && r.next).sort((a, b) => Number(b.visits) - Number(a.visits))[0]
    if (!best) break
    node = best.next
    visits = Number(best.visits)
    nodes.push(node)
  }
  return { nodes, visits }
}

/* ── one entry point, and the headline number ── */

/** the same question over an explicit range (the period before, for a report) */
export function savedSpecFor(kind: InsightKind, def: Record<string, unknown>, range: Range): QuerySpec {
  if (kind === 'funnels') return funnelSpec({ ...FUNNEL_DEFAULT, ...def } as FunnelDef, range) as QuerySpec
  if (kind === 'retention') return retentionSpec({ ...RETENTION_DEFAULT, ...def } as RetentionDef, range) as QuerySpec
  if (kind === 'paths') return pathsSpec({ ...PATHS_DEFAULT, ...def } as PathsDef, range) as unknown as QuerySpec
  return trendSpec({ ...TREND_DEFAULT, ...def } as TrendDef, range) as QuerySpec
}

const LABELS: Record<string, string> = { today: 'today', yesterday: 'yesterday', '24h': 'the last 24 hours', '7d': 'the last 7 days', '30d': 'the last 30 days', '90d': 'the last 90 days', mtd: 'this month so far', '12mo': 'the last 12 months', '30m': 'the last 30 minutes' }
const label = (p: Preset) => LABELS[p] ?? (customDays(p) ? `${customDays(p)!.from} to ${customDays(p)!.to}` : 'the range')

/** the query a saved insight asks; `preset` (a dashboard's range) wins over its own */
export function savedSpec(kind: InsightKind, def: Record<string, unknown>, tz: string, preset?: Preset | null): QuerySpec {
  if (kind === 'funnels') {
    const d = { ...FUNNEL_DEFAULT, ...def } as FunnelDef
    return funnelSpec(d, rangeFor(preset ?? d.preset, tz)) as QuerySpec
  }
  if (kind === 'retention') {
    const d = { ...RETENTION_DEFAULT, ...def } as RetentionDef
    return retentionSpec(d, rangeFor(preset ?? d.preset, tz)) as QuerySpec
  }
  if (kind === 'paths') {
    const d = { ...PATHS_DEFAULT, ...def } as PathsDef
    return pathsSpec(d, rangeFor(preset ?? d.preset, tz)) as unknown as QuerySpec
  }
  const d = { ...TREND_DEFAULT, ...def } as TrendDef
  return trendSpec(d, rangeFor(preset ?? d.preset, tz)) as QuerySpec
}

export type Headline = { value: string; n: number; unit: 'count' | 'percent'; label: string; series: number[]; steps?: { name: string; n: number }[] }

/** the one number a report leads with, said in words, plus a small series to draw */
export function headline(kind: InsightKind, def: Record<string, unknown>, results: unknown[][], preset?: Preset | null): Headline {
  if (kind === 'funnels') {
    const d = { ...FUNNEL_DEFAULT, ...def } as FunnelDef
    const steps = ((results[0]?.[0] as { steps?: number[] } | undefined)?.steps ?? []).map(Number)
    const first = steps[0] ?? 0
    const last = steps[steps.length - 1] ?? 0
    const pct = first ? (100 * last) / first : 0
    return { value: `${Math.round(pct)}%`, n: pct, unit: 'percent', steps: d.steps.map((x, i) => ({ name: x.events.join(' or '), n: steps[i] ?? 0 })), label: `converted, ${steps.map((n) => n.toLocaleString('en-US')).join(' → ')}, over ${label(preset ?? d.preset)}`, series: steps }
  }
  if (kind === 'retention') {
    const d = { ...RETENTION_DEFAULT, ...def } as RetentionDef
    const cohorts = (results[0] ?? []) as { cohort: string; size: number; kept: number[] }[]
    const n = Number(d.count)
    const days = d.period === 'month' ? 30 : d.period === 'week' ? 7 : 1
    const avg = Array.from({ length: n }, (_, k) => {
      let size = 0
      let kept = 0
      for (const c of cohorts) if (Date.parse(c.cohort) + (k + 2) * days * 86_400_000 <= Date.now()) (size += Number(c.size)), (kept += Number(c.kept[k] ?? 0))
      return size ? (100 * kept) / size : 0
    })
    return { value: `${Math.round(avg[0] ?? 0)}%`, n: avg[0] ?? 0, unit: 'percent', label: `came back in ${d.period} 1, on average`, series: avg }
  }
  if (kind === 'paths') {
    const d = { ...PATHS_DEFAULT, ...def } as PathsDef
    const route = topRoute((results[0] ?? []) as { step: number; node: string; next: string; visits: number }[])
    return { value: route.visits.toLocaleString('en-US'), n: route.visits, unit: 'count', label: `visits took ${route.nodes.join(' → ') || 'no route'}, ${label(preset ?? d.preset)}`, series: [] }
  }
  const d = { ...TREND_DEFAULT, ...def } as TrendDef
  const rows = (results[0] ?? []) as { value: number }[]
  const total = d.breakdown === 'none' ? Number((results[d.series.length]?.[0] as { value?: number } | undefined)?.value ?? 0) : rows.reduce((a, r) => a + Number(r.value), 0)
  const what = d.series[0]?.math === 'total' ? `${d.series[0]?.event}` : d.series[0]?.math === 'unique_sessions' ? `visits with ${d.series[0]?.event}` : `people who did ${d.series[0]?.event}`
  return { value: total.toLocaleString('en-US'), n: total, unit: 'count', label: `${what}, ${label(preset ?? d.preset)}`, series: rows.map((r) => Number(r.value)) }
}
