import { useEffect, useState } from 'react'
import { Download, Layers, ListChecks, Plus, RotateCw, Trash2, Upload, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, PillSelect } from '@platform/ui/components/product'
import { Segmented } from '@platform/ui/components/navigation'
import { api, del, patch, useQuery, useResource, type ApiError, type Project } from '../lib/api'
import { navigate, setParams } from '../lib/router'
import { useCohorts, type Cohort } from '../lib/cohorts'
import { eventLabel, eventOptions } from '../lib/eventNames'
import { ago } from '../lib/time'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { Loading } from '../components/Loading'
import { Chip, Chips, Crumbs, Section, Title, Mark, READING } from '../components/Profile'

/* ─────────────────────────────────────────────────────────
 * COHORTS (PRD 10.8)
 *   list      name, made from rules or a list, how many
 *             people, and its state: calculating, or failed
 *             with the reason and Retry
 *   new       rules (did an event N times in D days, has a
 *             property, first seen, in another cohort; all or
 *             any) or a list (paste ids or emails, or a CSV)
 *   one       the rules in words, the members, Export CSV,
 *             Recalculate; used as a filter or a breakdown in
 *             every insight (the People and Break down rows)
 * ───────────────────────────────────────────────────────── */

type Rule = { type: 'did' | 'has' | 'first' | 'cohort'; event?: string; op?: string; count?: number; days?: number; key?: string; value?: string; cohort?: number }
type Def = { match: 'all' | 'any'; rules: Rule[] }

const DAYS = [
  { id: '0', label: 'ever' },
  { id: '7', label: 'in the last 7 days' },
  { id: '30', label: 'in the last 30 days' },
  { id: '90', label: 'in the last 90 days' },
  { id: '365', label: 'in the last year' },
]
const FIRST_DAYS = ['7', '14', '30', '60', '90', '180', '365'].map((d) => ({ id: d, label: `${d} days` }))
const KINDS = [
  { id: 'did', label: 'Did an event' },
  { id: 'has', label: 'Has a property' },
  { id: 'first', label: 'First seen' },
  { id: 'cohort', label: 'In another cohort' },
]
const COUNTS = [
  { id: 'at_least', label: 'at least' },
  { id: 'exactly', label: 'exactly' },
  { id: 'at_most', label: 'at most' },
  { id: 'none', label: 'never' },
]
const PROP_OPS = [
  { id: 'is', label: 'is' },
  { id: 'is_not', label: 'is not' },
  { id: 'contains', label: 'contains' },
  { id: 'set', label: 'is set' },
  { id: 'not_set', label: 'is not set' },
]

const fresh = (type: Rule['type']): Rule =>
  type === 'did' ? { type, event: '', op: 'at_least', count: 1, days: 30 } : type === 'has' ? { type, key: 'plan', op: 'is', value: '' } : type === 'first' ? { type, op: 'within', days: 30 } : { type, op: 'in', cohort: 0 }

const plural = (n: number, one: string, many: string) => `${n.toLocaleString()} ${n === 1 ? one : many}`

/** a rule in words, for the cohort's page */
function says(r: Rule, cohorts: Cohort[]): string {
  const when = !r.days ? '' : r.days === 365 ? ' in the last year' : ` in the last ${r.days} days`
  switch (r.type) {
    case 'did':
      if (r.op === 'none') return `never did ${eventLabel(r.event ?? '')}${when}`
      return `did ${eventLabel(r.event ?? '')} ${r.op === 'exactly' ? 'exactly' : r.op === 'at_most' ? 'at most' : 'at least'} ${plural(r.count ?? 1, 'time', 'times')}${when}`
    case 'has':
      return r.op === 'set' ? `has ${r.key} set` : r.op === 'not_set' ? `has no ${r.key}` : `${r.key} ${r.op === 'is_not' ? 'is not' : r.op === 'contains' ? 'contains' : 'is'} "${r.value}"`
    case 'first':
      return `was first seen ${r.op === 'before' ? 'more than' : 'within the last'} ${r.days} days${r.op === 'before' ? ' ago' : ''}`
    default:
      return `is ${r.op === 'not_in' ? 'not ' : ''}in ${cohorts.find((c) => c.id === r.cohort)?.name ?? 'a cohort'}`
  }
}

function State({ c, onRetry }: { c: Cohort; onRetry?: () => void }) {
  if (c.status === 'calculating') return <span className="animate-pulse text-fg-3 motion-reduce:animate-none">Calculating</span>
  if (c.status === 'error')
    return (
      <span className="flex items-center gap-2">
        <span className="text-danger-text">Failed</span>
        {onRetry && (
          <button type="button" onClick={(e) => (e.stopPropagation(), onRetry())} className="press flex h-6 items-center gap-1 rounded-[6px] px-1.5 text-sm text-fg-2 hover-fine:bg-hover">
            <RotateCw className="size-3.5" /> Retry
          </button>
        )}
      </span>
    )
  return <span className="tabular-nums text-fg-1">{c.members.toLocaleString()}</span>
}

/* ── the list ─────────────────────────────────────────── */

export function CohortList({ project }: { project: Project }) {
  const r = useCohorts(project)
  const [making, setMaking] = useState(false)
  const list = r.data?.cohorts ?? []
  const can = project.role !== 'viewer'
  // while one calculates, look again every two seconds
  useEffect(() => {
    if (!list.some((c) => c.status === 'calculating')) return
    const t = setInterval(r.reload, 2000)
    return () => clearInterval(t)
  }, [list, r.reload])
  const retry = async (c: Cohort) => (await api(`/api/projects/${project.id}/cohorts/${c.id}/calculate`, {}), r.reload())
  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <p className="text-md text-fg-3">Saved groups of people. Use one in any insight as a filter or a breakdown.</p>
        {can && (
          <Button variant="primary" leading={<Plus />} onClick={() => setMaking(true)}>
            New cohort
          </Button>
        )}
      </div>
      {r.error && <ErrorNote error={r.error} />}
      {!r.data && !r.error && <Loading label="Loading cohorts" />}
      {r.data && !list.length && (
        <EmptyState art="segment" title="No cohorts yet" body="Group people by what they did or who they are, like everyone who bought twice this month.">
          {can && (
            <Button variant="primary" leading={<Plus />} onClick={() => setMaking(true)}>
              New cohort
            </Button>
          )}
        </EmptyState>
      )}
      {list.length > 0 && (
        <DataTable
          caption="Cohorts"
          rows={list}
          rowKey={(c) => String(c.id)}
          onRowClick={(c) => setParams({ cohort: String(c.id) })}
          rowLabel={(c) => `Open ${c.name}`}
          columns={[
            { key: 'n', label: 'Name', width: '2fr', cell: (c) => <span className="truncate text-fg-1">{c.name}</span> },
            { key: 'k', label: 'Made from', cell: (c) => <span className="text-fg-3">{c.kind === 'dynamic' ? 'Rules' : 'A list'}</span> },
            { key: 'm', label: 'People', cell: (c) => <State c={c} onRetry={can && c.kind === 'dynamic' ? () => retry(c) : undefined} /> },
            { key: 'u', label: 'Updated', cell: (c) => <span className="text-fg-3">{ago(c.calculated_at ?? c.created_at, 'never')}</span> },
          ]}
        />
      )}
      <Editor open={making} project={project} onClose={() => setMaking(false)} onSaved={(c) => (setMaking(false), r.reload(), setParams({ cohort: String(c.id) }))} />
    </div>
  )
}

/* ── making and changing one ──────────────────────────── */

export function Editor({ open, project, cohort, members, onClose, onSaved }: { open: boolean; project: Project; cohort?: Cohort; members?: string[]; onClose: () => void; onSaved: (c: Cohort) => void }) {
  const list = useCohorts(project).data?.cohorts ?? []
  const names = useQuery<{ event: string; total: number }[][]>(project.id, open ? { kind: 'event_names' } : null)
  const events = eventOptions(names.data?.[0] ?? [])
  const [name, setName] = useState('')
  const [kind, setKind] = useState<'dynamic' | 'static'>('dynamic')
  const [def, setDef] = useState<Def>({ match: 'all', rules: [fresh('did')] })
  const [paste, setPaste] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    if (!open) return
    setErr(null)
    setBusy(false)
    if (cohort) {
      setName(cohort.name)
      setKind(cohort.kind)
      setDef((cohort.def as Def)?.rules?.length ? (cohort.def as Def) : { match: 'all', rules: [fresh('did')] })
    } else if (members) {
      setName('')
      setKind('static')
      setPaste(members.join('\n'))
    } else {
      setName('')
      setKind('dynamic')
      setDef({ match: 'all', rules: [fresh('did')] })
      setPaste('')
    }
  }, [open, cohort, members])
  useEffect(() => {
    if (!open || cohort) return
    const first = events[0]?.id
    if (first) setDef((d) => ({ ...d, rules: d.rules.map((r) => (r.type === 'did' && !r.event ? { ...r, event: first } : r)) }))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, names.data])
  const set = (i: number, r: Partial<Rule>) => setDef((d) => ({ ...d, rules: d.rules.map((x, j) => (j === i ? { ...x, ...r } : x)) }))
  const people = paste.split(/[\n,;\t]+/).map((s) => s.trim().replace(/^"|"$/g, '')).filter(Boolean)
  const csv = async (f: File) => {
    const text = await f.text()
    // the first column of each row; a header row that is not an id or email is skipped
    const rows = text.split(/\r?\n/).map((l) => l.split(',')[0]?.trim().replace(/^"|"$/g, '')).filter(Boolean)
    if (rows[0] && /^(id|person|email|user|user_id)$/i.test(rows[0])) rows.shift()
    setPaste(rows.join('\n'))
  }
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      const c = cohort
        ? await patch<Cohort>(`/api/projects/${project.id}/cohorts/${cohort.id}`, { name, ...(kind === 'dynamic' ? { def } : {}) })
        : await api<Cohort>(`/api/projects/${project.id}/cohorts`, { name, kind, ...(kind === 'dynamic' ? { def } : { members: people }) })
      onSaved(c)
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  const others = list.filter((c) => c.id !== cohort?.id)
  return (
    <Dialog
      open={open}
      width={640}
      title={cohort ? 'Change cohort' : members ? 'Save as a cohort' : 'New cohort'}
      help={kind === 'dynamic' ? 'People join and leave as they match. It recalculates every hour.' : 'These people stay until you remove them.'}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" disabled={busy || !name.trim() || (kind === 'static' && !cohort && !people.length)} onClick={save}>
            {busy ? 'Saving' : cohort ? 'Save' : 'Make cohort'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Name">
          <Input inputSize="lg" value={name} onChange={(e) => setName(e.target.value)} placeholder="Bought twice this month" autoComplete="off" />
        </Field>
        {!cohort && !members && <Segmented items={[{ id: 'dynamic', label: 'From rules' }, { id: 'static', label: 'From a list' }]} value={kind} onChange={(v) => setKind(v as 'dynamic' | 'static')} />}
        {kind === 'dynamic' ? (
          <div className="rounded-[10px] bg-[var(--neutral-3)] p-[3px] pt-0">
            <div className="flex h-9 items-center gap-1.5 px-3 text-sm text-fg-3">
              People who match
              <PillSelect size="sm" label="Match" value={def.match} onChange={(v) => setDef({ ...def, match: v as Def['match'] })} options={[{ id: 'all', label: 'all' }, { id: 'any', label: 'any' }]} />
              of these
            </div>
            <div className="rounded-[7px] bg-panel shadow-[0_0_0_1px_var(--neutral-6)]">
              {def.rules.map((r, i) => (
                <div key={i} className="group/row flex min-h-11 flex-wrap items-center gap-1.5 border-b border-[var(--neutral-5)] py-2 pr-1.5 pl-3 text-sm text-fg-3 last:border-b-0">
                  <PillSelect size="sm" label={`Rule ${i + 1} kind`} value={r.type} onChange={(v) => set(i, fresh(v as Rule['type']))} options={KINDS} />
                  {r.type === 'did' && (
                    <>
                      <PillSelect size="sm" label="Event" value={r.event ?? ''} placeholder="Pick an event" onChange={(v) => set(i, { event: v })} options={events.length ? events : r.event ? [{ id: r.event, label: eventLabel(r.event) }] : []} />
                      <PillSelect size="sm" label="How often" value={r.op ?? 'at_least'} onChange={(v) => set(i, { op: v })} options={COUNTS} />
                      {r.op !== 'none' && (
                        <>
                          <input type="number" min={r.op === 'at_most' ? 0 : 1} max={1000} value={r.count ?? 1} onChange={(e) => set(i, { count: Math.max(0, Number(e.target.value)) })} aria-label="Times" className="h-7 w-14 rounded-[7px] bg-raised px-2 text-sm text-fg-1 tabular-nums shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none" />
                          <span>{(r.count ?? 1) === 1 ? 'time' : 'times'}</span>
                        </>
                      )}
                      <PillSelect size="sm" label="When" value={String(r.days ?? 0)} onChange={(v) => set(i, { days: Number(v) })} options={DAYS} />
                    </>
                  )}
                  {r.type === 'has' && (
                    <>
                      <input value={r.key ?? ''} onChange={(e) => set(i, { key: e.target.value })} placeholder="property" aria-label="Property" className="h-7 w-28 rounded-[7px] bg-raised px-2 font-mono text-[12px] text-fg-1 shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none" />
                      <PillSelect size="sm" label="Test" value={r.op ?? 'is'} onChange={(v) => set(i, { op: v })} options={PROP_OPS} />
                      {r.op !== 'set' && r.op !== 'not_set' && <input value={r.value ?? ''} onChange={(e) => set(i, { value: e.target.value })} placeholder="value" aria-label="Value" className="h-7 w-32 rounded-[7px] bg-raised px-2 text-sm text-fg-1 shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none" />}
                    </>
                  )}
                  {r.type === 'first' && (
                    <>
                      <PillSelect size="sm" label="When" value={r.op ?? 'within'} onChange={(v) => set(i, { op: v })} options={[{ id: 'within', label: 'within the last' }, { id: 'before', label: 'more than' }]} />
                      <PillSelect size="sm" label="Days" value={String(r.days ?? 30)} onChange={(v) => set(i, { days: Number(v) })} options={FIRST_DAYS} />
                      {r.op === 'before' && <span>ago</span>}
                    </>
                  )}
                  {r.type === 'cohort' && (
                    <>
                      <PillSelect size="sm" label="In or not" value={r.op ?? 'in'} onChange={(v) => set(i, { op: v })} options={[{ id: 'in', label: 'in' }, { id: 'not_in', label: 'not in' }]} />
                      <PillSelect size="sm" label="Cohort" value={String(r.cohort ?? 0)} placeholder="Pick a cohort" onChange={(v) => set(i, { cohort: Number(v) })} options={others.map((c) => ({ id: String(c.id), label: c.name }))} />
                    </>
                  )}
                  <span className="flex-1" />
                  {def.rules.length > 1 && (
                    <button type="button" aria-label={`Remove rule ${i + 1}`} onClick={() => setDef({ ...def, rules: def.rules.filter((_, j) => j !== i) })} className="hit flex size-6 items-center justify-center rounded-[6px] text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
                      <X className="size-3.5" />
                    </button>
                  )}
                </div>
              ))}
              {def.rules.length < 20 && (
                <button type="button" onClick={() => setDef({ ...def, rules: [...def.rules, fresh('did')] })} className="flex h-9 w-full items-center gap-2 rounded-b-[7px] border-t border-[var(--neutral-5)] px-3 text-sm text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                  <Plus className="size-3.5" /> Add rule
                </button>
              )}
            </div>
          </div>
        ) : !cohort ? (
          <div className="flex flex-col gap-2">
            <Field label="People" hint={people.length ? `${plural(people.length, 'person', 'people')}. Email addresses find the person they belong to.` : 'One per line: ids or email addresses.'}>
              <textarea value={paste} onChange={(e) => setPaste(e.target.value)} rows={6} placeholder={'ada@shop.com\nusr_123'} className="w-full resize-y rounded-[10px] bg-raised px-3 py-2.5 font-mono text-[12px] leading-5 text-fg-1 shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none placeholder:text-fg-4" />
            </Field>
            <label className="press inline-flex h-8 w-fit cursor-pointer items-center gap-1.5 rounded-[8px] px-2.5 text-sm text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)] hover-fine:bg-pressed">
              <Upload className="size-3.5" /> Upload a CSV
              <input type="file" accept=".csv,text/csv,text/plain" className="sr-only" onChange={(e) => e.target.files?.[0] && csv(e.target.files[0])} />
            </label>
          </div>
        ) : null}
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

/* ── one cohort ───────────────────────────────────────── */

type Member = { person: string; name: string; email: string }

export function CohortPage({ project, id }: { project: Project; id: number }) {
  const r = useResource<Cohort>(`/api/projects/${project.id}/cohorts/${id}`)
  const all = useCohorts(project).data?.cohorts ?? []
  const [offset, setOffset] = useState(0)
  const m = useResource<{ members: Member[]; more: boolean }>(`/api/projects/${project.id}/cohorts/${id}/members?offset=${offset}`)
  const [editing, setEditing] = useState(false)
  const c = r.data
  const can = project.role !== 'viewer'
  useEffect(() => {
    if (c?.status !== 'calculating') return
    const t = setInterval(() => (r.reload(), m.reload()), 2000)
    return () => clearInterval(t)
  }, [c?.status, r.reload, m.reload])
  if (r.error) return <EmptyState art="notfound" title="No such cohort" body={r.error.message} />
  if (!c) return <Loading label="Loading cohort" />
  const def = c.def as Def
  const recalc = async () => (await api(`/api/projects/${project.id}/cohorts/${c.id}/calculate`, {}), r.reload())
  const remove = async () => {
    await del(`/api/projects/${project.id}/cohorts/${c.id}`)
    setParams({ cohort: null })
  }
  return (
    <div className="-mx-4 sm:-mx-8">
      <Crumbs project={project} trail={[{ label: 'Cohorts', to: `/p/${project.id}/people?tab=cohorts` }]} here={c.name}>
        <span className="flex items-center gap-1.5">
          <a href={`/api/projects/${project.id}/cohorts/${c.id}/members?format=csv`} className="press flex h-7 items-center gap-1.5 rounded-[7px] px-2.5 text-sm text-fg-1 shadow-control hover-fine:bg-hover">
            <Download className="size-3.5 text-fg-3" /> Export CSV
          </a>
          {can && c.kind === 'dynamic' && (
            <Button size="sm" leading={<RotateCw />} onClick={recalc} disabled={c.status === 'calculating'}>
              Recalculate
            </Button>
          )}
          {can && (
            <ActionMenu
              label="More for this cohort"
              actions={[
                { id: 'edit', label: c.kind === 'dynamic' ? 'Change rules' : 'Rename', icon: <ListChecks />, run: () => setEditing(true) },
                { id: 'use', label: 'Chart these people', icon: <Layers />, run: () => navigate(`/p/${project.id}/insights?new=1`) },
                { id: 'del', label: 'Delete cohort', icon: <Trash2 />, danger: true, run: remove },
              ]}
            />
          )}
        </span>
      </Crumbs>
      <div className={`${READING} pt-12`}>
        <Title mark={<Mark icon={<Layers />} />} title={c.name}>
          <span className="text-fg-2">{c.kind === 'dynamic' ? 'People who match ' + (def.match === 'any' ? 'any' : 'all') + ' of its rules' : 'A list of people'}</span>
        </Title>
        <Chips>
          <Chip>
            <State c={c} onRetry={can && c.kind === 'dynamic' ? recalc : undefined} /> {c.status === 'ready' && (c.members === 1 ? 'person' : 'people')}
          </Chip>
          {c.calculated_at && <Chip>Updated {ago(c.calculated_at)}</Chip>}
          {c.created_by && <Chip>By {c.created_by}</Chip>}
        </Chips>
        {c.status === 'error' && <p className="mt-4 text-md text-danger-text">{c.error}</p>}

        {c.kind === 'dynamic' && def.rules?.length > 0 && (
          <Section title="Rules">
            <ul className="flex flex-col gap-1.5 text-md text-fg-1">
              {def.rules.map((x, i) => (
                <li key={i} className="flex gap-2">
                  <span className="w-10 shrink-0 text-fg-4">{i === 0 ? 'Who' : def.match === 'any' ? 'or' : 'and'}</span>
                  <span>{says(x, all)}</span>
                </li>
              ))}
            </ul>
          </Section>
        )}

        <Section title="People" count={c.status === 'ready' ? c.members : undefined}>
          {m.error && <ErrorNote error={m.error} />}
          {m.data && !m.data.members.length && <EmptyState size="inline" art="people" title="Nobody yet" body={c.kind === 'dynamic' ? 'Nobody matches these rules right now.' : 'This list is empty.'} />}
          {m.data && m.data.members.length > 0 && (
            <>
              <DataTable
                caption={`People in ${c.name}`}
                maxHeight={520}
                rows={m.data.members}
                rowKey={(x) => x.person}
                onRowClick={(x) => navigate(`/p/${project.id}/people/person/${encodeURIComponent(x.person)}`)}
                rowLabel={(x) => `Open ${x.name || x.person}`}
                columns={[
                  { key: 'p', label: 'Person', width: '2fr', cell: (x) => <span className="truncate text-fg-1">{x.name || x.email || x.person}</span> },
                  { key: 'e', label: 'Email', width: '2fr', cell: (x) => <span className="truncate text-fg-3">{x.email}</span> },
                ]}
              />
              <div className="mt-3 flex gap-2">
                {offset > 0 && (
                  <Button size="sm" onClick={() => setOffset(Math.max(0, offset - 100))}>
                    Back
                  </Button>
                )}
                {m.data.more && (
                  <Button size="sm" onClick={() => setOffset(offset + 100)}>
                    Next 100
                  </Button>
                )}
              </div>
            </>
          )}
        </Section>
      </div>
      <Editor open={editing} project={project} cohort={c} onClose={() => setEditing(false)} onSaved={() => (setEditing(false), r.reload(), m.reload())} />
    </div>
  )
}
