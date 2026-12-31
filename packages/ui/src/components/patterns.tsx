import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { ArrowUp, Calendar, Check, ChevronLeft, ChevronRight, ChevronsUpDown, File, Home, List, Lock, LockOpen, Paperclip, Plus, X } from 'lucide-react'
import { cn } from './cn'
import { Button } from './primitives'
import { CopyMark, useCopy } from './product'

/* ─────────────────────────────────────────────────────────
 * PATTERNS
 * Built from the second reference set: metric strips on dotted
 * rules, week calendar and agenda, the credit dialog, plan
 * cards, the composer, and docs pieces. All on our tokens.
 * ───────────────────────────────────────────────────────── */

/* ── Stage ring: dotted arc that fills with progress ────── */

export function StageRing({ value, size = 18, tone = 'var(--accent)' }: { value: number; size?: number; tone?: string }) {
  const r = 7
  const C = 2 * Math.PI * r
  const done = Math.max(0.08, Math.min(1, value))
  return (
    <svg viewBox="0 0 18 18" width={size} height={size} aria-label={`${Math.round(value * 100)}% through`} role="img" className="shrink-0 -rotate-90">
      {/* the remaining part is dotted */}
      <circle cx="9" cy="9" r={r} fill="none" stroke={tone} strokeOpacity="0.55" strokeWidth="1.6" strokeLinecap="round" strokeDasharray="0.1 3.2" />
      <circle cx="9" cy="9" r={r} fill="none" stroke={tone} strokeWidth="2" strokeLinecap="round" strokeDasharray={`${C * done} ${C}`} />
    </svg>
  )
}

/* ── Icon toggle ──────────────────────────────────────────
 * A grey track; the chosen option is a white pill with its icon
 * and label, the others are icons only. Switching slides the pill
 * across and the label grows into the new one.
 * ───────────────────────────────────────────────────────── */

/* pill slide, label grow and label shrink share one soft curve, so width never wobbles mid-slide */
const TOGGLE_MOTION = { duration: 0.5, ease: [0.25, 1, 0.5, 1] } as const

/**
 * The segmented tab, everywhere: a grey track, text labels, the chosen one on a white raised pill
 * that slides between them. An optional count sits in a small grey badge after a label.
 * (Icons were dropped from tabs: the words are the label. `icon` is accepted and ignored.)
 */
export function IconToggle<T extends string>({
  value,
  onChange,
  items,
}: {
  value: T
  onChange: (v: T) => void
  items: { id: T; label: string; icon?: ReactNode; count?: number }[]
}) {
  const group = useId()
  return (
    <div role="radiogroup" className="inline-flex h-9 items-center gap-0.5 rounded-[11px] bg-pressed p-1">
      {items.map((it) => {
        const on = value === it.id
        return (
          <button
            key={it.id}
            role="radio"
            aria-checked={on}
            onClick={() => onChange(it.id)}
            className={cn('press relative flex h-7 items-center gap-1.5 rounded-[7px] px-3 text-base whitespace-nowrap transition-colors duration-150', on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1')}
          >
            {on && (
              <motion.span
                layoutId={`${group}-pill`}
                className="absolute inset-0 rounded-[7px] bg-raised shadow-[0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.12),0_1px_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]"
                transition={TOGGLE_MOTION}
              />
            )}
            <span className="relative">{it.label}</span>
            {it.count !== undefined && (
              <span className="tabular relative flex h-5 min-w-5 items-center justify-center rounded-[5px] bg-[var(--neutral-4)] px-1 text-xs font-medium text-fg-2">{it.count.toLocaleString()}</span>
            )}
          </button>
        )
      })}
    </div>
  )
}

/* ── Date stepper ("‹ 1 to 7 Jun ›") ────────────────────── */

export function DateStepper({ label, onPrev, onNext }: { label: string; onPrev: () => void; onNext: () => void }) {
  return (
    <div className="btn-paper inline-flex h-8 items-center rounded-[6px] px-1">
      <button aria-label="Previous" onClick={onPrev} className="hit press flex size-6 items-center justify-center rounded-[6px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
        <ChevronLeft className="size-4" />
      </button>
      <span className="tabular min-w-[84px] px-1 text-center text-base text-fg-1">{label}</span>
      <button aria-label="Next" onClick={onNext} className="hit press flex size-6 items-center justify-center rounded-[6px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
        <ChevronRight className="size-4" />
      </button>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * METRIC STRIP
 * Big ink numbers on faint dotted rules. A flag in meaning
 * colour ("3 overdue") sits beside the label; a sparkline
 * answers "and lately?" with a hover card for each point.
 * ───────────────────────────────────────────────────────── */

export type Metric = {
  label: string
  value: number
  flag?: { text: string; tone: 'forecast' | 'danger' | 'positive' }
  series: { label: string; value: number }[]
}

export function MetricStrip({ items }: { items: Metric[] }) {
  return (
    <div className="dotted-rules grid gap-x-10 gap-y-8 py-2 sm:grid-cols-2">
      {items.map((m) => (
        <MetricCell key={m.label} m={m} />
      ))}
    </div>
  )
}

function MetricCell({ m }: { m: Metric }) {
  const tone = { forecast: 'text-forecast-text', danger: 'text-danger-text', positive: 'text-positive-text' }
  return (
    <div className="grid grid-cols-[1fr_auto] items-end gap-x-6">
      <div className="text-lg font-medium text-fg-1">{m.label}</div>
      {m.flag ? <div className={cn('text-lg', tone[m.flag.tone])}>{m.flag.text}</div> : <span />}
      <motion.div
        key={m.value}
        initial={{ opacity: 0, y: 6 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ type: 'spring', duration: 0.35, bounce: 0 }}
        className="tabular mt-2 text-[56px] leading-[60px] font-medium tracking-[-0.03em] text-fg-1"
      >
        {m.value}
      </motion.div>
      <MiniSpark series={m.series} />
    </div>
  )
}

function MiniSpark({ series }: { series: { label: string; value: number }[] }) {
  const id = useId()
  const [hover, setHover] = useState<number | null>(null)
  const W = 72
  const H = 32
  const max = Math.max(...series.map((s) => s.value), 1)
  const pts = series.map((s, i) => [(i / (series.length - 1)) * W, H - 2 - (s.value / max) * (H - 6)] as const)
  const d = pts.map(([x, y], i) => `${i ? 'L' : 'M'}${x},${y}`).join(' ')
  const at = hover ?? series.length - 1
  return (
    <div
      className="relative mb-2"
      onPointerMove={(e) => {
        const r = e.currentTarget.getBoundingClientRect()
        setHover(Math.round(((e.clientX - r.left) / r.width) * (series.length - 1)))
      }}
      onPointerLeave={() => setHover(null)}
    >
      <svg width={W} height={H} viewBox={`0 0 ${W} ${H}`} className="overflow-visible" aria-label={`Trend, last ${series[series.length - 1].value}`}>
        <defs>
          <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--accent)" stopOpacity="0.22" />
            <stop offset="1" stopColor="var(--accent)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path d={`${d} L${W},${H} L0,${H} Z`} fill={`url(#${id})`} />
        <path d={d} fill="none" stroke="var(--accent)" strokeWidth="1.5" strokeLinejoin="round" />
        {hover !== null && <line x1={pts[at][0]} x2={pts[at][0]} y1={pts[at][1]} y2={H} stroke="var(--accent)" strokeDasharray="1 2" />}
        <circle cx={pts[at][0]} cy={pts[at][1]} r="2.5" fill="var(--accent)" />
      </svg>
      <AnimatePresence>
        {hover !== null && (
          <motion.div
            initial={{ opacity: 0, y: 4, scale: 0.97 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, transition: { duration: 0.08 } }}
            transition={{ type: 'spring', duration: 0.22, bounce: 0 }}
            className="tabular pointer-events-none absolute bottom-full left-1/2 mb-1 flex -translate-x-1/2 gap-3 rounded-[6px] bg-raised px-2.5 py-1 text-base whitespace-nowrap text-fg-1 shadow-md"
          >
            <span>{series[at].label}</span>
            <span>{series[at].value}</span>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * SCHEDULE: week calendar + agenda table
 * Grey rounded header row; today's date in an ink circle.
 * Events are hatched tints with a 3px bar in the event colour.
 * The now line is accent with a time chip on its left end.
 * ───────────────────────────────────────────────────────── */

export type Meeting = {
  day: number // 0 = Mon
  start: number // hours, 9.5 = 09:30
  end: number
  title: string
  people: number
  attendees: string
  related: { name: string; amount: string; stage: number }
  past?: boolean
}

const fmt = (h: number) => `${String(Math.floor(h)).padStart(2, '0')}:${String(Math.round((h % 1) * 60)).padStart(2, '0')}`
const ampm = (h: number) => `${((h + 11) % 12) + 1} ${h < 12 ? 'AM' : 'PM'}`

export function ScheduleCard({
  title,
  meetings,
  days,
  today,
  now,
}: {
  title: string
  meetings: Meeting[]
  days: { name: string; date: string }[]
  today: number
  now: number
}) {
  const [view, setView] = useState<'list' | 'week'>('week')
  return (
    <section className="rounded-3xl bg-surface p-5 shadow-xs sm:p-6">
      <header className="mb-5 flex items-center gap-2.5">
        <h3 className="text-lg font-medium text-fg-1">{title}</h3>
        <span className="tabular flex size-5 items-center justify-center rounded-full bg-raised text-xs text-fg-3 shadow-xs">{meetings.length}</span>
        <span className="flex-1" />
        <IconToggle
          value={view}
          onChange={setView}
          items={[
            { id: 'list', label: 'List', icon: <List /> },
            { id: 'week', label: 'Week', icon: <Calendar /> },
          ]}
        />
      </header>
      <AnimatePresence mode="wait" initial={false}>
        <motion.div
          key={view}
          initial={{ opacity: 0, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          exit={{ opacity: 0, transition: { duration: 0.08 } }}
          transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
        >
          {view === 'week' ? <Week meetings={meetings} days={days} today={today} now={now} /> : <Agenda meetings={meetings} days={days} today={today} now={now} />}
        </motion.div>
      </AnimatePresence>
    </section>
  )
}

function DayChip({ d, on }: { d: { name: string; date: string }; on: boolean }) {
  return (
    <span className={cn('inline-flex items-center gap-2 text-md', on ? 'text-fg-1' : 'text-fg-3')}>
      {d.name}
      <span className={cn('tabular flex h-6 min-w-6 items-center justify-center rounded-full px-1 text-sm', on && 'bg-fg-1 text-panel')}>{d.date}</span>
    </span>
  )
}

function NowChip({ now }: { now: number }) {
  return <span className="tabular rounded-[5px] bg-accent px-1.5 text-xs leading-[18px] font-medium text-fg-on-solid shadow-solid">{fmt(now)}</span>
}

function Week({ meetings, days, today, now }: { meetings: Meeting[]; days: { name: string; date: string }[]; today: number; now: number }) {
  const from = 9
  const to = 15
  const rowH = 48
  const y = (h: number) => (h - from) * rowH
  return (
    <div className="overflow-x-auto">
      <div className="min-w-[640px]">
        <div className="grid grid-cols-[repeat(4,1fr)_64px] rounded-xl bg-pressed py-2.5">
          {days.map((d, i) => (
            <div key={d.date} className={cn('flex justify-center', i > 0 && 'border-l border-line')}>
              <DayChip d={d} on={i === today} />
            </div>
          ))}
          <div className="flex items-center justify-end pr-1 text-xs text-fg-4">GMT+1</div>
        </div>
        <div className="relative grid grid-cols-[repeat(4,1fr)_64px]" style={{ height: (to - from) * rowH }}>
          {days.map((_, i) => (
            <div key={i} className={cn('relative', i > 0 && 'border-l border-line')}>
              {Array.from({ length: to - from }, (_, h) => (
                <div key={h} className="absolute inset-x-0 border-t border-line" style={{ top: (h + 1) * rowH }} />
              ))}
              {meetings
                .filter((m) => m.day === i)
                .map((m) => (
                  <EventBlock key={m.title + m.start} m={m} top={y(m.start)} height={Math.max(26, (m.end - m.start) * rowH - 4)} />
                ))}
              {i === today && (
                <div className="absolute inset-x-0 z-10 flex items-center" style={{ top: y(now) - 9 }}>
                  <NowChip now={now} />
                  <span className="h-[1.5px] flex-1 bg-accent" />
                </div>
              )}
            </div>
          ))}
          <div className="relative">
            {Array.from({ length: to - from }, (_, h) => (
              <span key={h} className="tabular absolute right-0 -translate-y-1/2 text-xs text-fg-4" style={{ top: (h + 1) * rowH }}>
                {ampm(from + h + 1)}
              </span>
            ))}
          </div>
        </div>
      </div>
    </div>
  )
}

function EventBlock({ m, top, height }: { m: Meeting; top: number; height: number }) {
  return (
    <button
      className={cn(
        'press absolute inset-x-1 flex items-start gap-2 overflow-hidden rounded-[6px] px-2 py-1 text-left text-md',
        m.past
          ? 'bg-[oklch(from_var(--fg-1)_l_c_h/0.06)] text-fg-3'
          : 'bg-[oklch(from_var(--commit)_l_c_h/0.1)] text-fg-1 hover-fine:bg-[oklch(from_var(--commit)_l_c_h/0.15)]',
      )}
      style={{ top: top + 2, height }}
    >
      <span className="absolute inset-0 bg-[repeating-linear-gradient(-45deg,oklch(1_0_0/0.45)_0_6px,transparent_6px_14px)] opacity-60 dark:opacity-10" />
      <span className={cn('relative mt-[3px] h-4 w-[3px] shrink-0 rounded-full', m.past ? 'bg-fg-4' : 'bg-commit')} />
      <span className="relative truncate">{m.title}</span>
      <span className="tabular relative text-fg-4">{m.people}</span>
    </button>
  )
}

function Agenda({ meetings, days, today, now }: { meetings: Meeting[]; days: { name: string; date: string }[]; today: number; now: number }) {
  const byDay = days.map((d, i) => ({ d, i, ms: meetings.filter((m) => m.day === i).sort((a, b) => a.start - b.start) })).filter((g) => g.ms.length)
  return (
    <div className="overflow-x-auto">
      <div className="min-w-[640px]">
        {byDay.map((g, gi) => (
          <div key={g.d.date}>
            <div className={cn('grid grid-cols-[150px_1.2fr_1.2fr_1fr] items-center rounded-xl bg-pressed px-4 text-md', gi === 0 ? 'h-12' : 'mt-2 h-11')}>
              <DayChip d={g.d} on={g.i === today} />
              {gi === 0 && (
                <>
                  <span className="text-fg-3">Title</span>
                  <span className="text-fg-3">Attendees</span>
                  <span className="text-fg-3">Related to</span>
                </>
              )}
            </div>
            {g.ms.map((m, mi) => {
              const showNow = g.i === today && m.start > now && (mi === 0 || g.ms[mi - 1].start <= now)
              return (
                <div key={m.title + m.start}>
                  {showNow && (
                    <div className="relative flex items-center py-1">
                      <NowChip now={now} />
                      <span className="h-[1.5px] flex-1 bg-accent" />
                    </div>
                  )}
                  <div className={cn('grid h-14 grid-cols-[150px_1.2fr_1.2fr_1fr] items-center px-4 text-md', m.past ? 'text-fg-4' : 'text-fg-1')}>
                    <span className={cn('tabular', m.past ? 'text-fg-4' : 'text-fg-3')}>
                      {fmt(m.start)} to {fmt(m.end)}
                    </span>
                    <span className="flex items-center gap-2 truncate">
                      <span className={cn('h-4 w-[3px] rounded-full', m.past ? 'bg-fg-4' : 'bg-commit')} />
                      {m.title}
                    </span>
                    <span className={cn('truncate', m.past ? 'text-fg-4' : 'text-fg-3')}>{m.attendees}</span>
                    <span className="flex items-center gap-2.5">
                      <StageRing value={m.related.stage} tone={m.past ? 'var(--fg-4)' : 'var(--accent)'} />
                      <span className="truncate">{m.related.name}</span>
                      <span className="tabular text-fg-4">{m.related.amount}</span>
                    </span>
                  </div>
                </div>
              )
            })}
          </div>
        ))}
      </div>
    </div>
  )
}

/* ── Pill tabs ("Current plan" / "Invoices") ────────────── */

export function PillTabs<T extends string>({ items, value, onChange }: { items: { id: T; label: string }[]; value: T; onChange: (v: T) => void }) {
  return (
    <div role="tablist" className="flex flex-wrap gap-2">
      {items.map((t) => (
        <button
          key={t.id}
          role="tab"
          aria-selected={value === t.id}
          onClick={() => onChange(t.id)}
          className={cn(
            'press h-8 rounded-full px-3.5 text-base transition-colors duration-[var(--dur-1)]',
            value === t.id ? 'bg-pressed font-medium text-fg-1 shadow-[inset_0_0_0_1px_var(--line)]' : 'text-fg-2 shadow-[inset_0_0_0_1px_var(--line-strong)] hover-fine:bg-hover',
          )}
        >
          {t.label}
        </button>
      ))}
    </div>
  )
}

/* ── Breadcrumbs ────────────────────────────────────────── */

export function Breadcrumbs({ items, home }: { items: string[]; home?: boolean }) {
  return (
    <nav aria-label="Breadcrumb" className="flex items-center gap-2 text-md text-fg-3">
      {home && (
        <>
          <Home className="size-[18px] stroke-[1.5]" aria-label="Home" />
          <ChevronRight className="size-3.5 text-fg-4" />
        </>
      )}
      {items.map((it, i) => (
        <span key={it} className="flex items-center gap-2">
          {i > 0 && <ChevronRight className="size-3.5 text-fg-4" />}
          <span className={i === items.length - 1 ? 'text-fg-2' : 'hover-fine:text-fg-1'} aria-current={i === items.length - 1 ? 'page' : undefined}>
            {it}
          </span>
        </span>
      ))}
    </nav>
  )
}

/* ── Plans ──────────────────────────────────────────────── */

export function CurrentPlan({ name, price, note, onCancel }: { name: string; price: string; note: string; onCancel?: () => void }) {
  return (
    <section className="overflow-hidden rounded-xl bg-raised shadow-sm">
      <div className="p-5">
        <div className="text-md text-fg-1">{name}</div>
        <div className="mt-1 flex items-baseline gap-1">
          <span className="tabular text-2xl font-medium text-fg-1">{price}</span>
          <span className="text-md text-fg-3">/mo, billed monthly</span>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-3 bg-surface px-5 py-3.5 shadow-[inset_0_1px_0_var(--line)]">
        <span className="flex-1 text-md text-fg-2">{note}</span>
        <Button variant="danger" size="sm" pill onClick={onCancel}>
          Cancel plan
        </Button>
        <Button size="sm" pill>
          Manage
        </Button>
      </div>
    </section>
  )
}

export function PlanCard({
  name,
  blurb,
  price,
  features,
  inherits,
  current,
  featured,
}: {
  name: string
  blurb: string
  price: string
  features: string[]
  inherits: string
  current?: boolean
  featured?: boolean
}) {
  return (
    <section
      className={cn(
        'relative flex flex-col overflow-hidden rounded-2xl p-6',
        featured ? 'bg-raised shadow-sm' : 'bg-surface shadow-xs',
      )}
    >
      {featured && (
        <span
          aria-hidden
          className="pointer-events-none absolute inset-x-0 top-0 h-40 opacity-70 dark:opacity-25"
          style={{ background: 'radial-gradient(120% 90% at 20% 0%, oklch(from var(--commit) 0.93 0.04 h / 0.9), transparent 60%), radial-gradient(90% 80% at 85% 0%, oklch(from var(--forecast) 0.95 0.04 h / 0.8), transparent 60%)' }}
        />
      )}
      <div className="relative">
        <div className="text-md font-medium text-fg-1">{name}</div>
        <div className="text-md text-fg-3">{blurb}</div>
        <div className="mt-5 flex items-baseline gap-1.5">
          <span className="tabular text-4xl font-medium text-fg-1">{price}</span>
          <span className="text-md text-fg-3">/mo, billed monthly</span>
        </div>
        <Button variant={current ? 'secondary' : 'primary'} pill size="lg" className="mt-5 w-full" disabled={current}>
          {current ? 'Current plan' : `Upgrade to ${name}`}
        </Button>
        <div className="mt-6 text-md text-fg-1">{inherits}</div>
        <ul className="mt-3 flex flex-col gap-2.5">
          {features.map((f) => (
            <li key={f} className="flex items-center gap-2.5 text-md text-fg-1">
              <span className="flex size-[18px] items-center justify-center rounded-full bg-pressed text-fg-3">
                <Check className="size-3" strokeWidth={2.25} />
              </span>
              {f}
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}

/* ─────────────────────────────────────────────────────────
 * DIALOG (credit reference)
 * Paper card, radius 24, header + description + close,
 * hairline dividers, and one strong pill action. Enters with
 * scale 0.97 and a short blur; Escape and the backdrop close.
 * ───────────────────────────────────────────────────────── */

export function Dialog({
  open,
  onClose,
  title,
  description,
  children,
  footer,
}: {
  open: boolean
  onClose: () => void
  title: string
  description?: string
  children: ReactNode
  footer?: ReactNode
}) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const prev = document.activeElement as HTMLElement | null
    const t = setTimeout(() => ref.current?.querySelector<HTMLElement>('input,button:not([data-close])')?.focus(), 30)
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => {
      clearTimeout(t)
      window.removeEventListener('keydown', onKey)
      prev?.focus?.()
    }
  }, [open, onClose])
  return (
    <AnimatePresence>
      {open && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
          <motion.div
            className="absolute inset-0 bg-[oklch(from_var(--canvas)_l_c_h/0.5)] backdrop-blur-[6px]"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0, transition: { duration: 0.14 } }}
            onClick={onClose}
          />
          <motion.div
            ref={ref}
            role="dialog"
            aria-modal="true"
            aria-label={title}
            initial={{ opacity: 0, scale: 0.97, y: 8, filter: 'blur(4px)' }}
            animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)' }}
            exit={{ opacity: 0, scale: 0.98, y: 4, transition: { duration: 0.14, ease: [0.4, 0, 1, 1] } }}
            transition={{ type: 'spring', duration: 0.36, bounce: 0 }}
            className="relative w-full max-w-[520px] rounded-3xl bg-panel shadow-lg"
          >
            <header className="flex items-start gap-4 px-7 pt-7 pb-6">
              <div className="flex-1">
                <h2 className="text-xl font-medium text-fg-1">{title}</h2>
                {description && <p className="mt-1 text-md text-fg-3">{description}</p>}
              </div>
              <button data-close aria-label="Close" onClick={onClose} className="hit press -mt-0.5 -mr-1 flex size-8 items-center justify-center rounded-full text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                <X className="size-[18px]" strokeWidth={1.5} />
              </button>
            </header>
            <div className="mx-7 border-t border-line" />
            <div className="px-7 py-6">{children}</div>
            {footer && (
              <>
                <div className="mx-7 border-t border-line" />
                <footer className="flex flex-wrap items-center gap-4 px-7 pt-5 pb-6">{footer}</footer>
              </>
            )}
          </motion.div>
        </div>
      )}
    </AnimatePresence>
  )
}

export function AmountField({ value, onChange }: { value: number; onChange: (n: number) => void }) {
  return (
    <label className="flex h-11 min-w-0 flex-1 items-center gap-1.5 rounded-full bg-raised px-4 text-lg text-fg-1 shadow-control hover-fine:not-focus-within:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] focus-within:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.18)]">
      <span className="text-fg-3">$</span>
      <input
        inputMode="numeric"
        aria-label="Amount in dollars"
        value={value.toLocaleString()}
        onChange={(e) => onChange(Number(e.target.value.replace(/\D/g, '')) || 0)}
        className="tabular min-w-0 flex-1 bg-transparent outline-none [@media(pointer:coarse)]:text-[16px]"
      />
    </label>
  )
}

export function DashedChip({ children, onClick }: { children: ReactNode; onClick?: () => void }) {
  return (
    <button onClick={onClick} className="chip-dashed press tabular h-11 shrink-0 rounded-full px-4 text-lg text-fg-2 transition-colors hover-fine:border-solid hover-fine:bg-surface hover-fine:text-fg-1">
      {children}
    </button>
  )
}

/* ─────────────────────────────────────────────────────────
 * COMPOSER
 * White card, optional context strip on top ("Monograph DEAL-142"),
 * attachments, the text area, and a toolbar with a round accent
 * send button. "glow" adds a faint spectrum along the bottom.
 * ───────────────────────────────────────────────────────── */

export function Composer({
  context,
  attachments = [],
  placeholder = 'Ask about customers, deals, people...',
  glow,
  onSend,
}: {
  context?: { icon: ReactNode; name: string; id: string }
  attachments?: { name: string; kind: string }[]
  placeholder?: string
  glow?: boolean
  onSend?: (text: string) => void
}) {
  const [text, setText] = useState('')
  const [locked, setLocked] = useState(false)
  const [files, setFiles] = useState(attachments)
  const send = () => {
    if (!text.trim()) return
    onSend?.(text)
    setText('')
  }
  return (
    <div className="relative overflow-hidden rounded-2xl bg-surface shadow-sm">
      {context && (
        <div className="flex h-10 items-center gap-2 px-4 text-md">
          <span className="flex [&_svg]:size-4">{context.icon}</span>
          <span className="font-medium text-fg-1">{context.name}</span>
          <span className="text-fg-3">{context.id}</span>
        </div>
      )}
      <div className={cn('relative bg-raised', context && 'rounded-t-2xl shadow-[0_-1px_0_var(--line)]')}>
        {glow && (
          <span
            aria-hidden
            className="pointer-events-none absolute inset-x-0 bottom-0 h-16 opacity-60 dark:opacity-25"
            style={{ background: 'linear-gradient(90deg, oklch(0.95 0.06 120 / 0.0), oklch(0.95 0.05 130 / 0.7) 20%, oklch(0.94 0.04 230 / 0.8) 55%, oklch(0.94 0.05 300 / 0.7) 85%, transparent)', maskImage: 'linear-gradient(transparent, black)' }}
          />
        )}
        <AnimatePresence initial={false}>
          {files.length > 0 && (
            <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} className="overflow-hidden">
              <div className="flex gap-2 px-4 pt-4">
                {files.map((f) => (
                  <div key={f.name} className="group relative flex h-16 items-center gap-3 rounded-xl bg-raised pr-4 pl-2 shadow-sm">
                    <span className="flex size-12 items-center justify-center rounded-lg bg-surface text-fg-4">
                      <File className="size-5" strokeWidth={1.5} />
                    </span>
                    <span className="flex flex-col">
                      <span className="max-w-[140px] truncate text-md text-fg-1">{f.name}</span>
                      <span className="text-sm text-fg-3">{f.kind}</span>
                    </span>
                    <button
                      aria-label={`Remove ${f.name}`}
                      onClick={() => setFiles((fs) => fs.filter((x) => x !== f))}
                      className="absolute -top-1.5 -right-1.5 flex size-5 items-center justify-center rounded-full bg-fg-1 text-panel opacity-0 shadow-sm transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
                    >
                      <X className="size-3" strokeWidth={2.5} />
                    </button>
                  </div>
                ))}
              </div>
            </motion.div>
          )}
        </AnimatePresence>
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.metaKey || e.ctrlKey || !e.shiftKey)) {
              e.preventDefault()
              send()
            }
          }}
          rows={2}
          aria-label="Message"
          placeholder={placeholder}
          className="relative block w-full resize-none bg-transparent px-4 pt-4 text-md text-fg-1 outline-none placeholder:text-fg-4 [@media(pointer:coarse)]:text-[16px]"
        />
        <div className="relative flex items-center gap-1 px-2.5 pt-1 pb-2.5">
          <button aria-label="Add" className="hit press flex size-8 items-center justify-center rounded-full text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            <Plus className="size-[18px]" strokeWidth={1.5} />
          </button>
          <button
            aria-label={locked ? 'Private, only you can see this' : 'Shared with the workspace'}
            aria-pressed={locked}
            title={locked ? 'Private' : 'Shared'}
            onClick={() => setLocked((l) => !l)}
            className={cn('hit press flex size-8 items-center justify-center rounded-full hover-fine:bg-hover', locked ? 'bg-pressed text-fg-1' : 'text-fg-3')}
          >
            {locked ? <Lock className="size-4" strokeWidth={1.75} /> : <LockOpen className="size-4" strokeWidth={1.5} />}
          </button>
          <span className="flex-1" />
          <button aria-label="Attach" className="hit press flex size-8 items-center justify-center rounded-full text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            <Paperclip className="size-4" strokeWidth={1.5} />
          </button>
          <button
            aria-label="Send"
            onClick={send}
            disabled={!text.trim()}
            className="btn-solid btn-accent press flex size-8 items-center justify-center rounded-full disabled:opacity-60"
          >
            <ArrowUp className="size-4" strokeWidth={2.25} />
          </button>
        </div>
      </div>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * DOCS pieces
 * ───────────────────────────────────────────────────────── */

/** wrap: prose to paste (a privacy notice) wraps in the body font instead of scrolling */
export function CodeBlock({ code, wrap = false }: { code: string; wrap?: boolean }) {
  const { done, copy } = useCopy()
  return (
    <div className="group relative rounded-xl bg-raised shadow-xs">
      <pre className={wrap ? 'px-5 py-4 pr-12 font-sans text-md leading-6 whitespace-pre-wrap text-pretty text-fg-1' : 'overflow-x-auto px-5 py-4 font-mono text-sm leading-6 text-link'}>
        <code>{code}</code>
      </pre>
      <button
        type="button"
        aria-label={done ? 'Copied' : 'Copy code'}
        onClick={() => void copy(code)}
        className={cn(
          'press absolute top-2.5 right-2.5 flex size-7 items-center justify-center rounded-[7px] bg-surface text-fg-3 shadow-xs transition-opacity focus-visible:opacity-100',
          !done && 'hover-fine:opacity-0 hover-fine:group-hover:opacity-100',
        )}
      >
        <CopyMark done={done} className="size-3.5" />
      </button>
      <span className="sr-only" aria-live="polite">{done ? 'Copied' : ''}</span>
    </div>
  )
}

export function Code({ children }: { children: ReactNode }) {
  return <code className="rounded-[5px] bg-raised px-1.5 py-0.5 font-mono text-[0.86em] text-fg-1 shadow-xs">{children}</code>
}

export function Toc({ items, active, onPick }: { items: string[]; active: string; onPick: (s: string) => void }) {
  return (
    <nav aria-label="On this page" className="flex flex-col gap-1">
      <div className="pb-1 text-base font-medium text-fg-1">On this page</div>
      {items.map((i) => (
        <button key={i} onClick={() => onPick(i)} className={cn('py-1 text-left text-base transition-colors', i === active ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-2')}>
          {i}
        </button>
      ))}
    </nav>
  )
}

export function StackPicker({ rows }: { rows: { key: string; value: ReactNode }[] }) {
  return (
    <div className="rounded-xl bg-surface p-1 shadow-xs">
      <div className="px-3 pt-1.5 pb-2 text-base text-fg-3">Your stack</div>
      <div className="rounded-[6px] bg-raised shadow-xs">
        {rows.map((r, i) => (
          <button key={r.key} className={cn('flex h-11 w-full items-center gap-2 px-3 text-base hover-fine:bg-hover', i > 0 && 'border-t border-line', i === 0 && 'rounded-t-[6px]', i === rows.length - 1 && 'rounded-b-[6px]')}>
            <span className="flex-1 text-left text-fg-3 uppercase">{r.key}</span>
            <span className="flex items-center gap-1.5 text-fg-1">{r.value}</span>
            <ChevronsUpDown className="size-3.5 text-fg-4" />
          </button>
        ))}
      </div>
    </div>
  )
}
