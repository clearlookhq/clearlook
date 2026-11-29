import { motion } from 'motion/react'
import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'

/* ─────────────────────────────────────────────────────────
 * MINI CHARTS: small pieces that sit inside cards and pages
 *
 *   Spark      a small line with a soft fill, for a stat card
 *              (small multiples: every card the same 30 days)
 *
 *   Breakdown  one strip of capsule ticks shared out between the
 *              parts (a hue each; the rest in grey), then a
 *              list: swatch, name, count, share. Hovering a row or
 *              its ticks lifts that part and quiets the others.
 *
 *   Activity   a GitHub-style calendar in our blue: a square per day,
 *              Monday at the top, as many weeks as the width holds,
 *              today at the end. Darker means more. Hover a square for
 *              what happened that day; hover or click a chip below
 *              (an event, a member) to light only their days.
 *
 * Motion: ticks and squares rise in on a left-to-right stagger
 * (0.45s, iOS curve); colour changes ease over 200ms. Nothing moves
 * with reduced motion.
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

/** parts get their own hues at one lightness and chroma, so none shouts: blue (our accent), violet, green, amber, rose */
const HUES = ['var(--accent)', 'oklch(0.63 0.17 292)', 'oklch(0.7 0.14 158)', 'oklch(0.76 0.14 70)', 'oklch(0.66 0.17 12)']

export function Spark({ values, height = 28 }: { values: number[]; height?: number }) {
  if (values.length < 2) return <div style={{ height }} />
  const max = Math.max(1, ...values)
  const pts = values.map((v, i) => [(i / (values.length - 1)) * 100, 100 - (v / max) * 92 - 4] as const)
  const line = pts.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(2)} ${y.toFixed(2)}`).join(' ')
  return (
    <svg viewBox="0 0 100 100" preserveAspectRatio="none" className="block w-full" style={{ height }} aria-hidden>
      <path d={`${line} L100 100 L0 100 Z`} fill="var(--accent)" opacity={0.08} />
      <motion.path d={line} fill="none" stroke="var(--accent)" strokeWidth={1.5} vectorEffect="non-scaling-stroke" strokeLinejoin="round" strokeLinecap="round" initial={{ pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ duration: 0.8, ease: EASE }} />
    </svg>
  )
}

/* ── Breakdown ─────────────────────────────────────────── */

const pctText = (p: number) => (p >= 10 || p === 0 ? String(Math.round(p)) : p.toFixed(1)) + '%'

export function Breakdown({ items, total, unit = 'people', restLabel = 'Everywhere else', ticks = 64 }: { items: { key: string; label: ReactNode; value: number }[]; total: number; unit?: string; restLabel?: string; ticks?: number }) {
  const [on, setOn] = useState<string | null>(null)
  const top = items.slice(0, 5)
  const restValue = Math.max(0, total - top.reduce((a, x) => a + x.value, 0))
  const parts = [...top.map((x, i) => ({ ...x, color: HUES[i % HUES.length] })), ...(restValue > 0 ? [{ key: '__rest', label: restLabel, value: restValue, color: 'var(--neutral-8)' }] : [])]
  const sum = parts.reduce((a, x) => a + x.value, 0) || 1

  // share the ticks out by largest remainder, so they always add up and every part gets at least one
  const counts = useMemo(() => {
    const raw = parts.map((p) => (p.value / sum) * ticks)
    const n = raw.map((r) => Math.max(1, Math.floor(r)))
    let left = ticks - n.reduce((a, b) => a + b, 0)
    const order = raw.map((r, i) => [r - Math.floor(r), i] as const).sort((a, b) => b[0] - a[0])
    for (let k = 0; left > 0; k++, left--) n[order[k % order.length][1]]++
    for (let k = n.length - 1; left < 0 && k >= 0; k--) if (n[k] > 1) (n[k]--, left++)
    return n
  }, [parts.map((p) => p.value).join(','), ticks])

  const strip: { key: string; color: string }[] = []
  parts.forEach((p, i) => {
    for (let k = 0; k < counts[i]; k++) strip.push({ key: p.key, color: p.color })
  })

  return (
    <div onPointerLeave={() => setOn(null)}>
      <div className="flex h-10 items-stretch gap-[3px]" role="img" aria-label={parts.map((p) => `${typeof p.label === 'string' ? p.label : p.key} ${pctText((100 * p.value) / sum)}`).join(', ')}>
        {strip.map((t, i) => (
          <span
            key={i}
            onPointerEnter={() => setOn(t.key)}
            className="tick-in min-w-0 flex-1 rounded-full transition-[opacity,background-color] duration-200"
            style={{
              background: t.color,
              opacity: on && on !== t.key ? 0.28 : 1,
              animationDelay: `${i * 9}ms`,
              boxShadow: 'inset 0 1px 0 oklch(1 0 0 / 0.22), inset 0 -1px 0 oklch(0 0 0 / 0.06)',
            }}
          />
        ))}
      </div>
      <ul className="mt-4 flex flex-col">
        {parts.map((p) => (
          <li
            key={p.key}
            onPointerEnter={() => setOn(p.key)}
            className={`-mx-2 flex items-center gap-2.5 rounded-[8px] px-2 py-1.5 text-md transition-[background-color,opacity] duration-200 ${on === p.key ? 'bg-[var(--neutral-2)]' : ''} ${on && on !== p.key ? 'opacity-60' : ''}`}
          >
            <span aria-hidden className="size-2.5 shrink-0 rounded-[3px]" style={{ background: p.color }} />
            <span className="min-w-0 flex-1 truncate text-fg-1">{p.label}</span>
            <span className="tabular text-fg-1">{p.value.toLocaleString()}</span>
            <span className="tabular w-12 text-right text-sm text-fg-3">{pctText((100 * p.value) / sum)}</span>
          </li>
        ))}
      </ul>
      <span className="sr-only">{unit}</span>
    </div>
  )
}

/* ── Activity ──────────────────────────────────────────── */

const CELL = 13
const GAP = 3
const DAYS = ['Mon', '', 'Wed', '', 'Fri', '', '']
const LEVEL = [
  'var(--neutral-3)',
  'oklch(from var(--accent) calc(l + 0.26) calc(c * 0.42) h)',
  'oklch(from var(--accent) calc(l + 0.15) calc(c * 0.7) h)',
  'oklch(from var(--accent) calc(l + 0.05) c h)',
  'oklch(from var(--accent) calc(l - 0.08) c h)',
]

type Item = { key: string; label: ReactNode; times: number[] }

/** The grid always fills its width: as many weeks as fit, the cells stretched a touch so the last
 *  column meets the edge. since: when this person or account was first seen; days before it are
 *  drawn faint, so someone new is not read against months they were not around for. */
export function Activity({ items, tz, noun = ['event', 'events'], chipsLabel, since }: { items: Item[]; tz: string; noun?: [string, string]; chipsLabel?: string; since?: string | number }) {
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  const [focus, setFocus] = useState<string | null>(null)
  const [pinned, setPinned] = useState<string | null>(null)
  const [tip, setTip] = useState<{ day: string; x: number; y: number } | null>(null)
  const only = focus ?? pinned

  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setWidth(e.contentRect.width))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // days are the project's days, keyed YYYY-MM-DD
  const keyOf = useMemo(() => {
    const f = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' })
    return (t: number) => f.format(new Date(t))
  }, [tz])
  const byDay = useMemo(() => {
    const m = new Map<string, Map<string, number>>()
    for (const it of items)
      for (const t of it.times) {
        const d = keyOf(t)
        const row = m.get(d) ?? new Map<string, number>()
        row.set(it.key, (row.get(it.key) ?? 0) + 1)
        m.set(d, row)
      }
    return m
  }, [items, keyOf])

  const labelW = 30
  const fit = Math.max(8, Math.min(53, Math.floor((width - labelW + GAP) / (CELL + GAP))))
  const today = keyOf(Date.now())
  const t0 = Date.UTC(+today.slice(0, 4), +today.slice(5, 7) - 1, +today.slice(8, 10))
  const dow = (new Date(t0).getUTCDay() + 6) % 7
  const first = since == null ? NaN : typeof since === 'number' ? since : Date.parse(since)
  const before = Number.isFinite(first) ? Date.UTC(new Date(first).getUTCFullYear(), new Date(first).getUTCMonth(), new Date(first).getUTCDate()) : -Infinity
  // the grid starts at the week they were first seen (at least four weeks), not months before it
  const known = Number.isFinite(before) ? Math.floor((t0 - before) / 86400_000 / 7) + 2 : Infinity
  const weeks = Math.max(1, Math.min(fit, Math.max(4, known)))
  // the cell size that makes the weeks fill the width exactly; a short history keeps cells small
  const cell = width > 0 ? Math.min(weeks < fit ? 22 : Infinity, Math.max(CELL, (width - labelW - (weeks - 1) * GAP) / weeks)) : CELL
  const start = t0 - (dow + (weeks - 1) * 7) * 86400_000
  const iso = (t: number) => new Date(t).toISOString().slice(0, 10)

  const count = (d: string) => {
    const row = byDay.get(d)
    if (!row) return 0
    if (only) return row.get(only) ?? 0
    let n = 0
    for (const v of row.values()) n += v
    return n
  }
  const cols = Array.from({ length: weeks }, (_, w) => Array.from({ length: 7 }, (_, r) => start + (w * 7 + r) * 86400_000))
  const visible = cols.flat().filter((t) => t <= t0).map((t) => count(iso(t)))
  const max = Math.max(1, ...visible)
  const level = (n: number) => (n === 0 ? 0 : Math.min(4, Math.max(1, Math.ceil((4 * n) / max))))
  const total = visible.reduce((a, b) => a + b, 0)
  const activeDays = visible.filter((n) => n > 0).length

  // the busiest weekday, said in words
  const perDow = [0, 0, 0, 0, 0, 0, 0]
  cols.forEach((c) => c.forEach((t, r) => t <= t0 && (perDow[r] += count(iso(t)))))
  const busiest = total ? ['Mondays', 'Tuesdays', 'Wednesdays', 'Thursdays', 'Fridays', 'Saturdays', 'Sundays'][perDow.indexOf(Math.max(...perDow))] : ''

  const month = (t: number) => new Intl.DateTimeFormat('en-GB', { month: 'short', timeZone: 'UTC' }).format(new Date(t))
  const months: { w: number; label: string }[] = []
  cols.forEach((c, w) => {
    const m = new Date(c[0]).getUTCMonth()
    const prev = w ? new Date(cols[w - 1][0]).getUTCMonth() : -1
    if (m !== prev && (!months.length || w - months[months.length - 1].w >= 3)) months.push({ w, label: month(c[0]) })
  })
  if (months.length > 1 && months[1].w - months[0].w < 3) months.shift()

  const word = (n: number) => (n === 1 ? noun[0] : noun[1])
  const say = (n: number) => (n === 1 ? `once` : n === 2 ? 'twice' : `${n.toLocaleString()} times`)
  const tipDay = tip ? byDay.get(tip.day) : null
  const tipRows = tipDay ? [...tipDay.entries()].filter(([k]) => !only || k === only).sort((a, b) => b[1] - a[1]) : []
  const labelOf = (k: string) => items.find((i) => i.key === k)?.label ?? k
  const gridW = weeks * (cell + GAP) - GAP

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <p className="text-md text-fg-1">
          <span className="tabular">{total.toLocaleString()}</span> {word(total)} on <span className="tabular">{activeDays}</span> {activeDays === 1 ? 'day' : 'days'}
          {busiest && <span className="text-fg-3">, mostly on {busiest}</span>}
        </p>
        <Legend />
      </div>

      <div ref={box} className="relative" onPointerLeave={() => setTip(null)}>
        {width > 0 && (
          <>
            <div className="relative mb-1.5 h-4 text-xs text-fg-4" style={{ marginLeft: labelW, width: gridW }}>
              {months.map((m) => (
                <span key={m.w} className="absolute top-0" style={{ left: m.w * (cell + GAP) }}>
                  {m.label}
                </span>
              ))}
            </div>
            <div className="flex">
              <div className="flex flex-col text-xs text-fg-4" style={{ width: labelW, gap: GAP }}>
                {DAYS.map((d, i) => (
                  <span key={i} className="leading-none" style={{ height: cell, lineHeight: `${cell}px` }}>
                    {d}
                  </span>
                ))}
              </div>
              <div className="flex" style={{ gap: GAP }} role="grid" aria-label={`${total} ${word(total)} over ${weeks} weeks`}>
                {cols.map((c, w) => (
                  <div key={w} className="flex flex-col" style={{ gap: GAP }} role="row">
                    {c.map((t, r) => {
                      if (t > t0) return <span key={r} style={{ width: cell, height: cell }} />
                      const d = iso(t)
                      const n = count(d)
                      const lv = level(n)
                      const isToday = t === t0
                      return (
                        <span
                          key={r}
                          role="gridcell"
                          aria-label={`${n} ${word(n)}, ${d}`}
                          onPointerEnter={(e) => {
                            const el = e.currentTarget
                            setTip({ day: d, x: el.offsetLeft + labelW + cell / 2, y: el.offsetTop })
                          }}
                          className="cell-in rounded-[3px] transition-[background-color,box-shadow,transform] duration-200 ease-out hover:scale-[1.18]"
                          style={{
                            width: cell,
                            height: cell,
                            background: LEVEL[lv],
                            opacity: t < before && !n ? 0.45 : 1,
                            animationDelay: `${Math.min(500, w * 14 + r * 10)}ms`,
                            boxShadow: tip?.day === d ? '0 0 0 1.5px var(--fg-1)' : isToday ? '0 0 0 1px var(--accent)' : lv ? 'inset 0 0 0 1px oklch(0 0 0 / 0.05)' : 'inset 0 0 0 1px oklch(0 0 0 / 0.025)',
                          }}
                        />
                      )
                    })}
                  </div>
                ))}
              </div>
            </div>
          </>
        )}

        {tip && (
          <div
            className="pointer-events-none absolute z-10 min-w-[160px] -translate-x-1/2 -translate-y-full rounded-[10px] bg-panel px-3 py-2 text-sm shadow-[0_0_0_1px_var(--neutral-6),0_8px_24px_-6px_oklch(from_var(--shadow-ink)_l_c_h/0.18)]"
            style={{ left: Math.min(Math.max(tip.x, 90), width - 90), top: tip.y + 16 - 8 - cell }}
          >
            <div className="text-fg-3">{new Intl.DateTimeFormat('en-GB', { weekday: 'long', day: 'numeric', month: 'long', timeZone: 'UTC' }).format(new Date(tip.day + 'T00:00:00Z'))}</div>
            {tipRows.length ? (
              <ul className="mt-1 flex flex-col gap-0.5">
                {tipRows.slice(0, 5).map(([k, n]) => (
                  <li key={k} className="flex items-center justify-between gap-4">
                    <span className="truncate text-fg-1">{labelOf(k)}</span>
                    <span className="tabular shrink-0 text-fg-3">{say(n)}</span>
                  </li>
                ))}
                {tipRows.length > 5 && <li className="text-fg-4">and {tipRows.length - 5} more</li>}
              </ul>
            ) : (
              <div className="mt-0.5 text-fg-4">Nothing</div>
            )}
          </div>
        )}
      </div>

      {items.length > 1 && (
        <div className="mt-4 flex flex-wrap gap-1.5" role="group" aria-label={chipsLabel ?? 'Show one'} onPointerLeave={() => setFocus(null)}>
          {items.map((it) => {
            const on = only === it.key
            return (
              <button
                key={it.key}
                type="button"
                aria-pressed={pinned === it.key}
                onPointerEnter={() => setFocus(it.key)}
                onClick={() => setPinned(pinned === it.key ? null : it.key)}
                className={`flex h-7 max-w-[220px] items-center gap-1.5 rounded-[8px] px-2.5 text-sm transition-[background-color,color,box-shadow] duration-150 active:scale-[0.97] ${
                  on ? 'bg-[oklch(from_var(--accent)_l_c_h/0.1)] text-accent-text shadow-[inset_0_0_0_1px_oklch(from_var(--accent)_l_c_h/0.35)]' : 'text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)] hover:bg-[var(--neutral-2)]'
                }`}
              >
                <span className="truncate">{it.label}</span>
                <span className={`tabular ${on ? 'text-accent-text/70' : 'text-fg-4'}`}>{it.times.length.toLocaleString()}</span>
              </button>
            )
          })}
        </div>
      )}
    </div>
  )
}

function Legend() {
  return (
    <span className="flex items-center gap-1.5 text-xs text-fg-4" aria-hidden>
      Less
      <span className="flex gap-[3px]">
        {LEVEL.map((c, i) => (
          <span key={i} className="size-[11px] rounded-[3px]" style={{ background: c, boxShadow: 'inset 0 0 0 1px oklch(0 0 0 / 0.04)' }} />
        ))}
      </span>
      More
    </span>
  )
}
