import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ArrowRight, Calendar, Check, ChevronLeft, ChevronRight, ChevronsUpDown } from 'lucide-react'
import { customDays, presetLabel, rangeFor, type Preset } from '../lib/dates'

/* ─────────────────────────────────────────────────────────
 * DATE RANGE: our calendar (never the browser's)
 *   trigger   our pill with a calendar: "Last 30 days" or
 *             "12 Oct to 20 Nov"
 *   card      presets on a grey rail at the left, a tick beside the
 *             one in use; at the right two date fields (From → To)
 *             you can type in, the month with its arrows, and the grid
 *   grid      weeks start on Monday; the range is a soft blue band,
 *             its two ends filled blue circles; today has a ring;
 *             other months' days are faint
 *   picking   click a start, then an end (hovering shows the band
 *             before you click); it applies on the second click
 *   keys      Esc closes; the fields take DD/MM/YYYY
 *   motion    the card opens 0.26s from 0.97 out of a blur; months
 *             slide 8px in the direction you went
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
const fromIso = (s: string) => {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y, m - 1, d)
}
const dmy = (s: string) => {
  const [y, m, d] = s.split('-')
  return `${d}/${m}/${y}`
}
const parseDmy = (s: string) => {
  const m = /^(\d{1,2})\/(\d{1,2})\/(\d{4})$/.exec(s.trim())
  if (!m) return null
  const d = new Date(Number(m[3]), Number(m[2]) - 1, Number(m[1]))
  return d.getDate() === Number(m[1]) ? iso(d) : null
}
const today = () => iso(new Date())
const MONTH = new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric' })
const DOW = ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su']

/** the days a preset covers, as local calendar days (for drawing it on the grid) */
function daysOf(p: Preset, tz: string) {
  const c = customDays(p)
  if (c) return c
  const r = rangeFor(p, tz)
  const f = new Intl.DateTimeFormat('en-CA', { timeZone: tz })
  return { from: f.format(new Date(r.from)), to: f.format(new Date(Date.parse(r.to) - 1)) }
}

export function DateRange({ value, onChange, options, tz = Intl.DateTimeFormat().resolvedOptions().timeZone }: { value: Preset; onChange: (p: Preset) => void; options: { id: Preset; label: string; group?: string }[]; tz?: string }) {
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const card = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null)
  const shown = useMemo(() => daysOf(value, tz), [value, tz])
  const [from, setFrom] = useState(shown.from)
  const [to, setTo] = useState<string | null>(shown.to)
  const [hoverDay, setHoverDay] = useState<string | null>(null)
  const [month, setMonth] = useState(() => fromIso(shown.to))
  const [dir, setDir] = useState(1)
  const [fields, setFields] = useState({ from: dmy(shown.from), to: dmy(shown.to) })

  useEffect(() => {
    if (!open) return
    const d = daysOf(value, tz)
    setFrom(d.from)
    setTo(d.to)
    setMonth(fromIso(d.to))
    setFields({ from: dmy(d.from), to: dmy(d.to) })
  }, [open, value, tz])

  const place = () => {
    const t = trigger.current?.getBoundingClientRect()
    if (t) setPos({ left: Math.max(8, Math.min(t.left, innerWidth - 560)), top: t.bottom + 6 })
  }
  useEffect(() => {
    if (!open) return
    const down = (e: PointerEvent) => {
      const t = e.target as Node
      if (!trigger.current?.contains(t) && !card.current?.contains(t)) setOpen(false)
    }
    const key = (e: KeyboardEvent) => e.key === 'Escape' && (setOpen(false), trigger.current?.focus())
    const follow = () => place()
    addEventListener('pointerdown', down)
    addEventListener('keydown', key)
    addEventListener('scroll', follow, true)
    return () => (removeEventListener('pointerdown', down), removeEventListener('keydown', key), removeEventListener('scroll', follow, true))
  }, [open])

  const apply = (a: string, b: string) => {
    const [x, y] = a <= b ? [a, b] : [b, a]
    onChange(`custom:${x}:${y}`)
    setOpen(false)
  }
  const pick = (d: string) => {
    if (d > today()) return
    if (to !== null) {
      // a new range starts
      setFrom(d)
      setTo(null)
      setFields({ from: dmy(d), to: '' })
    } else {
      const [x, y] = d < from ? [d, from] : [from, d]
      setFrom(x)
      setTo(y)
      setFields({ from: dmy(x), to: dmy(y) })
      apply(x, y)
    }
  }
  const typed = (which: 'from' | 'to', text: string) => {
    const next = { ...fields, [which]: text }
    setFields(next)
    const a = parseDmy(next.from)
    const b = parseDmy(next.to)
    if (a) setFrom(a)
    if (b) setTo(b)
    const m = parseDmy(text)
    if (m) setMonth(fromIso(m))
  }
  const go = (n: number) => (setDir(n), setMonth(new Date(month.getFullYear(), month.getMonth() + n, 1)))

  // the six weeks shown, Monday first
  const first = new Date(month.getFullYear(), month.getMonth(), 1)
  const start = new Date(first)
  start.setDate(1 - ((first.getDay() + 6) % 7))
  const days = Array.from({ length: 42 }, (_, i) => {
    const d = new Date(start)
    d.setDate(start.getDate() + i)
    return d
  })
  const end = to ?? (hoverDay && hoverDay >= from ? hoverDay : null)
  const lo = end && end < from ? end : from
  const hi = end && end < from ? from : end
  const now = today()
  const custom = !!customDays(value)

  return (
    <>
      <button
        ref={trigger}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`Date range: ${presetLabel(value)}`}
        onClick={() => (place(), setOpen(!open))}
        className={`press inline-flex h-8 max-w-full items-center gap-1.5 rounded-[8px] pr-2.5 pl-2.5 text-base font-medium text-fg-1 transition-[box-shadow,background-color] duration-150 ${open ? 'bg-raised shadow-[inset_0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.16)]' : 'bg-raised shadow-control hover-fine:bg-hover'}`}
      >
        <Calendar className="size-4 shrink-0 text-fg-3" />
        <span className="truncate">{presetLabel(value)}</span>
        <ChevronsUpDown className="size-3.5 shrink-0 text-fg-3" strokeWidth={1.75} />
      </button>
      {createPortal(
        <AnimatePresence>
          {open && pos && (
            <motion.div
              ref={card}
              role="dialog"
              aria-label="Date range"
              initial={{ opacity: 0, scale: 0.97, y: -4, filter: 'blur(4px)' }}
              animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.26, ease: EASE } }}
              exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.14 } }}
              style={{ left: pos.left, top: pos.top, transformOrigin: 'top left' }}
              className="fixed z-[95] flex w-[min(552px,calc(100vw-16px))] overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--line),0_16px_40px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.24),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]"
            >
              {/* presets */}
              <div className="hidden w-[172px] shrink-0 flex-col gap-0.5 border-r border-line bg-[var(--neutral-2)] p-1.5 sm:flex">
                {options.map((o) => {
                  const on = o.id === value
                  return (
                    <button key={o.id} onClick={() => (onChange(o.id), setOpen(false))} className={`flex h-9 items-center gap-2 rounded-[8px] px-2 text-left text-md transition-colors duration-150 ${on ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--line),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]' : 'text-fg-2 hover-fine:bg-[var(--neutral-3)]'}`}>
                      <span className="flex size-4 items-center justify-center">{on && <Check className="size-4 text-accent-text" strokeWidth={2.25} />}</span>
                      {o.label}
                    </button>
                  )
                })}
                <div className={`flex h-9 items-center gap-2 rounded-[8px] px-2 text-md ${custom ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--line)]' : 'text-fg-3'}`}>
                  <span className="flex size-4 items-center justify-center">{custom && <Check className="size-4 text-accent-text" strokeWidth={2.25} />}</span>
                  Custom
                </div>
              </div>

              {/* fields and the month */}
              <div className="min-w-0 flex-1 p-3">
                <div className="flex items-center gap-2">
                  {(['from', 'to'] as const).map((w, i) => (
                    <div key={w} className="contents">
                      {i === 1 && <ArrowRight className="size-4 shrink-0 text-fg-4" />}
                      <label className="flex h-9 min-w-0 flex-1 items-center rounded-[8px] bg-raised px-2.5 shadow-[inset_0_0_0_1px_var(--neutral-6)] focus-within:shadow-[inset_0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.14)]">
                        <input
                          aria-label={w === 'from' ? 'From, day/month/year' : 'To, day/month/year'}
                          value={fields[w]}
                          placeholder="DD/MM/YYYY"
                          inputMode="numeric"
                          onChange={(e) => typed(w, e.target.value)}
                          onKeyDown={(e) => {
                            if (e.key !== 'Enter') return
                            const a = parseDmy(fields.from)
                            const b = parseDmy(fields.to)
                            if (a && b) apply(a, b)
                          }}
                          className="tabular w-full bg-transparent text-md text-fg-1 outline-none placeholder:text-fg-4"
                        />
                      </label>
                    </div>
                  ))}
                </div>

                <div className="mt-3 flex items-center justify-between px-1">
                  <span className="text-md font-medium text-fg-1">{MONTH.format(month)}</span>
                  <div className="flex items-center">
                    <button aria-label="Previous month" onClick={() => go(-1)} className="hit press flex size-8 items-center justify-center rounded-[8px] text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1">
                      <ChevronLeft className="size-4" />
                    </button>
                    <button aria-label="Next month" disabled={new Date(month.getFullYear(), month.getMonth() + 1, 1) > new Date()} onClick={() => go(1)} className="hit press flex size-8 items-center justify-center rounded-[8px] text-fg-2 enabled:hover-fine:bg-hover enabled:hover-fine:text-fg-1 disabled:opacity-30">
                      <ChevronRight className="size-4" />
                    </button>
                  </div>
                </div>

                <div className="mt-1 grid grid-cols-7 px-1 text-center text-sm text-fg-4">
                  {DOW.map((d) => (
                    <span key={d} className="flex h-8 items-center justify-center">
                      {d}
                    </span>
                  ))}
                </div>
                <div className="relative overflow-hidden px-1" onPointerLeave={() => setHoverDay(null)}>
                  <AnimatePresence mode="popLayout" initial={false} custom={dir}>
                    <motion.div
                      key={iso(first)}
                      custom={dir}
                      variants={{ in: (d: number) => ({ opacity: 0, x: 8 * d }), at: { opacity: 1, x: 0 }, out: (d: number) => ({ opacity: 0, x: -8 * d }) }}
                      initial="in"
                      animate="at"
                      exit="out"
                      transition={{ duration: 0.22, ease: EASE }}
                      className="grid grid-cols-7 gap-y-1"
                    >
                      {days.map((d) => {
                        const k = iso(d)
                        const inMonth = d.getMonth() === month.getMonth()
                        const future = k > now
                        const isEnd = k === lo || (hi && k === hi)
                        const inside = hi && k > lo && k < hi
                        const col = (d.getDay() + 6) % 7
                        return (
                          <div key={k} className="relative flex h-9 items-center justify-center">
                            {/* the band behind the range, squared where it runs on, rounded at the week's ends */}
                            {hi && lo !== hi && (inside || isEnd) && (
                              <span
                                aria-hidden
                                className={`absolute inset-y-0.5 bg-[color-mix(in_oklab,var(--accent)_10%,var(--raised))] ${k === lo ? 'left-1/2 right-0' : k === hi ? 'right-1/2 left-0' : 'inset-x-0'} ${inside && col === 0 ? 'rounded-l-[9px]' : ''} ${inside && col === 6 ? 'rounded-r-[9px]' : ''}`}
                              />
                            )}
                            <button
                              type="button"
                              disabled={future}
                              aria-pressed={!!isEnd}
                              aria-label={new Intl.DateTimeFormat('en-GB', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }).format(d)}
                              onClick={() => pick(k)}
                              onPointerEnter={() => setHoverDay(k)}
                              className={`tabular relative flex size-9 items-center justify-center rounded-full text-md transition-[background-color,color,box-shadow] duration-150 ${
                                isEnd
                                  ? 'bg-accent font-medium text-white shadow-[inset_0_0_0_1px_oklch(from_var(--accent)_calc(l-0.08)_c_h),0_1px_2px_oklch(from_var(--accent)_l_c_h/0.4)]'
                                  : inside
                                    ? 'text-accent-text hover-fine:bg-[color-mix(in_oklab,var(--accent)_16%,var(--raised))]'
                                    : future
                                      ? 'text-fg-4 opacity-40'
                                      : inMonth
                                        ? 'text-fg-1 hover-fine:bg-[var(--neutral-3)]'
                                        : 'text-fg-4 hover-fine:bg-[var(--neutral-3)]'
                              } ${k === now && !isEnd ? 'shadow-[inset_0_0_0_1.5px_var(--neutral-7)]' : ''}`}
                            >
                              {d.getDate()}
                            </button>
                          </div>
                        )
                      })}
                    </motion.div>
                  </AnimatePresence>
                </div>
                <p className="mt-2 px-1 text-sm text-fg-4">{to === null ? 'Now pick the last day.' : 'Pick a first day to start a new range.'}</p>
              </div>
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </>
  )
}
