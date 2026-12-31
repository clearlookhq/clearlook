import { useId, useMemo, useState, type ReactNode } from 'react'
import { Change } from './Stats'

/* ─────────────────────────────────────────────────────────
 * METRIC CARDS: a number with its own small chart
 *
 *   band     the house grey rim round a white card (as Card)
 *   top      icon + name, the number, its change against the
 *            period before (hover the badge for the old figure)
 *   below    a small chart of the range, first and last date
 *            under it. Hover a day for its value; the rest dim.
 *
 *   DayBars  a bar a day (revenue, visitors, customers)
 *   DayLine  a line with a soft fill and a dotted average
 *            (rates), or a running total (step: true)
 *
 * Bars rise in left to right (tick-in, 0.45s, iOS curve); the
 * line stays still. Nothing moves with reduced motion.
 * ───────────────────────────────────────────────────────── */

export type Day = { date: string; value: number }

const BAND = 'rounded-[14px] bg-[var(--neutral-3)] p-[3px]'
const INNER = 'rounded-[11px] bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

const dayLabel = (d: string, withMonth = true) => new Intl.DateTimeFormat(undefined, withMonth ? { day: 'numeric', month: 'short', timeZone: 'UTC' } : { day: 'numeric', timeZone: 'UTC' }).format(new Date(d + 'T00:00:00Z'))
const compact = (v: number) =>
  new Intl.NumberFormat(undefined, {
    notation: 'compact',
    maximumFractionDigits: v < 10 ? 1 : 0,
  }).format(v)

export function MetricCard({ icon, label, value, unit, change, better, vs, chart }: { icon: ReactNode; label: string; value: ReactNode; unit?: string; change?: number | null; better?: 'up' | 'down'; vs?: string; chart: ReactNode }) {
  return (
    <section aria-label={label} className={BAND}>
      <div className={`${INNER} flex h-full flex-col px-3.5 pt-3 pb-2.5`}>
        <header className="flex items-center gap-1.5 text-sm text-fg-3">
          <span aria-hidden className="flex size-3.5 items-center justify-center text-fg-4 [&>svg]:size-3.5">
            {icon}
          </span>
          <span className="truncate">{label}</span>
        </header>
        <p className="mt-2 flex min-w-0 items-center gap-2">
          <span className="tabular shrink-0 text-[22px] leading-7 font-medium tracking-[-0.02em] text-fg-1">{value}</span>
          {unit && (
            <span className="-ml-1 min-w-0 self-end truncate pb-0.5 text-xs text-fg-4" title={unit}>
              {unit}
            </span>
          )}
          {change != null && (
            <span title={vs}>
              <Change change={change} better={better} />
            </span>
          )}
        </p>
        <div className="mt-3 h-[64px]">{chart}</div>
      </div>
    </section>
  )
}

/** the change against the period before, or null when there was nothing before (never a % against 0) */
export function changeOf(now: number | null | undefined, before: number | null | undefined) {
  if (now == null || before == null || before <= 0) return null
  return ((now - before) / before) * 100
}

/* ── shared chart frame: guides, the right-edge scale, dates ── */

function Frame({ days, children, hover, setHover, format, guides }: { days: Day[]; max: number; format: (v: number) => string; children: ReactNode; hover: number | null; setHover: (i: number | null) => void; guides?: ReactNode }) {
  const n = days.length
  const h = hover == null ? null : days[hover]
  return (
    <div className="flex h-full flex-col">
      <div
        className="relative min-h-0 flex-1"
        onPointerLeave={() => setHover(null)}
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect()
          setHover(Math.max(0, Math.min(n - 1, Math.floor(((e.clientX - r.left) / r.width) * n))))
        }}
      >
        <span aria-hidden className="absolute inset-x-0 bottom-0 border-t border-dotted border-[var(--neutral-7)]" />
        {guides}
        {children}
        {h && (
          <span
            className="pointer-events-none absolute top-0 z-10 -translate-y-[calc(100%+4px)] rounded-[7px] bg-[var(--neutral-12)] px-2 py-1 text-xs whitespace-nowrap text-[var(--neutral-1)] shadow-sm"
            style={hover! / n > 0.6 ? { right: `${100 - ((hover! + 1) / n) * 100}%` } : { left: `${(hover! / n) * 100}%` }}
          >
            <span className="text-[var(--neutral-8)]">{dayLabel(h.date)}</span> <span className="tabular font-medium">{format(h.value)}</span>
          </span>
        )}
      </div>
      <div aria-hidden className="tabular mt-1.5 flex justify-between text-[11px] leading-none text-fg-4">
        <span>{dayLabel(days[0].date)}</span>
        <span>{dayLabel(days[n - 1].date)}</span>
      </div>
    </div>
  )
}

/** a bar a day; the best day carries its value; hovering lifts one day and quiets the rest */
export function DayBars({ days, format = compact, label }: { days: Day[]; format?: (v: number) => string; label: string }) {
  const [hover, setHover] = useState<number | null>(null)
  if (days.length < 2) return null
  const top = Math.max(...days.map((d) => d.value))
  const max = niceMax(top)
  const best = top > 0 ? days.findIndex((d) => d.value === top) : -1
  const gap = days.length > 60 ? 1 : 2
  return (
    <Frame days={days} max={max} format={format} hover={hover} setHover={setHover}>
      <div role="img" aria-label={`${label}, a bar a day. Best day ${best >= 0 ? `${dayLabel(days[best].date)}, ${format(top)}` : 'none'}.`} className="absolute inset-0 flex items-end" style={{ gap }}>
        {days.map((d, i) => (
          <span key={d.date} className="relative flex h-full min-w-0 flex-1 items-end">
            <span
              className="tick-in w-full rounded-t-[3px] rounded-b-[1px] transition-[opacity,background-color] duration-200"
              style={{
                height: d.value > 0 ? `max(3px, ${(d.value / max) * 100}%)` : 2,
                background: d.value > 0 ? (i === best || i === hover ? 'var(--accent)' : 'oklch(from var(--accent) calc(l + 0.2) calc(c * 0.55) h)') : 'var(--neutral-5)',
                opacity: hover != null && hover !== i ? 0.55 : 1,
                animationDelay: `${Math.min(i, 90) * 8}ms`,
              }}
            />
          </span>
        ))}
      </div>
    </Frame>
  )
}

/** a line a day with a soft fill and a dotted average, or a running total; the last point is ringed */
export function DayLine({ days, format = compact, label, running = false }: { days: Day[]; format?: (v: number) => string; label: string; running?: boolean }) {
  const [hover, setHover] = useState<number | null>(null)
  const grad = useId()
  const series = useMemo(() => {
    if (!running) return days
    let sum = 0
    return days.map((d) => ({ date: d.date, value: (sum += d.value) }))
  }, [days, running])
  if (series.length < 2) return null
  const n = series.length
  const max = niceMax(Math.max(...series.map((d) => d.value)))
  const x = (i: number) => ((i + 0.5) / n) * 100
  const y = (v: number) => 100 - (v / max) * 100
  const pts = series.map((d, i) => [x(i), y(d.value)] as const)
  const path = running ? pts.map(([px, py], i) => (i ? `H${px.toFixed(2)} V${py.toFixed(2)}` : `M${px.toFixed(2)} ${py.toFixed(2)}`)).join(' ') : pts.map(([px, py], i) => `${i ? 'L' : 'M'}${px.toFixed(2)} ${py.toFixed(2)}`).join(' ')
  const live = series.filter((d) => d.value > 0)
  const avg = !running && live.length ? live.reduce((a, d) => a + d.value, 0) / live.length : null
  const last = pts[n - 1]
  const at = hover == null ? last : pts[hover]
  return (
    <Frame
      days={series}
      max={max}
      format={format}
      hover={hover}
      setHover={setHover}
      guides={
        avg != null && (
          <>
            <span aria-hidden className="absolute inset-x-0 border-t border-dashed border-[oklch(from_var(--accent)_l_c_h/0.45)]" style={{ top: `${y(avg)}%` }} />
          </>
        )
      }
    >
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" className="absolute inset-0 size-full overflow-visible" role="img" aria-label={`${label}${running ? ', running total' : ''}. Now ${format(series[n - 1].value)}.`}>
        <defs>
          <linearGradient id={grad} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--accent)" stopOpacity="0.16" />
            <stop offset="1" stopColor="var(--accent)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path d={`${path} L${last[0]} 100 L${pts[0][0]} 100 Z`} fill={`url(#${grad})`} />
        <path d={path} fill="none" stroke="var(--accent)" strokeWidth={1.75} vectorEffect="non-scaling-stroke" strokeLinejoin="round" strokeLinecap="round" />
        {hover != null && <line x1={at[0]} x2={at[0]} y1={0} y2={100} stroke="var(--neutral-8)" strokeWidth={1} vectorEffect="non-scaling-stroke" strokeDasharray="2 2" />}
      </svg>
      {/* the dot sits in CSS so it stays round however the chart stretches */}
      <span
        aria-hidden
        className="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-panel shadow-[0_0_0_2px_var(--accent),0_0_0_6px_oklch(from_var(--accent)_l_c_h/0.15)]"
        style={{ left: `${at[0]}%`, top: `${at[1]}%` }}
      />
    </Frame>
  )
}

/** a round top for the scale: a few clean multiples of a power of ten, so the right-edge labels read cleanly */
function niceMax(v: number) {
  if (v <= 0) return 1
  const p = 10 ** Math.floor(Math.log10(v))
  for (const m of [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10]) if (m * p >= v) return m * p
  return 10 * p
}
