import { cohortBreakdowns, peopleOptions, useCohorts } from '../lib/cohorts'
import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { ArrowRight, Grid3x3, LineChart, X } from 'lucide-react'
import { retentionSpec, RETENTION_DEFAULT, type Dimension, type RetentionDef } from '@platform/query'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { useQuery, type Project, useResource } from '../lib/api'
import { navigate } from '../lib/router'
import { PRESETS, rangeFor, type Preset } from '../lib/dates'
import { DateRange } from '../components/DateRange'
import { defaultEvents, eventDid, eventLabel, eventOptions, isBuiltIn } from '../lib/eventNames'

import { countryName, flag } from '../lib/geo'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { PersonPanel } from '../components/PersonPanel'
import { Group, Row } from '../components/Panel'
import { TimeChart, type ChartSeries } from '../components/TimeChart'
import { ChartCard } from '../components/ChartCard'

/* ─────────────────────────────────────────────────────────
 * RETENTION (PRD 10.5)
 * Who comes back. One row per cohort, one cell per period, the
 * share that came back shaded by how many. Periods not over yet
 * are hatched and left out of the average. Every cell opens
 * its people.
 *
 *   cells    fade in row by row, 30ms apart, iOS curve
 *   curve    the average, plus one line per breakdown value
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
type Period = 'day' | 'week' | 'month'
type Cohort = { cohort: string; size: number; kept: number[] }
type Picked = { cohort: string; index: number }

const PERIODS: { id: Period; label: string }[] = [
  { id: 'day', label: 'Daily' },
  { id: 'week', label: 'Weekly' },
  { id: 'month', label: 'Monthly' },
]
const COUNTS = ['4', '6', '8', '12', '26', '52'].map((n) => ({ id: n, label: `${n} periods` }))
const ENTRY = [
  { id: 'first' as const, label: 'The first time' },
  { id: 'recurring' as const, label: 'Every time' },
]
const MODES = [
  { id: 'bounded' as const, label: 'In that period' },
  { id: 'unbounded' as const, label: 'In it or later' },
]
const BREAKDOWNS: { id: Dimension | 'none'; label: string }[] = [
  { id: 'none', label: 'No breakdown' },
  { id: 'channel', label: 'Channel' },
  { id: 'referrer_domain', label: 'Referrer' },
  { id: 'country_code', label: 'Country' },
  { id: 'device_type', label: 'Device' },
  { id: 'utm_campaign', label: 'Campaign' },
]
const LINE = ['var(--accent)', 'var(--commit)', 'var(--forecast)', 'var(--green-9)', 'var(--danger)', 'var(--warning)', 'var(--fg-3)']
export const ANY = '__any__'

const pct = (a: number, b: number) => (b ? (100 * a) / b : 0)
const fmtPct = (n: number) => `${n >= 10 || n === 0 ? Math.round(n) : n.toFixed(1)}%`

export { retentionSpec, RETENTION_DEFAULT, type RetentionDef }

export function RetentionView({ project, saved, onDef, switcher }: { project: Project; saved?: Partial<RetentionDef>; onDef?: (d: RetentionDef) => void; switcher?: React.ReactNode }) {
  const init = { ...RETENTION_DEFAULT, ...saved }
  const names = useQuery<{ event: string; total: number }[][]>(project.id, { kind: 'event_names' })
  const events = eventOptions(names.data?.[0] ?? [])
  const [start, setStart] = useState(saved?.start ?? '')
  const [back, setBack] = useState(init.back)
  // a new table starts from a sign-up-like event this project really sends; with none, the maker picks
  const seeded = useRef(!!saved?.start)
  // the team's activation and return events (Settings › Business, DD-4) come first
  const biz = useResource<{ context: { activation: string; return: string } }>(saved?.start ? null : `/api/projects/${project.id}/context`)
  useEffect(() => {
    if (seeded.current || !names.data || (!saved?.start && !biz.data && !biz.error)) return
    seeded.current = true
    const c = biz.data?.context
    setStart(c?.activation || defaultEvents(names.data[0] ?? []).signup || '')
    if (c?.return && !saved?.back) setBack(c.return)
  }, [names.data, biz.data, biz.error, saved?.start, saved?.back])
  const [entry, setEntry] = useState<'first' | 'recurring'>(init.entry)
  const [period, setPeriod] = useState<Period>(init.period)
  const [count, setCount] = useState(init.count)
  const [mode, setMode] = useState<'bounded' | 'unbounded'>(init.mode)
  const [breakdown, setBreakdown] = useState<Dimension | 'none'>(init.breakdown)
  const [people, setPeople] = useState(init.people ?? '')
  const cohortList = useCohorts(project).data?.cohorts ?? []
  const [preset, setPreset] = useState<Preset>(init.preset)
  const [view, setView] = useState<'grid' | 'curve'>(init.view)
  const [picked, setPicked] = useState<Picked | null>(null)
  const [person, setPerson] = useState<string | null>(null)
  const [peers, setPeers] = useState<string[]>([])
  const [unit, setUnit] = useState(init.unit)
  const types = useQuery<{ type: string }[][]>(project.id, { kind: 'account_types' })
  const unitOptions = [{ id: 'person', label: 'People' }, ...(types.data?.[0] ?? []).map((t) => ({ id: `account:${t.type}`, label: `${t.type[0].toUpperCase()}${t.type.slice(1)} accounts` }))]
  const accountType = unit.startsWith('account:') ? unit.slice(8) : undefined

  const range = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const n = Number(count)
  const def: RetentionDef = { start, back, entry, period, count, mode, breakdown, preset, view, unit, people }
  const defKey = JSON.stringify(def)
  useEffect(() => onDef?.(def), [defKey])
  const { kind: _k, ...spec } = retentionSpec(def, range)
  const q = useQuery<[Cohort[], { anonymous: number }[], (Cohort & { key: string })[]?]>(project.id, start ? { kind: 'retention', ...spec } : null)
  const cohorts = (start ? (q.data?.[0] ?? []) : []).map((c) => ({ ...c, size: Number(c.size), kept: c.kept.map(Number) }))
  const anonymous = Number(q.data?.[1]?.[0]?.anonymous ?? 0)

  // a period is over once its end has passed; open ones are hatched and left out of the average
  const step = (c: string, k: number) => {
    const d = new Date(c)
    if (period === 'month') d.setUTCMonth(d.getUTCMonth() + k)
    else d.setTime(d.getTime() + k * (period === 'week' ? 7 : 1) * 86_400_000)
    return d.getTime()
  }
  const done = (c: string, k: number) => step(c, k + 1) <= Date.now()
  const average = (rows: Cohort[]) =>
    Array.from({ length: n }, (_, i) => {
      let size = 0
      let kept = 0
      for (const c of rows) if (done(c.cohort, i + 1)) (size += c.size), (kept += c.kept[i] ?? 0)
      return size ? pct(kept, size) : null
    })
  const avg = average(cohorts)
  // breakdown values, each with its own cohorts, averaged the same way
  const byKey = useMemo(() => {
    const m = new Map<string, Cohort[]>()
    for (const row of q.data?.[2] ?? []) m.set(row.key, [...(m.get(row.key) ?? []), { cohort: row.cohort, size: Number(row.size), kept: row.kept.map(Number) }])
    return [...m].map(([key, rows]) => ({ key, size: rows.reduce((a, c) => a + c.size, 0), curve: average(rows) })).sort((a, b) => b.size - a.size)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q.data, n, period])
  const total = cohorts.reduce((a, c) => a + c.size, 0)

  const first = avg[0]
  const lastKnown = [...avg].map((v, i) => [v, i] as const).filter(([v]) => v !== null).pop()
  const startLabel = /^(signup_completed|signed_up|sign_up|signup|user_signed_up)$/i.test(start) ? 'signed up' : eventDid(start)
  const sentence = !start
    ? names.data ? 'Pick what counts as starting.' : ''
    : !q.data
    ? ''
    : !total
      ? `No ${accountType ? `${accountType} account` : 'one here'} ${startLabel} in this range.`
      : first === null
        ? `${total.toLocaleString()} people ${startLabel}. Their first ${period} is not over yet.`
        : `Of ${total.toLocaleString()} ${accountType ? `${accountType} accounts that` : 'people who'} ${startLabel}, ${fmtPct(first)} came back in ${period} 1${lastKnown && lastKnown[1] > 0 ? ` and ${fmtPct(lastKnown[0]!)} in ${period} ${lastKnown[1] + 1}` : ''}.`

  const close = () => setPicked(null)

  return (
    <div className="mx-auto grid w-full max-w-[1120px] gap-6 px-4 pt-8 pb-16 sm:px-8 lg:grid-cols-[minmax(0,1fr)_320px]">
      <aside aria-label="Question" className="flex flex-col gap-3 lg:order-2 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-32px)] lg:self-start lg:overflow-y-auto lg:overscroll-contain">
        {switcher}
        <Group title="Who">
          <Row label="Starts with">
            <PillSelect size="sm" align="end" label="Starting event" value={start} placeholder="Pick what counts as starting" title={isBuiltIn(start) ? start : undefined} onChange={(v) => (setStart(v), close())} options={events.length ? events : start ? [{ id: start, label: eventLabel(start) }] : []} />
          </Row>
          <Row label="Comes back with">
            <PillSelect size="sm" align="end" label="Returning event" value={back} title={isBuiltIn(back) ? back : undefined} onChange={(v) => (setBack(v), close())} options={[{ id: ANY, label: 'Any event' }, ...events]} />
          </Row>
          <Row label="Count">
            <PillSelect size="sm" align="end" label="Count" value={unit} onChange={(v) => (setUnit(v), close())} options={unitOptions} />
          </Row>
          <Row label="Counted from">
            <PillSelect size="sm" align="end" label="Counted from" value={entry} onChange={(v) => (setEntry(v), close())} options={ENTRY} />
          </Row>
        </Group>
        <Group title="Options">
          <Row label="Period">
            <PillSelect size="sm" align="end" label="Period" value={period} onChange={(v) => (setPeriod(v), close())} options={PERIODS} />
          </Row>
          <Row label="Show">
            <PillSelect size="sm" align="end" label="Number of periods" value={count} onChange={(v) => (setCount(v), close())} options={COUNTS} />
          </Row>
          <Row label="Back means">
            <PillSelect size="sm" align="end" label="Counts as back" value={mode} onChange={(v) => (setMode(v), close())} options={MODES} />
          </Row>
          <Row label="Break down">
            <PillSelect size="sm" align="end" label="Break down by, at entry" value={breakdown} onChange={setBreakdown} options={[...BREAKDOWNS, ...(cohortBreakdowns(cohortList) as never[])]} />
          </Row>
          <Row label="People">
            <PillSelect size="sm" align="end" label="Only these people" value={people} onChange={setPeople} options={peopleOptions(cohortList)} />
          </Row>
        </Group>
      </aside>

      <section className="min-w-0">
        <div className="flex min-h-9 flex-wrap items-center gap-2">
          <DateRange tz={project.timezone} value={preset} onChange={(v) => (setPreset(v), close())} options={PRESETS.filter((p) => !['30m', 'today', 'yesterday'].includes(p.id))} />
          <span className="flex-1" />
          <IconToggle
            value={view}
            onChange={setView}
            items={[
              { id: 'grid', label: 'Cohorts', icon: <Grid3x3 /> },
              { id: 'curve', label: 'Curve', icon: <LineChart /> },
            ]}
          />
        </div>
        <p className="mt-6 text-xl text-pretty text-fg-1" aria-live="polite">
          {sentence || ' '}
        </p>
        <p className="mt-1 text-sm text-fg-4">
          Cohorts start inside the range. Hatched cells are periods not over yet; they are left out of the average.
          {anonymous > 0 && !accountType && ` ${anonymous.toLocaleString()} anonymous visitors are not included: without consent their visits cannot be linked across days.`}
        </p>
        {q.error && <ErrorNote error={q.error} />}

        {total > 0 && view === 'grid' && <Grid cohorts={cohorts} avg={avg} n={n} period={period} tz={project.timezone} done={done} picked={picked} onPick={(p) => setPicked((c) => (c && c.cohort === p.cohort && c.index === p.index ? null : p))} />}
        {total > 0 && view === 'curve' && (
          <Curve
            n={n}
            period={period}
            tz={project.timezone}
            lines={[
              { name: 'Average', values: avg, color: LINE[0] },
              ...byKey.slice(0, 6).map((b, i) => ({
                name: breakdown === 'country_code' && b.key ? countryName(b.key) : b.key || '(none)',
                values: b.curve,
                color: LINE[i + 1],
              })),
            ]}
          />
        )}

        <AnimatePresence initial={false}>
          {picked && <CellPeople key={`${picked.cohort}-${picked.index}`} project={project} spec={spec} picked={picked} period={period} tz={project.timezone} onClose={close} onOpen={(id, ids) => (accountType ? navigate(`/p/${project.id}/people/account/${encodeURIComponent(accountType)}/${encodeURIComponent(id)}`) : (setPerson(id), setPeers(ids)))} />}
        </AnimatePresence>
        <AnimatePresence>{person && <PersonPanel projectId={project.id} id={person} ids={peers} onMove={setPerson} tz={project.timezone} onClose={() => setPerson(null)} />}</AnimatePresence>

        {breakdown !== 'none' && byKey.length > 0 && (
          <div className="mt-8">
            <h2 className="mb-2 text-md text-fg-2">By {(BREAKDOWNS.find((b) => b.id === breakdown)?.label ?? cohortList.find((c) => `cohort:${c.id}` === breakdown)?.name ?? 'cohort').toLowerCase()}, at entry</h2>
            <DataTable
              caption="Retention by breakdown"
              rows={byKey}
              rowKey={(r) => r.key || '(none)'}
              columns={[
                { key: 'k', label: BREAKDOWNS.find((b) => b.id === breakdown)?.label ?? 'Cohort', width: '2fr', cell: (r) => <span className="text-fg-1">{breakdown === 'country_code' && r.key ? `${flag(r.key)} ${countryName(r.key)}` : r.key || '(none)'}</span> },
                { key: 's', label: 'People', cell: (r) => r.size.toLocaleString() },
                ...[1, Math.min(4, n), n].filter((v, i, a) => a.indexOf(v) === i).map((k) => ({
                  key: `p${k}`,
                  label: `${period[0].toUpperCase() + period.slice(1)} ${k}`,
                  cell: (r: { curve: (number | null)[] }) => (r.curve[k - 1] === null ? <span className="text-fg-4">not over</span> : fmtPct(r.curve[k - 1]!)),
                })),
              ]}
            />
          </div>
        )}
      </section>
    </div>
  )
}

/* ── the cohort grid ──────────────────────────────────── */

/* a cell is a little striped bar, like the bars in a stacked total:
 * the accent's strength is the share, fine light stripes run across it,
 * a hairline one step darker holds the edge and the top edge is lit */
export function shade(v: number) {
  const fill = `color-mix(in oklab, var(--accent) ${Math.round(8 + v * 0.78)}%, var(--panel))`
  const edge = `color-mix(in oklab, var(--accent) ${Math.round(22 + v * 0.7)}%, var(--panel))`
  return {
    backgroundColor: fill,
    backgroundImage: 'repeating-linear-gradient(115deg, oklch(1 0 0 / 0.22) 0 1.5px, transparent 1.5px 8px)',
    boxShadow: `inset 0 0 0 1px ${edge}, inset 0 1px 0 oklch(1 0 0 / 0.25)`,
    color: v > 64 ? 'white' : 'var(--fg-1)',
  }
}

function Grid({ cohorts, avg, n, period, tz, done, picked, onPick }: { cohorts: Cohort[]; avg: (number | null)[]; n: number; period: Period; tz: string; done: (c: string, k: number) => boolean; picked: Picked | null; onPick: (p: Picked) => void }) {
  const label = (c: string) =>
    new Intl.DateTimeFormat('en-GB', period === 'month' ? { month: 'short', year: 'numeric', timeZone: tz } : { day: 'numeric', month: 'short', timeZone: tz }).format(new Date(c))
  const cols = `minmax(108px, 1.3fr) 72px repeat(${n + 1}, minmax(44px, 1fr))`
  const head = period[0].toUpperCase() + period.slice(1)
  return (
    <div className="mt-6 overflow-x-auto rounded-[12px] bg-[var(--neutral-3)] p-[3px] pt-0" role="table" aria-label="Retention by cohort">
      <div role="row" className="grid h-11 min-w-max items-center gap-1 px-3 text-sm text-fg-3" style={{ gridTemplateColumns: cols }}>
        <span role="columnheader">Cohort</span>
        <span role="columnheader" className="text-right">People</span>
        {Array.from({ length: n + 1 }, (_, k) => (
          <span key={k} role="columnheader" className="text-center">
            {k === 0 ? 'Start' : `${head} ${k}`}
          </span>
        ))}
      </div>
      <div className="min-w-max rounded-[9px] bg-panel p-1.5 shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
        {/* the average leads, cohorts follow newest last */}
        <div role="row" className="grid h-10 items-center gap-1 border-b border-[var(--neutral-5)] px-1.5 pb-1.5 text-md" style={{ gridTemplateColumns: cols }}>
          <span role="rowheader" className="font-medium text-fg-1">Average</span>
          <span role="cell" className="tabular text-right text-fg-3">{cohorts.reduce((a, c) => a + c.size, 0).toLocaleString()}</span>
          <Cell value={100} />
          {avg.map((v, k) => (v === null ? <Open key={k} /> : <Cell key={k} value={v} />))}
        </div>
        {cohorts.map((c, ri) => (
          <motion.div
            key={c.cohort}
            role="row"
            className="grid h-10 items-center gap-1 px-1.5 pt-1 text-md"
            style={{ gridTemplateColumns: cols }}
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.36, ease: EASE, delay: Math.min(ri, 20) * 0.03 }}
          >
            <span role="rowheader" className="text-fg-2">{label(c.cohort)}</span>
            <span role="cell" className="tabular text-right text-fg-3">{c.size.toLocaleString()}</span>
            <Cell value={100} onClick={() => onPick({ cohort: c.cohort, index: 0 })} on={picked?.cohort === c.cohort && picked.index === 0} label={`${c.size} people in the ${label(c.cohort)} cohort. Show them`} />
            {Array.from({ length: n }, (_, k) =>
              done(c.cohort, k + 1) ? (
                <Cell
                  key={k}
                  value={pct(c.kept[k] ?? 0, c.size)}
                  on={picked?.cohort === c.cohort && picked.index === k + 1}
                  onClick={() => onPick({ cohort: c.cohort, index: k + 1 })}
                  label={`${c.kept[k] ?? 0} of ${c.size} came back in ${period} ${k + 1}. Show them`}
                />
              ) : step0(c.cohort, k, period) ? (
                <Open key={k} partial={c.kept[k] ?? 0} />
              ) : (
                <span key={k} role="cell" />
              ),
            )}
          </motion.div>
        ))}
      </div>
    </div>
  )
}

/** has the period started at all (an open, partly counted period) */
function step0(c: string, k: number, period: Period) {
  const d = new Date(c)
  if (period === 'month') d.setUTCMonth(d.getUTCMonth() + k + 1)
  else d.setTime(d.getTime() + (k + 1) * (period === 'week' ? 7 : 1) * 86_400_000)
  return d.getTime() <= Date.now()
}

function Cell({ value, onClick, on, label }: { value: number; onClick?: () => void; on?: boolean; label?: string }) {
  const style = shade(value)
  const body = <span className="tabular">{fmtPct(value)}</span>
  if (!onClick)
    return (
      <span role="cell" className="flex h-8 items-center justify-center rounded-[6px] text-sm" style={style}>
        {body}
      </span>
    )
  return (
    <button
      role="cell"
      aria-label={label}
      aria-pressed={on}
      onClick={onClick}
      className="press flex h-8 items-center justify-center rounded-[6px] text-sm outline-offset-1 transition-[filter,box-shadow] duration-150 hover-fine:brightness-[0.96]"
      style={{ ...style, boxShadow: on ? `${style.boxShadow}, 0 0 0 2px var(--panel), 0 0 0 3.5px var(--accent-text)` : style.boxShadow }}
    >
      {body}
    </button>
  )
}

function Open({ partial }: { partial?: number }) {
  return (
    <span
      role="cell"
      title={partial ? `${partial} so far; this period is not over` : 'This period is not over'}
      className="flex h-8 items-center justify-center rounded-[6px] text-xs text-fg-4"
      style={{ background: 'repeating-linear-gradient(115deg, var(--neutral-4) 0 1.5px, var(--neutral-2) 1.5px 8px)', boxShadow: 'inset 0 0 0 1px var(--neutral-5)' }}
    />
  )
}

/* ── the average curve, on our chart with our hover card ──
 * Liveline plots time, so period k is drawn at a fixed slot
 * (an hour apart, ending now) and the axis names it "Week k".
 * ───────────────────────────────────────────────────────── */

const SLOT = 3600

function Curve({ n, period, tz, lines }: { n: number; period: Period; tz: string; lines: { name: string; values: (number | null)[]; color: string }[] }) {
  const box = useRef<HTMLDivElement>(null)
  const [hover, setHover] = useState<{ time: number; x: number; y: number } | null>(null)
  // slots on whole hours, so the chart's hour ticks land exactly on each period
  const t0 = useMemo(() => Math.floor(Date.now() / 1000 / SLOT) * SLOT - n * SLOT, [n])
  const name = period[0].toUpperCase() + period.slice(1)
  const at = (t: number) => Math.round((t - t0) / SLOT)
  const label = (k: number) => (k <= 0 ? 'Start' : `${name} ${k}`)
  const series: ChartSeries[] = lines.map((l, i) => ({
    id: l.name,
    label: l.name,
    tone: 'accent',
    color: l.color,
    points: [100, ...l.values]
      .map((v, k) => (v === null ? null : { t: new Date((t0 + k * SLOT) * 1000).toISOString(), value: Math.round(v * 10) / 10 }))
      .filter((p): p is { t: string; value: number } => p !== null),
    ...(i === 0 ? {} : {}),
  }))
  const range = { from: new Date(t0 * 1000).toISOString(), to: new Date((t0 + n * SLOT) * 1000).toISOString(), timezone: tz }
  const k = hover ? Math.min(n, Math.max(0, at(hover.time))) : 0
  return (
    <div className="mt-6">
      <div ref={box} className="relative">
        <TimeChart
          series={series}
          range={range}
          interval="hour"
          tz={tz}
          height={280}
          format={(v) => fmtPct(v)}
          formatX={(t) => (at(t) >= 0 && at(t) <= n ? label(at(t)) : '')}
          onHover={setHover}
        />
        <ChartCard
          hover={hover}
          width={box.current?.offsetWidth ?? 0}
          title={label(k)}
          note={k === 0 ? 'everyone starts here' : undefined}
          rows={lines.map((l, i) => {
            const v = k === 0 ? 100 : l.values[k - 1]
            return { key: l.name, label: l.name, color: l.color, value: v === null || v === undefined ? 'not over' : fmtPct(v), on: i === 0 }
          })}
        />
      </div>
    </div>
  )
}

/* ── who is in a cell ─────────────────────────────────── */

type PersonRow = { id: string; identified: number; country: string; last_at: string }

function CellPeople({ project, spec, picked, period, tz, onClose, onOpen }: { project: Project; spec: Record<string, unknown>; picked: Picked; period: Period; tz: string; onClose: () => void; onOpen: (id: string, ids: string[]) => void }) {
  const [offset, setOffset] = useState(0)
  const q = useQuery<PersonRow[][]>(project.id, { kind: 'retention_people', ...(spec as object), cohort: picked.cohort, index: picked.index, offset } as never)
  const rows = (q.data?.[0] ?? []).slice(0, 100)
  const more = (q.data?.[0]?.length ?? 0) > 100
  const day = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: tz }).format(new Date(picked.cohort))
  const title = picked.index === 0 ? `Everyone in the ${day} cohort` : `From the ${day} cohort, back in ${period} ${picked.index}`
  const ago = (iso: string) => {
    const s = (Date.now() - Date.parse(iso)) / 1000
    if (s < 3600) return `${Math.max(1, Math.floor(s / 60))} min ago`
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`
    return `${Math.floor(s / 86400)} days ago`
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
          rowLabel={(r) => `Open ${r.id}`}
          columns={[
            { key: 'id', label: 'Person', width: '2fr', cell: (r) => <span className="truncate text-fg-1">{r.id}</span> },
            { key: 'c', label: 'Country', cell: (r) => (r.country && r.country !== '\u0000\u0000' ? `${flag(r.country)} ${countryName(r.country)}` : '') },
            { key: 's', label: 'Last seen', cell: (r) => <span className="text-fg-3">{r.last_at ? ago(r.last_at) : ''}</span> },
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
    </motion.section>
  )
}

