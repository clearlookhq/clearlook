import { ArrowUpRight } from 'lucide-react'
import { LOOK, Poster } from './Poster'
import { BAND, SURFACE } from './Verdict'
import { day as date, type Tally, type Weeks } from './types'

/* ─────────────────────────────────────────────────────────
 * WEEK BY WEEK
 *   by name   one bar a week: how often Google showed the site to people
 *             who typed its name
 *   others    the searches without its name, and where it stood
 *   links     sites that sent someone for the first time
 *   Only what there is. A part with nothing to show is left out
 *   (internal/diagnosis/weeks.go).
 * ───────────────────────────────────────────────────────── */

const day = (week: string) => date(`${week}T12:00:00`)
const n = (v: number) => Math.round(v).toLocaleString()
const times = (v: number) => `${n(v)} ${Math.round(v) === 1 ? 'time' : 'times'}`

/** how a week compares with the one before, in words; small numbers move by chance, so they say nothing */
function moved(now: Tally, was?: Tally) {
  if (!was || Math.max(now.shown, was.shown) < 30) return ''
  if (Math.abs(now.shown - was.shown) < 0.1 * Math.max(was.shown, 1)) return 'About the same as the week before.'
  return `${now.shown > was.shown ? 'Up' : 'Down'} from ${n(was.shown)} the week before.`
}

export function Weekly({ weeks: w }: { weeks?: Weeks }) {
  if (!w) return null
  const names = w.names ?? []
  const last = names.at(-1)
  const most = Math.max(1, ...names.map((x) => x.own.shown))
  const fresh = w.new ?? []
  const links = w.links ?? []
  if (!last && !links.length) return null
  const top = Object.entries(links.at(-1)?.sites ?? {})
    .sort((a, b) => b[1] - a[1])
    .slice(0, 5)
  const sent = fresh.length ? fresh.slice(0, 5).map((l) => ({ host: l.host, n: l.visits, note: `week of ${day(l.week)}` })) : top.map(([host, v]) => ({ host, n: v, note: 'last week' }))
  return (
    <section aria-label="Week by week" className={`${BAND} mt-6`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">Week by week</h2>
        <p className="mt-0.5 text-sm text-pretty text-fg-3">{last ? 'From your Search Console and your visits. Google leaves out searches only a few people make.' : 'From your visits.'}</p>
      </div>
      <div className={`grid gap-1 ${last && (last.top.length > 0 || sent.length > 0) ? 'lg:grid-cols-2' : ''}`}>
        {last && (
          <article className={`${SURFACE} overflow-hidden`}>
            <Poster {...LOOK.found} className="m-1 flex h-[calc(100%-8px)] min-h-[200px] flex-col justify-between gap-6 rounded-[6px] p-5">
              <div>
                <h3 className="text-[26px] leading-8 font-semibold tracking-[-0.025em] text-balance">
                  {last.own.shown ? `Seen ${times(last.own.shown)} in a week by people who typed your name` : 'Nobody we can see typed your name last week'}
                </h3>
                <p className="mt-1 text-md text-pretty">
                  {last.own.shown > 0 && `${n(last.own.clicks)} of those led to a visit. `}
                  {moved(last.own, names.at(-2)?.own)}
                </p>
              </div>
              {names.length > 1 && (
                <div>
                  <div className="flex h-[84px] items-end gap-1.5" role="img" aria-label={names.map((x) => `Week of ${day(x.week)}: ${times(x.own.shown)}`).join(', ')}>
                    {names.map((x, i) => (
                      <span
                        key={x.week}
                        title={`Week of ${day(x.week)}: ${times(x.own.shown)}`}
                        className="min-w-0 flex-1 rounded-t-[4px]"
                        style={{ height: x.own.shown ? `${Math.max(6, (x.own.shown / most) * 100)}%` : 3, background: i === names.length - 1 ? 'var(--p-mark)' : 'var(--p-rest)' }}
                      />
                    ))}
                  </div>
                  <div className="mt-1.5 flex justify-between text-[12px] tabular-nums" aria-hidden>
                    <span>{day(names[0]!.week)}</span>
                    <span>{day(last.week)}</span>
                  </div>
                </div>
              )}
            </Poster>
          </article>
        )}
        {((last?.top.length ?? 0) > 0 || sent.length > 0) && (
          <div className="grid content-start gap-1">
            {last && last.top.length > 0 && (
              <article className={`${SURFACE} px-5 py-4`}>
                <h3 className="text-md font-medium text-fg-1">Seen {times(last.rest.shown)} without your name</h3>
                <ul className="mt-1.5 flex flex-col">
                  {last.top.map((t) => (
                    <li key={t.q} className="flex min-h-8 items-center gap-3 text-md">
                      <span className="min-w-0 flex-1 truncate text-fg-2" title={t.q}>
                        {t.q}
                      </span>
                      <span className="shrink-0 text-sm whitespace-nowrap text-fg-3 tabular-nums">
                        {t.was && Math.abs(t.was - (t.place ?? 0)) >= 1 ? `${t.was > (t.place ?? 0) ? 'up' : 'down'} from ${Math.round(t.was)} to ` : 'at number '}
                        <span className="font-medium text-fg-1">{Math.max(1, Math.round(t.place ?? 1))}</span>
                      </span>
                    </li>
                  ))}
                </ul>
              </article>
            )}
            {sent.length > 0 && (
              <article className={`${SURFACE} px-5 py-4`}>
                <h3 className="text-md font-medium text-fg-1">{fresh.length ? `${fresh.length === 1 ? 'A site' : `${fresh.length} sites`} sent you people for the first time` : 'Sites that sent you people'}</h3>
                <ul className="mt-1.5 flex flex-col">
                  {sent.map((s) => (
                    <li key={s.host}>
                      <a href={`https://${s.host}`} target="_blank" rel="noopener noreferrer" className="flex min-h-8 items-center gap-2 text-md text-fg-2 hover-fine:text-fg-1">
                        <span className="min-w-0 truncate">{s.host}</span>
                        <ArrowUpRight aria-hidden className="size-3.5 shrink-0 text-fg-4" strokeWidth={1.75} />
                        <span className="ml-auto shrink-0 text-sm whitespace-nowrap text-fg-3 tabular-nums">
                          {n(s.n)} {s.n === 1 ? 'visit' : 'visits'}
                          <span className="max-sm:hidden">, {s.note}</span>
                        </span>
                      </a>
                    </li>
                  ))}
                </ul>
              </article>
            )}
          </div>
        )}
      </div>
    </section>
  )
}
