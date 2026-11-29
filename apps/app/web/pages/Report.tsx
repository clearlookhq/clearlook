import { motion } from 'motion/react'
import { Loading } from '../components/Loading'
import { ArrowDownRight, ArrowUpRight, Filter, Repeat, TrendingUp } from 'lucide-react'
import { useResource, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { PRESETS, type Preset } from '../lib/dates'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { DateRange } from '../components/DateRange'
import { SubscribeButton } from '../components/Subscribe'

/* ─────────────────────────────────────────────────────────
 * REPORT (PRD 10.11): a dashboard written up, as a page
 *   head       today's date and the period, a headline and a
 *              summary, written from the numbers (server:
 *              dashboardReport); no document card round it
 *   stats      up to three insights on our grey band of white
 *              cards (the People overview): name, number, change
 *   takeaways  a rule down the left, a sentence, then the detail
 *   table      every insight now and before, the shared table
 *   key        the one sentence to remember, plain
 *   stops      for a funnel, where people stop, as one split bar
 *   motion     sections rise 8px out of a blur, 80ms apart
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const ICON = { trends: TrendingUp, funnels: Filter, retention: Repeat }

type Headline = { value: string; n: number; unit: 'count' | 'percent'; label: string; series: number[]; steps?: { name: string; n: number }[] }
type Item = { id: number; name: string; kind: 'trends' | 'funnels' | 'retention'; now: Headline; before: Headline | null; change: number | null; changeText: string; up: boolean | null }
type Report = { title: string; dashboard: string; period: { label: string }; date: string; summary: string; items: Item[]; takeaways: { title: string; body: string }[]; key: string }

const RANGES = PRESETS.filter((p) => ['7d', '30d', '90d', 'mtd', '12mo'].includes(p.id))

function Rise({ i, children, className = '' }: { i: number; children: React.ReactNode; className?: string }) {
  return (
    <motion.div className={className} initial={{ opacity: 0, y: 8, filter: 'blur(4px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.45, ease: EASE, delay: i * 0.08 }}>
      {children}
    </motion.div>
  )
}

export function ReportView({ project, id }: { project: Project; id: number }) {
  const { search } = useLocation()
  const preset = ((new URLSearchParams(search).get('range') as Preset | null) ?? '7d') as Preset
  const r = useResource<Report>(`/api/projects/${project.id}/dashboards/${id}/report?range=${encodeURIComponent(preset)}`)
  const rep = r.data
  const stats = rep?.items.slice(0, 3) ?? []
  const funnel = rep?.items.find((x) => x.kind === 'funnels' && x.now.steps && x.now.steps.length > 1)
  return (
    <div className="pb-24">
      <div className="flex h-12 items-center gap-1 border-b border-[var(--neutral-5)] pr-3 pl-2.5 text-base sm:pr-5 sm:pl-4.5">
        <nav aria-label="Breadcrumb" className="flex min-w-0 flex-1 items-center gap-1">
          <button onClick={() => navigate(`/p/${project.id}/dashboards`)} className="press shrink-0 rounded-[6px] px-1.5 py-1 text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            Dashboards
          </button>
          <span className="text-fg-4">/</span>
          <button onClick={() => navigate(`/p/${project.id}/dashboards/${id}`)} className="press min-w-0 truncate rounded-[6px] px-1.5 py-1 text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            {rep?.dashboard ?? 'Dashboard'}
          </button>
          <span className="text-fg-4">/</span>
          <span className="px-1.5 text-fg-1" aria-current="page">
            Report
          </span>
        </nav>
        <DateRange tz={project.timezone} value={preset} onChange={(v) => setParams({ range: v === '7d' ? null : v })} options={RANGES} />
        {rep && <SubscribeButton project={project} type="dashboard" id={id} name={rep.dashboard} />}
      </div>

      <div className="mx-auto w-full max-w-[880px] px-4 pt-10 sm:px-8">
        {r.error && <ErrorNote error={r.error} />}
        {!rep && !r.error && (
          <Loading label="Putting the report together" />
        )}
        {rep && (
          <>
            <Rise i={0}>
              <p className="tabular flex flex-wrap items-center gap-x-2 text-sm text-fg-3">
                <span className="rounded-[6px] bg-[var(--neutral-3)] px-1.5 leading-6 text-fg-2">{rep.date}</span>
                <span>{rep.period.label}</span>
              </p>
              <h1 className="mt-4 text-3xl leading-[1.15] font-medium tracking-[-0.02em] text-balance text-fg-1">{rep.title}</h1>
              <p className="mt-3 text-lg leading-relaxed text-pretty text-fg-2">{rep.summary}</p>
            </Rise>

            {stats.length > 0 && (
              <Rise i={1} className="mt-10">
                {/* as many columns as there are stats, so the band never shows an empty grey slot */}
                <div className={`grid gap-[3px] rounded-[12px] bg-[var(--neutral-3)] p-[3px] ${['', 'sm:grid-cols-1', 'sm:grid-cols-2', 'sm:grid-cols-3'][stats.length]}`}>
                  {stats.map((x) => {
                    const Icon = ICON[x.kind]
                    return (
                      <div key={x.id} className={`min-w-0 rounded-[9px] ${PANEL} px-4 pt-3.5 pb-3.5`}>
                        <div className="flex items-center gap-1.5 truncate text-sm text-fg-3">
                          <Icon className="size-3.5 shrink-0 text-fg-4" />
                          {x.name}
                        </div>
                        <div className="tabular mt-1.5 text-2xl leading-8 tracking-[-0.01em] text-fg-1">{x.now.value}</div>
                        <div className="mt-1 flex h-5 items-center gap-1 truncate text-sm">
                          {x.up !== null ? (
                            <>
                              <span className={`flex items-center gap-0.5 ${x.up ? 'text-positive-text' : 'text-danger-text'}`}>
                                {x.up ? <ArrowUpRight className="size-3.5" /> : <ArrowDownRight className="size-3.5" />}
                                <span className="tabular">{x.changeText}</span>
                              </span>
                              <span className="truncate text-fg-4">vs the period before</span>
                            </>
                          ) : (
                            <span className="text-fg-4">{x.change === null ? 'No earlier data' : 'Same as the period before'}</span>
                          )}
                        </div>
                      </div>
                    )
                  })}
                </div>
              </Rise>
            )}

            {rep.takeaways.length > 0 && (
              <Rise i={2} className="mt-12">
                <h2 className="text-md text-fg-1">What changed</h2>
                <div className="mt-4 flex flex-col gap-6">
                  {rep.takeaways.map((t) => (
                    <div key={t.title} className="border-l-2 border-[var(--neutral-5)] pl-4">
                      <h3 className="text-md font-medium text-fg-1">{t.title}</h3>
                      <p className="mt-1 text-md leading-relaxed text-pretty text-fg-3">{t.body}</p>
                    </div>
                  ))}
                </div>
              </Rise>
            )}

            {funnel?.now.steps && (
              <Rise i={3} className="mt-12">
                <Stops item={funnel} />
              </Rise>
            )}

            {!rep.items.length && <EmptyState art="report" title="Nothing to report yet" body="Add saved insights to this dashboard and its report writes itself." />}
            {rep.items.length > 0 && (
              <Rise i={4} className="mt-12">
                <h2 className="mb-3 text-md text-fg-1">Every insight</h2>
                <DataTable
                  caption="Every insight, now and before"
                  maxHeight={100_000}
                  rows={rep.items}
                  rowKey={(x) => String(x.id)}
                  onRowClick={(x) => navigate(`/p/${project.id}/insights?${x.kind === 'trends' ? '' : `kind=${x.kind}&`}insight=${x.id}`)}
                  rowLabel={(x) => `Open ${x.name}`}
                  columns={[
                    { key: 'n', label: 'Insight', width: '2fr', cell: (x) => <span className="text-fg-1">{x.name}</span> },
                    { key: 'a', label: 'Now', cell: (x) => <span className="text-fg-1">{x.now.value}</span> },
                    { key: 'b', label: 'Before', cell: (x) => <span className="text-fg-3">{x.before && x.change !== null ? x.before.value : ''}</span> },
                    { key: 'c', label: 'Change', cell: (x) => <span className={x.up === null ? 'text-fg-3' : x.up ? 'text-positive-text' : 'text-danger-text'}>{x.change === null ? '' : x.up === null ? 'No change' : x.changeText}</span> },
                  ]}
                />
              </Rise>
            )}

            <Rise i={5} className="mt-12">
              <h2 className="text-md text-fg-1">Key takeaway</h2>
              <p className="mt-2 text-lg leading-relaxed text-pretty text-fg-2">{rep.key}</p>
            </Rise>
          </>
        )}
      </div>
    </div>
  )
}

/** where people stop in a funnel: one split bar, then a row per part */
function Stops({ item }: { item: Item }) {
  const steps = item.now.steps!
  const first = steps[0].n || 1
  const parts = [
    ...steps.slice(1).map((s, k) => ({ name: `Stopped before ${s.name}`, n: steps[k].n - s.n })),
    { name: 'Finished', n: steps[steps.length - 1].n },
  ].filter((p) => p.n > 0)
  // finished in the accent; each lost part a paler, striped step of it (the funnel bars' language)
  const tone = (k: number, last: boolean) =>
    last
      ? { backgroundColor: 'var(--accent)' }
      : { backgroundColor: `color-mix(in oklab, var(--accent) ${Math.max(14, 34 - k * 10)}%, var(--panel))`, backgroundImage: 'repeating-linear-gradient(115deg, oklch(1 0 0 / 0.35) 0 1.5px, transparent 1.5px 7px)' }
  return (
    <div>
      <h2 className="text-md text-fg-1">Where people stop in {item.name.toLowerCase()}</h2>
      <div className="mt-3 rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
      <div className={`rounded-[9px] ${PANEL} px-4 pt-4 pb-1`}>
      <div className="flex h-8 gap-[3px] overflow-hidden rounded-[6px]" role="img" aria-label={parts.map((p) => `${p.name}: ${p.n}`).join(', ')}>
        {parts.map((p, k) => (
          <motion.span
            key={p.name}
            className="h-full first:rounded-l-[8px] last:rounded-r-[8px]"
            style={tone(k, k === parts.length - 1)}
            initial={{ flexGrow: 0 }}
            animate={{ flexGrow: p.n }}
            transition={{ duration: 0.6, ease: EASE, delay: 0.1 + k * 0.05 }}
          />
        ))}
      </div>
      <ul className="mt-4">
        {parts.map((p, k) => (
          <li key={p.name} className="flex h-12 items-center gap-3 border-b border-[var(--neutral-5)] text-md last:border-b-0">
            <span className="size-2.5 rounded-[3px]" style={tone(k, k === parts.length - 1)} />
            <span className="min-w-0 flex-1 truncate text-fg-2">{p.name}</span>
            <span className="tabular text-fg-1">
              {p.n.toLocaleString()} <span className="text-fg-3">people · {Math.round((100 * p.n) / first)}%</span>
            </span>
          </li>
        ))}
      </ul>
      </div>
      </div>
    </div>
  )
}
