import { motion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import type { Interval } from '@platform/query'
import { formatBucket } from '../lib/dates'
import { ChartCard } from './ChartCard'

/* ─────────────────────────────────────────────────────────
 * BAR CHART (trends, as bars)
 *   legend   a chip per series over the chart when there is more
 *            than one: a square of its colour, its name
 *   bars     one column per bucket; stacked (segments one on the
 *            other, 1px apart, the top one rounded) or side by side
 *   axis     dashed lines at round numbers, labels on the right in
 *            the mono face, a few dates along the bottom (the same
 *            reading as the line chart)
 *   hover    the column under the pointer lifts on a soft band;
 *            the shared dark card lists every series
 *   motion   bars rise from the floor, 0.5s, iOS curve, a few
 *            milliseconds apart left to right
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

type Line = { name: string; rows: { t: string; value: number }[]; color: string }

const nice = (max: number) => {
  if (max <= 0) return 1
  const p = 10 ** Math.floor(Math.log10(max))
  const m = max / p
  return (m <= 1 ? 1 : m <= 2 ? 2 : m <= 2.5 ? 2.5 : m <= 5 ? 5 : 10) * p
}
const short = (n: number) => (n >= 1e6 ? `${+(n / 1e6).toFixed(1)}M` : n >= 1e4 ? `${+(n / 1e3).toFixed(1)}k` : Math.round(n).toLocaleString())

export function BarChart({ lines, times, interval, tz, stacked = true, height = 280, compact = false }: { lines: Line[]; times: string[]; interval: Interval; tz: string; stacked?: boolean; height?: number; compact?: boolean }) {
  const box = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(0)
  const [hover, setHover] = useState<number | null>(null)
  useEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(() => setW(el.clientWidth))
    ro.observe(el)
    setW(el.clientWidth)
    return () => ro.disconnect()
  }, [])
  const val = (l: Line, t: string) => Number(l.rows.find((r) => r.t === t)?.value ?? 0)
  const totals = times.map((t) => (stacked ? lines.reduce((a, l) => a + val(l, t), 0) : Math.max(0, ...lines.map((l) => val(l, t)))))
  const max = Math.max(0, ...totals)
  const whole = lines.every((l) => l.rows.every((r) => Number.isInteger(Number(r.value))))
  // small whole counts get one tick per whole number (0, 1, 2, 3), never "0, 1, 1, 2, 2"
  const top = whole && max > 0 && max <= 4 ? Math.ceil(max) : nice(max)
  const right = 48
  const bottom = 26
  const plotW = Math.max(0, w - right)
  const plotH = height - bottom - 8
  const slot = times.length ? plotW / times.length : 0
  const bw = Math.max(2, Math.min(40, slot * (times.length > 60 ? 0.8 : 0.68)))
  const y = (v: number) => 8 + plotH - (plotH * v) / top
  // all zero: a single 0 line. Otherwise quarter steps, keeping only ticks whose labels differ
  const ticks =
    max === 0
      ? [0]
      : whole && top <= 4
        ? Array.from({ length: top + 1 }, (_, k) => k)
        : [0, 0.25, 0.5, 0.75, 1].map((f) => f * top).filter((v, k, a) => (!whole || Number.isInteger(v)) && a.findIndex((x) => short(x) === short(v)) === k)
  const every = Math.max(1, Math.ceil(times.length / Math.max(2, Math.floor(plotW / 110))))
  const hx = hover !== null ? hover * slot + slot / 2 : 0
  return (
    <div className="w-full">
      {lines.length > 1 && !compact && (
        <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-sm text-fg-2">
          {lines.map((l) => (
            <span key={l.name} className="flex items-center gap-1.5">
              <span className="size-2.5 rounded-[3px]" style={{ background: l.color }} />
              {l.name}
            </span>
          ))}
        </div>
      )}
      <div ref={box} className="relative w-full" style={{ height }} onPointerLeave={() => setHover(null)}>
        {w > 0 && (
          <svg width={w} height={height} role="img" aria-label={`${lines.map((l) => l.name).join(', ')}, as bars`} className="block overflow-visible">
            {ticks.map((v) => (
              <g key={v}>
                <line x1={0} x2={plotW} y1={y(v)} y2={y(v)} stroke="var(--neutral-5)" strokeDasharray={v ? '3 4' : undefined} />
                <text x={plotW + 10} y={y(v) + 4} className="fill-[var(--fg-4)] font-mono text-[10px]">
                  {short(v)}
                </text>
              </g>
            ))}
            {hover !== null && <rect x={hover * slot + 2} y={4} width={slot - 4} height={plotH + 6} rx={6} fill="var(--neutral-3)" opacity={0.7} />}
            {times.map((t, i) => {
              const cx = i * slot + slot / 2
              if (stacked) {
                let base = 0
                const segs = lines.map((l, k) => {
                  const v = val(l, t)
                  const s = { k, v, from: base, color: l.color }
                  base += v
                  return s
                })
                const lastOn = [...segs].reverse().find((s) => s.v > 0)?.k
                return (
                  <g key={t}>
                    {segs.map((s) =>
                      s.v > 0 ? (
                        <motion.rect
                          key={s.k}
                          x={cx - bw / 2}
                          width={bw}
                          rx={s.k === lastOn ? Math.min(4, bw / 3) : 0}
                          fill={s.color}
                          initial={{ y: y(0), height: 0 }}
                          animate={{ y: y(s.from + s.v) + (s.from > 0 ? 0 : 0), height: Math.max(0, y(s.from) - y(s.from + s.v) - (s.from > 0 ? 1 : 0)) }}
                          transition={{ duration: 0.5, ease: EASE, delay: Math.min(i, 60) * 0.006 }}
                        />
                      ) : null,
                    )}
                  </g>
                )
              }
              const gw = bw / lines.length
              return (
                <g key={t}>
                  {lines.map((l, k) => {
                    const v = val(l, t)
                    return (
                      <motion.rect
                        key={k}
                        x={cx - bw / 2 + k * gw + 0.5}
                        width={Math.max(1, gw - 1)}
                        rx={Math.min(3, gw / 3)}
                        fill={l.color}
                        initial={{ y: y(0), height: 0 }}
                        animate={{ y: y(v), height: y(0) - y(v) }}
                        transition={{ duration: 0.5, ease: EASE, delay: Math.min(i, 60) * 0.006 }}
                      />
                    )
                  })}
                </g>
              )
            })}
            {times.map((t, i) =>
              i % every === 0 ? (
                <text key={t} x={i * slot + slot / 2} y={height - 6} textAnchor="middle" className="fill-[var(--fg-4)] font-mono text-[10px]">
                  {formatBucket(t, interval, tz)}
                </text>
              ) : null,
            )}
            {/* hit areas, one per column */}
            {times.map((t, i) => (
              <rect key={t} x={i * slot} y={0} width={slot} height={height} fill="transparent" onPointerEnter={() => setHover(i)} />
            ))}
          </svg>
        )}
        <ChartCard
          hover={hover !== null ? { x: hx, y: y(totals[hover] ?? 0) } : null}
          width={w}
          height={height}
          title={hover !== null ? formatBucket(times[hover], interval, tz) : ''}
          rows={hover !== null ? lines.map((l, k) => ({ key: l.name, label: l.name, color: l.color, value: val(l, times[hover]).toLocaleString(), on: k === 0 })) : []}
        />
      </div>
    </div>
  )
}
