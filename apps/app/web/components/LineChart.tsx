import { motion } from 'motion/react'
import { useId, useMemo, useState } from 'react'

/* One line, an optional dashed comparison, a soft fill, and a
 * scrub line that reads both values. Gridlines are faint dots. */

export function LineChart({
  labels,
  series,
  compare,
  format,
  height = 240,
  name,
  color = 'var(--accent)',
}: {
  labels: string[]
  series: number[]
  compare?: number[]
  format: (n: number) => string
  height?: number
  name: string
  color?: string
}) {
  const id = useId()
  const [hover, setHover] = useState<number | null>(null)
  const W = 1000
  const H = height
  const pad = 12
  const max = Math.max(1, ...series, ...(compare ?? [])) * 1.12
  const x = (i: number) => (series.length < 2 ? W / 2 : (i / (series.length - 1)) * W)
  const y = (v: number) => pad + (1 - v / max) * (H - pad * 2)
  const path = (vals: number[]) => {
    if (!vals.length) return ''
    const pts = vals.map((v, i) => [x(i), y(v)] as const)
    let d = `M${pts[0][0]},${pts[0][1]}`
    for (let i = 0; i < pts.length - 1; i++) {
      const [x0, y0] = pts[i - 1] ?? pts[i]
      const [x1, y1] = pts[i]
      const [x2, y2] = pts[i + 1]
      const [x3, y3] = pts[i + 2] ?? pts[i + 1]
      const k = 1 / 6
      // clamp control points so a smooth line never dips below zero
      const c1y = Math.min(H - pad, y1 + (y2 - y0) * k)
      const c2y = Math.min(H - pad, y2 - (y3 - y1) * k)
      d += ` C${x1 + (x2 - x0) * k},${c1y} ${x2 - (x3 - x1) * k},${c2y} ${x2},${y2}`
    }
    return d
  }
  const main = useMemo(() => path(series), [series, max])
  const prev = useMemo(() => (compare ? path(compare) : ''), [compare, max])
  const ticks = [0.25, 0.5, 0.75].map((f) => max * f)
  const step = Math.max(1, Math.ceil(labels.length / 7))
  return (
    <div className="relative select-none">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="block w-full overflow-visible"
        style={{ height: H }}
        role="img"
        aria-label={`${name}: ${series.length} points, latest ${format(series.at(-1) ?? 0)}`}
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect()
          setHover(Math.max(0, Math.min(series.length - 1, Math.round(((e.clientX - r.left) / r.width) * (series.length - 1)))))
        }}
        onPointerLeave={() => setHover(null)}
      >
        <defs>
          <linearGradient id={`${id}f`} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor={color} stopOpacity="0.14" />
            <stop offset="1" stopColor={color} stopOpacity="0" />
          </linearGradient>
        </defs>
        {ticks.map((t) => (
          <line key={t} x1="0" x2={W} y1={y(t)} y2={y(t)} stroke="var(--line-strong)" strokeDasharray="1 5" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
        ))}
        <line x1="0" x2={W} y1={H - pad} y2={H - pad} stroke="var(--line)" vectorEffect="non-scaling-stroke" />
        {prev && <path d={prev} fill="none" stroke="var(--fg-4)" strokeWidth="1.5" strokeDasharray="4 5" vectorEffect="non-scaling-stroke" opacity="0.8" />}
        {main && (
          <>
            <motion.path key={`a${main.length}`} d={`${main} L${W},${H - pad} L0,${H - pad} Z`} fill={`url(#${id}f)`} initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.4 }} />
            <motion.path
              key={`l${main.length}`}
              d={main}
              fill="none"
              stroke={color}
              strokeWidth="2"
              strokeLinejoin="round"
              vectorEffect="non-scaling-stroke"
              initial={{ pathLength: 0 }}
              animate={{ pathLength: 1 }}
              transition={{ duration: 0.7, ease: [0.2, 0, 0, 1] }}
            />
          </>
        )}
        {hover !== null && <line x1={x(hover)} x2={x(hover)} y1="0" y2={H - pad} stroke="var(--line-strong)" vectorEffect="non-scaling-stroke" />}
      </svg>
      {hover !== null && (
        <>
          <span className="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-raised shadow-knob" style={{ left: `${(x(hover) / W) * 100}%`, top: y(series[hover]), background: color }} />
          <div
            className="tabular pointer-events-none absolute top-0 z-10 -translate-x-1/2 rounded-[7px] bg-raised px-3 py-2 text-base whitespace-nowrap shadow-md"
            style={{ left: `clamp(80px, ${(x(hover) / W) * 100}%, calc(100% - 80px))` }}
          >
            <div className="text-sm text-fg-3">{labels[hover]}</div>
            <div className="flex items-center gap-2 text-fg-1">
              <span className="size-2 rounded-full" style={{ background: color }} />
              {format(series[hover])}
            </div>
            {compare?.[hover] !== undefined && (
              <div className="flex items-center gap-2 text-fg-3">
                <span className="h-0 w-2 border-t-[1.5px] border-dashed border-fg-4" />
                {format(compare[hover])} before
              </div>
            )}
          </div>
        </>
      )}
      <div className="tabular relative mt-2 h-5 text-xs text-fg-4" aria-hidden>
        {labels.map((l, i) =>
          i % step === 0 ? (
            <span key={i} className="absolute -translate-x-1/2 whitespace-nowrap first:translate-x-0" style={{ left: `${(x(i) / W) * 100}%` }}>
              {l}
            </span>
          ) : null,
        )}
      </div>
    </div>
  )
}
