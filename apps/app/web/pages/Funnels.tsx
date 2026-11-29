import { Editor as CohortEditor } from './Cohorts'
import { cohortBreakdowns, peopleOptions, useCohorts } from '../lib/cohorts'
import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ArrowRight, BarChart3, Clock, Download, Layers, LineChart, Table2, X } from 'lucide-react'
import { funnelSpec, FUNNEL_DEFAULT, type Dimension, type FunnelDef, type FunnelOrder } from '@platform/query'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { useQuery, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { PRESETS, rangeFor, type Preset } from '../lib/dates'
import { DateRange } from '../components/DateRange'
import { defaultEvents, eventLabel, eventOptions, isBuiltIn } from '../lib/eventNames'

import { countryName, flag } from '../lib/geo'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { TimeChart } from '../components/TimeChart'
import { ChartCard } from '../components/ChartCard'
import { PersonPanel } from '../components/PersonPanel'
import { AddRow, Group, Row, RowIcon } from '../components/Panel'

/* ─────────────────────────────────────────────────────────
 * FUNNELS (PRD 10.4)
 * The question on the left, the answer in one sentence, then
 * the steps. Every bar has two parts you can click: the people
 * who got there, and the people who were lost on the way.
 *
 *   bars     grow from the floor, 0.5s, iOS curve, 60ms apart
 *   people   the list opens under the chart, never a modal
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

type Step = { events: string[] }
type Overall = { steps: number[]; median_s: number[]; p90_s: number[] }
type Picked = { step: number; outcome: 'converted' | 'dropped' }
type Exclusion = { events: string[]; from: number; to: number }

const HIST = ['Under 10s', '10s to 30s', '30s to 1m', '1m to 2m', '2m to 5m', '5m to 15m', '15m to 1h', '1h to 6h', '6h to 1 day', '1 to 3 days', '3 to 7 days', 'Over 7 days']

const WINDOWS: { id: string; label: string; s: number }[] = [
  { id: '1h', label: 'Within 1 hour', s: 3600 },
  { id: '1d', label: 'Within 1 day', s: 86400 },
  { id: '7d', label: 'Within 7 days', s: 7 * 86400 },
  { id: '14d', label: 'Within 14 days', s: 14 * 86400 },
  { id: '30d', label: 'Within 30 days', s: 30 * 86400 },
  { id: '90d', label: 'Within 90 days', s: 90 * 86400 },
]
const ORDERS: { id: FunnelOrder; label: string; group: string }[] = [
  { id: 'sequential', label: 'In order', group: 'Order' },
  { id: 'strict_order', label: 'In order, nothing between', group: 'Order' },
  { id: 'strict_increase', label: 'In order, never at once', group: 'Order' },
  { id: 'strict_dedup', label: 'In order, repeats stop it', group: 'Order' },
  { id: 'any', label: 'Any order', group: 'No order' },
]
const CONVERSIONS = [
  { id: 'first' as const, label: 'Once, their first run' },
  { id: 'every' as const, label: 'Every time they finish' },
]
const UNITS = [
  { id: 'person' as const, label: 'People' },
  { id: 'session' as const, label: 'Visits' },
]
const BREAKDOWNS: { id: Dimension | 'none'; label: string }[] = [
  { id: 'none', label: 'No breakdown' },
  { id: 'channel', label: 'Channel' },
  { id: 'referrer_domain', label: 'Referrer' },
  { id: 'country_code', label: 'Country' },
  { id: 'device_type', label: 'Device' },
  { id: 'browser', label: 'Browser' },
  { id: 'utm_campaign', label: 'Campaign' },
]

const pct = (a: number, b: number) => (b ? (100 * a) / b : 0)
const fmtPct = (n: number) => `${n >= 10 || n === 0 ? Math.round(n) : n.toFixed(1)}%`
export function fmtDur(s: number) {
  if (!s) return ''
  if (s < 60) return `${Math.round(s)}s`
  if (s < 3600) return `${Math.floor(s / 60)}m ${String(Math.round(s % 60)).padStart(2, '0')}s`
  if (s < 86400) return `${Math.floor(s / 3600)}h ${String(Math.round((s % 3600) / 60)).padStart(2, '0')}m`
  return `${Math.floor(s / 86400)}d ${Math.round((s % 86400) / 3600)}h`
}
const stepName = (s: Step) => s.events.filter(Boolean).map(eventLabel).join(' or ')

export { funnelSpec, FUNNEL_DEFAULT, type FunnelDef }

export function FunnelsView({ project, switcher, saved, onDef }: { project: Project; switcher: ReactNode; saved?: Partial<FunnelDef>; onDef?: (d: FunnelDef) => void }) {
  const init = { ...FUNNEL_DEFAULT, ...saved }
  const names = useQuery<{ event: string; total: number }[][]>(project.id, { kind: 'event_names' })
  const events = eventOptions(names.data?.[0] ?? [])
  const [steps, setSteps] = useState<Step[]>(saved?.steps ?? [{ events: [''] }, { events: [''] }])
  // a new funnel starts from events this project really sends: a page view first, a sign-up last
  const seeded = useRef(!!saved?.steps)
  useEffect(() => {
    if (seeded.current || !names.data) return
    seeded.current = true
    const { pageview, signup } = defaultEvents(names.data[0] ?? [])
    setSteps([{ events: [pageview ?? ''] }, { events: [signup && signup !== pageview ? signup : ''] }])
  }, [names.data])
  const ready = steps.every((s) => s.events.length > 0 && s.events.every(Boolean))
  const [preset, setPreset] = useState<Preset>(init.preset)
  const [win, setWin] = useState(init.win)
  const [order, setOrder] = useState<FunnelOrder>(init.order)
  // people, visits, or accounts of a type ("account:company")
  const [unit, setUnit] = useState<string>(init.unit)
  const types = useQuery<{ type: string }[][]>(project.id, { kind: 'account_types' })
  const unitOptions = [...UNITS, ...(types.data?.[0] ?? []).map((t) => ({ id: `account:${t.type}`, label: `${t.type[0].toUpperCase()}${t.type.slice(1)} accounts` }))]
  const accountType = unit.startsWith('account:') ? unit.slice(8) : undefined
  const [breakdown, setBreakdown] = useState<Dimension | 'none'>(init.breakdown)
  const [people, setPeople] = useState(init.people ?? '')
  const cohortList = useCohorts(project).data?.cohorts ?? []
  const [view, setView] = useState<'steps' | 'trend' | 'time' | 'table'>(init.view)
  const [picked, setPicked] = useState<Picked | null>(null)
  const [exclusions, setExclusions] = useState<Exclusion[]>(init.exclusions)
  const [conversions, setConversions] = useState<'first' | 'every'>(init.conversions)
  const [person, setPerson] = useState<string | null>(null)
  const [peers, setPeers] = useState<string[]>([])

  const range = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const def: FunnelDef = { steps, preset, win, order, unit, breakdown, view, exclusions, conversions, people }
  const defKey = JSON.stringify(def)
  useEffect(() => onDef?.(def), [defKey])
  const { kind: _k, ...spec } = funnelSpec(def, range)
  const q = useQuery<[Overall[], { t: string; entered: number; converted: number }[], { b: number; people: number }[], (Overall & { key: string })[]?]>(project.id, ready ? { kind: 'funnel', ...spec } : null)
  const bd = q.data?.[3]

  const all = ready ? q.data?.[0]?.[0] : undefined
  const counts = all?.steps.map(Number) ?? []
  const n = steps.length
  const first = counts[0] ?? 0
  const last = counts[n - 1] ?? 0
  const who = unit === 'person' ? 'people' : accountType ? `${accountType} accounts` : 'visits'
  const winLabel = WINDOWS.find((w) => w.id === win)!.label.toLowerCase()

  // the step where most are lost, said in words
  let worst = -1
  let worstLoss = 0
  for (let i = 1; i < counts.length; i++) {
    const loss = 100 - pct(counts[i], counts[i - 1])
    if (counts[i - 1] && loss > worstLoss) (worst = i), (worstLoss = loss)
  }
  const sentence = !ready
    ? !steps[0]?.events.every(Boolean)
      ? 'Pick your first step.'
      : 'Pick the step people should reach next.'
    : !all
    ? ''
    : !first
      ? `Nobody did ${stepName(steps[0])} in this range.`
      : `${fmtPct(pct(last, first))} of ${who} who did ${stepName(steps[0])} went on to ${stepName(steps[n - 1])} ${winLabel}.`
  const lost = worst > 0 ? `Most are lost before step ${worst + 1}: ${fmtPct(worstLoss)} of those who reached step ${worst} stop there.` : ''

  const update = (next: Step[]) => {
    setSteps(next)
    setPicked(null)
  }
  const stepOpts = steps.map((_, i) => ({ id: String(i + 1), label: `Step ${i + 1}` }))
  const every = spec.conversions === 'every'
  const pick = (p: Picked) => setPicked((c) => (c && c.step === p.step && c.outcome === p.outcome ? null : p))

  return (
    <div className="mx-auto grid w-full max-w-[1120px] gap-6 px-4 pt-8 pb-16 sm:px-8 lg:grid-cols-[minmax(0,1fr)_320px]">
      {/* the question */}
      <aside
        aria-label="Question"
        className="flex flex-col gap-3 lg:order-2 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-32px)] lg:self-start lg:overflow-y-auto lg:overscroll-contain lg:pb-2 [scrollbar-width:thin]"
      >
        {switcher}

        {/* steps: one row each */}
        <Group title="Steps">
          <ol>
            {steps.map((s, i) => (
              <li key={i} className="group/row flex min-h-10 items-center gap-2 border-b border-[var(--neutral-5)] py-1.5 pr-1.5 pl-3 last:border-b-0">
                <span className="tabular flex size-5 shrink-0 items-center justify-center rounded-[5px] bg-accent-soft text-xs font-medium text-accent-text">{i + 1}</span>
                <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                  {s.events.map((ev, j) => (
                    <span key={j} className="flex min-w-0 items-center gap-1">
                      {j > 0 && <span className="px-0.5 text-sm text-fg-4">or</span>}
                      <PillSelect
                        size="sm"
                        label={`Step ${i + 1} event${j ? ` ${j + 1}` : ''}`}
                        value={ev}
                        placeholder={i === 0 ? 'Pick your first step' : 'Pick the next step'}
                        title={isBuiltIn(ev) ? ev : undefined}
                        onChange={(v) => update(steps.map((x, k) => (k === i ? { events: x.events.map((e, m) => (m === j ? v : e)) } : x)))}
                        options={events.length ? events : ev ? [{ id: ev, label: eventLabel(ev) }] : []}
                      />
                      {j > 0 && (
                        <RowIcon label={`Remove ${eventLabel(ev)} from step ${i + 1}`} onClick={() => update(steps.map((x, k) => (k === i ? { events: x.events.filter((_, m) => m !== j) } : x)))}>
                          <X />
                        </RowIcon>
                      )}
                    </span>
                  ))}
                </div>
                <span className="flex shrink-0 items-center opacity-0 transition-opacity duration-150 group-hover/row:opacity-100 group-focus-within/row:opacity-100 [@media(hover:none)]:opacity-100">
                  {s.events.length < 10 && (
                    <button
                      aria-label={`Add another event to step ${i + 1}`}
                      title="Or another event"
                      onClick={() => update(steps.map((x, k) => (k === i ? { events: [...x.events, events.find((e) => !x.events.includes(e.id))?.id ?? x.events[0]] } : x)))}
                      className="hit h-6 rounded-[6px] px-1.5 text-sm text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1"
                    >
                      + or
                    </button>
                  )}
                  {steps.length > 2 && (
                    <RowIcon label={`Remove step ${i + 1}`} onClick={() => update(steps.filter((_, j) => j !== i))}>
                      <X />
                    </RowIcon>
                  )}
                </span>
              </li>
            ))}
          </ol>
          {steps.length < 20 && (
            <AddRow onClick={() => update([...steps, { events: [events.find((e) => !steps.some((s) => s.events.includes(e.id)))?.id ?? '$pageview'] }])}>Add step</AddRow>
          )}
        </Group>

        {/* options: inspector rows */}
        <Group title="Options">
          <Row label="Window">
            <PillSelect size="sm" align="end" label="Conversion window" value={win} onChange={(v) => (setWin(v), setPicked(null))} options={WINDOWS} />
          </Row>
          <Row label="Order">
            <PillSelect size="sm" align="end" label="Step order" value={order} onChange={(v) => (setOrder(v), setPicked(null))} options={ORDERS} />
          </Row>
          <Row label="Count">
            <PillSelect size="sm" align="end" label="Count" value={unit} onChange={(v) => (setUnit(v), setPicked(null))} options={unitOptions} />
          </Row>
          <Row label={unit === 'person' ? 'Each person' : accountType ? 'Each account' : 'Each visit'}>
            <PillSelect size="sm" align="end" label="Count each" value={spec.conversions} onChange={(v) => (setConversions(v), v === 'every' && setOrder('sequential'), setPicked(null))} options={CONVERSIONS} />
          </Row>
          <Row label="Break down">
            <PillSelect size="sm" align="end" label="Break down by, from the first step" value={breakdown} onChange={setBreakdown} options={[...BREAKDOWNS, ...(cohortBreakdowns(cohortList) as never[])]} />
          </Row>
          <Row label="People">
            <PillSelect size="sm" align="end" label="Only these people" value={people} onChange={setPeople} options={peopleOptions(cohortList)} />
          </Row>
        </Group>

        {/* exclusions: one sentence per row */}
        <Group title="Leave out anyone who">
          {exclusions.map((e, i) => (
            <div key={i} className="group/row flex min-h-10 flex-wrap items-center gap-1 border-b border-[var(--neutral-5)] py-1.5 pr-1.5 pl-3 text-sm text-fg-3">
              did
              <PillSelect
                size="sm"
                label={`Exclusion ${i + 1} event`}
                value={e.events[0]}
                title={isBuiltIn(e.events[0]) ? e.events[0] : undefined}
                onChange={(v) => (setExclusions(exclusions.map((x, j) => (j === i ? { ...x, events: [v] } : x))), setPicked(null))}
                options={events.length ? events : [{ id: e.events[0], label: eventLabel(e.events[0]) }]}
              />
              from
              <PillSelect size="sm" label={`Exclusion ${i + 1} from step`} value={String(e.from)} onChange={(v) => setExclusions(exclusions.map((x, j) => (j === i ? { ...x, from: Number(v), to: Math.max(x.to, Number(v) + 1) } : x)))} options={stepOpts.slice(0, -1)} />
              to
              <PillSelect size="sm" label={`Exclusion ${i + 1} to step`} value={String(Math.min(e.to, steps.length))} onChange={(v) => setExclusions(exclusions.map((x, j) => (j === i ? { ...x, to: Number(v) } : x)))} options={stepOpts.filter((o) => Number(o.id) > e.from)} />
              <span className="flex-1" />
              <RowIcon label={`Remove exclusion ${i + 1}`} onClick={() => (setExclusions(exclusions.filter((_, j) => j !== i)), setPicked(null))}>
                <X />
              </RowIcon>
            </div>
          ))}
          {exclusions.length < 5 && (
            <AddRow onClick={() => setExclusions([...exclusions, { events: [events.find((x) => !steps.some((s) => s.events.includes(x.id)))?.id ?? '$pageleave'], from: 1, to: steps.length }])}>
              Add exclusion
            </AddRow>
          )}
        </Group>
      </aside>

      {/* the answer */}
      <section className="min-w-0">
        <div className="flex min-h-9 flex-wrap items-center gap-2">
          <DateRange tz={project.timezone} value={preset} onChange={(v) => (setPreset(v), setPicked(null))} options={PRESETS.filter((p) => p.id !== '30m')} />
          <span className="flex-1" />
          <IconToggle
            value={view}
            onChange={setView}
            items={[
              { id: 'steps', label: 'Steps', icon: <BarChart3 /> },
              { id: 'trend', label: 'Trend', icon: <LineChart /> },
              { id: 'time', label: 'Time', icon: <Clock /> },
              { id: 'table', label: 'Table', icon: <Table2 /> },
            ]}
          />
        </div>
        <p className="mt-6 text-xl text-pretty text-fg-1" aria-live="polite">
          {sentence || ' '}
        </p>
        {lost && <p className="mt-1 text-md text-fg-3">{lost}</p>}
        <p className="mt-1 text-sm text-fg-4">
          {every ? 'Every finished run counts, so one person can count several times.' : 'Each person counts once, from their first entry.'} People who enter near the end of the range still get the whole window to finish.
        </p>
        {q.error && <ErrorNote error={q.error} />}

        {all && first > 0 && view === 'steps' && <Bars steps={steps} counts={counts} overall={all} who={who} picked={picked} onPick={pick} />}
        {all && first > 0 && view === 'trend' && (
          <Trend rows={q.data?.[1] ?? []} range={range} tz={project.timezone} who={who} />
        )}
        {all && first > 0 && view === 'time' && <Histogram rows={q.data?.[2] ?? []} steps={steps} who={who} />}
        {all && first > 0 && view === 'table' && <StepTable steps={steps} overall={all} who={who} />}

        <AnimatePresence initial={false}>
          {picked && (
            <People key={`${picked.step}-${picked.outcome}`} project={project} spec={spec} picked={picked} steps={steps} who={who} onClose={() => setPicked(null)} onOpen={(id, ids) => (accountType ? navigate(`/p/${project.id}/people/account/${encodeURIComponent(accountType)}/${encodeURIComponent(id)}`) : (setPerson(id), setPeers(ids)))} />
          )}
        </AnimatePresence>
        {all && first > 0 && <Correlation key={JSON.stringify(spec)} project={project} spec={spec} who={who} />}
        <AnimatePresence>{person && <PersonPanel projectId={project.id} id={person} ids={peers} onMove={setPerson} unit={unit === 'session' ? 'session' : 'person'} tz={project.timezone} onClose={() => setPerson(null)} />}</AnimatePresence>

        {breakdown !== 'none' && bd && bd.length > 0 && (
          <div className="mt-8">
            <h2 className="mb-2 text-md text-fg-2">By {(BREAKDOWNS.find((b) => b.id === breakdown)?.label ?? cohortList.find((c) => `cohort:${c.id}` === breakdown)?.name ?? 'cohort').toLowerCase()}, from the first step</h2>
            <DataTable
              caption="Funnel by breakdown"
              rows={bd}
              rowKey={(r) => r.key || '(none)'}
              columns={[
                {
                  key: 'k',
                  label: BREAKDOWNS.find((b) => b.id === breakdown)?.label ?? 'Cohort',
                  width: '2fr',
                  cell: (r) => <span className="text-fg-1">{breakdown === 'country_code' && r.key ? `${flag(r.key)} ${countryName(r.key)}` : r.key || '(none)'}</span>,
                },
                ...steps.map((s, i) => ({ key: `s${i}`, label: `Step ${i + 1}`, cell: (r: Overall) => Number(r.steps[i]).toLocaleString() })),
                { key: 'c', label: 'Converted', cell: (r) => <span className="text-fg-1">{fmtPct(pct(Number(r.steps[n - 1]), Number(r.steps[0])))}</span> },
              ]}
            />
          </div>
        )}
      </section>
    </div>
  )
}

/* ── steps: one column per step, two clickable parts ───── */

function Bars({ steps, counts, overall, who, picked, onPick }: { steps: Step[]; counts: number[]; overall: Overall; who: string; picked: Picked | null; onPick: (p: Picked) => void }) {
  const first = counts[0] || 1
  const H = 260
  return (
    <div className="mt-6 rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
      <div className="grid gap-[3px]" style={{ gridTemplateColumns: `repeat(${steps.length}, minmax(0, 1fr))` }}>
        {steps.map((s, i) => {
          const c = counts[i] ?? 0
          const prev = i ? counts[i - 1] : c
          const dropped = prev - c
          const on = (o: Picked['outcome']) => picked?.step === i + 1 && picked.outcome === o
          return (
            <div key={i} className="flex min-w-0 flex-col rounded-[9px] bg-panel p-3.5 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
              <div className="flex items-center gap-2">
                <span className="tabular flex size-5 shrink-0 items-center justify-center rounded-[5px] bg-accent-soft text-xs font-medium text-accent-text">{i + 1}</span>
                <span className="truncate text-md text-fg-1" title={stepName(s)}>
                  {stepName(s)}
                </span>
              </div>
              <div className="tabular mt-3 flex items-baseline gap-2">
                <span className="text-2xl text-fg-1">{c.toLocaleString()}</span>
                <span className="text-base text-fg-3">{fmtPct(pct(c, first))}</span>
              </div>
              <div className="tabular mt-0.5 h-5 text-sm text-fg-3">
                {i > 0 && (
                  <>
                    {fmtPct(pct(c, prev))} of step {i}
                    {overall.median_s[i] ? ` · median ${fmtDur(Number(overall.median_s[i]))}` : ''}
                  </>
                )}
              </div>
              <div className="relative mt-4 flex flex-col justify-end overflow-hidden rounded-[6px] bg-[var(--neutral-2)]" style={{ height: H }}>
                {i > 0 && dropped > 0 && (
                  <motion.button
                    aria-label={`${dropped.toLocaleString()} ${who} lost before step ${i + 1}. Show them`}
                    aria-pressed={on('dropped')}
                    onClick={() => onPick({ step: i + 1, outcome: 'dropped' })}
                    initial={{ height: 0 }}
                    animate={{ height: `${pct(dropped, first)}%` }}
                    transition={{ duration: 0.5, ease: EASE, delay: 0.06 * i + 0.12 }}
                    className="group relative w-full shrink-0 rounded-t-[6px] outline-offset-[-2px]"
                    style={{
                      background: `repeating-linear-gradient(135deg, color-mix(in oklab, var(--danger) ${on('dropped') ? 22 : 12}%, var(--panel)) 0 6px, color-mix(in oklab, var(--danger) ${on('dropped') ? 12 : 5}%, var(--panel)) 6px 12px)`,
                    }}
                  >
                    <span hidden={pct(dropped, first) < 9} className="pointer-events-none absolute inset-x-0 top-2 text-center text-sm text-danger-text opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100 group-aria-pressed:opacity-100">
                      −{dropped.toLocaleString()}
                    </span>
                  </motion.button>
                )}
                <motion.button
                  aria-label={`${c.toLocaleString()} ${who} reached step ${i + 1}. Show them`}
                  aria-pressed={on('converted')}
                  onClick={() => onPick({ step: i + 1, outcome: 'converted' })}
                  initial={{ height: 0 }}
                  animate={{ height: `${pct(c, first)}%` }}
                  transition={{ duration: 0.5, ease: EASE, delay: 0.06 * i }}
                  className="w-full shrink-0 outline-offset-[-2px] transition-[filter] duration-150 hover-fine:brightness-110"
                  style={{
                    background: 'var(--accent)',
                    borderRadius: i === 0 || dropped === 0 ? '6px' : '0 0 6px 6px',
                    boxShadow: on('converted') ? 'inset 0 0 0 2px var(--accent-text), inset 0 0 0 4px var(--panel)' : 'inset 0 1px 0 oklch(1 0 0 / 0.25)',
                  }}
                />
              </div>
            </div>
          )
        })}
      </div>
      <p className="px-3 pt-2 pb-1.5 text-sm text-fg-3">Click a bar to see who got there, or the striped part to see who was lost.</p>
    </div>
  )
}

/* ── conversion over time, by the day people entered ───── */

function Trend({ rows, range, tz, who }: { rows: { t: string; entered: number; converted: number }[]; range: { from: string; to: string; timezone?: string }; tz: string; who: string }) {
  const box = useRef<HTMLDivElement>(null)
  const [hover, setHover] = useState<{ time: number; x: number; y: number } | null>(null)
  const points = rows.map((r) => ({ t: r.t, value: Number(r.entered) ? Math.round(1000 * pct(Number(r.converted), Number(r.entered))) / 1000 : 0 }))
  const days = (Date.parse(range.to) - Date.parse(range.from)) / 86_400_000
  let i = -1
  if (hover) {
    let best = Infinity
    rows.forEach((r, k) => {
      const d = Math.abs(Date.parse(r.t) / 1000 - hover.time)
      if (d < best) (best = d), (i = k)
    })
  }
  const r = i >= 0 ? rows[i] : null
  const title = r ? new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', timeZone: tz }).format(new Date(r.t)) : ''
  return (
    <div className="mt-6">
      <p className="mb-2 text-sm text-fg-3">Share of {who} who finished, by the {days > 92 ? 'week' : 'day'} they entered. Recent days can still convert.</p>
      <div ref={box} className="relative">
        <TimeChart series={[{ id: 'c', label: 'Conversion', points, tone: 'accent' }]} range={range} interval={days > 92 ? 'week' : 'day'} tz={tz} format={(v) => `${v.toFixed(1)}%`} height={280} onHover={setHover} />
        <ChartCard
          hover={r ? hover : null}
          width={box.current?.offsetWidth ?? 0}
          title={title}
          note={days > 92 ? 'that week' : undefined}
          rows={
            r
              ? [
                  { key: 'c', label: 'Finished', color: 'var(--accent)', value: fmtPct(pct(Number(r.converted), Number(r.entered))), on: true },
                  { key: 'e', label: 'Entered', color: 'var(--fg-4)', value: Number(r.entered).toLocaleString() },
                  { key: 'f', label: 'Went all the way', color: 'var(--fg-4)', value: Number(r.converted).toLocaleString() },
                ]
              : []
          }
        />
      </div>
    </div>
  )
}

/* ── what sets finishers apart (PRD 10.4, correlation) ──
 * Finishers against everyone who entered and did not finish.
 * Odds ratio with +1 smoothing; "clear" when |ln OR| is more than
 * twice its standard error, so a pattern from a few people never
 * reads as a finding.
 * ───────────────────────────────────────────────────────── */

type CorrRow = { label: string; s: number; f: number; or: number; clear: boolean }

const DIM_LABEL: Record<string, string> = {
  channel: 'Channel',
  referrer_domain: 'Referrer',
  utm_campaign: 'Campaign',
  country_code: 'Country',
  device_type: 'Device',
  browser: 'Browser',
  os: 'OS',
}

function score(s: number, f: number, S: number, F: number) {
  const or = ((s + 1) / (S - s + 1)) / ((f + 1) / (F - f + 1))
  const se = Math.sqrt(1 / (s + 1) + 1 / (S - s + 1) + 1 / (f + 1) + 1 / (F - f + 1))
  return { or, clear: Math.abs(Math.log(or)) > 2 * se }
}

/** "2.4× more likely"; one sided and huge ratios said in words */
function effect(r: CorrRow) {
  if (!r.f && r.s) return 'Only finishers did this'
  if (!r.s && r.f) return 'None of the finishers did this'
  if (r.or >= 1) return r.or >= 50 ? 'Over 50× more likely' : `${r.or.toFixed(1)}× more likely`
  return 1 / r.or >= 50 ? 'Over 50× less likely' : `${(1 / r.or).toFixed(1)}× less likely`
}

function Correlation({ project, spec, who }: { project: Project; spec: Record<string, unknown>; who: string }) {
  const [on, setOn] = useState(false)
  const [tab, setTab] = useState<'events' | 'properties'>('events')
  const q = useQuery<[{ finished: number; others: number }[], { event: string; s: number; f: number }[], { dimension: string; value: string; s: number; f: number }[]]>(
    project.id,
    on ? ({ kind: 'funnel_correlation', ...spec } as never) : null,
  )
  const S = Number(q.data?.[0]?.[0]?.finished ?? 0)
  const F = Number(q.data?.[0]?.[0]?.others ?? 0)
  const rank = (rows: CorrRow[]) => rows.sort((a, b) => Number(b.clear) - Number(a.clear) || Math.abs(Math.log(b.or)) - Math.abs(Math.log(a.or)))
  const events = rank(
    (q.data?.[1] ?? []).map((r) => ({
      label: r.event.startsWith('$pageview ') ? `Viewed ${r.event.slice(10)}` : eventLabel(r.event),
      s: Number(r.s),
      f: Number(r.f),
      ...score(Number(r.s), Number(r.f), S, F),
    })),
  )
  const props = rank(
    (q.data?.[2] ?? []).map((r) => ({
      label: `${DIM_LABEL[r.dimension] ?? r.dimension} is ${r.dimension === 'country_code' ? `${flag(r.value)} ${countryName(r.value)}` : r.value}`,
      s: Number(r.s),
      f: Number(r.f),
      ...score(Number(r.s), Number(r.f), S, F),
    })),
  )
  const rows = tab === 'events' ? events : props
  const top = rows.find((r) => r.clear)

  return (
    <section className="mt-10" aria-label="What sets finishers apart">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <h2 className="text-lg text-fg-1">What sets finishers apart</h2>
        {on && (
          <div role="tablist" className="flex gap-3 text-md">
            {(['events', 'properties'] as const).map((t) => (
              <button key={t} role="tab" aria-selected={tab === t} onClick={() => setTab(t)} className={tab === t ? 'text-fg-1' : 'text-fg-4 hover-fine:text-fg-2'}>
                {t === 'events' ? 'What they did' : 'Who they are'}
              </button>
            ))}
          </div>
        )}
      </div>
      {!on ? (
        <div className="mt-3 flex flex-wrap items-center gap-3">
          <p className="text-md text-fg-3">Compare the {who} who finished with those who did not: which events and traits make finishing more or less likely.</p>
          <Button size="sm" onClick={() => setOn(true)}>
            Compare them
          </Button>
        </div>
      ) : (
        <>
          {q.error && <ErrorNote error={q.error} />}
          {q.data && (
            <p className="mt-2 text-md text-fg-3">
              {top
                ? `${top.label}: ${effect(top).replace('Only finishers did this', 'only finishers did this').replace('None of the finishers', 'none of the finishers')}${top.s && top.f ? ' to finish' : ''}.`
                : 'Nothing stands out clearly yet. More people would make the differences clearer.'}{' '}
              {S.toLocaleString()} finished, {F.toLocaleString()} did not. Account traits join this once accounts exist.
            </p>
          )}
          {rows.length > 0 && (
            <div className="mt-3">
              <DataTable
                caption={tab === 'events' ? 'Events and finishing' : 'Traits and finishing'}
                maxHeight={520}
                rows={rows}
                rowKey={(r) => r.label}
                columns={[
                  { key: 'l', label: tab === 'events' ? 'Did this' : 'Trait', width: '2fr', cell: (r) => <span className={r.clear ? 'text-fg-1' : 'text-fg-3'}>{r.label}</span> },
                  {
                    key: 'or',
                    label: 'Chance of finishing',
                    width: '1.4fr',
                    cell: (r) => (
                      <span className={!r.clear ? 'text-fg-4' : r.or >= 1 ? 'text-positive-text' : 'text-danger-text'}>
                        {effect(r)}
                        {!r.clear && ' · unclear'}
                      </span>
                    ),
                  },
                  { key: 's', label: 'Of finishers', cell: (r) => `${fmtPct(pct(r.s, S))} · ${r.s.toLocaleString()}` },
                  { key: 'f', label: 'Of the rest', cell: (r) => `${fmtPct(pct(r.f, F))} · ${r.f.toLocaleString()}` },
                ]}
              />
            </div>
          )}
          {q.data && !rows.length && <EmptyState size="inline" art="noresults" title={`No other ${tab === 'events' ? 'events' : 'traits'} to compare`} body="Try a longer date range." />}
        </>
      )}
    </section>
  )
}

/* ── how long converters took, first step to last ─────── */

function Histogram({ rows, steps, who }: { rows: { b: number; people: number }[]; steps: Step[]; who: string }) {
  const counts = HIST.map((_, i) => Number(rows.find((r) => Number(r.b) === i)?.people ?? 0))
  // trim empty buckets at both ends so the shape fills the width
  const lo = counts.findIndex((c) => c > 0)
  const hi = counts.length - 1 - [...counts].reverse().findIndex((c) => c > 0)
  const shown = lo < 0 ? [] : counts.slice(lo, hi + 1).map((c, i) => ({ c, label: HIST[lo + i] }))
  const max = Math.max(1, ...counts)
  const total = counts.reduce((a, b) => a + b, 0)
  if (!total) return <EmptyState size="inline" art="funnel" title="Nobody finished yet" body="Times to convert show once someone gets through every step." />
  return (
    <div className="mt-6 rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
      <p className="px-3 pt-2 pb-2.5 text-sm text-fg-3">
        How long {who} took from {stepName(steps[0])} to {stepName(steps[steps.length - 1])}, for the {total.toLocaleString()} who finished
      </p>
      <div className="rounded-[9px] bg-panel p-3.5 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
        <div className="flex h-[240px] items-end gap-2" role="img" aria-label="Time to convert">
          {shown.map((b, i) => (
            <div key={b.label} className="flex h-full min-w-0 flex-1 flex-col items-center justify-end gap-1.5">
              <span className="tabular text-sm text-fg-2">{b.c ? fmtPct(pct(b.c, total)) : ''}</span>
              <motion.div
                className="w-full rounded-[5px]"
                style={{ background: 'var(--accent)' }}
                initial={{ height: 0 }}
                animate={{ height: `${(b.c / max) * 82}%` }}
                transition={{ duration: 0.5, ease: EASE, delay: 0.04 * i }}
                title={`${b.c.toLocaleString()} ${who}`}
              />
            </div>
          ))}
        </div>
        <div className="mt-2 flex gap-2">
          {shown.map((b) => (
            <span key={b.label} className="min-w-0 flex-1 truncate text-center text-xs text-fg-3" title={b.label}>
              {b.label}
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}

/* ── the numbers ──────────────────────────────────────── */

function StepTable({ steps, overall, who }: { steps: Step[]; overall: Overall; who: string }) {
  const c = overall.steps.map(Number)
  return (
    <div className="mt-6">
      <DataTable
        caption="Funnel steps"
        rows={steps.map((s, i) => ({ s, i }))}
        rowKey={({ i }) => String(i)}
        columns={[
          { key: 'step', label: 'Step', width: '2fr', cell: ({ s, i }) => <span className="text-fg-1">{i + 1}. {stepName(s)}</span> },
          { key: 'n', label: who[0].toUpperCase() + who.slice(1), cell: ({ i }) => <span className="text-fg-1">{c[i].toLocaleString()}</span> },
          { key: 'f', label: 'Of first', cell: ({ i }) => fmtPct(pct(c[i], c[0])) },
          { key: 'p', label: 'Of previous', cell: ({ i }) => (i ? fmtPct(pct(c[i], c[i - 1])) : '') },
          { key: 'd', label: 'Lost', cell: ({ i }) => (i ? (c[i - 1] - c[i]).toLocaleString() : '') },
          { key: 'm', label: 'Median time', cell: ({ i }) => fmtDur(Number(overall.median_s[i])) },
          { key: 'p90', label: '9 in 10 within', cell: ({ i }) => fmtDur(Number(overall.p90_s[i])) },
        ]}
      />
    </div>
  )
}

/* ── who: converted or lost at a step ─────────────────── */

type PersonRow = { id: string; identified: number; country: string; last_at: string; level: number }

function People({ project, spec, picked, steps, who, onClose, onOpen }: { project: Project; spec: Record<string, unknown>; picked: Picked; steps: Step[]; who: string; onClose: () => void; onOpen: (id: string, ids: string[]) => void }) {
  const [offset, setOffset] = useState(0)
  const [saving, setSaving] = useState(false)
  const q = useQuery<PersonRow[][]>(project.id, { kind: 'funnel_people', ...(spec as object), step: picked.step, outcome: picked.outcome, offset } as never)
  const rows = (q.data?.[0] ?? []).slice(0, 100)
  const more = (q.data?.[0]?.length ?? 0) > 100
  const title =
    picked.outcome === 'converted'
      ? `${who[0].toUpperCase() + who.slice(1)} who reached step ${picked.step}, ${stepName(steps[picked.step - 1])}`
      : `${who[0].toUpperCase() + who.slice(1)} lost between step ${picked.step - 1} and ${picked.step}`
  const ago = (iso: string) => {
    const s = (Date.now() - Date.parse(iso)) / 1000
    if (s < 60) return 'just now'
    if (s < 3600) return `${Math.floor(s / 60)} min ago`
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`
    return `${Math.floor(s / 86400)} days ago`
  }
  const csv = () => {
    const body = ['id,identified,country,furthest_step,last_seen', ...rows.map((r) => [r.id, r.identified ? 'yes' : 'no', r.country, r.level, r.last_at].join(','))].join('\n')
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([body], { type: 'text/csv' }))
    a.download = `funnel-step-${picked.step}-${picked.outcome}.csv`
    a.click()
  }
  return (
    <motion.section
      aria-label={title}
      initial={{ opacity: 0, y: 8, filter: 'blur(4px)' }}
      animate={{ opacity: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.32, ease: EASE } }}
      exit={{ opacity: 0, y: 4, transition: { duration: 0.16, ease: [0.4, 0, 1, 1] } }}
      className="mt-6"
    >
      <div className="mb-2 flex items-center gap-2">
        <h2 className="flex-1 truncate text-md text-fg-1">{title}</h2>
        {project.role !== 'viewer' && rows.length > 0 && (
          <Button size="sm" leading={<Layers />} onClick={() => setSaving(true)}>
            Save as cohort
          </Button>
        )}
        <button onClick={csv} disabled={!rows.length} aria-label="Download this list as CSV" title="Download CSV" className="hit press flex size-7 items-center justify-center rounded-[6px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1 disabled:opacity-40">
          <Download className="size-4" />
        </button>
        <button onClick={onClose} aria-label="Close the list" className="hit press flex size-7 items-center justify-center rounded-[6px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
          <X className="size-4" />
        </button>
      </div>
      {q.error && <ErrorNote error={q.error} />}
      {q.data && !rows.length && <EmptyState size="inline" art="search" title="Nobody here" body="No one falls in this part." />}
      {rows.length > 0 && (
        <DataTable
          caption={title}
          maxHeight={420}
          rows={rows}
          rowKey={(r) => r.id}
          onRowClick={(r) => onOpen(r.id, rows.map((x) => x.id))}
          rowLabel={(r) => `Open ${r.id.slice(0, 16)}`}
          columns={[
            {
              key: 'id',
              label: 'Person',
              width: '2fr',
              cell: (r) => (
                <span className="flex items-center gap-2">
                  <span className="truncate font-mono text-base text-fg-1">{r.id.slice(0, 16)}</span>
                  <span className="shrink-0 text-sm text-fg-4">{r.identified ? 'identified' : 'anonymous'}</span>
                </span>
              ),
            },
            { key: 'c', label: 'Country', cell: (r) => (r.country && r.country !== '\u0000\u0000' ? `${flag(r.country)} ${countryName(r.country)}` : '') },
            { key: 'l', label: 'Got to', cell: (r) => `Step ${r.level}` },
            { key: 's', label: 'Last seen', cell: (r) => <span className="text-fg-3">{ago(r.last_at)}</span> },
          ]}
        />
      )}
      {(offset > 0 || more) && (
        <div className="mt-3 flex items-center gap-2">
          <Button size="sm" disabled={!offset} onClick={() => setOffset(Math.max(0, offset - 100))}>
            Previous 100
          </Button>
          <Button size="sm" disabled={!more} trailing={<ArrowRight />} onClick={() => setOffset(offset + 100)}>
            Next 100
          </Button>
        </div>
      )}
      <CohortEditor open={saving} project={project} members={rows.map((r) => r.id)} onClose={() => setSaving(false)} onSaved={(c) => navigate(`/p/${project.id}/people?tab=cohorts&cohort=${c.id}`)} />
    </motion.section>
  )
}
