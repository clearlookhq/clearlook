import { useEffect, useState } from 'react'
import { Liveline, type LivelineSeries } from 'liveline'
import type { Interval, Range } from '@platform/query'
import { useTokens } from '../lib/tokens'
import { EmptyState } from './EmptyState'
import { Loading } from './Loading'

/* ─────────────────────────────────────────────────────────
 * TIME CHART
 * Benji Taylor's Liveline (MIT) drawing our numbers: one canvas,
 * everything lerps, a scrub that reads time and value.
 *
 * Liveline's right edge is the wall clock. A range that ends now
 * is drawn as is; a past range is shifted so its end sits at
 * "now", and the time labels shift it back.
 * ───────────────────────────────────────────────────────── */

/** a moment drawn on the chart as a thin line: a deploy, a note */
export type ChartMark = { t: string; label: string; detail?: string; href?: string; kind?: 'deploy' | 'note' | 'outage' | 'incident' | 'campaign' | 'google' }
export const MARK_RING: Record<string, string> = { deploy: 'var(--fg-3)', note: 'var(--accent)', outage: 'var(--danger)', incident: 'var(--warning)', campaign: 'var(--positive)', google: 'var(--fg-2)' }

export type ChartSeries = { id: string; label: string; points: { t: string; value: number }[]; tone: 'accent' | 'muted' | 'commit'; /** any CSS colour; wins over tone */ color?: string }

const toSec = (iso: string) => Date.parse(iso.endsWith('Z') || iso.includes('+') ? iso : iso.replace(' ', 'T') + 'Z') / 1000

export function TimeChart({
  series,
  range,
  interval,
  tz,
  format,
  height = 260,
  live = false,
  compact = false,
  onHover,
  formatX,
  fit = false,
  loading = false,
  marks,
  onSelect,
}: {
  series: ChartSeries[]
  range: Range
  interval: Interval
  tz: string
  format: (n: number) => string
  /** px, or 'fill' to take the parent's height */
  height?: number | 'fill'
  /** a real-time window: no shifting, momentum on */
  live?: boolean
  /** small cards: no value badge or momentum arrows, so the line runs to the axis (the number is in the card's title) */
  compact?: boolean
  /** hover position, with time in real (unshifted) seconds; null when the pointer leaves */
  onHover?: (p: { time: number; x: number; y: number } | null) => void
  /** axis labels for charts whose x is not a date (time in real seconds) */
  formatX?: (t: number) => string
  /** the line runs edge to edge: the window is exactly first point to last */
  fit?: boolean
  /** still fetching: a loader, never "nothing here" before the answer is in */
  loading?: boolean
  /** deploys and notes, drawn where they happened */
  marks?: ChartMark[]
  /** drag across the chart: the stretch picked, in real seconds, and its middle in px */
  onSelect?: (s: { from: number; to: number; x: number; width: number }) => void
}) {
  // state, not a ref: the chart mounts after its data, and the width is measured when it does
  const [box, setBox] = useState<HTMLDivElement | null>(null)
  const [w, setW] = useState(0)
  const [sel, setSel] = useState<{ x0: number; x1: number } | null>(null)
  useEffect(() => {
    const el = box
    if (!el || (!marks?.length && !onSelect)) return
    const ro = new ResizeObserver(() => setW(el.clientWidth))
    ro.observe(el)
    setW(el.clientWidth)
    return () => ro.disconnect()
  }, [box, marks?.length, !!onSelect])
  const { colors, mode } = useTokens(['accent', 'fg-4', 'commit'] as const)
  // Liveline draws on a canvas, so CSS variables are resolved to real colours first
  const resolve = (c: string) => {
    const m = /^var\((--[\w-]+)\)$/.exec(c)
    return m ? getComputedStyle(document.documentElement).getPropertyValue(m[1]).trim() || c : c
  }
  const now = Date.now() / 1000
  const from = toSec(range.from)
  const end = Math.min(toSec(range.to), now)
  const times = (series[0]?.points ?? []).map((p) => toSec(p.t))
  const lo = times.length ? Math.min(...times) : from
  const hi = times.length ? Math.max(...times) : end
  // fit: the last point sits at "now" so Liveline's head is the newest bucket
  const shift = live ? 0 : fit ? now - hi : now - end
  // Liveline keeps room at the right of the head; widen a little so the first bucket stays on screen
  const windowSecs = fit ? Math.max(60, (hi - lo) * 1.04) : Math.max(60, (end - from) * (live ? 1 : 1.1))

  // Liveline's x: the right edge is now plus a small buffer (5% with the value badge, 1.5% without)
  const geo = { left: 0, right: compact ? 48 : 80, buffer: compact ? 0.015 : 0.05 }
  const xToTime = (x: number) => {
    const rightEdge = Date.now() / 1000 + windowSecs * geo.buffer
    const plot = w - geo.left - geo.right
    return rightEdge - windowSecs + ((x - geo.left) / plot) * windowSecs - shift
  }
  const toPoints = (s: ChartSeries) => s.points.map((p) => ({ time: toSec(p.t) + shift, value: Number(p.value) }))
  const color = (s: ChartSeries) => (s.color ? resolve(s.color) : s.tone === 'accent' ? colors.accent : s.tone === 'commit' ? colors.commit : colors['fg-4'])

  const spanDays = (end - from) / 86400
  const opts: Intl.DateTimeFormatOptions =
    (interval === 'minute' || interval === 'hour') && spanDays <= 1.5
      ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
      : interval === 'hour'
        ? { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
        : interval === 'month'
          ? { month: 'short', year: '2-digit' }
          : { day: 'numeric', month: 'short' }
  const fmt = new Intl.DateTimeFormat('en-GB', { ...opts, timeZone: tz })
  const dayOnly = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: tz })
  const hourOf = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz })
  // multi-day hourly: axis ticks on midnight read as a short date, everything else keeps its hour
  const formatTime = (t: number) => {
    if (formatX) return formatX(t - shift)
    const d = new Date((t - shift) * 1000)
    if (interval === 'hour' && spanDays > 1.5 && hourOf.format(d) === '00:00') return dayOnly.format(d)
    return fmt.format(d)
  }

  // Axis ticks: Liveline steps its grid in fractions (0.05, 0.25 …), which whole-number data
  // rounds into repeats ("0, 0, -0", "2, 2, 1, 1"). When every value is whole, label only the
  // whole, non-negative ticks, so the axis reads 0, 1, 2 (or a single 0 when all is 0).
  // Grid ticks land on at most three decimals; hover values between points almost never do,
  // so those still read in full.
  const whole = series.every((s) => s.points.every((p) => Number.isInteger(Number(p.value))))
  const isTick = (v: number) => Math.abs(v * 1000 - Math.round(v * 1000)) < 1e-6
  const formatValue = whole
    ? (v: number) => (isTick(v) && (v < -1e-9 || Math.abs(v - Math.round(v)) > 1e-9) ? '' : format(Object.is(Math.round(v), -0) || Math.abs(v) < 1e-9 ? 0 : v))
    : format

  const first = series[0]
  const data = first ? toPoints(first) : []
  const value = data.at(-1)?.value ?? 0
  const multi: LivelineSeries[] | undefined =
    series.length > 1 ? series.map((s) => { const d = toPoints(s); return { id: s.id, label: s.label, data: d, value: d.at(-1)?.value ?? 0, color: color(s) } }) : undefined

  // still fetching: the loader where the chart will be
  if (loading && series.every((x) => !x.points.length))
    return (
      <div style={height === 'fill' ? undefined : { height }} className={`flex items-center justify-center ${height === 'fill' ? 'absolute inset-x-3.5 top-3 bottom-1' : 'relative'}`}>
        <Loading size="inline" label="Loading the chart" />
      </div>
    )
  // nothing to draw: our Kit empty state, never the chart library's own text
  if (!live && series.every((x) => !x.points.length))
    return (
      <div style={height === 'fill' ? undefined : { height }} className={`flex items-center justify-center ${height === 'fill' ? 'absolute inset-x-3.5 top-3 bottom-1' : 'relative'}`}>
        <EmptyState size="inline" art="linechart" title="Nothing in this range yet" body={compact ? undefined : 'Pick a longer range, or check back once data arrives.'} />
      </div>
    )
  return (
    <div
      ref={setBox}
      onPointerDown={onSelect ? (e) => {
        if (e.button !== 0) return
        const x = e.clientX - e.currentTarget.getBoundingClientRect().left
        if (x > w - geo.right) return
        e.currentTarget.setPointerCapture?.(e.pointerId)
        setSel({ x0: x, x1: x })
      } : undefined}
      onPointerMove={onSelect ? (e) => sel && setSel({ ...sel, x1: Math.max(geo.left, Math.min(w - geo.right, e.clientX - e.currentTarget.getBoundingClientRect().left)) }) : undefined}
      onPointerUp={onSelect ? (e) => {
        // the release point itself, so a quick drag with no move events still counts
        const x1 = sel ? Math.max(geo.left, Math.min(w - geo.right, e.clientX - e.currentTarget.getBoundingClientRect().left)) : 0
        if (sel && Math.abs(x1 - sel.x0) > 10) {
          const a = Math.min(sel.x0, x1), b = Math.max(sel.x0, x1)
          onSelect({ from: xToTime(a), to: Math.min(xToTime(b), Date.now() / 1000), x: (a + b) / 2, width: w })
        }
        setSel(null)
      } : undefined}
      onPointerLeave={onSelect ? () => setSel(null) : undefined}
      style={height === 'fill' ? undefined : { height }} className={height === 'fill' ? 'absolute inset-x-3.5 top-3 bottom-1' : 'relative'} role="img" aria-label={`${first?.label ?? 'Chart'}, latest ${format(value)}`}>
      {sel && Math.abs(sel.x1 - sel.x0) > 10 && (
        <div aria-hidden className="pointer-events-none absolute z-10 rounded-[6px] bg-[color-mix(in_oklab,var(--accent)_10%,transparent)] shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--accent)_35%,transparent)]" style={{ left: Math.min(sel.x0, sel.x1), width: Math.abs(sel.x1 - sel.x0), top: compact ? 12 : 16, bottom: 28 }} />
      )}
      {!!marks?.length && w > 0 && (
        <Marks marks={marks} toSec={toSec} shift={shift} windowSecs={windowSecs} badge={!compact} pad={compact ? { left: 0, right: 48 } : { left: 0, right: 80 }} top={compact ? 12 : 16} bottom={28} width={w} />
      )}
      <Liveline
        data={data}
        value={value}
        series={multi}
        theme={mode}
        color={first ? color(first) : colors.accent}
        window={windowSecs}
        grid
        fill
        scrub
        badge={!compact}
        badgeVariant="minimal"
        momentum={!compact}
        pulse
        lineWidth={2}
        formatValue={formatValue}
        formatTime={formatTime}
        seriesToggleCompact
        emptyText="No visits in this range yet"
        padding={compact ? { top: 12, bottom: 28, left: 0, right: 48 } : { top: 16, bottom: 28, left: 0 }}
        // our own hover card replaces Liveline's text tooltip; its crosshair and dot stay
        tooltipY={onHover ? -9999 : undefined}
        onHover={onHover ? (h) => onHover(h ? { time: h.time - shift, x: h.x, y: h.y } : null) : undefined}
      />
    </div>
  )
}

/* Liveline's x: the right edge is now plus a small buffer (5% of the window with the value badge,
 * 1.5% without); the plot runs from the left padding to width minus the right padding. */
function Marks({ marks, toSec, shift, windowSecs, badge, pad, top, bottom, width }: {
  marks: ChartMark[]; toSec: (iso: string) => number; shift: number; windowSecs: number; badge: boolean
  pad: { left: number; right: number }; top: number; bottom: number; width: number
}) {
  const now = Date.now() / 1000
  const right = now + windowSecs * (badge ? 0.05 : 0.015)
  const left = right - windowSecs
  const plot = width - pad.left - pad.right
  return (
    <div className="pointer-events-none absolute inset-0 z-10" aria-hidden={false}>
      {marks.map((m, i) => {
        const t = toSec(m.t) + shift
        if (t < left || t > now) return null
        const x = pad.left + ((t - left) / windowSecs) * plot
        const Tag = m.href ? 'a' : 'span'
        return (
          <div key={i} className="group absolute" style={{ left: x, top, bottom }}>
            <span className="absolute inset-y-0 left-0 border-l border-dashed border-[var(--neutral-7)]" />
            <Tag
              {...(m.href ? { href: m.href, target: '_blank', rel: 'noreferrer' } : {})}
              aria-label={`${m.label}${m.detail ? `: ${m.detail}` : ''}`}
              style={{ boxShadow: `0 0 0 1.5px ${MARK_RING[m.kind ?? 'deploy']}` }}
              className="pointer-events-auto absolute -bottom-1 -left-[5px] block size-2.5 rounded-full bg-panel transition-[scale] duration-150 group-hover:scale-125 before:absolute before:-inset-2 before:content-['']"
            />
            <span className="pointer-events-none absolute bottom-3 left-1/2 w-max max-w-[240px] -translate-x-1/2 rounded-[8px] bg-panel px-2 py-1 text-xs text-fg-2 opacity-0 shadow-[0_0_0_1px_var(--neutral-6),0_4px_12px_rgba(0,0,0,0.08)] transition-opacity duration-150 group-hover:opacity-100">
              <span className="font-medium text-fg-1">{m.label}</span>
              {m.detail && <span className="block truncate">{m.detail}</span>}
            </span>
          </div>
        )
      })}
    </div>
  )
}
