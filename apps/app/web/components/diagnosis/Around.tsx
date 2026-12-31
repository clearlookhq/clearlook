import { ArrowUpRight, Check, Plus } from 'lucide-react'
import { LOOK, PLAIN, Poster } from './Poster'
import { BAND, SURFACE } from './Verdict'
import { day, type Mentions, type Since, type WebFacts } from './types'

/* ─────────────────────────────────────────────────────────
 * WHAT THE WEB KNOWS ABOUT A SITE
 *   years   one bar a year, as tall as the months its homepage had
 *           changed (the Wayback Machine's copies). Left out when every
 *           year looks alike: then it shows nothing
 *   said    who links to it: a count and up to three of them
 *   Only what was found is drawn. Silence isn't a problem, so it is
 *   never shown as one.
 * ───────────────────────────────────────────────────────── */

const month = (ym: string) => new Intl.DateTimeFormat(undefined, { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${ym}-01T00:00:00Z`))

export function WebKnows({ web }: { web?: WebFacts }) {
  if (!web || (!web.since && !web.talk && !web.code && !web.wiki)) return null
  const said = [
    web.talk && { id: 'hn', what: (n: string) => `${n} on Hacker News`, one: 'post', many: 'posts', m: web.talk },
    web.wiki && { id: 'wiki', what: (n: string, one: boolean) => `${n} ${one ? 'cites' : 'cite'} it`, one: 'Wikipedia article', many: 'Wikipedia articles', m: web.wiki },
    web.code && { id: 'gh', what: (n: string, one: boolean) => `${n} ${one ? 'names' : 'name'} it`, one: 'GitHub project', many: 'GitHub projects', m: web.code },
  ].filter((x): x is { id: string; what: (n: string, one: boolean) => string; one: string; many: string; m: Mentions } => !!x)
  return (
    <section aria-label="What the web knows about this site" className={`${BAND} mt-6`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">What the web knows about this site</h2>
        <p className="mt-0.5 text-sm text-pretty text-fg-3">From open sources. Nothing to fix here.</p>
      </div>
      <div className={`grid gap-1 ${web.since && said.length ? 'lg:grid-cols-2' : ''}`}>
        {web.since && <Years web={web} />}
        {said.length > 0 && (
          <div className="grid gap-1">
            {said.map((s) => (
              <article key={s.id} className={`${SURFACE} px-5 py-4`}>
                <h3 className="text-md font-medium text-fg-1">{s.what(`${s.m.n.toLocaleString()}${s.m.more ? ' or more' : ''} ${s.m.n === 1 ? s.one : s.many}`, s.m.n === 1)}</h3>
                <ul className="mt-1.5 flex flex-col">
                  {s.m.top.map((t) => (
                    <li key={t.url}>
                      <a href={t.url} target="_blank" rel="noopener noreferrer" className="group flex min-h-8 items-center gap-2 text-md text-fg-2 hover-fine:text-fg-1">
                        <span className="min-w-0 truncate">{t.title}</span>
                        {t.note && <span className="shrink-0 text-sm whitespace-nowrap text-fg-4">{t.note}</span>}
                        <ArrowUpRight aria-hidden className="size-3.5 shrink-0 text-fg-4" strokeWidth={1.75} />
                      </a>
                    </li>
                  ))}
                </ul>
              </article>
            ))}
          </div>
        )}
      </div>
    </section>
  )
}

function Years({ web }: { web: WebFacts }) {
  const years = web.years ?? []
  const from = years[0]?.year ?? 0
  const to = years[years.length - 1]?.year ?? 0
  const all = Array.from({ length: to - from + 1 }, (_, i) => years.find((y) => y.year === from + i) ?? { year: from + i, seen: 0, changed: 0 })
  const most = Math.max(1, ...all.map((y) => y.changed))
  const every = Math.ceil(all.length / 6)
  // bars that are all the same height, or only one or two of them, say nothing
  const whole = all.slice(1, -1).map((y) => y.changed)
  const tells = whole.length > 1 && Math.max(...whole) - Math.min(...whole) > 2
  return (
    <article className={`${SURFACE} overflow-hidden`}>
      <Poster {...LOOK.found} className="m-1 flex h-[calc(100%-8px)] min-h-[116px] flex-col justify-between gap-6 rounded-[6px] p-5">
        <div>
          <h3 className="text-[26px] leading-8 font-semibold tracking-[-0.025em]">On the web since {month(web.since!)}</h3>
          <p className="mt-1 text-md text-pretty">{web.domain && web.domain < web.since! ? `The name was registered in ${month(web.domain)}. ` : ''}{!!web.rank && `By how many sites lead to it, it is number ${web.rank.toLocaleString()} on the web. `}{tells && 'Taller years are ones its homepage changed more.'}</p>
        </div>
        {tells && <div>
          <div className="flex h-[84px] items-end gap-[3px]" role="img" aria-label={all.map((y) => `${y.year}: changed in ${y.changed} months`).join(', ')}>
            {all.map((y) => (
              <span key={y.year} title={y.seen ? `${y.year}: its homepage had changed in ${y.changed} of ${y.seen} months` : `${y.year}: no copies kept`} className="min-w-[3px] flex-1 rounded-t-[3px]" style={{ height: y.seen ? `${Math.max(7, (y.changed / most) * 100)}%` : 3, background: y.seen ? 'var(--p-mark)' : 'var(--p-rest)' }} />
            ))}
          </div>
          <div className="mt-1.5 flex gap-[3px] text-[12px] tabular-nums" aria-hidden>
            {all.map((y, i) => (
              <span key={y.year} className="min-w-0 flex-1 overflow-visible text-center whitespace-nowrap">
                {i % every === 0 ? y.year : ''}
              </span>
            ))}
          </div>
        </div>}
      </Poster>
    </article>
  )
}

/** checked again: what was put right since */
export function SinceLast({ since }: { since?: Since }) {
  if (!since || (!since.fixed.length && !since.new.length)) return null
  const n = since.fixed.length
  return (
    <section aria-label="Since the last check" className={`${BAND} mb-4`}>
      <div className={`${SURFACE} overflow-hidden`}>
        <Poster {...(n ? LOOK.converted : PLAIN)} className="m-1 flex flex-wrap items-start gap-x-10 gap-y-4 rounded-[6px] px-5 py-4">
          <p className="text-[26px] leading-8 font-semibold tracking-[-0.025em]">
            {n ? `${n} fixed` : `${since.new.length} new`}
            <span className="block text-md font-normal tracking-normal">since {day(since.at)}</span>
          </p>
          <ul className="flex min-w-[240px] flex-1 flex-col gap-1.5 text-md">
            {since.fixed.map((f) => (
              <li key={f.id} className="flex items-start gap-2.5">
                <Check aria-hidden className="mt-0.5 size-4 shrink-0" strokeWidth={2.5} />
                <span className="text-pretty">{f.title}</span>
              </li>
            ))}
            {since.new.map((f) => (
              <li key={f.id} className="flex items-start gap-2.5">
                <Plus aria-hidden className="mt-0.5 size-4 shrink-0" strokeWidth={2.5} />
                <span className="text-pretty">New: {f.title}</span>
              </li>
            ))}
          </ul>
        </Poster>
      </div>
    </section>
  )
}
