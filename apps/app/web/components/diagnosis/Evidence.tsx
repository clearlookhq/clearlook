import { useState } from 'react'
import { motion, useReducedMotion } from 'motion/react'
import { Check as Tick, Minus, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { ago } from '../../lib/time'
import { Block } from '../Block'
import { rowIcon } from '../SourceIcon'
import { BrandMark, PLAIN, Poster, tones } from './Poster'
import { Dot, EASE } from './Verdict'
import { host, SOURCE, type Access, type Check, type Report, type StageId, type From, shotUrl } from './types'

/* ─────────────────────────────────────────────────────────
 * THE EVIDENCE, as pictures you can press
 *   bots      a column per page, as tall as the words it hands a
 *             bot; an empty page is a red stub. Press one to read
 *             the page the way the bot does
 *   access    three places: let in, can't tell, turned away. Every
 *             bot is a chip standing in one of them
 *   channels  a column per channel; the foot is the part that
 *             reached a goal, and the best one is green
 *   checks    a board: one square per check, by stage
 * ───────────────────────────────────────────────────────── */

const n = (v: number) => v.toLocaleString()
// columns are grey; dark for the one you picked, green for the best, red for an empty page
const GREY = tones(null)
const GREEN = tones(158)
const rise = (i: number) => ({ duration: 0.5, delay: 0.1 + i * 0.04, ease: EASE })

export function BotsSee({ rep, projectId }: { rep: Report; projectId: From }) {
  const still = useReducedMotion()
  const bots = (rep.bots ?? []).slice(0, 10)
  const [path, setPath] = useState((bots.find((b) => b.empty) ?? bots[0])?.path ?? '/')
  const b = bots.find((x) => x.path === path) ?? bots[0]
  if (!b) return null
  const pg = b.page
  const top = Math.max(...bots.map((x) => x.words), 1)
  const empty = bots.filter((x) => x.empty).length
  const has: [string, boolean][] = [
    ['Title', !!pg?.title],
    ['Description', !!pg?.description],
    ['Heading', !!pg?.h1?.[0]],
    ['Picture', !!(pg?.og?.['og:image'] ?? pg?.og?.image)],
  ]
  return (
    <Block title="What bots read" help={empty ? `${empty} of ${bots.length} pages hand them almost nothing.` : bots.length === 1 ? 'Your homepage hands them real words.' : `All ${bots.length} pages hand them real words.`} action={<span className="text-sm text-fg-4">Clearlook check</span>}>
      <div className="!p-0">
        <div className="grid lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
          <div className="flex items-end gap-1.5 overflow-x-auto px-5 pt-6 pb-5 [scrollbar-width:none] sm:gap-2" role="group" aria-label="Words on each page">
            {bots.map((x, i) => {
              const on = x.path === b.path
              return (
                <button key={x.path} type="button" aria-pressed={on} title={x.path} aria-label={`${x.path}: ${x.words} words`} onClick={() => setPath(x.path)} className="press group flex min-w-[34px] flex-1 flex-col items-center justify-end gap-1.5">
                  <span className={`text-sm font-medium tabular-nums ${x.empty ? 'text-danger-text' : 'text-fg-1'}`}>{n(x.words)}</span>
                  <motion.span
                    className={`block w-full max-w-[56px] origin-bottom rounded-[7px] transition-[background-color,filter] duration-150 ${on ? '' : 'group-hover:brightness-95'}`}
                    style={{ height: Math.max(10, (x.words / top) * 190), backgroundColor: x.empty ? 'var(--danger)' : on ? GREY.mark : GREY.rest }}
                    initial={still ? false : { scaleY: 0 }}
                    animate={{ scaleY: 1 }}
                    transition={rise(i)}
                  />
                  <span className={`w-full truncate text-center text-xs ${on ? 'text-fg-1' : 'text-fg-4'}`}>{x.path === '/' ? 'Home' : x.path.split('/').filter(Boolean).pop()}</span>
                </button>
              )
            })}
          </div>
          <Poster {...PLAIN} className="m-1 flex items-center justify-center gap-4 rounded-[6px] px-5 py-6">
            {b.shot && <img src={shotUrl(projectId, b.path)} alt={`${host(rep.site)}${b.path} on a phone`} className="hidden max-h-[250px] w-auto rounded-[12px] outline outline-1 -outline-offset-1 outline-black/10 dark:outline-white/10 sm:block" />}
            <div className="w-full max-w-[400px] min-w-0 rounded-[12px] bg-raised shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]">
              <p className="truncate px-4 py-2 text-xs text-fg-3 shadow-[0_1px_0_var(--neutral-4)]">
                {host(rep.site)}
                {b.path === '/' ? '' : b.path}
              </p>
              <div className="relative h-[138px] overflow-hidden px-4 pt-3">
                {b.empty ? (
                  <div className="flex h-full flex-col items-center justify-center pb-3">
                    <span className="text-[48px] leading-none font-semibold tracking-[-0.04em] text-danger tabular-nums">{b.words}</span>
                    <span className="mt-1 text-sm text-fg-3">{b.words === 1 ? 'word' : 'words'} to read</span>
                  </div>
                ) : (
                  <>
                    <p className="line-clamp-2 text-[17px] leading-[22px] font-semibold tracking-[-0.01em] text-fg-1">{pg?.h1?.[0] || pg?.title}</p>
                    <p className="mt-1.5 text-sm text-fg-3">{pg?.text?.slice(0, 260)}</p>
                    <span className="absolute inset-x-0 bottom-0 h-12 bg-gradient-to-t from-[var(--raised)] to-transparent" />
                  </>
                )}
              </div>
              <ul className="flex flex-wrap gap-x-4 gap-y-1 px-4 py-2.5 text-sm shadow-[0_-1px_0_var(--neutral-4)]">
                {has.map(([k, ok]) => (
                  <li key={k} className={`flex items-center gap-1.5 ${ok ? 'text-fg-2' : 'text-danger-text'}`}>
                    {ok ? <Tick aria-hidden className="size-3.5 text-positive-text" strokeWidth={2.5} /> : <X aria-hidden className="size-3.5" strokeWidth={2.5} />}
                    {ok ? k : `No ${k.toLowerCase()}`}
                  </li>
                ))}
              </ul>
            </div>
          </Poster>
        </div>
      </div>
    </Block>
  )
}

const PLACES: { id: string; title: string; hue: number | null; of: (a: Access) => boolean }[] = [
  { id: 'in', title: 'Let in', hue: 158, of: (a) => a.status === 'allowed' },
  { id: 'maybe', title: 'Nothing stops them', hue: null, of: (a) => a.status === 'unknown' },
  { id: 'out', title: 'Turned away', hue: 22, of: (a) => a.status.startsWith('blocked') || a.status === 'probably_blocked' },
]
const BY: Partial<Record<Access['status'], string>> = { blocked_robots: 'by robots.txt', blocked_host: 'by your host', probably_blocked: 'probably' }

export function AIAccess({ rep, onConnect }: { rep: Report; onConnect?: () => void }) {
  const list = rep.access ?? []
  if (!list.length) return null
  const places = PLACES.map((p) => ({ ...p, list: list.filter(p.of) })).filter((p) => p.list.length || p.id === 'out')
  return (
    <Block title="Who gets in" help="Search engines and AI assistants at your door." action={onConnect && !rep.crawlers_connected && <Button size="sm" onClick={onConnect}>Record their visits</Button>}>
      <div className={`!p-1 grid gap-1 ${places.length === 3 ? 'lg:grid-cols-3' : places[1]?.list.length ? 'lg:grid-cols-2' : 'lg:grid-cols-[minmax(0,1fr)_260px]'}`}>
        {places.map((p) => (
          <section key={p.id} aria-label={p.title} className="flex flex-col rounded-[6px] p-4" style={{ background: p.list.length && p.hue != null ? `color-mix(in oklab, ${tones(p.hue).paper} 55%, var(--raised))` : 'var(--neutral-2)' }}>
            <h3 className="flex items-baseline gap-2.5">
              <span className="text-[34px] leading-10 font-semibold tracking-[-0.04em] tabular-nums" style={{ color: p.list.length ? tones(p.hue).ink : 'var(--fg-1)' }}>
                {p.list.length}
              </span>
              <span className="text-md font-medium text-fg-1">{p.title}</span>
            </h3>
            <ul className="mt-3 flex flex-wrap gap-1.5">
              {p.list.map((a) => (
                <li key={a.name} title={a.why} className="flex items-center gap-2 rounded-[9px] bg-raised py-1.5 pr-2.5 pl-2 text-sm text-fg-1 shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)]">
                  <BrandMark operator={a.operator} className="[&_svg]:!size-4" />
                  <span className="min-w-0">
                    {a.label}
                    {(BY[a.status] || a.last_seen) && <span className="text-fg-4"> {BY[a.status] ?? ago(a.last_seen!)}</span>}
                  </span>
                </li>
              ))}
              {!p.list.length && <li className="text-md text-fg-2">Nobody.</li>}
            </ul>
          </section>
        ))}
      </div>
    </Block>
  )
}

export function Channels({ rep }: { rep: Report }) {
  const still = useReducedMotion()
  const list = (rep.channels ?? []).slice(0, 8)
  if (!list.length) return null
  const rate = (c: { visits: number; converted: number }) => (c.visits ? c.converted / c.visits : 0)
  const top = Math.max(...list.map((c) => c.visits), 1)
  // the best one needs enough visits to mean something, and "Direct" isn't a place you can do more of
  const best = list.filter((c) => c.name !== 'Direct' && c.visits >= 50 && c.converted >= 5).sort((a, b) => rate(b) - rate(a))[0]
  const won = list.some((c) => c.converted > 0)
  return (
    <div id="channels" className="scroll-mt-16">
      <Block title="Where visits come from" help={best ? `${best.name} works best: ${Math.round(rate(best) * 100)} in 100 reach ${rep.outcome === 'sales' ? 'a sale' : rep.outcome === 'contact taps' ? 'a contact tap' : 'a goal'}.` : `${n(rep.visits)} visits in 28 days.`} action={<span className="text-sm text-fg-4">Real visitors, 28 days</span>}>
        <div>
          <ul className="flex items-end gap-2 overflow-x-auto pt-2 [scrollbar-width:none] sm:gap-4">
            {list.map((c, i) => {
              const t = c === best ? GREEN : GREY
              const h = Math.max(8, (c.visits / top) * 200)
              return (
                <li key={c.name} className="flex min-w-[58px] flex-1 flex-col items-center" aria-label={`${c.name}: ${n(c.visits)} visits, ${n(c.converted)} ${rep.outcome}`}>
                  {won && <span className={`mb-1 rounded-full px-1.5 text-xs whitespace-nowrap tabular-nums ${c === best ? 'bg-positive-soft font-medium text-positive-text' : 'text-fg-4'}`}>{Math.round(rate(c) * 100)}%</span>}
                  <span className="text-lg font-semibold tracking-[-0.02em] text-fg-1 tabular-nums">{n(c.visits)}</span>
                  <motion.span className="relative mt-1.5 block w-full origin-bottom overflow-hidden rounded-[8px]" style={{ height: h, background: t.rest }} initial={still ? false : { scaleY: 0 }} animate={{ scaleY: 1 }} transition={rise(i)}>
                    {c.converted > 0 && <span className="absolute inset-x-0 bottom-0 " style={{ height: `${rate(c) * 100}%`, background: t.mark }} />}
                  </motion.span>
                  <span className="mt-2.5 flex [&_svg]:!size-5">{rowIcon('source', c.name)}</span>
                  <span className="mt-1 max-w-full truncate text-sm text-fg-2">{c.name}</span>
                </li>
              )
            })}
          </ul>
          {won && (
            <p className="mt-4 flex items-center gap-2 text-sm text-fg-3">
              <span aria-hidden className="size-3 rounded-[3px]" style={{ background: GREY.mark }} />
              The foot of each column, and the share on top, are the visits that reached {rep.outcome === 'sales' ? 'a sale' : rep.outcome === 'contact taps' ? 'a contact tap' : 'a goal'}.
            </p>
          )}
        </div>
      </Block>
    </div>
  )
}

const CHECK: Record<Check['status'], { word: string; tone: string }> = {
  fail: { word: 'Needs fixing', tone: 'var(--warning)' },
  unknown: { word: "Can't tell", tone: 'var(--neutral-8)' },
  info: { word: 'For information', tone: 'var(--neutral-8)' },
  pass: { word: 'Fine', tone: 'var(--positive)' },
}
const TITLE: Record<StageId, string> = { found: 'Found', clicked: 'Clicked', stayed: 'Stayed', converted: 'Converted' }

/** every check as one square; pressing one says what we saw */
export function CheckBoard({ checks }: { checks: Check[] }) {
  const [at, setAt] = useState(() => Math.max(0, checks.findIndex((c) => c.status === 'fail')))
  const c = checks[at]
  const stages = (Object.keys(TITLE) as StageId[]).filter((s) => checks.some((x) => x.stage === s))
  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-wrap gap-x-10 gap-y-4">
        {stages.map((s) => (
          <section key={s} aria-label={TITLE[s]}>
            <h3 className="mb-2 text-sm text-fg-3">{TITLE[s]}</h3>
            <div className="flex flex-wrap gap-1.5">
              {checks.map((x, i) =>
                x.stage !== s ? null : (
                  <button
                    key={i}
                    type="button"
                    title={x.title}
                    aria-label={`${x.title}. ${CHECK[x.status].word}`}
                    aria-pressed={i === at}
                    onClick={() => setAt(i)}
                    className={`press relative flex size-9 items-center justify-center rounded-[9px] after:absolute after:-inset-[2px] [&_svg]:size-4 ${x.status === 'pass' ? 'bg-positive-soft text-positive-text shadow-[inset_0_0_0_1px_oklch(from_var(--positive)_l_c_h/0.18)]' : x.status === 'fail' ? 'bg-danger text-white' : 'bg-[var(--neutral-4)] text-fg-3'} ${i === at ? 'shadow-[0_0_0_2px_var(--raised),0_0_0_3.5px_var(--fg-1)]' : ''}`}
                  >
                    {x.status === 'pass' ? <Tick strokeWidth={2.75} /> : x.status === 'fail' ? <X strokeWidth={2.75} /> : <Minus strokeWidth={2.5} />}
                  </button>
                ),
              )}
            </div>
          </section>
        ))}
      </div>
      {c && (
        <p className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 rounded-[10px] bg-[var(--neutral-2)] px-4 py-3 text-md" aria-live="polite">
          <span className="font-medium text-fg-1">{c.title}</span>
          <span className="text-fg-2">{c.value || CHECK[c.status].word}</span>
          <span className="text-sm text-fg-4 sm:ml-auto">{SOURCE[c.source]}</span>
        </p>
      )}
    </div>
  )
}

export function CheckRows({ checks }: { checks: Check[] }) {
  const order = ['fail', 'unknown', 'info', 'pass']
  const list = [...checks].sort((a, b) => order.indexOf(a.status) - order.indexOf(b.status))
  return (
    <ul className="divide-y divide-[var(--neutral-4)]">
      {list.map((c, i) => (
        <li key={c.id + i} className="grid gap-x-6 gap-y-0.5 px-5 py-3 text-md sm:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)_170px] sm:items-baseline">
          <span className="flex min-w-0 items-baseline gap-2 text-fg-1">
            <span className="-translate-y-px">
              <Dot tone={CHECK[c.status].tone} />
            </span>
            <span className="min-w-0 text-pretty">
              {c.title}
              <span className="sr-only">. {CHECK[c.status].word}</span>
            </span>
          </span>
          <span className="min-w-0 text-pretty break-words text-fg-2 max-sm:pl-[15px]">{c.value || CHECK[c.status].word}</span>
          <span className="text-sm text-fg-4 max-sm:pl-[15px] sm:text-right">{SOURCE[c.source]}</span>
        </li>
      ))}
    </ul>
  )
}
