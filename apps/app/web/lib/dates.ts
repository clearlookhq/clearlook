import type { Interval, Range } from '@platform/query'

import { customDays, type Preset } from '@platform/query'
export type { Preset }
export { customDays }

export const PRESETS: { id: Preset; label: string; group: string; hint?: string }[] = [
  { id: '30m', label: 'Last 30 minutes', group: 'Live' },
  { id: '24h', label: 'Last 24 hours', group: 'Days' },
  { id: 'today', label: 'Today', group: 'Days' },
  { id: 'yesterday', label: 'Yesterday', group: 'Days' },
  { id: '7d', label: 'Last 7 days', group: 'Ranges' },
  { id: '30d', label: 'Last 30 days', group: 'Ranges' },
  { id: '90d', label: 'Last 90 days', group: 'Ranges' },
  { id: 'mtd', label: 'Month to date', group: 'Ranges' },
  { id: '12mo', label: 'Last 12 months', group: 'Ranges' },
]

export { rangeFor } from '@platform/query'

/** The period just before `r`, the same length. */
export function previous(r: Range): Range {
  const len = Date.parse(r.to) - Date.parse(r.from)
  return { from: new Date(Date.parse(r.from) - len).toISOString(), to: r.from, timezone: r.timezone }
}

export function intervalFor(p: Preset): Interval {
  const c = customDays(p)
  if (c) return (Date.parse(c.to) - Date.parse(c.from)) / 86_400_000 > 180 ? 'week' : 'day'
  return p === '30m' ? 'minute' : p === 'today' || p === 'yesterday' || p === '24h' ? 'hour' : p === '12mo' ? 'month' : 'day'
}

export function formatBucket(iso: string, interval: Interval, tz: string) {
  const d = new Date(iso.endsWith('Z') || iso.includes('+') ? iso : iso.replace(' ', 'T') + 'Z')
  const o: Intl.DateTimeFormatOptions =
    interval === 'minute' || interval === 'hour' ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' } : interval === 'month' ? { month: 'short', year: '2-digit' } : { day: 'numeric', month: 'short' }
  return new Intl.DateTimeFormat('en-GB', { ...o, timeZone: tz }).format(d)
}

export function formatDuration(s: number) {
  if (!s) return '0s'
  const m = Math.floor(s / 60)
  const r = Math.round(s % 60)
  return m ? `${m}m ${String(r).padStart(2, '0')}s` : `${r}s`
}

/** a range as words: the preset's label, or "12 Oct to 20 Nov" */
export function presetLabel(p: Preset) {
  const c = customDays(p)
  if (!c) return PRESETS.find((x) => x.id === p)?.label ?? p
  const f = (d: string) => new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', ...(c.from.slice(0, 4) !== c.to.slice(0, 4) ? { year: 'numeric' as const } : {}), timeZone: 'UTC' }).format(new Date(`${d}T12:00:00Z`))
  return `${f(c.from)} to ${f(c.to)}`
}
