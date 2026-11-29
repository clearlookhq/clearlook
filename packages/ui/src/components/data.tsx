import { motion } from 'motion/react'
import { useId, useMemo, useState, type ReactNode } from 'react'
import { cn } from './cn'

/* ─────────────────────────────────────────────────────────
 * DATA
 * Numbers are tabular. Colour carries meaning, and each series
 * keeps its colour everywhere: green = booked / positive,
 * violet = commit, orange = best case / forecast.
 * ───────────────────────────────────────────────────────── */

type Tone = 'positive' | 'commit' | 'forecast' | 'accent' | 'neutral' | 'danger'
const toneFill: Record<Tone, string> = {
  positive: 'var(--positive)',
  commit: 'var(--commit)',
  forecast: 'var(--forecast)',
  accent: 'var(--accent)',
  neutral: 'var(--fg-4)',
  danger: 'var(--danger)',
}
const toneText: Record<Tone, string> = {
  positive: 'text-positive-text',
  commit: 'text-commit-text',
  forecast: 'text-forecast-text',
  accent: 'text-accent-text',
  neutral: 'text-fg-2',
  danger: 'text-danger-text',
}

/* ── Stat ───────────────────────────────────────────────── */

export function Stat({
  label,
  value,
  delta,
  live,
  className,
}: {
  label: ReactNode
  value: ReactNode
  delta?: number
  live?: boolean
  className?: string
}) {
  return (
    <div className={cn('flex flex-col gap-1', className)}>
      <div className="flex items-center gap-1.5 text-sm text-fg-3">
        {live && <span className="size-1.5 rounded-full bg-positive" />}
        {label}
      </div>
      <div className="flex items-baseline gap-2">
        <span className="tabular text-2xl font-medium text-fg-1">{value}</span>
        {delta !== undefined && <Delta value={delta} />}
      </div>
    </div>
  )
}

export function Delta({ value }: { value: number }) {
  const up = value >= 0
  return (
    <span className={cn('tabular inline-flex items-center gap-0.5 text-sm font-medium', up ? 'text-positive-text' : 'text-danger-text')}>
      <svg viewBox="0 0 10 10" className={cn('size-2.5', !up && 'rotate-180')} aria-hidden>
        <path d="M5 2 8.5 7h-7z" fill="currentColor" />
      </svg>
      {Math.abs(value).toFixed(1)}%<span className="sr-only">{up ? ' up' : ' down'}</span>
    </span>
  )
}

/* ─────────────────────────────────────────────────────────
 * SEGMENTED METER (Objective reference)
 * Stacked pills with a gap, the remainder hatched. A white
 * "pace" dot rides the first segment; a thin marker shows the
 * target. Segments grow in on mount, staggered.
 * ───────────────────────────────────────────────────────── */

export type MeterSegment = { value: number; label: string; tone: Tone; display: string }

export function Meter({
  segments,
  max,
  pace,
  target,
  ticks,
  className,
}: {
  segments: MeterSegment[]
  max: number
  /** position of the pace dot, in the same units as value */
  pace?: number
  /** position of the target marker */
  target?: number
  ticks?: { at: number; label: string }[]
  className?: string
}) {
  // segments are cumulative: each one's value is its own end point
  let prev = 0
  const parts = segments.map((s) => {
    const from = prev
    prev = s.value
    return { ...s, from, to: s.value }
  })
  const pct = (v: number) => `${(Math.min(v, max) / max) * 100}%`
  return (
    <div className={cn('flex flex-col', className)}>
      <div className="relative h-3.5">
        <div className="hatch absolute inset-0 rounded-full bg-surface shadow-[inset_0_0_0_1px_var(--line)]" />
        {parts.map((p, i) => (
          <motion.div
            key={p.label}
            className="absolute inset-y-0 origin-left rounded-full"
            style={{
              left: `calc(${pct(p.from)} + ${i ? 2 : 0}px)`,
              width: `calc(${pct(p.to - p.from)} - ${i ? 2 : 0}px)`,
              background: `linear-gradient(180deg, oklch(from ${toneFill[p.tone]} calc(l + 0.06) c h), ${toneFill[p.tone]})`,
              boxShadow: `var(--shadow-solid), 0 2px 6px -2px oklch(from ${toneFill[p.tone]} l c h / 0.5)`,
            }}
            initial={{ scaleX: 0, opacity: 0 }}
            animate={{ scaleX: 1, opacity: 1 }}
            transition={{ type: 'spring', duration: 0.7, bounce: 0, delay: 0.1 + i * 0.12 }}
          >
            {/* fine diagonal sheen, like the reference bars */}
            <span className="absolute inset-0 rounded-full bg-[repeating-linear-gradient(-45deg,oklch(1_0_0/0.07)_0_1px,transparent_1px_4px)]" />
          </motion.div>
        ))}
        {pace !== undefined && (
          <motion.span
            className="absolute top-1/2 size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-raised shadow-knob"
            style={{ left: pct(pace) }}
            initial={{ opacity: 0, scale: 0.5 }}
            animate={{ opacity: 1, scale: 1 }}
            transition={{ delay: 0.6, type: 'spring', duration: 0.3, bounce: 0 }}
            aria-hidden
          />
        )}
        {target !== undefined && (
          <span
            className="absolute -top-1 -bottom-1 w-[5px] -translate-x-1/2 rounded-full bg-raised shadow-[0_0_0_1px_var(--line-strong),0_1px_2px_oklch(0_0_0/0.15)]"
            style={{ left: pct(target) }}
            aria-hidden
          />
        )}
      </div>
      {ticks && (
        <div className="relative mt-2 h-6 text-lg text-fg-4">
          {ticks.map((t, i) => (
            <span
              key={t.label}
              className={cn('tabular absolute', i === 0 ? '' : '-translate-x-1/2')}
              style={{ left: pct(t.at) }}
            >
              {t.label}
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

export function Legend({ items }: { items: { display: string; label: string; tone: Tone }[] }) {
  return (
    <div className="flex flex-wrap gap-x-6 gap-y-1 text-lg">
      {items.map((i) => (
        <span key={i.label} className="tabular">
          <span className={toneText[i.tone]}>{i.display}</span> <span className="text-fg-3">{i.label}</span>
        </span>
      ))}
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * BAR LIST (Visitors / Plausible pattern)
 * The bar sits behind the label, tinted by the row's meaning.
 * Hover lifts the bar a step and shows the share.
 * ───────────────────────────────────────────────────────── */

export function BarList({
  rows,
  tone = 'accent',
  valueLabel = 'Visitors',
  keyLabel,
}: {
  rows: { key: string; value: number; icon?: ReactNode }[]
  tone?: Tone
  valueLabel?: string
  keyLabel?: string
}) {
  const max = Math.max(...rows.map((r) => r.value), 1)
  const total = rows.reduce((a, r) => a + r.value, 0)
  return (
    <div className="flex flex-col">
      {keyLabel && (
        <div className="flex h-7 items-center justify-between text-xs text-fg-3">
          <span>{keyLabel}</span>
          <span>{valueLabel}</span>
        </div>
      )}
      <ul className="flex flex-col gap-1">
        {rows.map((r, i) => (
          <li key={r.key} className="group relative flex h-8 items-center gap-3">
            <div className="relative h-full flex-1">
              <motion.span
                className="absolute inset-y-0 left-0 origin-left rounded-sm transition-[background-color] duration-[var(--dur-1)]"
                style={{
                  width: `${(r.value / max) * 100}%`,
                  background: `oklch(from ${toneFill[tone]} l c h / 0.11)`,
                }}
                initial={{ scaleX: 0 }}
                animate={{ scaleX: 1 }}
                transition={{ type: 'spring', duration: 0.6, bounce: 0, delay: i * 0.04 }}
              />
              <span className="absolute inset-y-0 left-0 rounded-sm opacity-0 transition-opacity duration-[var(--dur-1)] group-hover:opacity-100" style={{ width: `${(r.value / max) * 100}%`, background: `oklch(from ${toneFill[tone]} l c h / 0.08)` }} />
              <span className="relative flex h-full items-center gap-2 px-2.5 text-base text-fg-1">
                {r.icon && <span className="flex shrink-0 [&_svg]:size-4">{r.icon}</span>}
                <span className="truncate">{r.key}</span>
              </span>
            </div>
            <span className="tabular w-16 shrink-0 text-right text-base text-fg-1">
              <span className="mr-2 text-xs text-fg-4 opacity-0 transition-opacity duration-[var(--dur-1)] group-hover:opacity-100">
                {Math.round((r.value / total) * 100)}%
              </span>
              {r.value.toLocaleString()}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * AREA CHART: one series, smooth, with a scrub line.
 * Light gridlines, the line in the series colour, a soft fill.
 * ───────────────────────────────────────────────────────── */

export function AreaChart({
  data,
  tone = 'accent',
  height = 180,
  format = (n: number) => n.toLocaleString(),
  labels,
}: {
  data: number[]
  tone?: Tone
  height?: number
  format?: (n: number) => string
  labels?: string[]
}) {
  const id = useId()
  const [hover, setHover] = useState<number | null>(null)
  const W = 600
  const H = height
  const pad = { t: 12, b: 4 }
  const max = Math.max(...data) * 1.15
  const pts = useMemo(
    () => data.map((v, i) => [(i / (data.length - 1)) * W, pad.t + (1 - v / max) * (H - pad.t - pad.b)] as const),
    [data, max, H],
  )
  // monotone-ish smoothing with a light cardinal spline
  const path = useMemo(() => {
    let d = `M${pts[0][0]},${pts[0][1]}`
    for (let i = 0; i < pts.length - 1; i++) {
      const [x0, y0] = pts[i - 1] ?? pts[i]
      const [x1, y1] = pts[i]
      const [x2, y2] = pts[i + 1]
      const [x3, y3] = pts[i + 2] ?? pts[i + 1]
      const t = 0.18
      d += ` C${x1 + (x2 - x0) * t},${y1 + (y2 - y0) * t} ${x2 - (x3 - x1) * t},${y2 - (y3 - y1) * t} ${x2},${y2}`
    }
    return d
  }, [pts])
  const color = toneFill[tone]
  const hp = hover !== null ? pts[hover] : null
  return (
    <div className="relative">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="block w-full overflow-visible"
        style={{ height: H }}
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect()
          const x = ((e.clientX - r.left) / r.width) * W
          setHover(Math.max(0, Math.min(data.length - 1, Math.round((x / W) * (data.length - 1)))))
        }}
        onPointerLeave={() => setHover(null)}
        role="img"
        aria-label={`Chart, latest value ${format(data[data.length - 1])}`}
      >
        <defs>
          <linearGradient id={`${id}-fill`} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor={color} stopOpacity="0.16" />
            <stop offset="1" stopColor={color} stopOpacity="0" />
          </linearGradient>
        </defs>
        {[0.25, 0.5, 0.75].map((g) => (
          <line key={g} x1="0" x2={W} y1={H * g} y2={H * g} stroke="var(--line)" strokeDasharray="2 4" vectorEffect="non-scaling-stroke" />
        ))}
        <motion.path
          d={`${path} L${W},${H} L0,${H} Z`}
          fill={`url(#${id}-fill)`}
          initial={{ opacity: 0 }}
          animate={{ opacity: 1 }}
          transition={{ duration: 0.5, delay: 0.2 }}
        />
        <motion.path
          d={path}
          fill="none"
          stroke={color}
          strokeWidth="1.75"
          strokeLinejoin="round"
          vectorEffect="non-scaling-stroke"
          initial={{ pathLength: 0 }}
          animate={{ pathLength: 1 }}
          transition={{ duration: 0.9, ease: [0.2, 0, 0, 1] }}
        />
        {hp && <line x1={hp[0]} x2={hp[0]} y1="0" y2={H} stroke="var(--line-strong)" vectorEffect="non-scaling-stroke" />}
      </svg>
      {hp && hover !== null && (
        <>
          <span
            className="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-raised shadow-knob"
            style={{ left: `${(hp[0] / W) * 100}%`, top: hp[1], background: color }}
          />
          <span
            className="tabular pointer-events-none absolute -translate-x-1/2 -translate-y-full rounded-sm bg-inverse px-2 py-1 text-xs whitespace-nowrap text-inverse-fg shadow-md"
            style={{ left: `${(hp[0] / W) * 100}%`, top: hp[1] - 10 }}
          >
            {labels?.[hover] && <span className="mr-1.5 text-inverse-fg-2">{labels[hover]}</span>}
            {format(data[hover])}
          </span>
        </>
      )}
    </div>
  )
}

/* ── Sparkline for stat tiles ───────────────────────────── */

export function Sparkline({ data, tone = 'accent', className }: { data: number[]; tone?: Tone; className?: string }) {
  const max = Math.max(...data)
  const min = Math.min(...data)
  const d = data
    .map((v, i) => `${i ? 'L' : 'M'}${(i / (data.length - 1)) * 100},${22 - ((v - min) / (max - min || 1)) * 20}`)
    .join(' ')
  return (
    <svg viewBox="0 0 100 24" preserveAspectRatio="none" className={cn('h-6 w-full', className)} aria-hidden>
      <path d={d} fill="none" stroke={toneFill[tone]} strokeWidth="1.5" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  )
}
