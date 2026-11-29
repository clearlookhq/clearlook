import { cohortBreakdowns, peopleOptions, useCohorts } from '../lib/cohorts'
import { EmptyState } from '../components/EmptyState'
import { AskBox } from '../components/AskBox'
import { PathsView } from './Paths'
import { motion } from 'motion/react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { BarChart3, Bookmark, Filter, LayoutGrid, Plus, Repeat, Route, TrendingUp, X } from 'lucide-react'
import { RetentionView } from './Retention'
import { IconToggle } from '@platform/ui/components/patterns'
import { setParams, useLocation } from '../lib/router'
import { FunnelsView } from './Funnels'
import { AddRow, Group, Row, RowIcon } from '../components/Panel'
import { trendSpec, TREND_DEFAULT, type Dimension, type Interval, type TrendDef } from '@platform/query'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect } from '@platform/ui/components/product'
import { api, patch, useQuery, useResource, type ApiError, type Project } from '../lib/api'
import { Input, Switch } from '@platform/ui/components/controls'
import { BarChart } from '../components/BarChart'
import { Dialog, Field } from '../components/Dialog'
import { SubscribeButton } from '../components/Subscribe'
import { KIND_LABEL, type Dashboard, type InsightKind, type SavedInsight } from '../lib/saved'
import { eventDid, eventLabel, eventOptions, isBuiltIn } from '../lib/eventNames'
import { Loading } from '../components/Loading'
import { PRESETS, rangeFor, formatBucket, presetLabel, previous, type Preset } from '../lib/dates'
import { DateRange } from '../components/DateRange'

import { ErrorNote } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { TimeChart, type ChartSeries } from '../components/TimeChart'
import { ChartCard } from '../components/ChartCard'

/* ─────────────────────────────────────────────────────────
 * INSIGHTS: trends (PRD 10.3)
 * Three zones, no modals: the question on the left, the chart
 * in the middle, the numbers below. One sentence states the
 * answer. Funnels live beside trends (?kind=funnels).
 * ───────────────────────────────────────────────────────── */

type Math = 'total' | 'unique_users' | 'unique_sessions'
export type Series = { event: string; math: Math }

export const MATHS: { id: Math; label: string }[] = [
  { id: 'total', label: 'Total count' },
  { id: 'unique_users', label: 'Unique people' },
  { id: 'unique_sessions', label: 'Unique visits' },
]
const BREAKDOWNS: { id: Dimension | 'none'; label: string }[] = [
  { id: 'none', label: 'No breakdown' },
  { id: 'channel', label: 'Channel' },
  { id: 'pathname', label: 'Page' },
  { id: 'country_code', label: 'Country' },
  { id: 'device_type', label: 'Device' },
  { id: 'browser', label: 'Browser' },
]
const INTERVALS: { id: Interval; label: string }[] = [
  { id: 'hour', label: 'Hourly' },
  { id: 'day', label: 'Daily' },
  { id: 'week', label: 'Weekly' },
  { id: 'month', label: 'Monthly' },
]
const COLORS = ['var(--accent)', 'var(--commit)', 'var(--forecast)', 'var(--green-9)', 'var(--danger)', 'var(--warning)', 'var(--fg-3)']

/** JSON with keys sorted, so a saved definition (Postgres reorders keys) compares equal */
const stable = (v: unknown): string =>
  Array.isArray(v) ? `[${v.map(stable).join(',')}]` : v && typeof v === 'object' ? `{${Object.keys(v).sort().map((k) => `${JSON.stringify(k)}:${stable((v as Record<string, unknown>)[k])}`).join(',')}}` : JSON.stringify(v)

export function InsightsPage({ project }: { project: Project }) {
  const { search } = useLocation()
  const params = new URLSearchParams(search)
  const k = params.get('kind')
  const kind = k === 'funnels' || k === 'retention' || k === 'paths' ? k : 'trends'
  const insightId = Number(params.get('insight')) || null
  // with no insight, kind or dashboard asked for, saved insights come first
  const browsing = !insightId && !k && !params.get('dashboard') && !params.get('new')
  const saved = useResource<SavedInsight>(insightId ? `/api/projects/${project.id}/insights/${insightId}` : null)
  const current = useRef<Record<string, unknown> | null>(null)
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [dialog, setDialog] = useState(false)
  const [reset, setReset] = useState(0)
  const loaded = insightId && saved.data?.id === insightId && !saved.data.deleted_at ? saved.data : null
  // a chart the Ask box set up: it opens filled in, unsaved
  const draftKey = params.get('draft')
  const draft = useMemo(() => {
    if (!draftKey) return null
    try {
      return JSON.parse(sessionStorage.getItem(`ask.draft.${draftKey}`) ?? 'null') as { def: object; title: string } | null
    } catch {
      return null
    }
  }, [draftKey])
  // the open view reports its settings on mount and on every change
  const onDef = (d: object) => {
    current.current = d as Record<string, unknown>
    setDirty(loaded ? stable(d) !== stable(loaded.def) : false)
  }

  const update = async () => {
    if (!loaded || !current.current) return
    setSaving(true)
    try {
      await patch(`/api/projects/${project.id}/insights/${loaded.id}`, { def: current.current })
      saved.reload()
      setDirty(false)
    } finally {
      setSaving(false)
    }
  }

  // the kind of insight changes the whole page, so it sits in the top bar beside Save
  const switcher = (
    <IconToggle
      value={kind}
      onChange={(v) => setParams({ kind: v === 'trends' ? null : v, insight: null, new: '1' })}
      items={[
        { id: 'trends', label: 'Trends', icon: <TrendingUp /> },
        { id: 'funnels', label: 'Funnels', icon: <Filter /> },
        { id: 'retention', label: 'Retention', icon: <Repeat /> },
        { id: 'paths', label: 'Paths', icon: <Route /> },
      ]}
    />
  )
  // one bar across the top: what this is on the left, what you can do with it on the right
  const header = (
    <div className="mx-auto flex w-full max-w-[1120px] flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 pt-8 sm:px-8">
      <h1 className="min-w-0 truncate text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1" title={loaded?.name}>
        {loaded ? loaded.name : `New ${kind === 'funnels' ? 'funnel' : kind === 'retention' ? 'retention table' : kind === 'paths' ? 'paths' : 'trend'}`}
      </h1>
      <div className="flex flex-wrap items-center gap-2">
        {switcher}
        <span aria-hidden className="mx-1 hidden h-5 w-px bg-[var(--neutral-5)] sm:block" />
        {loaded && !dirty && <span className="hidden text-sm text-fg-4 sm:inline">Saved</span>}
        {loaded && dirty && (
          <Button size="sm" variant="ghost" onClick={() => (setReset((n) => n + 1), setDirty(false))}>
            Discard changes
          </Button>
        )}
        {loaded ? (
          <>
            <SubscribeButton project={project} type="insight" id={loaded.id} name={loaded.name} />
            <Button size="sm" leading={<Bookmark />} onClick={() => setDialog(true)}>
              Save as new
            </Button>
            <Button size="sm" variant="primary" disabled={!dirty || saving} onClick={update}>
              {saving ? 'Saving' : 'Save'}
            </Button>
          </>
        ) : (
          <Button size="sm" variant="primary" leading={<Bookmark />} onClick={() => setDialog(true)}>
            Save
          </Button>
        )}
      </div>
    </div>
  )
  const viewKey = `${kind}-${loaded?.id ?? draftKey ?? 'new'}-${reset}`
  const ready = !insightId || saved.data || saved.error
  if (browsing) return <SavedList project={project} />
  return (
    <div className="relative">
      {header}
      {insightId && saved.data?.deleted_at && (
        <p className="mx-4 mt-3 rounded-[8px] bg-surface px-3.5 py-2.5 text-md text-fg-2 sm:mx-8">This insight was deleted {saved.data.deleted_by ? `by ${saved.data.deleted_by} ` : ''}on {new Date(saved.data.deleted_at).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })}. You are looking at a new one.</p>
      )}
      {ready && (
        <motion.div key={viewKey} initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.3, ease: [0.32, 0.72, 0, 1] }}>
          {kind === 'funnels' ? (
            <FunnelsView project={project} switcher={null} saved={(loaded?.def ?? draft?.def) as never} onDef={onDef} />
          ) : kind === 'paths' ? (
            <PathsView project={project} switcher={null} saved={(loaded?.def ?? draft?.def) as never} onDef={onDef} />
          ) : kind === 'retention' ? (
            <RetentionView project={project} switcher={null} saved={(loaded?.def ?? draft?.def) as never} onDef={onDef} />
          ) : (
            <TrendsView project={project} switcher={null} saved={(loaded?.def ?? draft?.def) as never} onDef={onDef} />
          )}
        </motion.div>
      )}
      <SaveInsight project={project} open={dialog} kind={kind} def={() => current.current} onClose={() => setDialog(false)} onSaved={(id) => (setDialog(false), setParams({ insight: String(id) }))} />
    </div>
  )
}

/* saved insights first: open one, or start a new one. With none saved
 * yet, the builder opens straight away, as before. */
function SavedList({ project }: { project: Project }) {
  const r = useResource<{ insights: SavedInsight[] }>(`/api/projects/${project.id}/insights`)
  const list = (r.data?.insights ?? []).filter((i) => !i.deleted_at)
  const open = (i: SavedInsight) => setParams({ kind: i.kind === 'trends' ? null : i.kind, insight: String(i.id) })
  const fresh = (kind: InsightKind) => setParams({ kind: kind === 'trends' ? null : kind, new: '1' })
  const when = (iso: string) => new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
  return (
    <div className="mx-auto w-full max-w-[1120px] px-4 pt-8 pb-16 sm:px-8">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Insights</h1>
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" leading={<Filter />} onClick={() => fresh('funnels')}>
            Funnel
          </Button>
          <Button size="sm" leading={<Repeat />} onClick={() => fresh('retention')}>
            Retention
          </Button>
          <Button size="sm" leading={<Route />} onClick={() => fresh('paths')}>
            Paths
          </Button>
          <Button size="sm" variant="primary" leading={<Plus />} onClick={() => fresh('trends')}>
            New
          </Button>
        </div>
      </div>
      <div className="mt-6">
        <AskBox project={project} autoFocus={new URLSearchParams(location.search).get('ask') === '1'} />
      </div>
      {r.error && <ErrorNote error={r.error} />}
      {!r.data && !r.error && <Loading size="page" label="Loading saved insights" />}
      {r.data && !list.length && (
        <div className="mt-10">
          <EmptyState art="linechart" title="No saved insights yet" body="Start a chart and save it here. To ask in plain words, connect your own AI app in Settings › AI apps.">
            <Button variant="primary" leading={<Plus />} onClick={() => fresh('trends')}>
              New chart
            </Button>
          </EmptyState>
        </div>
      )}
      {list.length > 0 && (
        <div className="mt-6">
          <DataTable
            caption="Saved insights"
            maxHeight={100_000}
            rows={list}
            rowKey={(i) => String(i.id)}
            onRowClick={open}
            rowLabel={(i) => `Open ${i.name}`}
            columns={[
              {
                key: 'n',
                label: 'Name',
                width: '2.2fr',
                cell: (i) => {
                  const Icon = i.kind === 'funnels' ? Filter : i.kind === 'retention' ? Repeat : i.kind === 'paths' ? Route : TrendingUp
                  return (
                    <span className="flex min-w-0 items-center gap-2.5">
                      <span className="flex size-6 shrink-0 items-center justify-center rounded-[6px] bg-[var(--neutral-3)] text-fg-3">
                        <Icon className="size-3.5" />
                      </span>
                      <span className="truncate text-fg-1">{i.name}</span>
                    </span>
                  )
                },
              },
              { key: 'k', label: 'Type', width: '0.8fr', cell: (i) => <span className="text-fg-3">{KIND_LABEL[i.kind]}</span> },
              { key: 'd', label: 'On dashboards', width: '1.4fr', cell: (i) => <span className="text-fg-3">{i.dashboards?.join(', ')}</span> },
              { key: 'u', label: 'Updated', cell: (i) => <span className="text-fg-3">{when(i.updated_at)}</span> },
            ]}
          />
        </div>
      )}
    </div>
  )
}

/* save: a name, an optional dashboard to put it on */
function SaveInsight({ project, open, kind, def, onClose, onSaved }: { project: Project; open: boolean; kind: InsightKind; def: () => Record<string, unknown> | null; onClose: () => void; onSaved: (id: number) => void }) {
  const boards = useResource<{ dashboards: Dashboard[] }>(open ? `/api/projects/${project.id}/dashboards` : null)
  const [name, setName] = useState('')
  const [board, setBoard] = useState('none')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (open) (setName(''), setErr(null), setBoard(new URLSearchParams(location.search).get('dashboard') ?? 'none'))
  }, [open])
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      const r = await api<{ id: number }>(`/api/projects/${project.id}/insights`, { name, kind, def: def(), dashboard_id: board === 'none' ? undefined : Number(board) })
      onSaved(r.id)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const list = boards.data?.dashboards ?? []
  return (
    <Dialog
      open={open}
      title="Save insight"
      help="It keeps the question, so numbers stay fresh."
      note={undefined}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={!name.trim() || busy} onClick={save}>
            {busy ? 'Saving' : 'Save'}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-5" onSubmit={(e) => (e.preventDefault(), name.trim() && save())}>
        <Field label="Name" description="Shown on dashboards and in reports.">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={kind === 'funnels' ? 'Sign up funnel' : kind === 'retention' ? 'Weekly retention' : kind === 'paths' ? 'Routes from the home page' : 'Daily visitors'} inputSize="lg" />
        </Field>
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">Add to a dashboard</span>
          <span className="mt-0.5 text-sm text-fg-3">Optional. You can add it to more dashboards later.</span>
          <div className="mt-2">
            <PillSelect variant="field" label="Dashboard" icon={<LayoutGrid />} value={board} onChange={setBoard} options={[{ id: 'none', label: 'Not now' }, ...list.map((d) => ({ id: String(d.id), label: d.name, group: 'Dashboards' }))]} />
          </div>
        </div>
        {err && <ErrorNote error={err} />}
      </form>
    </Dialog>
  )
}

export { trendSpec, TREND_DEFAULT, type TrendDef }
/** one line per series, or per breakdown value of the first series */
export function trendLines(d: TrendDef, data: { t: string; value: number; key?: string }[][] | null) {
  if (!data) return []
  if (d.breakdown !== 'none') {
    const by = new Map<string, { t: string; value: number }[]>()
    for (const r of data[0] ?? []) by.set(r.key ?? '', [...(by.get(r.key ?? '') ?? []), r])
    return [...by].slice(0, 7).map(([k, rows], i) => ({ name: k || '(none)', rows, color: COLORS[i] }))
  }
  return data.slice(0, d.series.length).map((rows, i) => ({ name: `${eventLabel(d.series[i]?.event ?? '')} · ${MATHS.find((m) => m.id === d.series[i]?.math)?.label.toLowerCase()}`, rows, color: COLORS[i] }))
}

function TrendsView({ project, switcher, saved, onDef }: { project: Project; switcher: React.ReactNode; saved?: Partial<TrendDef>; onDef?: (d: TrendDef) => void }) {
  const names = useQuery<{ event: string; total: number }[][]>(project.id, { kind: 'event_names' })
  const events = eventOptions(names.data?.[0] ?? [])
  const init = { ...TREND_DEFAULT, ...saved }
  const [series, setSeries] = useState<Series[]>(init.series)
  const [preset, setPreset] = useState<Preset>(init.preset)
  const [interval, setInterval] = useState<Interval>(init.interval)
  const [breakdown, setBreakdown] = useState<Dimension | 'none'>(init.breakdown)
  const [people, setPeople] = useState(init.people ?? '')
  const cohortList = useCohorts(project).data?.cohorts ?? []
  const [viz, setViz] = useState<'line' | 'bar'>(init.viz ?? 'line')
  const [stack, setStack] = useState(init.stack ?? true)
  const [compare, setCompare] = useState(init.compare ?? false)
  const def: TrendDef = { series, preset, interval, breakdown, viz, stack, compare, people }
  const defKey = JSON.stringify(def)
  useEffect(() => onDef?.(def), [defKey])
  const range = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const q = useQuery<{ t: string; value: number; key?: string }[][]>(project.id, trendSpec(def, range))
  const canCompare = compare && breakdown === 'none' && viz === 'line'
  const prevRange = useMemo(() => previous(range), [range])
  const qb = useQuery<{ t: string; value: number; key?: string }[][]>(project.id, canCompare ? trendSpec(def, prevRange) : null)

  const lines = useMemo(() => trendLines(def, q.data), [q.data, defKey])
  // true totals over the range come after the series in the answer
  const totals = breakdown === 'none' ? (q.data?.slice(series.length).map((r) => Number((r as unknown as { value: number }[])[0]?.value ?? 0)) ?? []) : []

  const times = [...new Set(lines.flatMap((l) => l.rows.map((r) => r.t)))].sort()
  const sum = (l: (typeof lines)[number]) => l.rows.reduce((a, r) => a + Number(r.value), 0)
  const total = (l: (typeof lines)[number], i: number) => (breakdown === 'none' ? (totals[i] ?? 0) : sum(l))
  const period = presetLabel(preset).replace(/^Last /, 'last ').replace(/^(Today|Yesterday|Month to date)$/, (m) => m.toLowerCase())
  const n = (totals[0] ?? 0).toLocaleString()
  const ev = eventLabel(series[0]?.event ?? '')
  const sentence = !lines.length
    ? ''
    : breakdown !== 'none'
      ? `${lines[0].name} leads, with ${sum(lines[0]).toLocaleString()} over the ${period}.`
      : series[0].math === 'total'
        ? `${ev} happened ${n} times over the ${period}.`
        : series[0].math === 'unique_users'
          ? `${n} people ${eventDid(series[0].event)} over the ${period}.`
          : `${ev} happened in ${n} visits over the ${period}.`
  // the totals of the period before come after its series, like this period's
  const beforeTotals = canCompare && qb.data ? qb.data.slice(series.length).map((r) => Number((r as unknown as { value: number }[])[0]?.value ?? 0)) : []
  const change = (i: number) => (beforeTotals[i] ? ((totals[i] ?? 0) - beforeTotals[i]) / beforeTotals[i] : null)
  const said = canCompare && beforeTotals.length ? (change(0) === null ? ' Nothing to compare with before.' : ` ${change(0)! >= 0 ? 'Up' : 'Down'} ${Math.abs(Math.round(change(0)! * 100))}% on the period before.`) : ''

  return (
    <div className="mx-auto grid w-full max-w-[1120px] gap-6 px-4 pt-8 pb-16 sm:px-8 lg:grid-cols-[minmax(0,1fr)_320px]">
      {/* the question */}
      <aside className="flex flex-col gap-3 lg:order-2 lg:sticky lg:top-4 lg:max-h-[calc(100dvh-32px)] lg:self-start lg:overflow-y-auto lg:overscroll-contain" aria-label="Question">
        {switcher}
        <Group title="Series">
          {series.map((s, i) => (
            <div key={i} className="group/row flex min-h-10 flex-wrap items-center gap-1 border-b border-[var(--neutral-5)] py-1.5 pr-1.5 pl-3 last:border-b-0">
              <span className="mr-1 size-2 shrink-0 rounded-full" style={{ background: COLORS[i] }} aria-hidden />
              <PillSelect size="sm" label={`Series ${i + 1} event`} value={s.event} onChange={(v) => setSeries(series.map((x, j) => (j === i ? { ...x, event: v } : x)))} title={isBuiltIn(s.event) ? s.event : undefined} options={events.length ? events : [{ id: s.event, label: eventLabel(s.event) }]} />
              <PillSelect size="sm" label={`Series ${i + 1} calculation`} value={s.math} onChange={(v) => setSeries(series.map((x, j) => (j === i ? { ...x, math: v } : x)))} options={MATHS} />
              <span className="flex-1" />
              {series.length > 1 && (
                <RowIcon label={`Remove series ${i + 1}`} onClick={() => setSeries(series.filter((_, j) => j !== i))}>
                  <X />
                </RowIcon>
              )}
            </div>
          ))}
          {series.length < 5 && <AddRow onClick={() => setSeries([...series, { event: events[0]?.id ?? '$pageview', math: 'total' }])}>Add series</AddRow>}
        </Group>
        <Group title="Options">
          <Row label="Break down">
            <PillSelect size="sm" align="end" label="Breakdown" value={breakdown} onChange={setBreakdown} options={[...BREAKDOWNS, ...(cohortBreakdowns(cohortList) as never[])]} />
          </Row>
          <Row label="People">
            <PillSelect size="sm" align="end" label="Only these people" value={people} onChange={setPeople} options={peopleOptions(cohortList)} />
          </Row>
        </Group>
        <Group title="Visualization">
          <Row label="Chart">
            <PillSelect size="sm" align="end" label="Chart" icon={viz === 'bar' ? <BarChart3 /> : <TrendingUp />} value={viz} onChange={setViz} options={[{ id: 'line', label: 'Line' }, { id: 'bar', label: 'Bar' }]} />
          </Row>
          {viz === 'line' && breakdown === 'none' && (
            <Row label="Compare with the period before">
              <Switch size="sm" aria-label="Compare with the period before" checked={compare} onChange={(e) => setCompare(e.target.checked)} />
            </Row>
          )}
          {viz === 'bar' && lines.length > 1 && (
            <Row label="Stack bars">
              <Switch size="sm" aria-label="Stack bars" checked={stack} onChange={(e) => setStack(e.target.checked)} />
            </Row>
          )}
        </Group>
      </aside>

      {/* the chart */}
      <section className="min-w-0">
        <div className="flex min-h-9 flex-wrap items-center gap-2">
          <DateRange tz={project.timezone} value={preset} onChange={setPreset} options={PRESETS.filter((p) => p.id !== '30m')} />
          <PillSelect label="Interval" value={interval} onChange={setInterval} options={INTERVALS} />
        </div>
        <p className="mt-6 text-xl text-fg-2" aria-live="polite">
          {sentence ? sentence + said : '\u00a0'}
        </p>
        {q.error && <ErrorNote error={q.error} />}
        {lines.length > 0 && (viz === 'bar' ? <div className="mt-4"><BarChart lines={lines} times={times} interval={interval} tz={project.timezone} stacked={stack} height={300} /></div> : (
          <MultiLine
            lines={lines}
            before={canCompare && qb.data ? trendLines(def, qb.data).slice(0, 1) : undefined}
            beforeTimes={canCompare && qb.data ? [...new Set(trendLines(def, qb.data).flatMap((l) => l.rows.map((r) => r.t)))].sort() : undefined}
            times={times}
            interval={interval}
            tz={project.timezone}
            range={range}
          />
        ))}

        {lines.length > 0 && series.some((x) => x.math === 'unique_users') && (
          <p className="mt-3 text-sm text-fg-3">Unique people: people who did this event at least once in the range. Anonymous visitors count once per device.</p>
        )}

        {/* the numbers, also the chart's accessible alternative */}
        {lines.length > 0 && (
          <div className="mt-8">
            <DataTable
              caption="Totals over the range"
              maxHeight={480}
              rows={lines.map((l, li) => ({ l, li }))}
              rowKey={({ l }) => l.name}
              columns={[
                {
                  key: 'name',
                  label: 'Series',
                  width: '2fr',
                  cell: ({ l }) => (
                    <span className="text-fg-1">
                      <span className="mr-2 inline-block size-2 rounded-full" style={{ background: l.color }} />
                      {l.name}
                    </span>
                  ),
                },
                { key: 'total', label: breakdown === 'none' ? 'Total' : 'Sum of days', cell: ({ l, li }) => <span className="text-fg-1">{total(l, li).toLocaleString()}</span> },
                ...(beforeTotals.length
                  ? [
                      { key: 'before', label: 'Before', cell: ({ li }: { li: number }) => <span className="text-fg-3">{(beforeTotals[li] ?? 0).toLocaleString()}</span> },
                      {
                        key: 'chg',
                        label: 'Change',
                        cell: ({ li }: { li: number }) => {
                          const c = change(li)
                          return <span className={c === null ? 'text-fg-4' : c >= 0 ? 'text-positive-text' : 'text-danger-text'}>{c === null ? '' : `${c >= 0 ? '+' : ''}${Math.round(c * 100)}%`}</span>
                        },
                      },
                    ]
                  : []),
              ]}
            />
            {/* every bucket in the range, one row each; long ranges scroll inside the card */}
            <div className="mt-4">
              <DataTable
                caption={`Values per ${interval}`}
                maxHeight={480}
                rows={[...times].reverse()}
                rowKey={(t) => t}
                columns={[
                  { key: 't', label: interval === 'hour' ? 'Hour' : interval === 'week' ? 'Week of' : interval === 'month' ? 'Month' : 'Day', width: '1.4fr', cell: (t) => <span className="text-fg-2">{formatBucket(t, interval, project.timezone)}</span> },
                  ...lines.map((l) => ({
                    key: l.name,
                    label: l.name,
                    cell: (t: string) => <span className="text-fg-1">{Number(l.rows.find((r) => r.t === t)?.value ?? 0).toLocaleString()}</span>,
                  })),
                ]}
              />
            </div>
          </div>
        )}
      </section>
    </div>
  )
}

/** Trends lines on our chart, with the shared hover card. */
type Line = { name: string; rows: { t: string; value: number }[]; color: string }
export function MultiLine({ lines, before, beforeTimes, times, interval, tz, range, height = 280, compact = false }: { lines: Line[]; /** the period before, laid over this one bucket by bucket */ before?: Line[]; beforeTimes?: string[]; times: string[]; interval: Interval; tz: string; range: { from: string; to: string; timezone?: string }; height?: number; compact?: boolean }) {
  const box = useRef<HTMLDivElement>(null)
  const [hover, setHover] = useState<{ time: number; x: number; y: number } | null>(null)
  const at = (l: Line, t: string) => Number(l.rows.find((r) => r.t === t)?.value ?? 0)
  // the period before: bucket k of it sits beside bucket k of this one
  const was = (l: Line, k: number) => (beforeTimes?.[k] ? at(l, beforeTimes[k]) : 0)
  // the period before stays out of the drawing (one clean line); it lives in the hover card
  const series: ChartSeries[] = lines.map((l) => ({ id: l.name, label: l.name, tone: 'accent' as const, color: l.color, points: times.map((t) => ({ t, value: at(l, t) })) }))
  let i = -1
  if (hover) {
    let best = Infinity
    times.forEach((t, k) => {
      const d = Math.abs(Date.parse(t) / 1000 - hover.time)
      if (d < best) (best = d), (i = k)
    })
  }
  const t = i >= 0 ? times[i] : null
  return (
    <div ref={box} className={compact ? 'relative' : 'relative mt-4'}>
      <TimeChart series={series} range={range} interval={interval} tz={tz} height={height} compact={compact} fit={compact} format={(v) => Math.round(v).toLocaleString()} onHover={setHover} />
      <ChartCard
        hover={t ? hover : null}
        width={box.current?.offsetWidth ?? 0}
        height={height}
        title={t ? formatBucket(t, interval, tz) : ''}
        rows={
          t
            ? [
                ...lines.map((l, k) => ({ key: l.name, label: before?.length ? 'This period' : l.name, color: l.color, value: at(l, t).toLocaleString(), on: k === 0 })),
                ...(before?.[0] && beforeTimes?.[i] ? [{ key: 'before', label: formatBucket(beforeTimes[i], interval, tz), color: 'var(--neutral-7)', value: was(before[0], i).toLocaleString() }] : []),
              ]
            : []
        }
        footer={
          t && before?.[0] && beforeTimes?.[i] ? (
            (() => {
              const a = at(lines[0], t)
              const b = was(before[0], i)
              const d = b ? ((a - b) / b) * 100 : null
              return (
                <span className="flex items-center justify-between text-sm">
                  <span className="text-white/60">Change</span>
                  <span className={d === null ? 'text-white/60' : d >= 0 ? 'text-[oklch(0.8_0.14_150)]' : 'text-[oklch(0.75_0.15_25)]'}>{d === null ? 'nothing before' : `${d >= 0 ? '+' : ''}${Math.round(d)}%`}</span>
                </span>
              )
            })()
          ) : undefined
        }
      />
    </div>
  )
}
