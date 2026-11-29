import { SQLView } from './SQL'
import { IconToggle } from '@platform/ui/components/patterns'
import { setParams, useLocation } from '../lib/router'
import { Archive, Code2, List } from 'lucide-react'
import { RetentionView } from './DataRetention'
import { eventLabel } from '../lib/eventNames'
import { useEffect, useMemo, useState } from 'react'
import { Loading } from '../components/Loading'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { api, put, useQuery, useResource, type ApiError, type Project } from '../lib/api'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { Dialog, Field } from '../components/Dialog'
import { ago } from '../lib/time'
import { MakeGoal } from '../components/MakeGoal'

/* ─────────────────────────────────────────────────────────
 * DATA: every event the project has seen
 *   the list    name (plain, with the raw name for developers),
 *               what it means in the team's words, how often,
 *               how recently
 *   an event    opens its card: the description to write or
 *               edit, and every property it carries over the
 *               last 30 days, with how often it is there, its
 *               kind and a few example values
 * ───────────────────────────────────────────────────────── */

type Def = { description: string; updated_at: string; by: string }
type Prop = { key: string; seen: number; share: number; distinct: number; examples: string[] | null; type: 'string' | 'number' | 'boolean' | 'object' }

export function DataPage({ project }: { project: Project }) {
  const { search } = useLocation()
  const t = new URLSearchParams(search).get('tab')
  const tab = t === 'sql' || t === 'retention' ? t : 'events'
  return (
    <div className="mx-auto w-full max-w-[1120px] px-4 pt-8 pb-16 sm:px-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Data</h1>
        <IconToggle value={tab} onChange={(v) => setParams({ tab: v === 'events' ? null : v })} items={[{ id: 'events', label: 'Events', icon: <List /> }, { id: 'sql', label: 'SQL', icon: <Code2 /> }, { id: 'retention', label: 'Retention', icon: <Archive /> }]} />
      </div>
      <div className="pt-6">{tab === 'sql' ? <SQLView project={project} /> : tab === 'retention' ? <RetentionView project={project} /> : <EventsView project={project} />}</div>
    </div>
  )
}

function EventsView({ project }: { project: Project }) {
  const q = useQuery<{ event: string; total: number; last_seen: string }[][]>(project.id, { kind: 'event_names' }, 10_000)
  const defs = useResource<{ definitions: Record<string, Def> }>(`/api/projects/${project.id}/event-definitions`)
  const goals = useResource<{ goals: { kind: string; match: string }[] }>(`/api/projects/${project.id}/goals`)
  const isGoal = new Set((goals.data?.goals ?? []).filter((g) => g.kind === 'event').map((g) => g.match))
  const canEdit = project.role !== 'viewer'
  const [find, setFind] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const d = defs.data?.definitions ?? {}
  const rows = useMemo(() => {
    const f = find.toLowerCase()
    return (q.data?.[0] ?? []).filter((r) => r.event.toLowerCase().includes(f) || eventLabel(r.event).toLowerCase().includes(f) || (d[r.event]?.description ?? '').toLowerCase().includes(f))
  }, [q.data, find, d])
  const described = (q.data?.[0] ?? []).filter((r) => d[r.event]).length
  return (
    <div>
      <div className="flex flex-wrap items-end gap-4">
        <div className="flex-1">
          <p className="text-md text-fg-3">
            Every event received. Open one to see its properties and say what it means.
            {q.data && (q.data[0]?.length ?? 0) > 0 && <span className="text-fg-4"> {described} of {q.data[0].length} described.</span>}
          </p>
        </div>
        <Input placeholder="Find an event" value={find} onChange={(e) => setFind(e.target.value)} className="w-full sm:w-64" aria-label="Find an event" />
      </div>
      {q.error && <ErrorNote error={q.error} />}
      {q.loading && !q.data && <Loading label="Loading events" />}
      {rows.length > 0 && (
        <div className="mt-6">
          <DataTable
            caption="Events"
            maxHeight={680}
            rows={rows}
            rowKey={(r) => r.event}
            onRowClick={(r) => setOpen(r.event)}
            rowLabel={(r) => `Open ${eventLabel(r.event)}`}
            columns={[
              {
                key: 'event',
                label: 'Event',
                width: '1.4fr',
                cell: (r) => (
                  <span className="min-w-0">
                    <span className="block truncate text-md text-fg-1">{eventLabel(r.event)}</span>
                    {eventLabel(r.event) !== r.event && <span className="block truncate font-mono text-sm text-fg-4">{r.event}</span>}
                  </span>
                ),
              },
              {
                key: 'means',
                label: 'What it means',
                width: '2fr',
                cell: (r) => (d[r.event] ? <span className="line-clamp-2 text-md text-fg-2">{d[r.event].description}</span> : <span className="text-md text-fg-4">Not described yet</span>),
              },
              { key: 'total', label: 'Total', width: '0.6fr', cell: (r) => <span className="tabular-nums">{Number(r.total).toLocaleString()}</span> },
              { key: 'seen', label: 'Last seen', width: '0.8fr', cell: (r) => <span className="text-fg-3">{ago(r.last_seen)}</span> },
              {
                key: 'goal',
                label: '',
                width: '120px',
                cell: (r) =>
                  canEdit && goals.data && !r.event.startsWith('$') ? (
                    <span className="flex w-full justify-end">
                      <MakeGoal key={r.event + isGoal.has(r.event)} projectId={project.id} event={r.event} done={isGoal.has(r.event)} onMade={goals.reload} />
                    </span>
                  ) : null,
              },
            ]}
          />
        </div>
      )}
      {q.data && !rows.length && (find ? <EmptyState art="search" title={`No event matches "${find}"`} body="Check the spelling, or clear the search." /> : <EmptyState art="satellite" title="No events yet" body="Events appear here seconds after your site or app sends them." />)}
      <EventCard project={project} event={open} def={open ? d[open] : undefined} onClose={() => setOpen(null)} onSaved={defs.reload} />
    </div>
  )
}

function EventCard({ project, event, def, onClose, onSaved }: { project: Project; event: string | null; def?: Def; onClose: () => void; onSaved: () => void }) {
  const can = project.role !== 'viewer'
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [props, setProps] = useState<{ read: number; properties: Prop[] } | null>(null)
  const [propsErr, setPropsErr] = useState<ApiError | null>(null)
  useEffect(() => {
    if (!event) return
    setText(def?.description ?? '')
    setErr(null)
    setProps(null)
    setPropsErr(null)
    api<{ read: number; properties: Prop[] }>(`/api/projects/${project.id}/event-properties?event=${encodeURIComponent(event)}`)
      .then(setProps)
      .catch((e) => setPropsErr(e as ApiError))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [event, project.id])
  const dirty = text.trim() !== (def?.description ?? '')
  const save = async () => {
    if (!event) return
    setBusy(true)
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/event-definitions/${encodeURIComponent(event)}`, { description: text })
      onSaved()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const own = (props?.properties ?? []).filter((p) => !p.key.startsWith('$'))
  const builtIn = (props?.properties ?? []).filter((p) => p.key.startsWith('$'))
  return (
    <Dialog
      open={!!event}
      width={640}
      title={event ? eventLabel(event) : ''}
      help={event && eventLabel(event) !== event ? <span className="font-mono">{event}</span> : undefined}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Close
          </Button>
          {can && (
            <Button variant="primary" disabled={!dirty || busy} onClick={save}>
              {busy ? 'Saving' : 'Save description'}
            </Button>
          )}
        </>
      }
    >
      <Field label="What it means" hint={def?.by ? `Last written by ${def.by}, ${ago(def.updated_at)}.` : undefined}>
        <textarea
          value={text}
          disabled={!can}
          onChange={(e) => setText(e.target.value)}
          rows={2}
          maxLength={500}
          placeholder={can ? 'Say when it is sent, in a sentence. For example: someone finishes checkout and pays.' : 'Nobody has described it yet.'}
          className="w-full resize-none rounded-[10px] bg-raised px-3 py-2.5 text-md text-fg-1 shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none placeholder:text-fg-4 focus:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.18)] [@media(pointer:coarse)]:text-[16px]"
        />
      </Field>
      <FormError error={err} />
      <div className="mt-5">
        <div className="mb-2 flex items-baseline justify-between gap-3">
          <span className="text-md font-medium text-fg-1">Properties</span>
          {props && <span className="text-sm text-fg-4">From the last {props.read.toLocaleString()} events, 30 days at most</span>}
        </div>
        {propsErr && <ErrorNote error={propsErr} />}
        {!props && !propsErr && <Loading label="Reading properties" size="inline" />}
        {props && !props.properties.length && <EmptyState art="search" size="inline" title="No properties" body="This event arrives with nothing attached." />}
        {props && props.properties.length > 0 && (
          <div className="max-h-[360px] overflow-auto rounded-[10px] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            {[...own, ...builtIn].map((p, i) => (
              <div key={p.key} className={`grid grid-cols-[minmax(0,1fr)_72px] gap-3 px-3.5 py-2.5 ${i ? 'border-t border-[var(--neutral-4)]' : ''}`}>
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="truncate font-mono text-[13px] text-fg-1">{p.key}</span>
                    <span className="shrink-0 rounded-full bg-pressed px-1.5 py-px text-[11px] text-fg-3">{p.type}</span>
                  </div>
                  {!!p.examples?.length && <div className="mt-0.5 truncate text-sm text-fg-4">{p.examples.join(', ')}</div>}
                </div>
                <div className="text-right">
                  <div className="tabular-nums text-md text-fg-1">{Math.round(p.share * 100)}%</div>
                  <div className="text-xs text-fg-4">{p.distinct.toLocaleString()} {p.distinct === 1 ? "value" : "values"}</div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </Dialog>
  )
}
