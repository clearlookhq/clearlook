import { useEffect, useMemo, useState } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { ArrowDownRight, ArrowUpRight, AtSign, BadgeDollarSign, ExternalLink, Handshake, Headphones, Link2, Megaphone, MessageSquare, Monitor, MousePointerClick, Network, Play, Search, ShoppingBag, Sparkles, Users, type LucideIcon } from 'lucide-react'
import type { GoalDef, Interval } from '@platform/query'
import { useQuery, useResource, type Project } from '../lib/api'
import { formatBucket, formatDuration, intervalFor, previous, rangeFor, type Preset } from '../lib/dates'
import { navigate } from '../lib/router'
import { countryName, flag } from '../lib/geo'
import { EmptyState } from './EmptyState'
import { Loading } from './Loading'
import { ErrorNote } from './ErrorNote'
import type { WebFunnel } from './WebFunnelDialog'

/* ─────────────────────────────────────────────────────────
 * A WEB ANALYTICS CARD ON A DASHBOARD (PRD 9.12, WA-36)
 *
 *   overview    headline number + change, segmented day bars
 *               (hover reads a day), then the other four numbers
 *               in a divided row, each with its change
 *   breakdown   total, one split bar of the top shares, then rows:
 *               logo or flag, name, a thin track, share, count
 *   goals       a gauge for the best goal, then every goal's rate
 *   funnel      overall conversion, step columns with the drop
 *               hatched above each one
 *
 *   Everything follows the dashboard's range (or the tile's pin)
 *   and compares with the period before. The title opens Web.
 * ───────────────────────────────────────────────────────── */

export type WebCard = { card: 'overview' | 'breakdown' | 'goals' | 'funnel'; dimension?: string; funnel_id?: string; title?: string }

const EASE = [0.32, 0.72, 0, 1] as const
const GROW = { duration: 0.6, ease: EASE }

export const WEB_CARD_TITLE: Record<string, string> = {
  pathname: 'Top pages',
  entry_page: 'Entry pages',
  exit_page: 'Exit pages',
  channel: 'Channels',
  referrer_domain: 'Referrers',
  utm_source: 'UTM sources',
  utm_medium: 'UTM mediums',
  utm_campaign: 'Campaigns',
  country_code: 'Countries',
  region_code: 'Regions',
  city: 'Cities',
  device_type: 'Devices',
  browser: 'Browsers',
  os: 'Operating systems',
  event: 'Custom events',
}

export function webCardTitle(w: WebCard) {
  if (w.title) return w.title
  if (w.card === 'overview') return 'Visitors and visits'
  if (w.card === 'goals') return 'Goals'
  if (w.card === 'funnel') return 'Funnel'
  return WEB_CARD_TITLE[w.dimension ?? ''] ?? 'Web analytics'
}

/** categorical colours for charts, in OKLCH so each reads equally strong, light and dark alike:
 *  blue, orange, teal, violet, amber, rose */
export const PALETTE = ['oklch(0.63 0.17 255)', 'oklch(0.72 0.16 50)', 'oklch(0.7 0.12 175)', 'oklch(0.62 0.17 295)', 'oklch(0.8 0.14 85)', 'oklch(0.68 0.16 0)']
/** funnel steps: teal, violet, orange, blue, rose, amber */
const STEP = [PALETTE[2], PALETTE[3], PALETTE[1], PALETTE[0], PALETTE[5], PALETTE[4]]
const soft = (c: string, pct: number) => `color-mix(in oklab, ${c} ${pct}%, transparent)`

export function WebTile({ project, web, preset, tz, rangeLabel }: { project: Project; web: WebCard; preset: Preset; tz: string; rangeLabel: string }) {
  const range = useMemo(() => rangeFor(preset, tz), [preset, tz])
  return (
    <div className="flex h-full flex-col">
      <header className="px-5 pt-4">
        <button onClick={() => navigate(`/p/${project.id}/web?range=${preset}`)} className="group flex max-w-full items-center gap-1.5 text-left text-md font-medium text-fg-1">
          <span className="truncate">{webCardTitle(web)}</span>
          <ExternalLink className="size-3.5 shrink-0 text-fg-4 opacity-0 transition-opacity group-hover:opacity-100" />
        </button>
        <p className="mt-0.5 truncate text-sm text-fg-3">{rangeLabel}</p>
      </header>
      <div className="flex min-h-[220px] flex-1 flex-col px-5 pt-4 pb-5">
        {web.card === 'overview' && <Overview project={project} range={range} preset={preset} tz={tz} />}
        {web.card === 'breakdown' && <Breakdown project={project} range={range} dimension={web.dimension ?? 'pathname'} />}
        {web.card === 'goals' && <Goals project={project} range={range} />}
        {web.card === 'funnel' && <Funnel project={project} range={range} funnelId={web.funnel_id} />}
      </div>
    </div>
  )
}

type R = ReturnType<typeof rangeFor>

/* ── shared bits ─────────────────────────────────────────── */

/** the change against the period before: up is good except where noted */
function Delta({ now, before, lowerIsBetter, className = '' }: { now: number; before?: number; lowerIsBetter?: boolean; className?: string }) {
  if (before === undefined || !Number.isFinite(before)) return null
  if (before === 0) return now === 0 ? null : <span className={`text-sm text-fg-4 ${className}`}>new</span>
  const pct = ((now - before) / Math.abs(before)) * 100
  if (Math.abs(pct) < 0.5) return <span className={`tabular text-sm text-fg-4 ${className}`}>no change</span>
  const up = pct > 0
  const good = lowerIsBetter ? !up : up
  const Icon = up ? ArrowUpRight : ArrowDownRight
  return (
    <span className={`tabular inline-flex items-center gap-0.5 text-sm ${good ? 'text-positive-text' : 'text-danger-text'} ${className}`}>
      <Icon className="size-3.5" strokeWidth={2} aria-hidden />
      {Math.abs(pct) >= 100 ? Math.round(Math.abs(pct)).toLocaleString() : Math.abs(pct).toFixed(1)}%<span className="sr-only">{up ? ' up' : ' down'} on the period before</span>
    </span>
  )
}


const compact = (n: number) => (n >= 10_000 ? new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 }).format(n) : n.toLocaleString())

/* ── overview ───────────────────────────────────────────── */

type O = { visitors: number; visits: number; pageviews: number; bounce_rate: number; visit_duration: number }
/** numbers divided by visits: with no visits they have no value, so they read "·", not 0 */
const RATIO = new Set<keyof O>(['bounce_rate', 'visit_duration'])
type B = { t: string } & O

function Overview({ project, range, preset, tz }: { project: Project; range: R; preset: Preset; tz: string }) {
  const prev = useMemo(() => previous(range), [range])
  const interval: Interval = intervalFor(preset) === 'minute' ? 'hour' : intervalFor(preset)
  const q = useQuery<O[][]>(project.id, { kind: 'web_overview', range, compare: prev })
  const b = useQuery<B[][]>(project.id, { kind: 'web_buckets', range, interval })
  if (q.error) return <ErrorNote error={q.error} />
  const o = q.data?.[0]?.[0]
  const p = q.data?.[1]?.[0]
  const n = (x?: O, k?: keyof O) => Number(x?.[k!] ?? 0)
  const stats: { k: keyof O; label: string; fmt: (v: number) => string; lower?: boolean }[] = [
    { k: 'visits', label: 'Visits', fmt: compact },
    { k: 'pageviews', label: 'Pageviews', fmt: compact },
    { k: 'bounce_rate', label: 'Bounce rate', fmt: (v) => `${v.toFixed(1)}%`, lower: true },
    { k: 'visit_duration', label: 'Visit length', fmt: (v) => formatDuration(v) },
  ]
  return (
    <div className="flex flex-1 flex-col">
      <div className="flex flex-wrap items-end gap-x-3 gap-y-1">
        <div>
          <p className="text-sm text-fg-3">Visitors</p>
          <p className="tabular mt-0.5 text-[32px] leading-9 font-medium tracking-[-0.02em] text-fg-1">{o ? compact(n(o, 'visitors')) : '·'}</p>
        </div>
        {o && <Delta now={n(o, 'visitors')} before={p ? n(p, 'visitors') : undefined} className="mb-1.5" />}
      </div>
      <Bars buckets={b.data?.[0]} interval={interval} tz={tz} />
      <dl className="-mx-5 mt-4 grid grid-cols-2 border-t border-[var(--neutral-5)] sm:grid-cols-4">
        {stats.map((s, i) => (
          <div key={s.k} className={`px-5 pt-3.5 ${i > 0 ? 'sm:border-l sm:border-[var(--neutral-5)]' : ''} ${i % 2 === 1 ? 'border-l border-[var(--neutral-5)] sm:border-l' : ''}`}>
            <dt className="text-sm text-fg-3">{s.label}</dt>
            <dd className="mt-1 flex flex-wrap items-baseline gap-x-2">
              <span className="tabular text-xl leading-7 text-fg-1">{!o ? '·' : RATIO.has(s.k) && !n(o, 'visits') ? '·' : s.fmt(n(o, s.k))}</span>
              {o && !(RATIO.has(s.k) && (!n(o, 'visits') || (p && !n(p, 'visits')))) && <Delta now={n(o, s.k)} before={p ? n(p, s.k) : undefined} lowerIsBetter={s.lower} />}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

/** segmented columns: each day a stack of small blocks, so the eye reads height in steps */
function Bars({ buckets, interval, tz }: { buckets?: B[]; interval: Interval; tz: string }) {
  const [hover, setHover] = useState<number | null>(null)
  const H = 112
  if (!buckets) return <div className="mt-4 h-[140px] animate-pulse rounded-[8px] bg-[var(--neutral-2)]" aria-hidden />
  const vals = buckets.map((x) => Number(x.visitors))
  const max = Math.max(1, ...vals)
  const top = niceMax(max)
  const h = hover === null ? null : buckets[hover]
  const label = (i: number) => formatBucket(buckets[i].t, interval, tz)
  return (
    <figure className="relative mt-4" onMouseLeave={() => setHover(null)}>
      <figcaption className="sr-only">Visitors per {interval}, highest {max.toLocaleString()}</figcaption>
      <div className="flex">
        <div className="relative flex-1" style={{ height: H }}>
          {/* dotted guides at the top and the middle */}
          {[0, 0.5].map((f) => (
            <div key={f} aria-hidden className="absolute inset-x-0 border-t border-dotted border-[var(--neutral-6)]" style={{ top: `${f * 100}%` }} />
          ))}
          <div aria-hidden className="absolute inset-x-0 bottom-0 border-t border-[var(--neutral-6)]" />
          <div className="absolute inset-0 flex items-end gap-[3px]">
            {vals.map((v, i) => (
              <button
                key={buckets[i].t}
                type="button"
                tabIndex={-1}
                aria-label={`${label(i)}: ${v.toLocaleString()} ${v === 1 ? 'visitor' : 'visitors'}`}
                onMouseEnter={() => setHover(i)}
                onFocus={() => setHover(i)}
                className="relative flex h-full min-w-0 flex-1 items-end"
              >
                <motion.span
                  className="block w-full"
                  initial={{ height: 0 }}
                  animate={{ height: `${(100 * v) / top}%` }}
                  transition={{ ...GROW, delay: Math.min(0.4, i * 0.012) }}
                  style={{
                    backgroundColor: hover === null || hover === i ? PALETTE[1] : soft(PALETTE[1], 35),
                    // 3 px blocks with 2 px gaps, counted from the floor
                    WebkitMaskImage: 'repeating-linear-gradient(to top, #000 0 3px, transparent 3px 5px)',
                    maskImage: 'repeating-linear-gradient(to top, #000 0 3px, transparent 3px 5px)',
                    transition: 'background-color 160ms ease',
                    minHeight: v > 0 ? 3 : 0,
                  }}
                />
              </button>
            ))}
          </div>
        </div>
        <div aria-hidden className="tabular relative ml-2 w-8 text-right font-mono text-[11px] text-fg-4" style={{ height: H }}>
          {/* all zero: only the 0 line; a half that is not a whole count stays unlabelled */}
          {vals.some((v) => v > 0) && (
            <span className="absolute right-0 -translate-y-1/2" style={{ top: 0 }}>
              {compact(top)}
            </span>
          )}
          {vals.some((v) => v > 0) && Number.isInteger(top / 2) && (
            <span className="absolute right-0 -translate-y-1/2" style={{ top: '50%' }}>
              {compact(top / 2)}
            </span>
          )}
          <span className="absolute right-0 -translate-y-1/2" style={{ top: '100%' }}>
            0
          </span>
        </div>
      </div>
      <div aria-hidden className="mr-10 mt-2 flex justify-between font-mono text-[11px] text-fg-4">
        <span>{buckets.length ? label(0) : ''}</span>
        {buckets.length > 4 && <span>{label(Math.floor(buckets.length / 2))}</span>}
        <span>{buckets.length ? label(buckets.length - 1) : ''}</span>
      </div>
      <AnimatePresence>
        {h && (
          <motion.div
            key="tip"
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 2 }}
            transition={{ duration: 0.14 }}
            className="pointer-events-none absolute -top-2 z-10 -translate-x-1/2 -translate-y-full rounded-[8px] bg-[var(--neutral-12)] px-2.5 py-1.5 text-sm whitespace-nowrap text-[var(--neutral-1)] shadow-lg"
            style={{ left: `calc((100% - 40px) * ${(hover! + 0.5) / buckets.length})` }}
          >
            <span className="tabular font-medium">{Number(h.visitors).toLocaleString()}</span> <span className="opacity-70">visitors, {label(hover!)}</span>
          </motion.div>
        )}
      </AnimatePresence>
    </figure>
  )
}

function niceMax(v: number) {
  const p = Math.pow(10, Math.floor(Math.log10(v)))
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p
  return 10 * p
}

/* ── breakdowns: channels, countries, pages … ───────────── */

function Breakdown({ project, range, dimension }: { project: Project; range: R; dimension: string }) {
  const q = useQuery<{ key: string; visitors: number }[][]>(project.id, { kind: 'web_breakdown', range, dimension: dimension as never, limit: 6 })
  const tot = useQuery<O[][]>(project.id, { kind: 'web_overview', range })
  const [hot, setHot] = useState<number | null>(null)
  if (q.error) return <ErrorNote error={q.error} />
  if (!q.data) return <Loading size="inline" />
  const rows = (q.data[0] ?? []).filter((r) => dimension !== 'event' || !r.key.startsWith('$')).map((r) => ({ key: r.key, n: Number(r.visitors) }))
  if (!rows.length) return <EmptyState size="inline" art="noresults" title="Nothing in this range" body="Try a longer range." />
  const total = Math.max(Number(tot.data?.[0]?.[0]?.visitors ?? 0), rows.reduce((a, r) => a + r.n, 0))
  const share = (n: number) => (total ? (100 * n) / total : 0)
  return (
    <div className="flex flex-1 flex-col" onMouseLeave={() => setHot(null)}>
      <div className="flex items-baseline gap-2">
        <span className="tabular text-[28px] leading-8 font-medium tracking-[-0.02em] text-fg-1">{compact(total)}</span>
        <span className="text-sm text-fg-3">{total === 1 ? 'visitor' : 'visitors'}</span>
      </div>
      <Capsules parts={rows.map((r) => r.n)} total={total} hot={hot} onHot={setHot} label={rows.map((r) => `${label(dimension, r.key)} ${Math.round(share(r.n))}%`).join(', ')} />
      <ul className="mt-4 flex flex-1 flex-col border-t border-[var(--neutral-4)] pt-2">
        {rows.map((r, i) => (
          <li
            key={r.key}
            onMouseEnter={() => setHot(i)}
            className={`-mx-2 flex max-h-11 min-h-9 flex-1 items-center gap-2.5 rounded-[8px] px-2 text-md transition-[background-color,opacity] duration-150 ${hot !== null && hot !== i ? 'opacity-45' : ''} ${hot === i ? 'bg-[var(--neutral-2)]' : ''}`}
          >
            <span aria-hidden className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: PALETTE[i % PALETTE.length] }} />
            <Mark dimension={dimension} k={r.key} />
            <span className="min-w-0 flex-1 truncate text-fg-1">{label(dimension, r.key)}</span>
            <span className="tabular w-10 text-right text-sm text-fg-4">{Math.round(share(r.n))}%</span>
            <span className="tabular w-10 text-right text-fg-2">{compact(r.n)}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** the share as a row of rounded capsules, each part in its colour, the rest pale; hover a part
 *  and it stays lit while the others step back */
function Capsules({ parts, total, hot, onHot, label: aria }: { parts: number[]; total: number; hot: number | null; onHot: (i: number | null) => void; label: string }) {
  const N = 40
  // largest remainder, so the capsules add up to exactly N and a small part still gets one
  const raw = parts.map((n) => (total ? (N * n) / total : 0))
  const whole = raw.map((x) => (x > 0 && x < 1 ? 1 : Math.floor(x)))
  let left = Math.min(N, Math.round(raw.reduce((a, x) => a + x, 0))) - whole.reduce((a, x) => a + x, 0)
  raw.map((x, i) => ({ i, r: x - Math.floor(x) })).sort((a, b) => b.r - a.r).forEach(({ i }) => left > 0 && raw[i] >= 1 && (whole[i]++, left--))
  const owner: (number | null)[] = []
  whole.forEach((c, i) => owner.push(...Array(c).fill(i)))
  while (owner.length < N) owner.push(null)
  owner.length = N
  return (
    <div className="mt-4 flex h-11 items-stretch gap-[3px]" role="img" aria-label={aria}>
      {owner.map((o, k) => (
        <motion.span
          key={k}
          onMouseEnter={() => onHot(o)}
          className="min-w-0 flex-1 origin-bottom rounded-full"
          style={{
            backgroundColor: o === null ? 'var(--neutral-3)' : PALETTE[o % PALETTE.length],
            backgroundImage: o === null ? undefined : 'linear-gradient(to bottom, oklch(1 0 0 / 0.28), transparent 45%)',
            opacity: hot !== null && o !== hot ? 0.28 : 1,
            transition: 'opacity 160ms ease',
          }}
          initial={{ scaleY: 0.2, opacity: 0 }}
          animate={{ scaleY: 1, opacity: hot !== null && o !== hot ? 0.28 : 1 }}
          transition={{ scaleY: { duration: 0.45, ease: EASE, delay: k * 0.012 }, opacity: { duration: 0.16 } }}
        />
      ))}
    </div>
  )
}

function label(dimension: string, k: string) {
  if (dimension === 'country_code') return countryName(k)
  return k || '(none)'
}

function Mark({ dimension, k }: { dimension: string; k: string }) {
  if (dimension === 'country_code') return <span aria-hidden className="text-[15px] leading-none">{flag(k)}</span>
  const Icon = dimension === 'channel' ? TRAFFIC[k] : undefined
  if (Icon) return <Icon aria-hidden className="size-3.5 shrink-0 text-fg-3" strokeWidth={1.75} />
  return null
}

/** traffic channels (9.6) as small line icons */
const TRAFFIC: Record<string, LucideIcon> = {
  Direct: MousePointerClick,
  'Organic Search': Search,
  'AI Assistants': Sparkles,
  'Paid Search': BadgeDollarSign,
  'Organic Social': Users,
  'Paid Social': Megaphone,
  Referral: Link2,
  Email: AtSign,
  SMS: MessageSquare,
  Display: Monitor,
  'Organic Video': Play,
  'Paid Video': Play,
  Affiliates: Handshake,
  Audio: Headphones,
  'Organic Shopping': ShoppingBag,
  'Paid Shopping': ShoppingBag,
  'Cross-network': Network,
}

/* ── goals: a gauge for the best one ────────────────────── */

function Goals({ project, range }: { project: Project; range: R }) {
  const goals = useResource<{ goals: GoalDef[] }>(`/api/projects/${project.id}/goals`)
  const list = goals.data?.goals ?? []
  const q = useQuery<[{ id: string; uniques: number }[], { visitors: number }[]]>(project.id, list.length ? { kind: 'web_goals', range, goals: list } : null)
  if (goals.data && !list.length) return <EmptyState size="inline" art="kpi" title="No goals yet" body="Add them on the Web page." />
  if (q.error) return <ErrorNote error={q.error} />
  if (!q.data) return <Loading size="inline" />
  const visitors = Number(q.data[1]?.[0]?.visitors ?? 0)
  const by = new Map((q.data[0] ?? []).map((r) => [r.id, Number(r.uniques)]))
  const rows = list.map((g) => ({ g, u: by.get(g.id) ?? 0, rate: visitors ? (100 * (by.get(g.id) ?? 0)) / visitors : 0 })).sort((a, b) => b.u - a.u)
  const best = rows[0]
  return (
    <div className="flex flex-1 flex-col items-center">
      <Gauge pct={best?.rate ?? 0} label={best ? best.g.name : ''} count={best?.u ?? 0} of={visitors} />
      <ul className="mt-4 flex w-full flex-1 flex-col border-t border-[var(--neutral-4)] pt-2">
        {rows.slice(0, 4).map((r, i) => (
          <li key={r.g.id} className="flex max-h-11 min-h-9 flex-1 items-center gap-2.5 text-md">
            <span aria-hidden className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: PALETTE[(i + 2) % PALETTE.length] }} />
            <span className="min-w-0 flex-1 truncate text-fg-1">{r.g.name}</span>
            <span className="tabular w-12 text-right text-sm text-fg-4">{compact(r.u)}</span>
            <span className="tabular w-10 text-right text-fg-2">{Math.round(r.rate)}%</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/* A half ring, measured from the reference:
 *   band     30 px, our blue with a fine diagonal hatch, round cap at the start
 *   track    the rest of the ring in a pale grey, round cap at the end
 *   marker   a green pill across the band where the share ends (white edge, soft shadow);
 *            it rides round the ring as the band grows
 *   centre   the share, large; one line under it: what, then count/of in the darker ink */
const G = { cx: 130, cy: 122, r: 100, w: 30 }

function Gauge({ pct, label, count, of }: { pct: number; label: string; count: number; of: number }) {
  const f = Math.max(0, Math.min(1, pct / 100))
  const arc = `M ${G.cx - G.r} ${G.cy} A ${G.r} ${G.r} 0 0 1 ${G.cx + G.r} ${G.cy}`
  const len = Math.PI * G.r
  const pill = G.w + 12
  // the marker turns with a CSS transition from the start once it is on screen
  const [grown, setGrown] = useState(false)
  useEffect(() => {
    const t = requestAnimationFrame(() => setGrown(true))
    return () => cancelAnimationFrame(t)
  }, [])
  return (
    <div className="w-full max-w-[300px]">
      <div className="relative">
        <svg viewBox="0 0 260 140" className="w-full overflow-visible" role="img" aria-label={`${label}: ${Math.round(pct)}%, ${count} of ${of}`}>
          <defs>
            <pattern id="gauge-hatch" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <rect width="4" height="4" fill="oklch(0.66 0.16 255)" />
              <rect width="1.4" height="4" fill="oklch(0.74 0.13 255)" />
            </pattern>
            <filter id="gauge-shadow" x="-50%" y="-50%" width="200%" height="200%">
              <feDropShadow dx="0" dy="1" stdDeviation="1.2" floodColor="oklch(0.2 0.02 255)" floodOpacity="0.22" />
            </filter>
          </defs>
          <path d={arc} fill="none" stroke="var(--neutral-3)" strokeWidth={G.w} strokeLinecap="round" />
          <motion.path
            d={arc}
            fill="none"
            stroke="url(#gauge-hatch)"
            strokeWidth={G.w}
            strokeLinecap="butt"
            strokeDasharray={len}
            initial={{ strokeDashoffset: len }}
            animate={{ strokeDashoffset: len * (1 - f) }}
            transition={{ duration: 0.9, ease: EASE }}
          />
          {/* the band's round cap at the start only; its end hides under the marker */}
          {f > 0 && <path d={`M ${G.cx - G.r - G.w / 2} ${G.cy} a ${G.w / 2} ${G.w / 2} 0 0 0 ${G.w} 0 Z`} fill="url(#gauge-hatch)" />}
          {/* drawn at the start, turned round the centre to where the band ends */}
          <g
            style={{
              transform: `rotate(${grown ? f * 180 : 0}deg)`,
              transformOrigin: `${G.cx}px ${G.cy}px`,
              transformBox: 'view-box',
              transition: 'transform 0.9s cubic-bezier(0.32, 0.72, 0, 1)',
            }}
          >
            <rect x={G.cx - G.r - pill / 2} y={G.cy - 5} width={pill} height={10} rx={5} fill="oklch(0.78 0.17 150)" stroke="white" strokeWidth={2.5} filter="url(#gauge-shadow)" />
          </g>
        </svg>
        <div className="absolute inset-x-0 bottom-0 flex flex-col items-center">
          <span className="tabular text-[40px] leading-[44px] font-semibold tracking-[-0.03em] text-fg-1">{Math.round(pct)}%</span>
        </div>
      </div>
      <p className="mt-1.5 truncate text-center text-sm text-fg-3">
        {label} <span className="tabular font-medium text-fg-1">{count.toLocaleString()}/{of.toLocaleString()}</span>
      </p>
    </div>
  )
}

/* ── funnel: step columns, the drop hatched above ───────── */

function Funnel({ project, range, funnelId }: { project: Project; range: R; funnelId?: string }) {
  const goals = useResource<{ goals: GoalDef[] }>(`/api/projects/${project.id}/goals`)
  const funnels = useResource<{ funnels: WebFunnel[] }>(`/api/projects/${project.id}/web-funnels`)
  const f = funnels.data?.funnels.find((x) => x.id === funnelId)
  const by = new Map((goals.data?.goals ?? []).map((g) => [g.id, g]))
  const steps = (f?.goal_ids ?? []).map((id) => by.get(id)).filter((g): g is GoalDef => !!g)
  const ok = !!f && steps.length === f.goal_ids.length && steps.length >= 2
  const q = useQuery<[{ step: number; visits: number }[]]>(project.id, ok ? { kind: 'web_funnel', range, goals: steps } : null)
  if (funnels.data && goals.data && !ok) return <EmptyState size="inline" art="funnel" title="Funnel removed" body="It was deleted, or one of its steps was." />
  if (q.error) return <ErrorNote error={q.error} />
  if (!q.data) return <Loading size="inline" />
  const counts = steps.map((_, i) => Number(q.data![0]?.find((r) => Number(r.step) === i)?.visits ?? 0))
  const first = counts[0] ?? 0
  const last = counts[counts.length - 1] ?? 0
  const overall = first ? (100 * last) / first : 0
  if (!first) return <EmptyState size="inline" art="funnel" title="No one started this funnel" body="Nobody reached the first step in this range." />
  return (
    <div className="flex flex-1 flex-col">
      <div className="flex items-baseline gap-2">
        <span className="tabular text-[28px] leading-8 font-medium tracking-[-0.02em] text-fg-1">{overall.toFixed(overall < 10 ? 1 : 0)}%</span>
        <span className="text-sm text-fg-3">go all the way</span>
      </div>
      <FunnelColumns names={steps.map((g) => g.name)} counts={counts} />
    </div>
  )
}

/** funnel steps as slim hatched columns, each in front of a pale ghost of the step before, with the
 *  drop as a small pill above; shared by the dashboard tile and the Web page */
export function FunnelColumns({ names, counts }: { names: string[]; counts: number[] }) {
  const first = counts[0] ?? 0
  return (
    <div className="mt-10 grid min-h-[190px] flex-1 gap-3" style={{ gridTemplateColumns: `repeat(${names.length}, minmax(0, 1fr))` }}>
        {names.map((name, i) => {
          const pct = (100 * counts[i]) / first
          const before = i > 0 ? (100 * counts[i - 1]) / first : 100
          const drop = i > 0 && counts[i - 1] ? 100 - (100 * counts[i]) / counts[i - 1] : 0
          const c = STEP[i % STEP.length]
          return (
            <div key={i} className="group flex min-w-0 flex-col items-center">
              <div className="relative flex w-full max-w-[72px] min-h-[120px] flex-1 items-end justify-center">
                {/* the step before, as a pale ghost: what was lost reads at a glance */}
                <motion.div
                  aria-hidden
                  className="absolute inset-x-0 bottom-0 rounded-[12px] bg-[var(--neutral-3)]"
                  initial={{ height: 0 }}
                  animate={{ height: `${before}%` }}
                  transition={{ ...GROW, delay: i * 0.06 }}
                />
                <motion.div
                  className="relative w-full rounded-[12px] shadow-[inset_0_1px_0_oklch(1_0_0/0.35)]"
                  style={{ backgroundColor: c, backgroundImage: 'repeating-linear-gradient(135deg, oklch(1 0 0 / 0.2) 0 2px, transparent 2px 7px)' }}
                  initial={{ height: 0 }}
                  animate={{ height: `${pct}%` }}
                  transition={{ ...GROW, delay: 0.1 + i * 0.08 }}
                />
                {i > 0 && (
                  <span className={`tabular absolute -top-6 left-1/2 -translate-x-1/2 rounded-full px-1.5 text-[11px] leading-5 whitespace-nowrap ${drop > 0 ? 'bg-danger-soft text-danger-text' : 'bg-[var(--neutral-3)] text-fg-3'}`}>
                    {drop > 0 ? `−${Math.round(drop)}%` : 'no drop'}
                  </span>
                )}
              </div>
              <p className="tabular mt-2.5 text-md text-fg-1">{compact(counts[i])}</p>
              <p className="w-full truncate text-center text-sm text-fg-3" title={name}>
                {name}
              </p>
            </div>
          )
        })}
      </div>
  )
}
