import { motion, useReducedMotion } from 'motion/react'
import { useState } from 'react'
import { ArrowLeft, Check, FlaskConical, Play, Plus, RefreshCw, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { CheckBox, PillSelect } from '@platform/ui/components/product'
import { api, useResource, type ApiError, type Project } from '../lib/api'
import { navigate, setParams } from '../lib/router'
import { Dialog, Field } from './Dialog'
import { EmptyState } from './EmptyState'
import { FormError } from './ErrorNote'
import { Loading } from './Loading'

/* ─────────────────────────────────────────────────────────
 * EXPERIMENTS (feature flags PRD FX-10, FX-12, FX-13)
 *   list     each experiment with its flag, status and the latest
 *            verdict in one sentence
 *   set up   a flag with variants, a hypothesis, control, one primary
 *            metric (an event, a goal or revenue per visitor), optional
 *            guardrails, the smallest change worth finding
 *   result   the verdict badge and sentence; the three checks; each
 *            metric per variant with its lift and interval; Refresh
 *            now (once per 10 minutes); End (ship a variant or stop,
 *            a note, a remove-by date); Archive
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const PANEL = 'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07)]'

type Metric = { kind: 'event' | 'goal' | 'revenue'; event?: string; goal_id?: string; name: string; lower_is_better?: boolean }
type Cmp = { expected: number; ci: [number, number]; p_value: number; error?: string }
type VariantResult = { variant: string; people: number; value: number; control?: boolean; compare?: Cmp; adjusted_p?: number }
type MetricResult = { metric: Metric; role: 'primary' | 'secondary' | 'guardrail'; unit: 'rate' | 'amount'; currency?: string; variants: VariantResult[] }
type Result = {
  computed_at: string
  verdict: 'ship' | 'keep_running' | 'stop' | 'check_failed' | 'no_data'
  winner?: string
  sentence: string
  checks: { name: string; ok: boolean; detail: string }[]
  exposed: Record<string, number>
  seen_both: number
  metrics: MetricResult[]
  days_left?: number
}
type Experiment = {
  id: string
  flag_id: string
  flag_key: string
  name: string
  hypothesis: string
  control: string
  primary_metric: Metric
  guardrails: Metric[]
  min_effect: number
  status: 'draft' | 'running' | 'ended' | 'archived'
  started_at?: string
  ended_at?: string
  decision?: string
  decision_note?: string
  remove_by?: string
  result: Result | null
}
type FlagLite = { id: string; key: string; name: string; kind: string; variants: { key: string }[]; archived_at?: string }

const BADGE: Record<Result['verdict'], [string, string]> = {
  ship: ['Ship', 'bg-positive-soft text-positive-text'],
  keep_running: ['Keep running', 'bg-[var(--neutral-3)] text-fg-2'],
  stop: ['Stop', 'bg-danger-soft text-danger-text'],
  check_failed: ['Check failed', 'bg-warning-soft text-warning-text'],
  no_data: ['Waiting for data', 'bg-[var(--neutral-3)] text-fg-3'],
}
const STATUS: Record<Experiment['status'], string> = { draft: 'Draft', running: 'Running', ended: 'Ended', archived: 'Archived' }

const pct = (x: number, digits = 1) => `${x > 0 ? '+' : ''}${(x * 100).toFixed(digits)}%`
const days = (from?: string, to?: string) => (from ? Math.max(0, Math.round(((to ? Date.parse(to) : Date.now()) - Date.parse(from)) / 86400e3)) : 0)

export function ExperimentsTab({ project, openId, adding, onCloseAdd }: { project: Project; openId: string | null; adding: boolean; onCloseAdd: () => void }) {
  const r = useResource<{ experiments: Experiment[]; hosted_limit: number }>(`/api/projects/${project.id}/experiments`)
  const still = useReducedMotion()
  const list = (r.data?.experiments ?? []).filter((e) => e.status !== 'archived')
  const dialog = adding && <AddExperiment project={project} onClose={onCloseAdd} onMade={(id) => (onCloseAdd(), r.reload(), setParams({ experiment: id }))} />
  if (openId)
    return (
      <>
        <ExperimentView project={project} id={openId} onChanged={r.reload} />
        {dialog}
      </>
    )
  return (
    <>
      {r.loading && !r.data && <Loading label="Loading experiments" />}
      {r.error && <EmptyState art="error500" title="Experiments could not load" body={r.error.message} />}
      {r.data && !list.length && (
        <EmptyState art="report" title="No experiments yet" body="An experiment is a flag with a question: split people between variants, pick the number that should move, and get a plain verdict: ship, keep running or stop." />
      )}
      {list.length > 0 && (
        <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
          {list.map((e, i) => {
            const v = e.result?.verdict
            return (
              <motion.li key={e.id} initial={still ? false : { opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3, ease: EASE, delay: Math.min(i, 8) * 0.03 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
                <button
                  onClick={() => setParams({ experiment: e.id })}
                  className="grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 px-4 py-3.5 text-left transition-colors duration-150 hover-fine:bg-hover md:grid-cols-[minmax(0,1.2fr)_minmax(0,1.4fr)_110px]"
                >
                  <span className="min-w-0">
                    <span className="block truncate text-md text-fg-1">{e.name}</span>
                    <span className="block truncate text-sm text-fg-4">
                      <span className="font-mono">{e.flag_key}</span> · {STATUS[e.status]}
                      {e.status === 'running' && `, day ${days(e.started_at) + 1}`}
                    </span>
                  </span>
                  <span className="hidden truncate text-sm text-fg-3 md:block">{e.status === 'draft' ? 'Not started' : (e.result?.sentence ?? 'Working out the first result')}</span>
                  <span className="text-right">
                    {v && e.status !== 'draft' ? <span className={`rounded-full px-2.5 py-0.5 text-xs font-medium ${BADGE[v][1]}`}>{BADGE[v][0]}</span> : <span className="text-sm text-fg-4">{STATUS[e.status]}</span>}
                  </span>
                </button>
              </motion.li>
            )
          })}
        </ul>
      )}
      {r.data && r.data.hosted_limit > 0 && <p className="mt-3 text-sm text-fg-4">Up to {r.data.hosted_limit} experiments run at once on this server; results refresh every 6 hours.</p>}
      {dialog}
    </>
  )
}

/* ── set up (FX-10) ── */

function MetricPicker({ project, value, onChange, label }: { project: Project; value: Metric; onChange: (m: Metric) => void; label: string }) {
  const goals = useResource<{ goals: { id: string; name: string }[] }>(`/api/projects/${project.id}/goals`)
  return (
    <div className="grid gap-2 sm:grid-cols-[180px_1fr]">
      <PillSelect
        variant="field"
        label={label}
        value={value.kind}
        onChange={(k) => onChange({ kind: k as Metric['kind'], name: k === 'revenue' ? 'Revenue per visitor' : '' })}
        options={[
          { id: 'event', label: 'An event' },
          { id: 'goal', label: 'A goal', hint: goals.data?.goals.length ? undefined : 'none yet' },
          { id: 'revenue', label: 'Revenue per visitor' },
        ]}
      />
      {value.kind === 'event' && <Input value={value.event ?? ''} onChange={(e) => onChange({ ...value, event: e.target.value, name: e.target.value })} placeholder="signed_up" spellCheck={false} autoComplete="off" aria-label={`${label} event`} />}
      {value.kind === 'goal' && (
        <PillSelect
          variant="field"
          label="Goal"
          placeholder="Pick a goal"
          value={value.goal_id ?? ''}
          onChange={(id) => onChange({ ...value, goal_id: id, name: goals.data?.goals.find((g) => g.id === id)?.name ?? '' })}
          options={(goals.data?.goals ?? []).map((g) => ({ id: g.id, label: g.name }))}
        />
      )}
      {value.kind === 'revenue' && <p className="self-center text-sm text-fg-3">Confirmed payments after each person saw the flag.</p>}
    </div>
  )
}

function AddExperiment({ project, onClose, onMade }: { project: Project; onClose: () => void; onMade: (id: string) => void }) {
  const flags = useResource<{ flags: FlagLite[] }>(`/api/projects/${project.id}/flags`)
  const usable = (flags.data?.flags ?? []).filter((f) => f.variants.length >= 2 && f.kind !== 'config')
  const [flagId, setFlagId] = useState('')
  const [name, setName] = useState('')
  const [hypothesis, setHypothesis] = useState('')
  const [control, setControl] = useState('')
  const [primary, setPrimary] = useState<Metric>({ kind: 'event', event: '', name: '' })
  const [guard, setGuard] = useState<Metric | null>(null)
  const [effect, setEffect] = useState('5')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const flag = usable.find((f) => f.id === flagId)
  const ready = !!flag && name.trim() && (primary.kind === 'revenue' || (primary.kind === 'event' ? !!primary.event?.trim() : !!primary.goal_id))
  const save = async (start: boolean) => {
    setBusy(true)
    setErr(null)
    try {
      const made = await api<{ id: string }>(`/api/projects/${project.id}/experiments`, {
        flag_id: flagId, name, hypothesis, control: control || flag?.variants[0]?.key, primary_metric: primary,
        guardrails: guard && (guard.kind === 'revenue' || guard.event || guard.goal_id) ? [guard] : [], min_effect: Number(effect) / 100,
      })
      if (start) await api(`/api/projects/${project.id}/experiments/${made.id}/start`, {})
      onMade(made.id)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      width={600}
      title="New experiment"
      help="Split people with a flag, then see what it did to one number."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button disabled={busy || !ready} onClick={() => save(false)}>
            Save as draft
          </Button>
          <Button variant="primary" leading={<Play />} disabled={busy || !ready} onClick={() => save(true)}>
            {busy ? 'Starting…' : 'Start'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Flag" description={flags.data && !usable.length ? 'No flag with two or more variants yet. Add one from the A/B test template first.' : 'It decides who sees which variant; its rules decide who is in.'}>
          <PillSelect
            variant="field"
            label="Flag"
            placeholder="Pick a flag"
            value={flagId}
            onChange={(id) => {
              setFlagId(id)
              const f = usable.find((x) => x.id === id)
              setControl(f?.variants[0]?.key ?? '')
              if (!name) setName(f?.name ?? '')
            }}
            options={usable.map((f) => ({ id: f.id, label: f.name || f.key, hint: f.variants.map((v) => v.key).join(' / ') }))}
          />
        </Field>
        <Field label="Name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Shorter checkout" autoComplete="off" />
        </Field>
        <Field label="What do you expect?" description="Optional. One sentence you can check later.">
          <Input value={hypothesis} onChange={(e) => setHypothesis(e.target.value)} placeholder="A shorter checkout gets more people to pay." autoComplete="off" />
        </Field>
        {flag && (
          <Field label="Compare against">
            <PillSelect variant="field" label="Control" value={control || flag.variants[0].key} onChange={setControl} options={flag.variants.map((v) => ({ id: v.key, label: v.key }))} />
          </Field>
        )}
        <Field label="The number that should move">
          <MetricPicker project={project} value={primary} onChange={setPrimary} label="Primary metric" />
        </Field>
        <Field label="Smallest change worth finding" description="Smaller changes need more people before there's a verdict.">
          <div className="flex items-center gap-2">
            <Input value={effect} onChange={(e) => setEffect(e.target.value.replace(/[^0-9.]/g, ''))} inputMode="decimal" className="w-24" aria-label="Minimum effect in percent" />
            <span className="text-md text-fg-3">%</span>
          </div>
        </Field>
        {guard ? (
          <Field label="Guardrail" description="If this gets clearly worse, the verdict says stop.">
            <MetricPicker project={project} value={guard} onChange={(m) => setGuard({ ...m, lower_is_better: guard.lower_is_better })} label="Guardrail" />
            <button type="button" role="checkbox" aria-checked={!!guard.lower_is_better} onClick={() => setGuard({ ...guard, lower_is_better: !guard.lower_is_better })} className="mt-2 flex items-center gap-2.5 text-md text-fg-2">
              <CheckBox on={!!guard.lower_is_better} /> Lower is better (like refunds or errors)
            </button>
          </Field>
        ) : (
          <button type="button" onClick={() => setGuard({ kind: 'event', event: '', name: '', lower_is_better: true })} className="press flex h-8 w-fit items-center gap-1.5 rounded-[8px] px-2 text-sm text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            <Plus className="size-3.5" /> Add a guardrail
          </button>
        )}
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

/* ── the result (FX-12) ── */

function LiftBar({ c }: { c: Cmp }) {
  // the interval on a scale of ±max(|ci|), 0 in the middle
  const span = Math.max(Math.abs(c.ci[0]), Math.abs(c.ci[1]), 0.01) * 1.15
  const x = (v: number) => 50 + (v / span) * 50
  const tone = c.ci[0] > 0 ? 'bg-[oklch(0.62_0.15_150)]' : c.ci[1] < 0 ? 'bg-[oklch(0.6_0.19_25)]' : 'bg-[var(--neutral-7)]'
  return (
    <span className="relative block h-2 w-full" aria-hidden>
      <span className="absolute inset-x-0 top-1/2 h-1.5 -translate-y-1/2 rounded-full bg-[var(--neutral-3)]" />
      <span className="absolute inset-y-[-3px] left-1/2 w-px bg-[var(--neutral-7)]" />
      <span className={`absolute top-1/2 h-1.5 -translate-y-1/2 rounded-full ${tone}`} style={{ left: `${x(c.ci[0])}%`, width: `${Math.max(1, x(c.ci[1]) - x(c.ci[0]))}%` }} />
      <span className="absolute top-1/2 size-2 -translate-x-1/2 -translate-y-1/2 rounded-full bg-fg-1" style={{ left: `${x(c.expected)}%` }} />
    </span>
  )
}

function MetricTable({ m }: { m: MetricResult }) {
  const fmt = (v: number) =>
    m.unit === 'rate' ? `${(v * 100).toFixed(1)}%` : new Intl.NumberFormat(undefined, { style: m.currency ? 'currency' : 'decimal', currency: m.currency || undefined, maximumFractionDigits: 2 }).format(v)
  return (
    <div className={`overflow-hidden rounded-[12px] ${PANEL}`}>
      <div className="flex items-baseline justify-between gap-3 border-b border-[var(--neutral-5)] px-4 py-3">
        <span className="text-md text-fg-1">{m.metric.name}</span>
        <span className="text-xs text-fg-4">{m.role === 'primary' ? 'Primary' : m.role === 'guardrail' ? `Guardrail${m.metric.lower_is_better ? ', lower is better' : ''}` : 'Secondary'}</span>
      </div>
      <div className="hidden grid-cols-[minmax(0,1fr)_90px_90px_minmax(160px,1.2fr)] gap-x-4 border-b border-[var(--neutral-5)] px-4 py-2 text-xs text-fg-4 sm:grid">
        <span>Variant</span>
        <span className="text-right">People</span>
        <span className="text-right">{m.unit === 'rate' ? 'Converted' : 'Per person'}</span>
        <span className="text-right">Change against control, with its likely range</span>
      </div>
      {m.variants.map((v) => (
        <div key={v.variant} className="grid grid-cols-[minmax(0,1fr)_90px_90px] items-center gap-x-4 border-b border-[var(--neutral-5)] px-4 py-2.5 last:border-b-0 sm:grid-cols-[minmax(0,1fr)_90px_90px_minmax(160px,1.2fr)]">
          <span className="min-w-0 truncate text-md text-fg-1">
            {v.variant}
            {v.control && v.variant !== 'control' && <span className="ml-1.5 text-sm text-fg-4">control</span>}
          </span>
          <span className="tabular text-right text-sm text-fg-3">{v.people.toLocaleString()}</span>
          <span className="tabular text-right text-md text-fg-1">{fmt(v.value)}</span>
          <span className="col-span-3 sm:col-span-1">
            {v.compare && !v.compare.error ? (
              <span className="flex items-center gap-3">
                <span className="w-full"><LiftBar c={v.compare} /></span>
                <span className="tabular w-[132px] shrink-0 text-right text-sm text-fg-2" title={`Between ${pct(v.compare.ci[0])} and ${pct(v.compare.ci[1])}`}>
                  {m.role === 'guardrail' ? `${pct(v.compare.expected)} pts` : pct(v.compare.expected)} <span className="text-fg-4">({pct(v.compare.ci[0], 0)} to {pct(v.compare.ci[1], 0)})</span>
                </span>
              </span>
            ) : (
              !v.control && <span className="text-sm text-fg-4">Not enough to compare yet</span>
            )}
          </span>
        </div>
      ))}
    </div>
  )
}

function ExperimentView({ project, id, onChanged }: { project: Project; id: string; onChanged: () => void }) {
  const r = useResource<Experiment>(`/api/projects/${project.id}/experiments/${id}`)
  const [busy, setBusy] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [ending, setEnding] = useState(false)
  const [archiving, setArchiving] = useState(false)
  const canEdit = project.role !== 'viewer'
  const act = async (what: string, body: object = {}) => {
    setBusy(what)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/experiments/${id}/${what}`, body)
      r.reload()
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(null)
    }
  }
  const e = r.data
  if (!e) return r.error ? <EmptyState art="notfound" title="Experiment not found" body={r.error.message} /> : <Loading label="Loading experiment" />
  const res = e.result
  const badge = res && e.status !== 'draft' ? BADGE[res.verdict] : null
  const variants = res?.metrics[0]?.variants.map((v) => v.variant) ?? []
  return (
    <div>
      <button onClick={() => setParams({ experiment: null })} className="press -ml-1.5 flex h-8 items-center gap-1.5 rounded-[8px] px-1.5 text-sm text-fg-3 hover-fine:text-fg-1">
        <ArrowLeft className="size-4" /> All experiments
      </button>
      <div className="mt-3 flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">{e.name}</h2>
          <p className="mt-0.5 text-md text-fg-3">
            Flag <button onClick={() => navigate(`/p/${project.id}/flags/${e.flag_id}`)} className="font-mono text-sm text-fg-2 underline decoration-[var(--neutral-6)] underline-offset-2 hover-fine:text-fg-1">{e.flag_key}</button>
            {' · '}
            {STATUS[e.status]}
            {e.started_at && `, ${days(e.started_at, e.ended_at)} ${days(e.started_at, e.ended_at) === 1 ? 'day' : 'days'}`}
          </p>
          {e.hypothesis && <p className="mt-2 max-w-[640px] text-md text-pretty text-fg-2">“{e.hypothesis}”</p>}
        </div>
        {canEdit && (
          <div className="flex flex-wrap gap-2">
            {e.status === 'draft' && <Button variant="primary" leading={<Play />} disabled={!!busy} onClick={() => act('start')}>{busy === 'start' ? 'Starting…' : 'Start'}</Button>}
            {e.status === 'running' && <Button leading={<RefreshCw />} disabled={!!busy} onClick={() => act('refresh')}>{busy === 'refresh' ? 'Refreshing…' : 'Refresh now'}</Button>}
            {e.status === 'running' && <Button variant="primary" onClick={() => setEnding(true)}>End experiment</Button>}
            {(e.status === 'ended' || e.status === 'draft') && <Button onClick={() => setArchiving(true)}>Archive</Button>}
          </div>
        )}
      </div>
      <FormError error={err} />

      {e.status === 'ended' && (
        <p className={`mt-5 rounded-[12px] px-4 py-3 text-md ${PANEL}`}>
          {e.decision?.startsWith('ship:') ? `Shipped ${e.decision.slice(5)} to everyone the flag reaches.` : 'Stopped; the flag was left as it was.'}
          {e.decision_note && <span className="text-fg-3"> {e.decision_note}</span>}
          {e.remove_by && <span className="text-fg-3"> Take the flag out of the code by {e.remove_by}.</span>}
        </p>
      )}

      {e.status === 'draft' ? (
        <EmptyState art="report" title="Not started" body={`Starting switches the flag on and counts everyone who sees it. The result looks at ${e.primary_metric.name}.`} />
      ) : !res ? (
        <Loading label="Working out the first result" />
      ) : (
        <>
          <div className={`mt-5 rounded-[14px] px-5 py-4 ${PANEL}`}>
            <div className="flex flex-wrap items-center gap-3">
              {badge && <span className={`rounded-full px-3 py-1 text-sm font-medium ${badge[1]}`}>{badge[0]}</span>}
              <span className="text-xs text-fg-4">as of {new Date(res.computed_at).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}</span>
            </div>
            <p className="mt-2 text-lg leading-7 text-pretty text-fg-1">{res.sentence}</p>
            <ul className="mt-3 flex flex-col gap-1.5">
              {res.checks.map((c) => (
                <li key={c.name} className="flex items-start gap-2 text-sm">
                  {c.ok ? <Check className="mt-0.5 size-4 shrink-0 text-positive-text" /> : <X className="mt-0.5 size-4 shrink-0 text-warning-text" />}
                  <span><span className="text-fg-1">{c.name}.</span> <span className="text-fg-3">{c.detail}</span></span>
                </li>
              ))}
              {res.seen_both > 0 && <li className="pl-6 text-sm text-fg-4">{res.seen_both.toLocaleString()} {res.seen_both === 1 ? 'person' : 'people'} saw two variants and are left out.</li>}
            </ul>
          </div>
          <div className="mt-4 flex flex-col gap-3">
            {res.metrics.map((m, i) => <MetricTable key={i} m={m} />)}
          </div>
          <p className="mt-3 text-sm text-fg-4">Each number counts only after a person first saw the flag. Results refresh every 6 hours; intervals stay valid however often you look.</p>
        </>
      )}

      {ending && (
        <EndDialog
          variants={variants.length ? variants : [e.control]}
          winner={res?.winner}
          control={e.control}
          busy={busy === 'end'}
          onClose={() => setEnding(false)}
          onEnd={async (b) => (await act('end', b), setEnding(false))}
        />
      )}
      {archiving && (
        <ArchiveDialog onClose={() => setArchiving(false)} onArchive={async (flag) => (await act('archive', { flag }), setArchiving(false), setParams({ experiment: null }))} />
      )}
    </div>
  )
}

/* ── end and archive (FX-13) ── */

function EndDialog({ variants, winner, control, busy, onClose, onEnd }: { variants: string[]; winner?: string; control: string; busy: boolean; onClose: () => void; onEnd: (b: { decision: string; note: string; remove_by: string }) => void }) {
  const [decision, setDecision] = useState(winner ? `ship:${winner}` : 'stop')
  const [note, setNote] = useState('')
  const [removeBy, setRemoveBy] = useState(() => new Date(Date.now() + 30 * 86400e3).toISOString().slice(0, 10))
  return (
    <Dialog
      open
      width={520}
      title="End experiment"
      help="Record what you decided. Shipping a variant gives it to everyone the flag reaches."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={busy} onClick={() => onEnd({ decision, note, remove_by: removeBy })}>
            {busy ? 'Ending…' : 'End experiment'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Decision">
          <PillSelect
            variant="field"
            label="Decision"
            value={decision}
            onChange={setDecision}
            options={[
              ...variants.filter((v) => v !== control).map((v) => ({ id: `ship:${v}`, label: `Ship ${v}`, hint: v === winner ? 'the verdict' : undefined })),
              { id: `ship:${control}`, label: `Keep ${control}`, hint: 'everyone gets control' },
              { id: 'stop', label: 'Stop, change nothing', hint: 'the flag stays as it is' },
            ]}
          />
        </Field>
        <Field label="Why" description="Optional. Kept with the experiment.">
          <Input value={note} onChange={(e) => setNote(e.target.value)} placeholder="Clear win on sign-ups, no change to refunds." autoComplete="off" />
        </Field>
        <Field label="Take the flag out of the code by" description="A reminder; the flag shows as stale after it.">
          <Input type="date" value={removeBy} onChange={(e) => setRemoveBy(e.target.value)} />
        </Field>
      </div>
    </Dialog>
  )
}

function ArchiveDialog({ onClose, onArchive }: { onClose: () => void; onArchive: (flag: boolean) => void }) {
  const [flag, setFlag] = useState(true)
  return (
    <Dialog
      open
      width={480}
      title="Archive experiment"
      help="It leaves the list; its result is kept."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={() => onArchive(flag)}>Archive</Button>
        </>
      }
    >
      <button type="button" role="checkbox" aria-checked={flag} onClick={() => setFlag(!flag)} className="flex items-start gap-2.5 text-left text-md text-fg-1">
        <CheckBox on={flag} />
        <span>
          Archive the flag too
          <span className="block text-sm text-fg-3">It stops being evaluated and leaves the rules. Only do this once the code no longer reads it.</span>
        </span>
      </button>
    </Dialog>
  )
}

export const ExperimentIcon = FlaskConical
