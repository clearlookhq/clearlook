import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { BadgeCheck, Bot, Check, ChevronRight, DoorOpen, Gauge, Minus, MousePointerClick, Paintbrush, Radar, Search, Sparkles, type LucideIcon } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { CopyButton } from '@platform/ui/components/product'
import { Block } from '../Block'
import { LOOK, Poster } from './Poster'
import { BAND, Dot, EASE, SURFACE } from './Verdict'
import { host, type Area, type Goal, type Issue, type Report } from './types'

/* ─────────────────────────────────────────────────────────
 * THE WHOLE SITE, PART BY PART
 * Shared by the public check and the owner's Diagnosis
 *   areas      nine parts, each a word: good, needs work, broken,
 *              not measured. Never a number or a total. Pressing one
 *              shows what is in it
 *   wonder     what people still want to know, and what is answered
 *   small      small things, one line each, out of the way
 *   read       every page as we read it. A quote anywhere in the
 *              report opens here, at its line
 * ───────────────────────────────────────────────────────── */

const AREA: Record<Area['id'], { name: string; icon: LucideIcon; fine: string; blank: string }> = {
  reach: { name: 'Opens', icon: DoorOpen, fine: 'Your pages open for people and for bots.', blank: 'We could not open enough pages to say.' },
  first: { name: 'First words', icon: Sparkles, fine: 'We saw nothing in the way in the first words.', blank: 'There were too few words to read.' },
  finish: { name: 'Finish', icon: Paintbrush, fine: 'Nothing we saw looks unfinished.', blank: 'There was too little on the page to judge.' },
  act: { name: 'Next step', icon: MousePointerClick, fine: 'People can take the next step.', blank: 'There was too little on the page to judge.' },
  proof: { name: 'Trust', icon: BadgeCheck, fine: 'We saw nothing that would cost you trust.', blank: 'There was too little on the page to judge.' },
  find: { name: 'On Google', icon: Search, fine: 'Your pages tell search engines what they are.', blank: 'We could not read enough pages to say.' },
  speed: { name: 'Speed', icon: Gauge, fine: 'It is fast enough on a phone.', blank: "We don't have a phone test of this site yet." },
  outside: { name: 'Around it', icon: Radar, fine: 'Its domain and certificate are in order.', blank: 'The places we ask did not answer.' },
  ai: { name: 'AI', icon: Bot, fine: 'AI assistants can read your pages.', blank: 'We could not tell who gets in.' },
}
const STATUS: Record<Area['status'], { word: string; tone: string }> = {
  good: { word: 'Good', tone: 'var(--positive)' },
  work: { word: 'Needs work', tone: 'var(--warning)' },
  broken: { word: 'Broken', tone: 'var(--danger)' },
  unmeasured: { word: 'Not measured', tone: 'var(--neutral-7)' },
}

/** a finding in one line */
function Line({ i, onOpen }: { i: Issue; onOpen: () => void }) {
  return (
    <li>
      <button type="button" onClick={onOpen} className="flex min-h-12 w-full items-center gap-3 px-5 py-2.5 text-left text-md transition-[background-color] duration-150 hover-fine:bg-[var(--neutral-2)]">
        <Dot tone={i.severity === 1 || i.confidence === 'low' ? 'var(--neutral-7)' : i.severity === 3 && i.confidence === 'high' ? 'var(--danger)' : 'var(--warning)'} />
        <span className="min-w-0 flex-1 text-pretty text-fg-1">{i.title}</span>
        <ChevronRight aria-hidden className="size-4 shrink-0 text-fg-4" />
      </button>
    </li>
  )
}

export function Areas({ areas, issues, onOpen }: { areas?: Area[]; /** every finding shown, small ones too */ issues: Issue[]; onOpen: (id: string) => void }) {
  const [at, setAt] = useState<Area['id'] | null>(null)
  if (!areas?.length) return null
  const a = areas.find((x) => x.id === at)
  const inside = a ? issues.filter((i) => i.area === a.id) : []
  return (
    <section aria-label="Part by part" className={`${BAND} mt-6`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">Part by part</h2>
      </div>
      <div className={`${SURFACE} overflow-hidden`}>
        <div className="grid grid-cols-3 gap-px bg-[var(--neutral-4)] lg:grid-cols-9">
          {areas.map((x) => {
            const { name, icon: Icon } = AREA[x.id]
            const s = STATUS[x.status]
            const on = x.id === at
            return (
              <button key={x.id} type="button" aria-expanded={on} onClick={() => setAt(on ? null : x.id)} className={`flex min-h-[104px] flex-col items-center justify-center gap-1.5 px-1.5 py-3 text-center transition-[background-color] duration-150 ${on ? 'bg-[var(--neutral-3)]' : 'bg-raised hover-fine:bg-[var(--neutral-2)]'}`}>
                <Icon aria-hidden className={`size-5 ${x.status === 'unmeasured' ? 'text-fg-4' : 'text-fg-2'}`} strokeWidth={1.75} />
                <span className="text-md font-medium whitespace-nowrap text-fg-1">{name}</span>
                <span className="flex items-center gap-1.5 text-[12px] leading-4 whitespace-nowrap text-fg-3">
                  <Dot tone={s.tone} /> {s.word}
                </span>
              </button>
            )
          })}
        </div>
        <AnimatePresence initial={false} mode="wait">
          {a && (
            <motion.div key={a.id} className="overflow-hidden" initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.22, ease: EASE }}>
              <div className="border-t border-[var(--neutral-4)]">
                {inside.length ? <ul className="divide-y divide-[var(--neutral-4)]">{inside.map((i) => <Line key={i.id} i={i} onOpen={() => onOpen(i.id)} />)}</ul> : <p className="px-5 py-4 text-md text-fg-2">{a.status === 'unmeasured' ? AREA[a.id].blank : AREA[a.id].fine}</p>}
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>
    </section>
  )
}

/** what people want to know on a site like this, the first unanswered one in front */
export function Wonder({ goal, kind }: { goal: Goal; kind: string }) {
  const all = goal.asks?.[kind] ?? []
  const open = all.find((a) => a.answer === 'no')
  if (all.length < 2) return null
  const rest = all.filter((a) => a !== open)
  return (
    <article aria-label="What they still want to know" className={`${SURFACE} mt-1 grid overflow-hidden md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]`}>
      <Poster {...(open ? LOOK.stayed : LOOK.converted)} className="m-1 flex min-h-[132px] flex-col justify-center gap-1.5 rounded-[6px] px-5 py-5">
        <h3 className="text-md">{open ? 'They leave without knowing' : 'They leave knowing what they came for'}</h3>
        <p className="text-[24px] leading-[29px] font-semibold tracking-[-0.025em] text-balance text-fg-1">{open ? open.q : 'We saw no question left open.'}</p>
      </Poster>
      <ul className="flex flex-col justify-center gap-2.5 px-5 py-4">
        {rest.map((a) => (
          <li key={a.q} className="flex items-center gap-3 text-md">
            <span className={`flex size-5 shrink-0 items-center justify-center rounded-full [&_svg]:size-3 ${a.answer === 'yes' ? 'bg-positive-soft text-positive-text' : 'bg-[var(--neutral-4)] text-fg-3'}`}>{a.answer === 'yes' ? <Check aria-hidden strokeWidth={3} /> : <Minus aria-hidden strokeWidth={3} />}</span>
            <span className="min-w-0 flex-1 text-pretty text-fg-1">{a.q}</span>
            <span className="text-sm whitespace-nowrap text-fg-3">{{ yes: 'Answered', no: 'Not seen', unsure: "Can't tell" }[a.answer]}</span>
          </li>
        ))}
      </ul>
    </article>
  )
}

/** the small things, one line each */
export function Small({ issues, onOpen }: { issues: Issue[]; onOpen: (id: string) => void }) {
  const [all, setAll] = useState(false)
  if (!issues.length) return null
  const shown = all ? issues : issues.slice(0, 4)
  return (
    <Block
      title="Small things"
      help="None of these is why people leave. Fix them when you are there anyway."
      action={
        issues.length > 4 && (
          <Button size="sm" onClick={() => setAll(!all)}>
            {all ? 'Show four' : `Show all ${issues.length}`}
          </Button>
        )
      }
    >
      <ul className="divide-y divide-[var(--neutral-4)]">
        {shown.map((i) => (
          <Line key={i.id} i={i} onOpen={() => onOpen(i.id)} />
        ))}
      </ul>
    </Block>
  )
}

/** every fix as one prompt, in the order they matter */
export function CopyAll({ rep, issues, onUse }: { rep: Report; issues: Issue[]; onUse?: () => void }) {
  if (issues.length < 2) return null
  const text = () =>
    [`Fix these ${issues.length} problems on ${host(rep.site)}, one at a time and in this order. After each, do its check before you start the next. Stop and ask the owner wherever a fact is missing.`, ...issues.map((i, n) => `## ${n + 1}. ${i.title}\n\n${i.prompt_agent}${i.fixed_when ? `\n\nDone when: ${i.fixed_when}` : ''}`)].join('\n\n')
  return <CopyButton size="sm" text={text} label="Copy all for my agent" onCopy={onUse} />
}

/* ── what we read ── */

const even = (s: string) => s.toLowerCase().replace(/[“”]/g, '"').replace(/[’‘]/g, "'").replace(/…/g, '').replace(/\s+/g, ' ').trim()
export type Spot = { path?: string; quote: string }
/** is this quote on a page we can show? */
export const canShow = (rep: Report, quote: string) => (rep.read ?? []).some((p) => p.lines.some((l) => even(l.t).includes(even(quote))))

function Marked({ text, quotes }: { text: string; quotes: string[] }): ReactNode {
  const t = even(text)
  for (const q of quotes) {
    const n = t.indexOf(q)
    if (n < 0) continue
    // the same letters in both, so the place is the same unless spaces were folded
    const cut = t.length === text.length
    return cut ? (
      <>
        {text.slice(0, n)}
        <mark className="rounded-[4px] bg-[light-dark(oklch(0.93_0.075_85),oklch(0.4_0.07_85))] px-0.5 text-fg-1">{text.slice(n, n + q.length)}</mark>
        {text.slice(n + q.length)}
      </>
    ) : (
      <mark className="rounded-[4px] bg-[light-dark(oklch(0.93_0.075_85),oklch(0.4_0.07_85))] px-0.5 text-fg-1">{text}</mark>
    )
  }
  return text
}

export function WhatWeRead({ rep, issues, spot }: { rep: Report; issues: Issue[]; /** a quote someone pressed */ spot: Spot | null }) {
  const pages = rep.read ?? []
  const [at, setAt] = useState(0)
  const box = useRef<HTMLDivElement>(null)
  const top = useRef<HTMLElement>(null)
  const quotes = useMemo(() => [...new Set(issues.flatMap((i) => i.quotes ?? []).map(even).filter((q) => q.length > 1))].sort((a, b) => b.length - a.length), [issues])
  useEffect(() => {
    if (!spot) return
    const q = even(spot.quote)
    const has = (n: number) => pages[n]?.lines.some((l) => even(l.t).includes(q))
    const named = pages.findIndex((p) => p.path === spot.path)
    const n = named >= 0 && has(named) ? named : pages.findIndex((_, k) => has(k))
    if (n < 0) return
    setAt(n)
    const t = setTimeout(() => {
      top.current?.scrollIntoView({ block: 'start', behavior: 'smooth' })
      const line = [...(box.current?.querySelectorAll<HTMLElement>('[data-line]') ?? [])].find((e) => even(e.dataset.line ?? '').includes(q))
      if (line && box.current) box.current.scrollTop = line.offsetTop - box.current.clientHeight / 3
    }, 60)
    return () => clearTimeout(t)
  }, [spot]) // eslint-disable-line react-hooks/exhaustive-deps
  if (!pages.length) return null
  const p = pages[Math.min(at, pages.length - 1)]
  return (
    <section ref={top} aria-label="What we read" className={`${BAND} mt-6 scroll-mt-20`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">What we read</h2>
        <p className="mt-0.5 text-sm text-pretty text-fg-3">
          {rep.moved && `${rep.moved} sends people to ${host(rep.site)}, so that is what we read. `}
          {pages.length === 1 ? 'One page' : `${pages.length} pages`}
          {rep.known ? ` of the ${rep.known >= 1000 ? `${Math.round(rep.known / 100) / 10} thousand`.replace('.0 ', ' ') : rep.known} your site lists` : ''}, word for word.{quotes.length > 0 && ' The marked words are in this report.'}
        </p>
      </div>
      <div className={`${SURFACE} grid overflow-hidden md:h-[420px] md:grid-cols-[240px_minmax(0,1fr)]`}>
        <ul className="flex gap-0.5 overflow-auto border-[var(--neutral-4)] p-1.5 max-md:border-b md:flex-col md:border-r">
          {pages.map((x, n) => (
            <li key={x.path} className="max-md:shrink-0">
              <button type="button" aria-pressed={n === at} onClick={() => setAt(n)} className={`flex min-h-9 w-full items-center justify-between gap-3 rounded-[7px] px-2.5 text-left text-md ${n === at ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-2 hover-fine:bg-[var(--neutral-2)]'}`}>
                <span className="min-w-0 truncate max-md:max-w-[200px]">{x.path === '/' ? 'Homepage' : x.path}</span>
                <span className="text-sm text-fg-4 tabular-nums max-md:hidden">{x.status ? x.status : x.words.toLocaleString()}</span>
              </button>
            </li>
          ))}
        </ul>
        <div ref={box} tabIndex={0} aria-label={`Words on ${p.path}`} className="relative overflow-auto px-6 py-5 max-md:max-h-[420px]">
          {p.status ? (
            <p className="text-md text-fg-2">This page answered {p.status}, so there was nothing to read.</p>
          ) : (
            <div className="flex max-w-[640px] flex-col gap-1.5">
              {p.title && <p className="mb-2 text-sm text-fg-3">Title: {p.title}</p>}
              {p.lines.map((l, n) => (
                <p key={n} data-line={l.t} className={`break-words ${!l.l ? 'text-md text-fg-2' : l.l < 3 ? 'mt-2 text-lg font-semibold tracking-[-0.01em] text-fg-1' : l.l < 7 ? 'mt-1 text-md font-medium text-fg-1' : 'text-md text-fg-2'}`}>
                  <Marked text={l.t} quotes={quotes} />
                  {l.l === 7 && <span className="ml-2 text-sm text-fg-4">link or button</span>}
                  {l.l === 8 && <span className="ml-2 text-sm text-fg-4">only for screen readers</span>}
                </p>
              ))}
              {p.cut && <p className="mt-2 text-sm text-fg-4">We read further than we show.</p>}
              {!p.lines.length && <p className="text-md text-fg-2">The page arrived without words.</p>}
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
