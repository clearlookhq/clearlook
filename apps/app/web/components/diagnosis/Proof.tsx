import { useState } from 'react'
import { motion, useReducedMotion } from 'motion/react'
import { Check, Minus } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { LOOK, PLAIN, BrandMark, Poster } from './Poster'
import { BAND, Dot, EASE, Hundred, SURFACE } from './Verdict'
import { day, SOURCE, type Outcome, type Proof, type Report } from './types'

/* ─────────────────────────────────────────────────────────
 * DID THE FIX WORK?
 *   road      fixed → Google saw it → enough visits → what it did;
 *             one stop is lit, only its words are shown
 *   picture   where it is now, counted:
 *               Google hasn't read it   a dot a day since the fix
 *               not enough visits       100 dots, the visits so far lit
 *               measured                before as a ring, after as a
 *                                       band (a range, never one
 *                                       number), and the pages nobody
 *                                       touched on the line below
 *   fall      56 days of people, a bar a day: the level before, the
 *             level now, and the day it stepped down
 * ───────────────────────────────────────────────────────── */

const STATE: Record<Proof['state'], { word: string; tone: string }> = {
  proving: { word: 'Proving', tone: 'var(--accent)' },
  proven: { word: 'Proven', tone: 'var(--positive)' },
  changed: { word: 'Rose, nothing to compare with', tone: 'var(--positive)' },
  mixed: { word: 'Mixed with a Google update', tone: 'var(--warning)' },
  worse: { word: 'Went the wrong way', tone: 'var(--danger)' },
  no_change: { word: 'No change yet', tone: 'var(--neutral-9)' },
  too_few: { word: 'Too few visits', tone: 'var(--neutral-9)' },
  done: { word: 'Fixed', tone: 'var(--positive)' },
  removed: { word: 'Page removed', tone: 'var(--neutral-9)' },
}

/** the fixes on their way and what they did; the ones with nothing to measure are one line each */
export function Proofs({ proofs }: { proofs: Proof[] }) {
  const [all, setAll] = useState(false)
  const road = proofs.filter((p) => p.state !== 'done' && p.state !== 'removed')
  const plain = proofs.filter((p) => p.state === 'done' || p.state === 'removed')
  if (!proofs.length) return null
  const proven = proofs.filter((p) => p.state === 'proven').length
  return (
    <section aria-label="Your fixes" className={`${BAND} mt-6`}>
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 pt-3 pb-2.5">
        <div className="min-w-0">
          <h2 className="text-md font-medium text-fg-1">Your fixes</h2>
          <p className="mt-0.5 text-sm text-fg-3">{proven ? `${proven} of ${proofs.length} proven to work so far.` : 'We keep watching until we know what each one did.'}</p>
        </div>
        {road.length > 3 && (
          <Button size="sm" onClick={() => setAll(!all)}>
            {all ? 'Show three' : `Show all ${road.length}`}
          </Button>
        )}
      </div>
      <div className="flex flex-col gap-1">
        {(all ? road : road.slice(0, 3)).map((p) => (
          <ProofCard key={p.id + p.fixed_at} p={p} />
        ))}
        {plain.length > 0 && (
          <ul className={`${SURFACE} divide-y divide-[var(--neutral-4)]`}>
            {plain.map((p) => (
              <li key={p.id + p.fixed_at} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1 px-5 py-3 text-md">
                <span className="flex min-w-0 items-center gap-2.5 text-fg-1">
                  <Check className="size-4 shrink-0 text-positive-text" aria-hidden /> {p.title}
                </span>
                <span className="text-sm text-fg-3">
                  {p.state === 'removed' ? 'Page removed' : 'Gone since'} {day(p.fixed_at)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}

function ProofCard({ p }: { p: Proof }) {
  const s = STATE[p.state]
  const o = p.outcome
  return (
    <article aria-label={p.title} className={`${SURFACE} grid overflow-hidden lg:grid-cols-[minmax(0,1fr)_minmax(0,400px)]`}>
      <div className="flex min-w-0 flex-col px-5 pt-5 pb-5 sm:px-6">
        <p className="flex items-center gap-2 text-sm text-fg-2">
          <Dot tone={s.tone} /> {s.word}
        </p>
        <h3 className="mt-2 text-lg leading-6 font-semibold tracking-[-0.01em] text-balance text-fg-1">{p.title}</h3>
        <p className="mt-1 max-w-[460px] text-md text-pretty text-fg-2">{p.text}</p>
        {(o?.worse ?? []).map((w) => (
          <p key={w} className="mt-1 max-w-[460px] text-md text-pretty text-warning-text">
            {w}.
          </p>
        ))}
        {(p.with ?? []).length > 0 && <p className="mt-1 text-sm text-pretty text-fg-3">Measured together with {p.with!.join(', ')}.</p>}
        <Road p={p} />
      </div>
      <Poster {...(o && o.weeks > 0 ? LOOK[p.stage] : PLAIN)} className="m-1 flex min-h-[208px] flex-col justify-center rounded-[6px] px-6 py-5 max-lg:order-first">
        <Picture p={p} />
      </Poster>
    </article>
  )
}

/** the stops, with a line that fills as far as it has got */
function Road({ p }: { p: Proof }) {
  const here = p.steps.reduce((a, s, i) => (s.state === 'done' ? i : a), 0)
  return (
    <ol className="mt-auto grid pt-6" style={{ gridTemplateColumns: `repeat(${p.steps.length}, minmax(0, 1fr))` }}>
      {p.steps.map((s, i) => (
        <li key={s.id} className="relative min-w-0 pr-2">
          {i < p.steps.length - 1 && <span aria-hidden className={`absolute top-[10px] right-0 left-[22px] border-t-[1.5px] ${i < here ? 'border-[var(--fg-1)]' : 'border-dashed border-[var(--neutral-7)]'}`} />}
          <span aria-hidden className={`relative flex size-[21px] items-center justify-center rounded-full ${s.state === 'done' ? 'bg-fg-1 text-panel' : s.state === 'now' ? 'bg-raised shadow-[inset_0_0_0_6px_var(--fg-1),0_0_0_4px_var(--neutral-4)]' : 'bg-raised text-fg-4 shadow-[inset_0_0_0_1.5px_var(--neutral-7)]'}`}>
            {s.state === 'done' && <Check className="size-3" strokeWidth={3} />}
            {s.state === 'skipped' && <Minus className="size-3" strokeWidth={2.5} />}
          </span>
          <span className={`mt-2 block text-[13px] leading-[17px] text-balance ${s.state === 'now' ? 'font-medium text-fg-1' : s.state === 'done' ? 'text-fg-1' : 'text-fg-3'}`}>
            {s.title}
            <span className="sr-only">{{ done: ', done', now: ', happening now', waiting: ', not yet', skipped: ', skipped' }[s.state]}</span>
          </span>
          <span className="block text-[12px] leading-4 text-fg-3 tabular-nums">{s.at ? day(s.at) : s.id === 'visitors' && s.of && s.state === 'now' ? `${s.n ?? 0} of ${s.of}` : s.state === 'skipped' && s.id === 'google' ? 'Not connected' : ''}</span>
        </li>
      ))}
    </ol>
  )
}

const since = (iso: string) => Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 864e5))

function Picture({ p }: { p: Proof }) {
  const o = p.outcome
  if (o && o.weeks > 0) return <Range o={o} />
  const google = p.steps.find((s) => s.id === 'google')
  const visitors = p.steps.find((s) => s.id === 'visitors')
  if (google?.state === 'now') {
    const n = since(p.fixed_at)
    return (
      <div aria-hidden>
        <div className="flex items-center justify-between gap-4">
          <p>
            <span className="text-[40px] leading-[44px] font-semibold tracking-[-0.04em] tabular-nums">{n}</span>
            <span className="ml-2 text-md">{n === 1 ? 'day' : 'days'} since the fix</span>
          </p>
          <BrandMark operator={p.id === 'A7' ? 'OpenAI' : 'Google'} className="size-11 rounded-[12px] bg-raised shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.08)] [&_svg]:!size-5" />
        </div>
        {/* a dot a day, for the month Google may take */}
        <div className="mt-5 grid grid-cols-[repeat(15,minmax(0,1fr))] gap-y-3">
          {Array.from({ length: 30 }, (_, i) => (
            <span key={i} className={`size-[9px] justify-self-center rounded-full ${i < n ? 'bg-[var(--p-mark)]' : 'bg-[var(--p-rest)]'}`} />
          ))}
        </div>
      </div>
    )
  }
  const n = visitors?.n ?? 0
  return (
    <div aria-hidden>
      <p>
        <span className="text-[40px] leading-[44px] font-semibold tracking-[-0.04em] tabular-nums">{n}</span>
        <span className="ml-2 text-md">of {visitors?.of ?? 100} visits</span>
      </p>
      <div className="mt-4">
        <Hundred n={visitors?.of ? (n / visitors.of) * 100 : 0} />
      </div>
    </div>
  )
}

const WHAT: Record<Outcome['metric'], string> = { search: 'visits a week from search', ai: 'visits a week from AI', shared: 'visits a week from shared links', stayed: 'of visitors stay' }

/** before and after on one scale: a ring for what was, a band for what is now */
function Range({ o }: { o: Outcome }) {
  const still = useReducedMotion()
  const show = (x: number) => (o.share ? `${Math.round(x * 100)}%` : Math.round(x).toLocaleString())
  const rest = !o.alone && o.rest_was != null && o.rest_now != null
  // counts on other pages can be far bigger, so each line has its own scale; shares are all out of 100
  const top = o.share ? Math.min(1, Math.max(o.high, o.was, rest ? Math.max(o.rest_was!, o.rest_now!) : 0) * 1.2) : Math.max(o.high, o.was) * 1.12
  const restTop = o.share ? top : Math.max(o.rest_was ?? 0, o.rest_now ?? 0, 1) * 1.35
  const x = (v: number, t = top) => `${Math.min(100, Math.max(0, (v / t) * 100))}%`
  return (
    <figure role="img" aria-label={`Was ${show(o.was)}, now between ${show(o.low)} and ${show(o.high)} ${WHAT[o.metric]}. ${rest ? `Other pages: ${show(o.rest_was!)}, then ${show(o.rest_now!)}.` : ''}`}>
      <p className="text-[36px] leading-[40px] font-semibold tracking-[-0.04em] whitespace-nowrap tabular-nums">
        {show(o.low)} <span className="text-[20px] tracking-normal">to</span> {show(o.high)}
      </p>
      <p className="text-[13px] leading-[18px]">
        {WHAT[o.metric]}
        {o.phones ? ' on phones' : ''}. {SOURCE.real_visitors}
      </p>
      <div className="mt-6 flex flex-col gap-5">
        <div>
          <div className="relative h-4">
            <span className="absolute inset-x-0 top-1/2 border-t-[1.5px] border-[var(--p-rest)]" />
            <motion.span className="absolute inset-y-0 rounded-full bg-[var(--p-mark)]" style={{ left: x(o.low), right: `calc(100% - ${x(o.high)})`, originX: 0 }} initial={still ? false : { scaleX: 0.2, opacity: 0 }} animate={{ scaleX: 1, opacity: 1 }} transition={{ duration: 0.5, ease: EASE, delay: 0.1 }} />
            <span className="absolute top-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[var(--p-paper)] shadow-[inset_0_0_0_2.5px_var(--p-mark)]" style={{ left: x(o.was) }} />
          </div>
          <p className="mt-1.5 flex justify-between text-[12px] leading-4">
            <span>The pages you fixed</span>
            <span className="tabular-nums">was {show(o.was)}</span>
          </p>
        </div>
        {rest && (
          <div>
            <div className="relative h-4">
              <span className="absolute inset-x-0 top-1/2 border-t-[1.5px] border-[var(--p-rest)]" />
              <span className="absolute top-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[var(--p-paper)] shadow-[inset_0_0_0_2.5px_var(--p-rest)]" style={{ left: x(o.rest_was!, restTop) }} />
              <span className="absolute top-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[var(--p-ink)] opacity-55" style={{ left: x(o.rest_now!, restTop) }} />
            </div>
            <p className="mt-1.5 flex justify-between text-[12px] leading-4">
              <span>Pages you didn&apos;t touch</span>
              <span className="tabular-nums">
                {show(o.rest_was!)}, now {show(o.rest_now!)}
              </span>
            </p>
          </div>
        )}
      </div>
    </figure>
  )
}

/** eight weeks, a bar a day: the usual before, the usual now, and the day between them */
export function FallPicture({ fall, traffic }: { fall: NonNullable<Report['fall']>; traffic: NonNullable<Report['traffic']> }) {
  const still = useReducedMotion()
  const days = traffic.days.slice(-56)
  const at = days.findIndex((d) => d.d >= fall.since)
  const cut = at < 0 ? 0 : at
  const W = 328
  const H = 132
  const step = W / days.length
  // one wild day mustn't flatten the rest
  const sorted = days.map((d) => d.n).sort((a, b) => a - b)
  const top = Math.max(1, sorted[Math.floor(sorted.length * 0.97)] ?? 1, (fall.was / 7) * 1.25)
  const y = (n: number) => H - Math.max(2, (Math.min(n, top) / top) * H)
  const level = (w: number) => y(w / 7)
  const same = fall.source === traffic.source
  return (
    <div className="w-[328px]">
      <div className="flex items-end justify-between">
        <span>
          <span className="block text-[26px] leading-[30px] font-semibold tracking-[-0.03em] tabular-nums">{fall.was.toLocaleString()}</span>
          <span className="block text-[12px] leading-4">a week before</span>
        </span>
        <span className="text-right">
          <span className="block text-[26px] leading-[30px] font-semibold tracking-[-0.03em] tabular-nums">{fall.now.toLocaleString()}</span>
          <span className="block text-[12px] leading-4">a week now</span>
        </span>
      </div>
      <svg viewBox={`0 0 ${W} ${H + 18}`} className="mt-3 w-full overflow-visible">
        {days.map((d, i) => (
          <motion.rect key={d.d} x={i * step + 0.75} width={step - 1.5} rx="1.5" y={y(d.n)} height={H - y(d.n)} fill={i < cut ? 'var(--p-rest)' : 'var(--p-mark)'} initial={still ? false : { opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.3, delay: i * 0.006 }} />
        ))}
        {same && cut > 0 && <path d={`M0 ${level(fall.was)}H${cut * step}V${level(fall.now)}H${W}`} fill="none" stroke="var(--p-ink)" strokeWidth="1.5" strokeDasharray="3 3" />}
        {at >= 0 && (
          <text x={Math.min(W - 44, Math.max(0, cut * step))} y={H + 15} fontSize="11.5" fill="var(--p-ink)">
            {day(fall.since + 'T12:00:00Z')}
          </text>
        )}
      </svg>
    </div>
  )
}
