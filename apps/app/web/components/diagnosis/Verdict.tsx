import { useState, type ReactNode } from 'react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { ChevronDown } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { LogoTile, LOOK, Poster, readers, Scene } from './Poster'
import { FallPicture } from './Proof'
import { SOURCE, type Fact, type Report, type Stage, type StageId, type Verdict, type From } from './types'

/* ─────────────────────────────────────────────────────────
 * THE ANSWER AND THE JOURNEY
 *   answer    a few words and one next step on the left; on the
 *             right the problem itself, drawn from the site's own
 *             pages, on the colour of the stage it belongs to
 *   journey   found → clicked → stayed → converted: four posters,
 *             each a big number and a picture that counts:
 *               found      who is let in, by logo
 *               clicked    100 dots, the ones that click are lit
 *               stayed     10 phones, the ones that leave fall over
 *               converted  100 dots, the ones that make it land in
 *                          the middle of a target
 *             nothing measured yet: the same picture, unlit
 *   motion    marks light up once, 12ms apart; still when motion
 *             is reduced
 * ───────────────────────────────────────────────────────── */

export const EASE = [0.32, 0.72, 0, 1] as const
export const BAND = 'rounded-[14px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1'
export const SURFACE = 'rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)]'

const STATE: Record<Verdict['state'], { word: string; tone: string; hue: number | null }> = {
  problem: { word: 'Something to fix', tone: 'var(--warning)', hue: null },
  unreachable: { word: 'Site not opening', tone: 'var(--danger)', hue: 22 },
  blocked_check: { word: "Couldn't look", tone: 'var(--neutral-9)', hue: null },
  not_installed: { word: 'Seen from outside', tone: 'var(--accent)', hue: null },
  no_visits: { word: 'No visits here yet', tone: 'var(--accent)', hue: null },
  new_site: { word: 'New site', tone: 'var(--accent)', hue: null },
  not_enough_data: { word: 'Too early to say', tone: 'var(--neutral-9)', hue: null },
  fell: { word: 'Visits fell', tone: 'var(--warning)', hue: 300 },
  healthy: { word: 'Nothing in the way', tone: 'var(--positive)', hue: 158 },
}
const SURE = { high: 'We are sure of this', medium: 'We are fairly sure of this', low: 'This is our best guess' }

export function Dot({ tone }: { tone: string }) {
  return <span aria-hidden className="inline-block size-[7px] shrink-0 rounded-full" style={{ background: tone }} />
}

export function Facts({ facts }: { facts: Fact[] }) {
  return (
    <ul className="flex flex-col gap-1.5">
      {facts.map((f, i) => (
        <li key={i} className="grid gap-x-6 text-md sm:grid-cols-[minmax(0,1fr)_auto] sm:items-baseline">
          <span className="min-w-0 text-pretty break-words text-fg-2">{f.text}</span>
          <span className="text-sm whitespace-nowrap text-fg-4">{SOURCE[f.source]}</span>
        </li>
      ))}
    </ul>
  )
}

export function VerdictPanel({ rep, projectId, onNext, onWrong, canEdit }: { rep: Report; projectId: From; onNext: () => void; onWrong: () => void; canEdit: boolean }) {
  const v = rep.verdict
  const s = STATE[v.state]
  const [why, setWhy] = useState(false)
  const facts = v.evidence ?? []
  const issue = [...rep.issues, ...rep.possible].find((i) => i.id === v.cause) ?? null
  const look = v.state === 'problem' && v.stage ? LOOK[v.stage] : { hue: s.hue, texture: 'grid' as const }
  // what we saw, with its address and its number, then what that costs them
  const text = v.state === 'problem' && issue ? `${issue.text} ${issue.why}` : v.text.split(/(?<=\.)\s/).slice(0, 2).join(' ')
  // only answers that name a reason can be argued with
  const arguable = canEdit && (v.state === 'problem' || v.state === 'fell' || v.state === 'healthy')
  return (
    <section aria-label="Verdict" className={BAND}>
      <div className={`${SURFACE} overflow-hidden`}>
        <div className="grid lg:grid-cols-[minmax(0,1fr)_minmax(0,460px)]">
          <div className="flex min-w-0 flex-col justify-center px-6 py-8 sm:px-8 lg:min-h-[316px]">
            <p className="flex items-center gap-2 text-sm text-fg-2">
              <Dot tone={s.tone} /> {s.word}
            </p>
            <h2 className="mt-3 max-w-[480px] text-[30px] leading-[36px] font-semibold tracking-[-0.025em] text-balance text-fg-1">{v.title}</h2>
            <p className="mt-2.5 max-w-[440px] text-lg leading-6 text-pretty text-fg-2">{text}</p>
            <div className="mt-6 flex flex-wrap items-center gap-2">
              {v.next && (
                <Button variant="primary" onClick={onNext}>
                  {v.next.label}
                </Button>
              )}
              {facts.length > 0 && (
                <Button variant="ghost" aria-expanded={why} onClick={() => setWhy(!why)} trailing={<ChevronDown className={`transition-transform duration-200 ${why ? 'rotate-180' : ''}`} />}>
                  Why we say so
                </Button>
              )}
              {arguable && (
                <Button variant="ghost" onClick={onWrong}>
                  {"This isn't why"}
                </Button>
              )}
            </div>
          </div>
          <Poster hue={look.hue} texture={look.texture} className="m-1 flex min-h-[260px] items-center justify-center rounded-[6px] px-4 py-7 max-lg:order-first">
            <div aria-hidden className="max-[400px]:scale-[0.86] sm:scale-110">
              {v.state === 'fell' && rep.fall && rep.traffic ? <FallPicture fall={rep.fall} traffic={rep.traffic} /> : <Scene rep={rep} projectId={projectId} state={v.state === 'problem' ? undefined : v.state} issue={issue} />}
            </div>
          </Poster>
        </div>
        <AnimatePresence initial={false}>
          {why && (
            <motion.div className="overflow-hidden" initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.28, ease: EASE }}>
              <div className="border-t border-[var(--neutral-4)] px-6 py-5 sm:px-8">
                <Facts facts={facts} />
                {v.state === 'fell' && (rep.fall?.maybe ?? []).length > 0 && (
                  <div className="mt-4">
                    <p className="text-sm text-fg-3">Could be part of it</p>
                    <ul className="mt-1 flex flex-col gap-1 text-md text-fg-2">
                      {rep.fall!.maybe!.map((m) => (
                        <li key={m}>{m}</li>
                      ))}
                    </ul>
                  </div>
                )}
                {v.confidence && <p className="mt-3 text-sm text-fg-3">{SURE[v.confidence]}.</p>}
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>
    </section>
  )
}

/* ── the four pictures ── */

const num = (s?: string) => parseFloat((s ?? '').replace(/,/g, ''))
const at = (i: number) => ({ duration: 0.35, delay: 0.15 + i * 0.012, ease: EASE })

/** n of 100, lit from the left */
export function Hundred({ n }: { n: number | null }) {
  const still = useReducedMotion()
  return (
    <svg viewBox="0 0 200 80" className="w-full" aria-hidden>
      {Array.from({ length: 100 }, (_, i) => {
        // down each column, so the lit ones gather at the left
        const x = Math.floor(i / 5) * 10 + 5
        const y = (i % 5) * 16 + 8
        const on = n != null && i < Math.round(n)
        return <motion.circle key={i} cx={x} cy={y} fill={on ? 'var(--p-mark)' : 'var(--p-rest)'} initial={still ? false : { r: 1, opacity: 0.2 }} animate={{ r: on ? 4.6 : 2.6, opacity: 1 }} transition={at(i / 2)} />
      })}
    </svg>
  )
}

/** ten devices; the share that leaves has fallen over */
function Leavers({ share, wide }: { share: number | null; wide: boolean }) {
  const still = useReducedMotion()
  const [w, h] = wide ? [30, 21] : [17, 31]
  return (
    <svg viewBox="0 0 200 82" className="w-full" aria-hidden>
      {Array.from({ length: 10 }, (_, i) => {
        const cx = (i % 5) * 40 + 20
        const cy = Math.floor(i / 5) * 42 + 20
        const left = share != null && i >= 10 - Math.round(share / 10)
        const lit = share != null && !left
        return (
          <motion.g key={i} initial={still ? false : { rotate: 0, opacity: 0.4 }} animate={{ rotate: left ? 62 : 0, opacity: 1 }} transition={{ ...at(i * 4), duration: 0.5 }} style={{ transformOrigin: `${cx}px ${cy}px` }}>
            <rect x={cx - w / 2} y={cy - h / 2} width={w} height={h} rx={wide ? 2.5 : 4} fill={lit ? 'var(--p-mark)' : 'transparent'} stroke={lit ? 'var(--p-mark)' : left ? 'var(--p-mark)' : 'var(--p-rest)'} strokeWidth="1.6" strokeDasharray={share == null ? '3 3' : undefined} />
            {wide ? <path d={`M${cx - 6} ${cy + h / 2 + 4}h12`} stroke={lit || left ? 'var(--p-mark)' : 'var(--p-rest)'} strokeWidth="1.8" strokeLinecap="round" /> : <path d={`M${cx - 2.5} ${cy + h / 2 - 4}h5`} stroke={lit ? 'var(--p-paper)' : left ? 'var(--p-mark)' : 'var(--p-rest)'} strokeWidth="1.4" strokeLinecap="round" />}
          </motion.g>
        )
      })}
    </svg>
  )
}

/** a hundred visits around a target; the ones that got there are in the middle */
function Target({ n }: { n: number | null }) {
  const still = useReducedMotion()
  const k = n == null ? 0 : n > 0 ? Math.max(1, Math.round(n)) : 0
  const dots = Array.from({ length: 100 }, (_, i) => {
    const on = i < k
    const a = i * 2.39996
    // a sunflower: the middle holds the ones that made it, a gap, then everyone else
    const r = on ? 3.6 * Math.sqrt(i + 0.4) : 12 + 3.6 * Math.sqrt(i + 1)
    return { x: 100 + r * Math.cos(a) * 1.75, y: 42 + r * Math.sin(a) * 0.82, on }
  })
  const inner = 3.6 * Math.sqrt(k + 1) + 4
  return (
    <svg viewBox="0 0 200 84" className="w-full overflow-visible" aria-hidden>
      {n != null && <ellipse cx="100" cy="42" rx={inner * 1.75 + 2} ry={inner * 0.82 + 3} fill="var(--raised)" />}
      {dots.map((d, i) => (
        <motion.circle key={i} cx={d.x} cy={d.y} fill={d.on ? 'var(--p-mark)' : 'var(--p-rest)'} initial={still ? false : { r: 0.8, opacity: 0 }} animate={{ r: d.on ? 2.7 : 2, opacity: 1 }} transition={at(i / 2)} />
      ))}
    </svg>
  )
}

const STATUS: Record<Stage['status'], { word: string; tone: string }> = {
  working: { word: 'Working', tone: 'oklch(0.6 0.15 155)' },
  problem: { word: 'Needs a fix', tone: 'oklch(0.68 0.15 70)' },
  blocked: { word: 'Blocked', tone: 'oklch(0.58 0.21 25)' },
  not_enough_data: { word: 'Too early', tone: 'oklch(0.7 0.01 255)' },
  not_set_up: { word: 'Not set up', tone: 'oklch(0.7 0.01 255)' },
}
const SHORT: [RegExp, string][] = [
  [/^times shown on Google.*/, 'times shown on Google'],
  [/^of times shown.*/, 'click when they see you'],
  [/^of visits on (\w+)s leave.*/, 'of $1 visits leave in 10 seconds'],
  [/^visits ended in (.*) in 28 days/, 'visits reached $1'],
  [/ in 28 days$/, ''],
]
const short = (l = '') => {
  for (const [re, to] of SHORT) if (re.test(l)) return l.replace(re, to)
  return l
}

/** "from 38% the 28 days before" → "Was 38%", "up 5% on the 28 days before" → "Up 5%" */
const moved = (c: string) => {
  const t = c.replace(/^from /, 'was ').replace(/^same as.*/, 'no change').replace(/( on)? the 28 days before$/, '')
  return t[0].toUpperCase() + t.slice(1)
}

export function Journey({ rep, why, open, onOpen, connect }: { rep: Report; /** the first problem of a stage */ why: Partial<Record<StageId, string>>; open: StageId | null; onOpen: (s: StageId | null) => void; /** what a stage without data needs */ connect: Partial<Record<StageId, { label: string; run: () => void }>> }) {
  const who = readers(rep.access)
  // let in, but handed an empty homepage: the words are the number that matters
  const bare = (rep.bots ?? []).find((b) => b.path === '/' && b.empty)
  const inside = who.filter((r) => r.state !== 'out').length
  const picture = (s: Stage): ReactNode => {
    const pct = s.number?.includes('%') ? num(s.number) : null
    if (s.id === 'found')
      return (
        <div className="grid w-full max-w-[216px] grid-cols-3 gap-y-3">
          {who.slice(0, 6).map((r) => (
            <LogoTile key={r.operator} r={r} size={44} />
          ))}
        </div>
      )
    if (s.id === 'clicked') return <Hundred n={pct} />
    if (s.id === 'stayed') return <Leavers share={pct} wide={/computers|desktop/.test(s.label ?? '')} />
    return <Target n={s.number && rep.visits ? (num(s.number) / rep.visits) * 100 : null} />
  }
  return (
    <div role="group" aria-label="The four stages" className="grid gap-1 sm:grid-cols-2 lg:grid-cols-4">
      {rep.stages.map((s) => {
        const st = STATUS[s.status]
        const on = open === s.id
        const cta = !s.number && connect[s.id]
        // before Search Console is connected, who is let in is the number
        const big = s.number ?? (s.id !== 'found' || !who.length ? '' : bare ? `${bare.words} ${bare.words === 1 ? 'word' : 'words'}` : `${inside} of ${who.length}`)
        const label = s.number ? short(s.label) : s.id === 'found' && who.length ? (bare ? 'on your homepage for them to read' : 'are let in') : ''
        const line = why[s.id] ?? (s.number && s.status !== 'problem' ? '' : s.note)
        return (
          <article
            key={s.id}
            className={`${SURFACE} relative flex flex-col overflow-hidden transition-[translate,opacity,filter,box-shadow] duration-200 ease-out motion-reduce:transition-none ${
              on
                ? 'z-10 -translate-y-1.5 !shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_6px_12px_-4px_oklch(from_var(--shadow-ink)_l_c_h/0.12),0_18px_36px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.2)]'
                : open
                  ? 'opacity-45 saturate-[0.7] blur-[0.5px] hover-fine:opacity-80 hover-fine:blur-none'
                  : ''
            }`}
          >
            <Poster {...LOOK[s.id]} className="m-1 flex flex-col rounded-[6px] p-4">
              <span className="flex items-center justify-between gap-2">
                <span className="text-lg font-semibold tracking-[-0.01em]">{s.title}</span>
                <span className="flex items-center gap-1.5 rounded-full bg-raised px-2 py-0.5 text-[12px] font-medium whitespace-nowrap text-fg-1 shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
                  <Dot tone={st.tone} /> {st.word}
                </span>
              </span>
              <span className="mt-3 flex min-h-[66px] flex-col justify-end">
                {big && <span className="text-[40px] leading-[44px] font-semibold tracking-[-0.04em] whitespace-nowrap tabular-nums">{big}</span>}
                <span className={big ? 'text-[13px] leading-[18px]' : 'text-[15px] leading-5 font-medium text-balance'}>{label || (!big && s.question)}</span>
              </span>
              <span className="mt-4 flex h-[104px] items-center">{picture(s)}</span>
            </Poster>
            <div className="flex min-h-[72px] flex-1 flex-col justify-center gap-1 px-4 py-3">
              {cta ? (
                <Button size="sm" className="relative z-10 self-start" onClick={cta.run}>
                  {cta.label}
                </Button>
              ) : (
                <>
                  {line && <span className="text-md leading-5 font-medium text-pretty text-fg-1">{line}</span>}
                  {s.change && <span className={`text-sm ${s.better == null ? 'text-fg-3' : s.better ? 'text-positive-text' : 'text-warning-text'}`}>{moved(s.change)}</span>}
                  {s.source && <span className="text-xs text-fg-4">{SOURCE[s.source]}</span>}
                </>
              )}
            </div>
            <button type="button" aria-expanded={on} aria-label={`${s.title}: ${st.word}. ${s.number ? `${s.number} ${s.label}` : (why[s.id] ?? s.note ?? '')} Show its checks`} onClick={() => onOpen(on ? null : s.id)} className="absolute inset-0 rounded-[10px]" />
          </article>
        )
      })}
    </div>
  )
}
