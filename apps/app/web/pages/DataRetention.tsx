import { useEffect, useState } from 'react'
import { Download, Eye, Plus, Trash2, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { PillSelect } from '@platform/ui/components/product'
import { api, put, useQuery, useResource, type ApiError, type Project } from '../lib/api'
import { eventLabel, eventOptions } from '../lib/eventNames'
import { Block } from '../components/Block'
import { Dialog } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'

/* ─────────────────────────────────────────────────────────
 * DATA, RETENTION (PRD 7.6, 7.7)
 *   keep      how long each kind of data stays: events, error
 *             events, bot traffic, replays, and chosen events
 *             sooner; a change shows what it removes first, and
 *             runs at 3am project time
 *   delete    events by name, a property and dates: preview the
 *             count and a sample, then delete; it cannot be
 *             undone
 *   history   every deletion, by a person or a rule, verified,
 *             with a certificate to download
 *   who       everyone sees it; project admins change it
 * ───────────────────────────────────────────────────────── */

type Rule = { kind: string; days: number | null; events: string[]; default: boolean }
type Rules = { rules: Record<string, Rule>; replays: number | null; timezone: string; last_run: string; stored: { rows: number; bytes: number } }
type Deletion = { id: number; kind: 'bulk' | 'retention'; description: string; status: string; expected: number; counts: { deleted?: Record<string, number> }; error?: string; by: string; created_at: string; finished_at?: string }
type Prop = { key: string; op: string; value: string }
type Preview = { rows: number; bytes: number; says: string; sample: { timestamp: string; event: string; person: string; pathname: string; properties: string }[] }

const DAYS = [
  { id: 'forever', label: 'Forever' },
  { id: '30', label: '30 days' },
  { id: '90', label: '90 days' },
  { id: '180', label: '6 months' },
  { id: '365', label: '1 year' },
  { id: '730', label: '2 years' },
]
const keepLabel = (d: number | null) => DAYS.find((x) => x.id === String(d ?? 'forever'))?.label ?? `${d} days`
const toDays = (id: string) => (id === 'forever' ? null : Number(id))
const options = (d: number | null) => (DAYS.some((x) => x.id === String(d ?? 'forever')) ? DAYS : [...DAYS, { id: String(d), label: `${d} days` }])

export function bytes(n: number) {
  if (n < 1024) return `${n} B`
  if (n < 1024 ** 2) return `${Math.round(n / 1024)} KB`
  if (n < 1024 ** 3) return `${(n / 1024 ** 2).toFixed(n < 10 * 1024 ** 2 ? 1 : 0)} MB`
  return `${(n / 1024 ** 3).toFixed(1)} GB`
}
const fmt = (n: number) => n.toLocaleString()

export function RetentionView({ project }: { project: Project }) {
  const admin = project.role === 'admin'
  const r = useResource<Rules>(`/api/projects/${project.id}/retention`)
  const hist = useResource<{ deletions: Deletion[] }>(`/api/projects/${project.id}/deletions`)
  const busy = hist.data?.deletions.some((d) => d.status === 'received' || d.status === 'deleting')
  useEffect(() => {
    if (!busy) return
    const t = setInterval(() => (hist.reload(), r.reload()), 2000)
    return () => clearInterval(t)
  }, [busy, hist, r])
  return (
    <div className="flex flex-col">
      <Keep project={project} admin={admin} r={r} onDone={() => (r.reload(), hist.reload())} />
      <Delete project={project} admin={admin} onDone={() => (hist.reload(), r.reload())} />
      <History project={project} list={hist.data?.deletions} loading={hist.loading} />
    </div>
  )
}

/* ── how long to keep ─────────────────────────────────── */

function Keep({ project, admin, r, onDone }: { project: Project; admin: boolean; r: ReturnType<typeof useResource<Rules>>; onDone: () => void }) {
  const names = useQuery<{ event: string; total: number }[][]>(project.id, { kind: 'event_names' })
  const events = eventOptions(names.data?.[0] ?? [])
  const [asking, setAsking] = useState<{ kind: string; days: number | null; events?: string[]; label: string } | null>(null)
  if (!r.data) return <Block title="How long to keep data">{r.error ? <FormError error={r.error} /> : <Loading size="inline" label="Loading retention" />}</Block>
  const rules = r.data.rules
  const sooner = { ...rules.events_filter, events: rules.events_filter.events ?? [] }
  const row = (kind: string, label: string, says: string, days: number | null, isDefault?: boolean) => (
    <li key={kind} className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--neutral-5)] px-4 py-3 last:border-b-0">
      <div className="min-w-0">
        <div className="text-md text-fg-1">{label}</div>
        <div className="text-sm text-fg-3">
          {says}
          {isDefault ? ' The default.' : ''}
        </div>
      </div>
      {admin ? (
        <PillSelect label={`Keep ${label.toLowerCase()} for`} value={String(days ?? 'forever')} options={kind === 'replays' ? options(days).filter((o) => o.id !== 'forever') : options(days)} onChange={(v) => setAsking({ kind, days: toDays(v), label })} />
      ) : (
        <span className="text-md text-fg-2">{keepLabel(days)}</span>
      )}
    </li>
  )
  return (
    <Block
      title="How long to keep data"
      help={`Anything older is removed each night at 3am (${r.data.timezone}). Free on every plan.`}
    >
      <ul className="overflow-hidden rounded-[10px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)]">
        {row('events', 'Events', 'Pageviews, clicks and everything you send.', rules.events.days, rules.events.default)}
        {row('errors', 'Error events', 'Each time an error happened. Issues stay listed.', rules.errors.days, rules.errors.default)}
        {row('bots', 'Bot traffic', 'Visits from crawlers and scripts, already left out of charts.', rules.bots.days, rules.bots.default)}
        {r.data.replays != null && row('replays', 'Replays', 'Session recordings and heatmap clicks.', r.data.replays)}
        <li className="flex flex-col gap-3 px-4 py-3">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="text-md text-fg-1">Some events sooner</div>
              <div className="text-sm text-fg-3">Noisy events you only need for a while, like autocapture.</div>
            </div>
            {admin ? (
              <PillSelect
                label="Keep the chosen events for"
                value={String(sooner.days ?? 'forever')}
                options={options(sooner.days).map((o) => (o.id === 'forever' ? { ...o, label: 'Off' } : o))}
                onChange={(v) => setAsking({ kind: 'events_filter', days: toDays(v), events: sooner.events, label: 'Chosen events' })}
              />
            ) : (
              <span className="text-md text-fg-2">{sooner.days ? keepLabel(sooner.days) : 'Off'}</span>
            )}
          </div>
          {(admin || sooner.events.length > 0) && (
            <Picker
              value={sooner.events}
              options={events}
              disabled={!admin}
              add="Add an event"
              onChange={(list) => setAsking({ kind: 'events_filter', days: sooner.days ?? (list.length ? 90 : null), events: list, label: 'Chosen events' })}
            />
          )}
        </li>
      </ul>
      <p className="mt-3 text-sm text-fg-3 tabular-nums">
        Stored now: {fmt(r.data.stored.rows)} rows, about {bytes(r.data.stored.bytes)}. {r.data.last_run ? `Last run ${new Date(r.data.last_run).toLocaleString()}.` : 'The rules have not run yet.'}
      </p>
      {asking && <ChangeRule project={project} change={asking} onClose={() => setAsking(null)} onSaved={() => (setAsking(null), onDone())} />}
    </Block>
  )
}

// a change says what it removes before it is saved
function ChangeRule({ project, change, onClose, onSaved }: { project: Project; change: { kind: string; days: number | null; events?: string[]; label: string }; onClose: () => void; onSaved: () => void }) {
  const [pv, setPv] = useState<{ rows: number; bytes?: number; unit: string } | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const body = { kind: change.kind, days: change.days, events: change.events }
  useEffect(() => {
    api<{ rows: number; bytes?: number; unit: string }>(`/api/projects/${project.id}/retention/preview`, body).then(setPv, (e) => setErr(e as ApiError))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/retention/${change.kind}`, body)
      onSaved()
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  const what = change.kind === 'events_filter' && change.events?.length ? change.events.map(eventLabel).join(', ') : change.label.toLowerCase()
  const title = change.days == null ? (change.kind === 'events_filter' ? 'Stop deleting these sooner' : `Keep ${what} forever`) : `Keep ${what} for ${keepLabel(change.days).toLowerCase()}`
  return (
    <Dialog
      open
      title={title}
      help={change.days == null ? 'Nothing more is removed by this rule.' : 'The change runs tonight at 3am. Removed data cannot be brought back.'}
      onClose={onClose}
      footer={
        <>
          <span className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant={pv && pv.rows > 0 ? 'danger' : 'primary'} disabled={!pv || busy} onClick={save}>
            Save
          </Button>
        </>
      }
    >
      {!pv && !err && <Loading size="inline" label="Counting what this removes" />}
      {pv && change.days != null && (
        <p className="text-md text-fg-1 tabular-nums">
          {pv.rows === 0 ? 'Nothing is old enough to be removed yet.' : `This removes ${fmt(pv.rows)} ${pv.unit === 'recordings' ? (pv.rows === 1 ? 'recording' : 'recordings') : 'rows'}${pv.bytes ? `, about ${bytes(pv.bytes)}` : ''}, tonight.`}
        </p>
      )}
      <FormError error={err} />
    </Dialog>
  )
}

/* ── event chips ──────────────────────────────────────── */

function Picker({ value, options, onChange, disabled, add }: { value: string[]; options: { id: string; label: string }[]; onChange: (v: string[]) => void; disabled?: boolean; add: string }) {
  value = value ?? []
  const free = options.filter((o) => !value.includes(o.id))
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {value.map((ev) => (
        <span key={ev} className="flex h-7 items-center gap-1 rounded-[7px] bg-[var(--neutral-3)] pr-1 pl-2.5 text-sm text-fg-1">
          {eventLabel(ev)}
          {!disabled && (
            <button type="button" aria-label={`Remove ${eventLabel(ev)}`} onClick={() => onChange(value.filter((x) => x !== ev))} className="hit flex size-5 items-center justify-center rounded-[5px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
              <X className="size-3" />
            </button>
          )}
        </span>
      ))}
      {!disabled && free.length > 0 && <PillSelect size="sm" label={add} value={'' as string} placeholder={add} icon={<Plus />} options={free} onChange={(v) => onChange([...value, v])} />}
    </div>
  )
}

/* ── delete events ────────────────────────────────────── */

const OPS = [
  { id: 'is', label: 'is' },
  { id: 'is_not', label: 'is not' },
  { id: 'contains', label: 'contains' },
  { id: 'not_contains', label: 'does not contain' },
  { id: 'is_set', label: 'is set' },
  { id: 'is_not_set', label: 'is not set' },
]

function Delete({ project, admin, onDone }: { project: Project; admin: boolean; onDone: () => void }) {
  const names = useQuery<{ event: string; total: number }[][]>(admin ? project.id : null, { kind: 'event_names' })
  const events = eventOptions(names.data?.[0] ?? [])
  const [picked, setPicked] = useState<string[]>([])
  const [prop, setProp] = useState<Prop>({ key: '', op: 'is', value: '' })
  const [from, setFrom] = useState('')
  const [to, setTo] = useState('')
  const [pv, setPv] = useState<Preview | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const filter = { events: picked, property: prop.key.trim() ? { ...prop, key: prop.key.trim() } : undefined, from, to }
  const key = JSON.stringify(filter)
  useEffect(() => setPv(null), [key])
  if (!admin)
    return (
      <Block title="Delete events" help="Admins can delete events sent by mistake.">
        <span />
      </Block>
    )
  const preview = async () => {
    setBusy(true)
    setErr(null)
    try {
      setPv(await api<Preview>(`/api/projects/${project.id}/deletions/preview`, filter))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const run = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/deletions`, { ...filter, expected: pv?.rows ?? 0 })
      setConfirm(false)
      setPv(null)
      setPicked([])
      setProp({ key: '', op: 'is', value: '' })
      setFrom('')
      setTo('')
      onDone()
    } catch (e) {
      setErr(e as ApiError)
      setConfirm(false)
    } finally {
      setBusy(false)
    }
  }
  const valueless = prop.op === 'is_set' || prop.op === 'is_not_set'
  return (
    <Block title="Delete events" help="Events sent by mistake. This cannot be undone.">
      <div className="flex flex-col gap-4 rounded-[10px] bg-raised p-4 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
        <div className="grid gap-1.5 sm:grid-cols-[120px_1fr] sm:items-center">
          <span className="text-sm text-fg-3">Events</span>
          {picked.length ? <Picker value={picked} options={events} onChange={setPicked} add="Add an event" /> : <Picker value={[]} options={events} onChange={setPicked} add="Any event" />}
        </div>
        <div className="grid gap-1.5 sm:grid-cols-[120px_1fr] sm:items-center">
          <span className="text-sm text-fg-3">Property</span>
          <div className="flex flex-wrap items-center gap-2">
            <Input value={prop.key} onChange={(e) => setProp({ ...prop, key: e.target.value })} placeholder="Any property, like plan" aria-label="Property name" className="w-full sm:w-48" autoComplete="off" />
            <PillSelect label="How it matches" value={prop.op} options={OPS} onChange={(v) => setProp({ ...prop, op: v })} />
            {!valueless && <Input value={prop.value} onChange={(e) => setProp({ ...prop, value: e.target.value })} placeholder="Value" aria-label="Property value" className="w-full sm:w-48" autoComplete="off" />}
          </div>
        </div>
        <div className="grid gap-1.5 sm:grid-cols-[120px_1fr] sm:items-center">
          <span className="text-sm text-fg-3">Dates</span>
          <div className="flex flex-wrap items-center gap-2">
            <Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} aria-label="First day" className="w-full sm:w-44" />
            <span className="text-sm text-fg-4">to</span>
            <Input type="date" value={to} onChange={(e) => setTo(e.target.value)} aria-label="Last day" className="w-full sm:w-44" />
          </div>
        </div>
        <div>
          <Button leading={<Eye />} disabled={busy} onClick={preview}>
            Preview
          </Button>
        </div>
        <FormError error={err} />
      </div>

      {pv && (
        <div className="mt-4">
          <div className="mb-2 flex flex-wrap items-center gap-3">
            <p className="flex-1 text-md text-fg-1 tabular-nums">
              {pv.rows === 0 ? 'No events match.' : `${fmt(pv.rows)} ${pv.rows === 1 ? 'event matches' : 'events match'}, about ${bytes(pv.bytes)}.`} <span className="text-fg-3">{pv.says}</span>
            </p>
            {pv.rows > 0 && (
              <Button variant="danger" leading={<Trash2 />} disabled={busy} onClick={() => setConfirm(true)}>
                Delete {fmt(pv.rows)} {pv.rows === 1 ? 'event' : 'events'}
              </Button>
            )}
          </div>
          {pv.sample.length > 0 && (
            <div className="overflow-x-auto rounded-[10px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)]">
              <table className="w-full min-w-[640px] text-md">
                <thead className="text-left text-sm text-fg-3">
                  <tr>
                    {['When', 'Event', 'Who', 'Page', 'Properties'].map((h) => (
                      <th key={h} className="border-b border-[var(--neutral-5)] px-3 py-2 font-normal">
                        {h}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {pv.sample.map((s, i) => (
                    <tr key={i} className="text-fg-1">
                      <td className="border-b border-[var(--neutral-4)] px-3 py-1.5 whitespace-nowrap tabular-nums">{new Date(s.timestamp).toLocaleString()}</td>
                      <td className="border-b border-[var(--neutral-4)] px-3 py-1.5">{eventLabel(s.event)}</td>
                      <td className="max-w-[160px] truncate border-b border-[var(--neutral-4)] px-3 py-1.5 text-fg-2">{s.person}</td>
                      <td className="max-w-[160px] truncate border-b border-[var(--neutral-4)] px-3 py-1.5 text-fg-2">{s.pathname}</td>
                      <td className="max-w-[260px] truncate border-b border-[var(--neutral-4)] px-3 py-1.5 font-mono text-[12px] text-fg-3" title={s.properties}>
                        {s.properties}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <p className="px-3 py-2 text-sm text-fg-4">The newest {pv.sample.length} of them.</p>
            </div>
          )}
        </div>
      )}

      <Dialog
        open={confirm}
        title={`Delete ${fmt(pv?.rows ?? 0)} events?`}
        help={`${pv?.says ?? ''}. They are gone for good: charts, people and exports will no longer include them.`}
        onClose={() => setConfirm(false)}
        footer={
          <>
            <span className="flex-1" />
            <Button variant="ghost" onClick={() => setConfirm(false)}>
              Cancel
            </Button>
            <Button variant="danger" leading={<Trash2 />} disabled={busy} onClick={run}>
              {busy ? 'Deleting' : 'Delete for good'}
            </Button>
          </>
        }
      >
        <span />
      </Dialog>
    </Block>
  )
}

/* ── history ──────────────────────────────────────────── */

const STATUS: Record<string, string> = { received: 'Waiting', deleting: 'Deleting', verified: 'Done, checked', failed: 'Failed' }

function History({ project, list, loading }: { project: Project; list?: Deletion[]; loading: boolean }) {
  return (
    <Block title="Deleted" help="Everything removed, each with a certificate.">
      {loading && !list && <Loading size="inline" label="Loading deletions" />}
      {list && !list.length && <EmptyState size="inline" art="shredder" title="Nothing deleted yet" body="Deletions and rule runs show here." />}
      {list && list.length > 0 && (
        <ul className="overflow-hidden rounded-[10px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)]">
          {list.map((d) => {
            const n = Object.values(d.counts.deleted ?? {}).reduce((a, b) => a + b, 0)
            return (
              <li key={d.id} className="flex flex-wrap items-center gap-3 border-b border-[var(--neutral-5)] px-4 py-3 last:border-b-0">
                <div className="min-w-0 flex-1">
                  <div className="truncate text-md text-fg-1">{d.description}</div>
                  <div className="text-sm text-fg-3 tabular-nums">
                    {d.kind === 'retention' ? 'Retention rule' : d.by || 'Someone'} · {new Date(d.created_at).toLocaleString()} · {d.status === 'verified' ? `${fmt(n)} removed` : `${fmt(d.expected)} to remove`}
                    {d.error ? ` · ${d.error}` : ''}
                  </div>
                </div>
                <span className={`text-sm ${d.status === 'failed' ? 'text-danger-text' : 'text-fg-2'}`}>{STATUS[d.status] ?? d.status}</span>
                {d.status === 'verified' && (
                  <a href={`/api/projects/${project.id}/deletions/${d.id}/certificate`} aria-label={`Download the certificate for ${d.description}`} title="Certificate" className="hit press flex size-8 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                    <Download className="size-4" />
                  </a>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </Block>
  )
}
