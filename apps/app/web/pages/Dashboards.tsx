import { AnimatePresence, motion } from 'motion/react'
import { Loading } from '../components/Loading'
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { BadgeCheck, BarChart3, Building2, FileText, Info, Zap, Copy, ExternalLink, Filter, GripVertical, LayoutGrid, MoreHorizontal, Pencil, Plus, Repeat, Route, Trash2, TrendingUp, Type } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, patch, useQuery, useResource, type ApiError, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { PRESETS, rangeFor, type Preset } from '../lib/dates'
import { KIND_LABEL, newId, type Dashboard, type SavedInsight, type Tile } from '../lib/saved'
import { eventLabel } from '../lib/eventNames'
import { WebTile } from '../components/WebTile'
import { EmptyState } from '../components/EmptyState'
import type { ArtKey } from '@platform/ui/kit/DotArt'
import { ErrorNote } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { Dialog, Field, RadioCard } from '../components/Dialog'
import { SubscribeButton } from '../components/Subscribe'
import { BarChart } from '../components/BarChart'
import { ReportView } from './Report'
import { MultiLine, trendLines, trendSpec, TREND_DEFAULT, type TrendDef } from './Insights'
import { funnelSpec, FUNNEL_DEFAULT, type FunnelDef } from './Funnels'
import { pathsSpec, PATHS_DEFAULT, topRoute, type PathsDef, type Range as QRange } from '@platform/query'
import { retentionSpec, RETENTION_DEFAULT, shade, type RetentionDef } from './Retention'

/* ─────────────────────────────────────────────────────────
 * DASHBOARDS (PRD 10.11)
 *   /dashboards            dashboards · saved insights
 *   /dashboards/<id>       one dashboard
 *
 * LAYOUT
 *   a three column grid; a tile is a third, two thirds or the
 *   full width. Headings always run full width. Text tiles hold
 *   short markdown (headings, bold, links, lists).
 *   The dashboard's date range and timezone apply to every tile
 *   unless a tile is pinned to its own range.
 *
 * EDIT MODE
 *   drag a tile by its grip to move it; size, duplicate and
 *   remove from its bar. Changes wait in a dark bar at the
 *   bottom ("Unsaved changes", Reset, Save) until saved.
 *
 * MOTION
 *   tiles move with layout animation, 0.45s, ease-out-quart
 *   the changes bar rises 12px out of a blur, 0.3s iOS curve
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const MOVE = { duration: 0.45, ease: [0.25, 1, 0.5, 1] } as const
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const RANGES = PRESETS.filter((p) => p.id !== '30m')
const KIND_ICON = { trends: TrendingUp, funnels: Filter, retention: Repeat, paths: Route }

const ago = (iso?: string | null) => {
  if (!iso) return ''
  const s = (Date.now() - Date.parse(iso)) / 1000
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  const d = Math.floor(s / 86400)
  return d === 1 ? 'yesterday' : `${d} days ago`
}

export function DashboardsPage({ project }: { project: Project }) {
  const { path, search } = useLocation()
  const rest = path.replace(/^\/p\/\d+\/dashboards\/?/, '').split('/').filter(Boolean)
  if (rest[0] && Number(rest[0]) && rest[1] === 'report') return <ReportView key={`r${rest[0]}`} project={project} id={Number(rest[0])} />
  if (rest[0] && Number(rest[0])) return <DashboardView key={rest[0]} project={project} id={Number(rest[0])} />
  const view = new URLSearchParams(search).get('tab') === 'insights' ? 'insights' : 'dashboards'
  return (
    <div className="pb-20">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Dashboards</h1>
        <IconToggle
          value={view}
          onChange={(v) => setParams({ tab: v === 'dashboards' ? null : v })}
          items={[
            { id: 'dashboards', label: 'Dashboards', icon: <LayoutGrid /> },
            { id: 'insights', label: 'Saved insights', icon: <BarChart3 /> },
          ]}
        />
      </header>
      <motion.div key={view} className={`${COLUMN} pt-8`} initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.3, ease: EASE }}>
        {view === 'dashboards' ? <DashboardList project={project} /> : <InsightList project={project} />}
      </motion.div>
    </div>
  )
}

/* ── the list of dashboards ──────────────────────────── */

function DashboardList({ project }: { project: Project }) {
  const r = useResource<{ dashboards: Dashboard[] }>(`/api/projects/${project.id}/dashboards`)
  const [creating, setCreating] = useState(false)
  const [start, setStart] = useState<string | undefined>()
  const [removing, setRemoving] = useState<Dashboard | null>(null)
  const list = r.data?.dashboards ?? []
  return (
    <div>
      <div className="mb-3 flex items-center justify-between gap-3">
        <p className="flex items-center gap-2 text-md text-fg-3">
          {r.data ? (list.length ? `${list.length} ${list.length === 1 ? 'dashboard' : 'dashboards'}` : '') : ''}
        </p>
        <Button variant="primary" leading={<Plus />} onClick={() => (setStart(undefined), setCreating(true))}>
          New dashboard
        </Button>
      </div>
      {r.error && <ErrorNote error={r.error} />}
      {r.loading && !r.data && !r.error && <Loading label="Loading dashboards" />}
      {r.data && !list.length && (
        <>
          <Empty art="dashboard" title="No dashboards yet" body="Pick a template to start in one click, or begin with a blank page.">
            <Button leading={<Plus />} onClick={() => (setStart(undefined), setCreating(true))}>
              Blank dashboard
            </Button>
          </Empty>
          <TemplateGallery project={project} onChoose={(id) => (setStart(id), setCreating(true))} />
        </>
      )}
      {list.length > 0 && (
        <DataTable
          caption="Dashboards"
          maxHeight={100_000}
          rows={list}
          rowKey={(d) => String(d.id)}
          onRowClick={(d) => navigate(`/p/${project.id}/dashboards/${d.id}`)}
          rowLabel={(d) => `Open ${d.name}`}
          columns={[
            {
              key: 'n',
              label: 'Name',
              width: '2.4fr',
              cell: (d) => (
                <span className="flex min-w-0 items-center gap-2">
                  {/* the name keeps its room; the description gives way first */}
                  <span className="max-w-full flex-none truncate text-fg-1">{d.name}</span>
                  {d.certified && <BadgeCheck className="size-4 shrink-0 text-accent-text" aria-label="Certified" />}
                  {d.description && <span className="min-w-0 flex-1 truncate text-fg-4">{d.description}</span>}
                </span>
              ),
            },
            { key: 't', label: 'Tiles', width: '0.6fr', cell: (d) => d.layout.length.toLocaleString() },
            { key: 'g', label: 'Tags', cell: (d) => <span className="text-fg-3">{d.tags.join(', ')}</span> },
            { key: 'o', label: 'Owner', width: '0.8fr', cell: (d) => <span className="text-fg-3">{d.owner}</span> },
            { key: 'u', label: 'Updated', cell: (d) => <span className="text-fg-3">{ago(d.updated_at)}</span> },
            {
              key: 'x',
              label: '',
              width: '48px',
              cell: (d) => (
                <ActionMenu
                  label={`Actions for ${d.name}`}
                  actions={[
                    { id: 'open', label: 'Open', icon: <ExternalLink />, run: () => navigate(`/p/${project.id}/dashboards/${d.id}`) },
                    { id: 'edit', label: 'Edit tiles', icon: <Pencil />, run: () => navigate(`/p/${project.id}/dashboards/${d.id}?edit=1`) },
                    { id: 'delete', label: 'Delete dashboard', icon: <Trash2 />, danger: true, run: () => setRemoving(d) },
                  ]}
                />
              ),
            },
          ]}
        />
      )}
      <ConfirmDelete
        open={!!removing}
        title="Delete dashboard"
        what={removing?.name ?? ''}
        detail="Its saved insights stay; only this page goes."
        onClose={() => setRemoving(null)}
        onConfirm={async () => {
          if (removing) await del(`/api/projects/${project.id}/dashboards/${removing.id}`)
          setRemoving(null)
          r.reload()
        }}
      />
      <NewDashboard project={project} open={creating} start={start} onClose={() => setCreating(false)} />
    </div>
  )
}

/** the templates on the empty dashboards page: a click makes the dashboard when each placeholder
 *  has a suggested event this project already sends; otherwise it opens to pick them */
function TemplateGallery({ project, onChoose }: { project: Project; onChoose: (id: string) => void }) {
  const tpl = useResource<{ templates: TemplateInfo[] }>(`/api/projects/${project.id}/dashboard-templates`)
  const names = useQuery<{ event: string; total: number }[][]>(project.id, { kind: 'event_names' })
  const types = useQuery<{ type: string }[][]>(project.id, { kind: 'account_types' })
  const [busy, setBusy] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const ready = !!(tpl.data && names.data && types.data)
  const make = async (t: TemplateInfo) => {
    const events = (names.data?.[0] ?? []).map((r) => r.event)
    const accountTypes = (types.data?.[0] ?? []).map((r) => r.type)
    const mapping: Record<string, string> = {}
    for (const p of t.placeholders) {
      const have = p.kind === 'event' ? events : accountTypes
      const hit = p.suggest?.find((x) => have.includes(x))
      if (!hit) return onChoose(t.id)
      mapping[p.key] = hit
    }
    setBusy(t.id)
    setErr(null)
    try {
      const r = await api<{ id: number }>(`/api/projects/${project.id}/dashboards/from-template`, { template: t.id, mapping, name: t.name })
      navigate(`/p/${project.id}/dashboards/${r.id}`)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(null)
    }
  }
  if (tpl.error) return null
  if (!tpl.data) return <Loading size="inline" label="Loading templates" />
  return (
    <section aria-label="Templates" className="mx-auto mt-2 max-w-[880px]">
      <h2 className="mb-3 text-center text-sm text-fg-3">Templates</h2>
      <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {tpl.data.templates.map((t) => (
          <button
            key={t.id}
            disabled={!ready || !!busy}
            onClick={() => make(t)}
            className={`press flex flex-col items-start gap-1 rounded-[12px] ${PANEL} px-4 py-3.5 text-left transition-[background-color,opacity] enabled:hover-fine:bg-hover disabled:opacity-60`}
          >
            <span className="flex w-full items-center gap-2">
              <LayoutGrid className="size-4 shrink-0 text-fg-3" strokeWidth={1.75} />
              <span className="min-w-0 flex-1 truncate text-md font-medium text-fg-1">{t.name}</span>
              <span className="tabular shrink-0 text-sm text-fg-4">{busy === t.id ? 'Creating' : `${t.tiles} ${t.tiles === 1 ? 'insight' : 'insights'}`}</span>
            </span>
            <span className="line-clamp-2 text-sm text-fg-3">{t.description}</span>
          </button>
        ))}
      </div>
      {err && (
        <div className="mt-3">
          <ErrorNote error={err} />
        </div>
      )}
    </section>
  )
}

function Empty({ art, title, body, children }: { art: ArtKey; title: string; body: string; children?: ReactNode }) {
  return (
    <EmptyState art={art} title={title} body={body}>
      {children}
    </EmptyState>
  )
}

type TemplateInfo = { id: string; name: string; description: string; tiles: number; placeholders: { key: string; label: string; hint?: string; kind: 'event' | 'account_type'; suggest?: string[] }[] }

/* new dashboard: blank or a template; a template then asks for each of its placeholders */
function NewDashboard({ project, open, start, onClose }: { project: Project; open: boolean; start?: string; onClose: () => void }) {
  const tpl = useResource<{ templates: TemplateInfo[] }>(open ? `/api/projects/${project.id}/dashboard-templates` : null)
  const names = useQuery<{ event: string; total: number }[][]>(open ? project.id : null, { kind: 'event_names' })
  const types = useQuery<{ type: string }[][]>(open ? project.id : null, { kind: 'account_types' })
  const [pick, setPick] = useState<string>('blank')
  const [step, setStep] = useState<'choose' | 'details'>('choose')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [mapping, setMapping] = useState<Record<string, string>>({})
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (open) (setPick(start ?? 'blank'), setStep(start ? 'details' : 'choose'), setName(''), setDescription(''), setMapping({}), setErr(null))
  }, [open, start])
  const t = tpl.data?.templates.find((x) => x.id === pick)
  const events = (names.data?.[0] ?? []).map((r) => r.event)
  const accountTypes = (types.data?.[0] ?? []).map((r) => r.type)
  // each placeholder starts on the first suggestion this project actually has
  useEffect(() => {
    if (!t) return
    const m: Record<string, string> = {}
    for (const p of t.placeholders) {
      const have = p.kind === 'event' ? events : accountTypes
      m[p.key] = p.suggest?.find((x) => have.includes(x)) ?? have[0] ?? ''
    }
    setMapping(m)
    setName(t.name)
  }, [t?.id, events.length, accountTypes.length])

  const create = async () => {
    setBusy(true)
    setErr(null)
    try {
      const r = t
        ? await api<{ id: number }>(`/api/projects/${project.id}/dashboards/from-template`, { template: t.id, mapping, name })
        : await api<{ id: number }>(`/api/projects/${project.id}/dashboards`, { name, description })
      onClose()
      navigate(`/p/${project.id}/dashboards/${r.id}${t ? '' : '?edit=1'}`)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const choices = [{ id: 'blank', name: 'Blank', description: 'Start empty and add tiles yourself.', tiles: 0 }, ...(tpl.data?.templates ?? [])]
  return (
    <Dialog
      open={open}
      title={step === 'choose' ? 'New dashboard' : t ? t.name : 'Blank dashboard'}
      help={step === 'choose' ? 'Start blank or from a template.' : t ? 'Map each placeholder to one of your own events.' : 'Name it, then add saved insights, notes and headings.'}
      note={step === 'details' && t ? `Creates ${t.tiles} saved ${t.tiles === 1 ? 'insight' : 'insights'} you can change later.` : undefined}
      onClose={onClose}
      width={480}
      footer={
        step === 'choose' ? (
          <>
            <Button onClick={onClose}>Cancel</Button>
            <Button variant="primary" onClick={() => setStep('details')}>
              Continue
            </Button>
          </>
        ) : (
          <>
            <Button onClick={() => setStep('choose')} className="mr-auto">
              Back
            </Button>
            <Button onClick={onClose}>Cancel</Button>
            <Button variant="primary" disabled={!name.trim() || busy || (!!t && t.placeholders.some((p) => !mapping[p.key]))} onClick={create}>
              {busy ? 'Creating' : 'Create'}
            </Button>
          </>
        )
      }
    >
      {step === 'choose' ? (
        <div role="radiogroup" aria-label="Start from" className="flex flex-col gap-2">
          {choices.map((c) => (
            <RadioCard key={c.id} on={pick === c.id} title={c.name} aside={c.tiles > 0 ? `${c.tiles} insights` : undefined} detail={c.description} onClick={() => setPick(c.id)} onDoubleClick={() => (setPick(c.id), setStep('details'))} />
          ))}
          {tpl.loading && !tpl.data && (
            <Loading size="inline" label="Loading templates" />
          )}
        </div>
      ) : (
        <form className="flex flex-col gap-5" onSubmit={(e) => (e.preventDefault(), name.trim() && create())}>
          <Field label="Name" description="Shown in the dashboard list and on reports.">
            <Input inputSize="lg" value={name} onChange={(e) => setName(e.target.value)} placeholder="Product overview" />
          </Field>
          {!t && (
            <Field label="Description">
              <Input inputSize="lg" value={description} onChange={(e) => setDescription(e.target.value)} placeholder="What this dashboard is for" />
            </Field>
          )}
          {t?.placeholders.map((p) => {
            const have = p.kind === 'event' ? events : accountTypes
            return (
              <div key={p.key} className="flex flex-col">
                <span className="text-md font-medium text-fg-1">{p.label}</span>
                {p.hint && <span className="mt-0.5 text-sm text-fg-3">{p.hint}</span>}
                <div className="mt-2">
                  {have.length ? (
                    <PillSelect variant="field" label={p.label} icon={p.kind === 'event' ? <Zap /> : <Building2 />} value={mapping[p.key] || have[0]} onChange={(v) => setMapping({ ...mapping, [p.key]: v })} options={have.map((e) => ({ id: e, label: e }))} />
                  ) : (
                    <span className="text-sm text-danger-text">{p.kind === 'event' ? 'No events have arrived yet.' : 'No accounts yet. Call group() to send them.'}</span>
                  )}
                </div>
              </div>
            )
          })}
          {err && <ErrorNote error={err} />}
        </form>
      )}
    </Dialog>
  )
}

/* ── saved insights ──────────────────────────────────── */

function InsightList({ project }: { project: Project }) {
  const r = useResource<{ insights: SavedInsight[] }>(`/api/projects/${project.id}/insights`)
  const [removing, setRemoving] = useState<SavedInsight | null>(null)
  const list = r.data?.insights ?? []
  const open = (i: SavedInsight) => navigate(`/p/${project.id}/insights?${i.kind === 'trends' ? '' : `kind=${i.kind}&`}insight=${i.id}`)
  return (
    <div>
      {r.error && <ErrorNote error={r.error} />}
      {r.data && !list.length && <Empty art="linechart" title="No saved insights yet" body="Save one from Insights to reuse it here." />}
      {list.length > 0 && (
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
                const Icon = KIND_ICON[i.kind]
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
            { key: 'u', label: 'Updated', cell: (i) => <span className="text-fg-3">{ago(i.updated_at)}</span> },
            {
              key: 'x',
              label: '',
              width: '48px',
              cell: (i) => (
                <ActionMenu
                  label={`Actions for ${i.name}`}
                  actions={[
                    { id: 'open', label: 'Open', icon: <ExternalLink />, run: () => open(i) },
                    { id: 'delete', label: 'Delete insight', icon: <Trash2 />, danger: true, run: () => setRemoving(i) },
                  ]}
                />
              ),
            },
          ]}
        />
      )}
      <ConfirmDelete
        open={!!removing}
        title="Delete insight"
        what={removing?.name ?? ''}
        detail={removing?.dashboards?.length ? `Its tiles on ${removing.dashboards.join(', ')} will say it was deleted.` : undefined}
        onClose={() => setRemoving(null)}
        onConfirm={async () => {
          if (removing) await del(`/api/projects/${project.id}/insights/${removing.id}`)
          setRemoving(null)
          r.reload()
        }}
      />
    </div>
  )
}

function ConfirmDelete({ open, title, what, detail, onClose, onConfirm }: { open: boolean; title: string; what: string; detail?: string; onClose: () => void; onConfirm: () => Promise<void> }) {
  const [busy, setBusy] = useState(false)
  return (
    <Dialog
      open={open}
      title={title}
      tone="danger"
      note={detail ?? 'This cannot be undone from here.'}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="danger" disabled={busy} onClick={async () => (setBusy(true), await onConfirm().finally(() => setBusy(false)))} data-autofocus>
            {busy ? 'Deleting' : 'Delete'}
          </Button>
        </>
      }
    >
      <p className="text-md text-fg-2">
        Delete <span className="font-medium text-fg-1">{what}</span>?
      </p>
    </Dialog>
  )
}

/* ── one dashboard ───────────────────────────────────── */

function DashboardView({ project, id }: { project: Project; id: number }) {
  const { search } = useLocation()
  const editing = new URLSearchParams(search).get('edit') === '1'
  const r = useResource<Dashboard>(`/api/projects/${project.id}/dashboards/${id}`)
  const d = r.data
  const [tiles, setTiles] = useState<Tile[] | null>(null)
  const [saving, setSaving] = useState(false)
  const [adding, setAdding] = useState<'insight' | 'text' | null>(null)
  const [editText, setEditText] = useState<Tile | null>(null)
  const [removing, setRemoving] = useState(false)
  const [details, setDetails] = useState(false)
  useEffect(() => {
    if (d) setTiles(d.layout)
  }, [d])
  const layout = tiles ?? d?.layout ?? []
  const dirty = !!d && JSON.stringify(layout) !== JSON.stringify(d.layout)
  const insights = useMemo(() => new Map((d?.insights ?? []).map((i) => [i.id, i])), [d])
  const tz = d?.timezone || project.timezone
  const preset = (d?.filters?.preset as Preset | undefined) ?? null

  const save = async () => {
    setSaving(true)
    try {
      await patch(`/api/projects/${project.id}/dashboards/${id}`, { layout })
      r.reload()
    } finally {
      setSaving(false)
    }
  }
  const setMeta = async (body: Record<string, unknown>) => {
    await patch(`/api/projects/${project.id}/dashboards/${id}`, body)
    r.reload()
  }
  const edit = (on: boolean) => setParams({ edit: on ? '1' : null })
  const update = (tid: string, p: Partial<Tile>) => setTiles(layout.map((t) => (t.id === tid ? { ...t, ...p } : t)))

  // drag to move: the dragged tile takes the place of the one under the pointer
  const dragging = useRef<string | null>(null)
  const over = (tid: string) => {
    const from = dragging.current
    if (!from || from === tid) return
    const a = layout.findIndex((t) => t.id === from)
    const b = layout.findIndex((t) => t.id === tid)
    if (a < 0 || b < 0) return
    const next = [...layout]
    const [m] = next.splice(a, 1)
    next.splice(b, 0, m)
    setTiles(next)
  }

  if (r.error) return <div className={`${COLUMN} pt-10`}><ErrorNote error={r.error} /></div>
  if (!d) return <Loading label="Loading this dashboard" />

  return (
    <div className="pb-28">
      <div className="flex h-12 items-center gap-1 border-b border-[var(--neutral-5)] pr-3 pl-2.5 text-base sm:pr-5 sm:pl-4.5">
        <nav aria-label="Breadcrumb" className="flex min-w-0 flex-1 items-center gap-1">
          <button onClick={() => navigate(`/p/${project.id}/dashboards`)} className="press shrink-0 rounded-[6px] px-1.5 py-1 text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            Dashboards
          </button>
          <span className="text-fg-4" aria-hidden>
            /
          </span>
          <span className="truncate px-1.5 text-fg-1" aria-current="page">
            {d.name}
          </span>
        </nav>
        {editing ? (
          <>
            <AddMenu onPick={(k) => (k === 'heading' ? setTiles([...layout, { id: newId(), type: 'heading', text: 'New section', w: 3 }]) : setAdding(k))} />
            <Button size="sm" onClick={() => (dirty ? save().then(() => edit(false)) : edit(false))}>
              Done
            </Button>
          </>
        ) : (
          <>
            <Button size="sm" variant="ghost" leading={<FileText />} onClick={() => navigate(`/p/${project.id}/dashboards/${id}/report`)}>
              Report
            </Button>
            <SubscribeButton project={project} type="dashboard" id={id} name={d.name} />
            <Button size="sm" variant="ghost" leading={<MoreHorizontal />} onClick={() => setDetails(true)}>
              Details
            </Button>
            <Button size="sm" leading={<Pencil />} onClick={() => edit(true)}>
              Edit
            </Button>
          </>
        )}
      </div>

      <div className={`${COLUMN} pt-8`}>
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="min-w-0">
            <h1 className="flex items-center gap-2 text-2xl leading-8 font-medium tracking-[-0.015em] text-fg-1">
              <span className="truncate">{d.name}</span>
              {d.certified && <BadgeCheck className="size-5 shrink-0 text-accent-text" aria-label="Certified" />}
            </h1>
            {d.description && <p className="mt-1 text-md text-fg-3">{d.description}</p>}
            {d.tags.length > 0 && (
              <div className="mt-2 flex flex-wrap gap-1.5">
                {d.tags.map((t) => (
                  <span key={t} className="rounded-[6px] bg-[var(--neutral-3)] px-1.5 text-sm leading-6 text-fg-2">
                    {t}
                  </span>
                ))}
              </div>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <PillSelect
              label="Date range for every tile"
              value={preset ?? 'own'}
              onChange={(v) => setMeta({ filters: { preset: v === 'own' ? undefined : v } })}
              options={[{ id: 'own', label: "Each tile's own range" }, ...RANGES.map((p) => ({ ...p, group: 'Every tile' }))]}
            />
            <PillSelect
              label="Timezone"
              align="end"
              value={d.timezone ?? 'project'}
              onChange={(v) => setMeta({ timezone: v === 'project' ? null : v })}
              options={[{ id: 'project', label: `Project time, ${project.timezone}` }, ...ZONES.filter((z) => z !== project.timezone).map((z) => ({ id: z, label: z, group: 'Override' }))]}
            />
          </div>
        </div>

        {!layout.length && (
          <div className="mt-8">
            <Empty art="addtile" title="This dashboard is empty" body="Add a saved insight, a note or a heading.">
              <div className="flex gap-2">
                <Button variant="primary" leading={<BarChart3 />} onClick={() => (edit(true), setAdding('insight'))}>
                  Add insight
                </Button>
                <Button leading={<Type />} onClick={() => (edit(true), setAdding('text'))}>
                  Add note
                </Button>
              </div>
            </Empty>
          </div>
        )}

        <div className="mt-8 grid grid-cols-1 gap-3 md:grid-cols-3">
          {layout.map((t, i) => (
            <motion.div
              key={t.id}
              layout
              transition={MOVE}
              className={t.type === 'heading' || t.w === 3 ? 'md:col-span-3' : t.w === 2 ? 'md:col-span-2' : ''}
              draggable={editing}
              onDragStart={(e) => {
                dragging.current = t.id
                ;(e as unknown as DragEvent).dataTransfer?.setData('text/plain', t.id)
              }}
              onDragEnter={() => over(t.id)}
              onDragOver={(e) => e.preventDefault()}
              onDragEnd={() => (dragging.current = null)}
            >
              <TileFrame
                tile={t}
                editing={editing}
                onSize={(w) => update(t.id, { w })}
                onDuplicate={() => setTiles([...layout.slice(0, i + 1), { ...t, id: newId() }, ...layout.slice(i + 1)])}
                onRemove={() => setTiles(layout.filter((x) => x.id !== t.id))}
                onEditText={() => setEditText(t)}
                onPin={(p) => update(t.id, { preset: p ?? undefined })}
              >
                {t.type === 'heading' ? (
                  <HeadingTile tile={t} editing={editing} onChange={(text) => update(t.id, { text })} />
                ) : t.type === 'text' ? (
                  <TextTile text={t.text ?? ''} />
                ) : t.type === 'web' && t.web ? (
                  <WebTile project={project} web={t.web} preset={((t.preset as Preset | undefined) ?? preset ?? '30d') as Preset} tz={tz} rangeLabel={RANGES.find((r) => r.id === ((t.preset as Preset | undefined) ?? preset ?? '30d'))?.label ?? 'Last 30 days'} />
                ) : (
                  <InsightTile project={project} tile={t} insight={insights.get(t.insight_id!)} preset={(t.preset as Preset | undefined) ?? preset} tz={tz} pinned={!!t.preset && !!preset} />
                )}
              </TileFrame>
            </motion.div>
          ))}
        </div>
      </div>

      <ChangesBar show={editing && dirty} saving={saving} onReset={() => setTiles(d.layout)} onSave={save} />

      <AddInsight
        project={project}
        dashboardId={id}
        open={adding === 'insight'}
        taken={new Set(layout.filter((t) => t.type === 'insight').map((t) => t.insight_id!))}
        onClose={() => setAdding(null)}
        onPick={(ins) => {
          setTiles([...layout, { id: newId(), type: 'insight', insight_id: ins.id, w: 1 }])
          // the tile needs its insight: fetch it into the map on the next load
          r.data!.insights = [...(r.data!.insights ?? []), ins]
          setAdding(null)
        }}
      />
      <TextDialog
        open={adding === 'text' || !!editText}
        initial={editText?.text ?? ''}
        onClose={() => (setAdding(null), setEditText(null))}
        onSave={(text) => {
          if (editText) update(editText.id, { text })
          else setTiles([...layout, { id: newId(), type: 'text', text, w: 1 }])
          setAdding(null)
          setEditText(null)
        }}
      />
      <DetailsDialog open={details} dashboard={d} onClose={() => setDetails(false)} onSave={async (b) => (await setMeta(b), setDetails(false))} onDelete={() => (setDetails(false), setRemoving(true))} />
      <ConfirmDelete
        open={removing}
        title="Delete dashboard"
        what={d.name}
        detail="Its saved insights stay; only this page goes."
        onClose={() => setRemoving(false)}
        onConfirm={async () => {
          await del(`/api/projects/${project.id}/dashboards/${id}`)
          navigate(`/p/${project.id}/dashboards`)
        }}
      />
    </div>
  )
}

const ZONES = ['UTC', 'Africa/Lagos', 'Africa/Nairobi', 'Africa/Johannesburg', 'Europe/London', 'Europe/Berlin', 'America/New_York', 'America/Los_Angeles', 'Asia/Kolkata', 'Asia/Singapore', 'Australia/Sydney']

function AddMenu({ onPick }: { onPick: (k: 'insight' | 'text' | 'heading') => void }) {
  const [v, setV] = useState<'add'>('add')
  return (
    <PillSelect
      label="Add"
      align="end"
      size="sm"
      icon={<Plus />}
      value={v}
      onChange={(k) => {
        setV('add')
        if (k !== 'add') onPick(k as 'insight' | 'text' | 'heading')
      }}
      options={[
        { id: 'add' as const, label: 'Add' },
        { id: 'insight' as never, label: 'Saved insight', group: 'Add a tile' },
        { id: 'text' as never, label: 'Note', group: 'Add a tile' },
        { id: 'heading' as never, label: 'Section heading', group: 'Add a tile' },
      ]}
    />
  )
}

/* the frame round every tile: in edit mode a bar with grip, size and actions */
function TileFrame({ tile, editing, children, onSize, onDuplicate, onRemove, onEditText, onPin }: {
  tile: Tile
  editing: boolean
  children: ReactNode
  onSize: (w: 1 | 2 | 3) => void
  onDuplicate: () => void
  onRemove: () => void
  onEditText: () => void
  onPin: (p: string | null) => void
}) {
  if (tile.type === 'heading')
    return (
      <div className={`flex items-center gap-2 ${editing ? 'rounded-[10px] bg-[var(--neutral-2)] py-1 pr-1 pl-1' : 'pt-4'}`}>
        {editing && <GripVertical className="size-4 shrink-0 cursor-grab text-fg-4" aria-label="Drag to move" />}
        <div className="min-w-0 flex-1">{children}</div>
        {editing && (
          <IconButton label="Remove heading" onClick={onRemove}>
            <Trash2 />
          </IconButton>
        )}
      </div>
    )
  return (
    <div className={`flex h-full flex-col overflow-hidden rounded-[12px] ${PANEL} ${editing ? 'ring-1 ring-[color-mix(in_oklab,var(--accent)_25%,transparent)]' : ''}`}>
      <AnimatePresence initial={false}>
        {editing && (
          <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.26, ease: EASE }} className="overflow-hidden">
            <div className="flex h-10 items-center gap-1 border-b border-[var(--neutral-5)] bg-[var(--neutral-2)] pr-1.5 pl-2">
              <GripVertical className="size-4 shrink-0 cursor-grab text-fg-4" aria-label="Drag to move" />
              <span className="flex-1" />
              <div className="flex items-center rounded-[7px] bg-[var(--neutral-3)] p-0.5" role="group" aria-label="Width">
                {([1, 2, 3] as const).map((w) => (
                  <button
                    key={w}
                    aria-pressed={tile.w === w}
                    aria-label={`${w === 1 ? 'One third' : w === 2 ? 'Two thirds' : 'Full'} width`}
                    onClick={() => onSize(w)}
                    className={`h-6 rounded-[5px] px-1.5 text-xs transition-colors duration-150 ${tile.w === w ? 'bg-raised text-fg-1 shadow-[0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.12)]' : 'text-fg-3 hover-fine:text-fg-1'}`}
                  >
                    {w === 3 ? 'Full' : `${w}/3`}
                  </button>
                ))}
              </div>
              {(tile.type === 'insight' || tile.type === 'web') && (
                <PillSelect
                  size="sm"
                  align="end"
                  label="Pin this tile to a range"
                  value={tile.preset ?? 'follow'}
                  onChange={(v) => onPin(v === 'follow' ? null : v)}
                  options={[{ id: 'follow', label: 'Follows dashboard' }, ...RANGES.map((p) => ({ ...p, group: 'Pin to' }))]}
                />
              )}
              {tile.type === 'text' && (
                <IconButton label="Edit note" onClick={onEditText}>
                  <Pencil />
                </IconButton>
              )}
              <IconButton label="Duplicate" onClick={onDuplicate}>
                <Copy />
              </IconButton>
              <IconButton label="Remove from dashboard" onClick={onRemove}>
                <Trash2 />
              </IconButton>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
      <div className="flex min-h-0 flex-1 flex-col">{children}</div>
    </div>
  )
}

function IconButton({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button aria-label={label} title={label} onClick={onClick} className="hit press flex size-7 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1 [&_svg]:size-3.5">
      {children}
    </button>
  )
}

function HeadingTile({ tile, editing, onChange }: { tile: Tile; editing: boolean; onChange: (t: string) => void }) {
  if (editing)
    return (
      <input
        aria-label="Heading"
        value={tile.text ?? ''}
        onChange={(e) => onChange(e.target.value)}
        className="h-8 w-full rounded-[7px] bg-transparent px-1.5 text-lg font-medium text-fg-1 outline-none transition-colors duration-[var(--dur-1)] hover-fine:bg-hover focus:bg-raised focus:shadow-control"
      />
    )
  return <h2 className="text-lg font-medium tracking-[-0.01em] text-fg-1">{tile.text}</h2>
}

/* a small, safe markdown: # headings, **bold**, *italic*, [links](url), - lists, paragraphs */
function TextTile({ text }: { text: string }) {
  const inline = (s: string, k: string): ReactNode[] => {
    const out: ReactNode[] = []
    const re = /(\*\*[^*]+\*\*|\*[^*]+\*|\[[^\]]+\]\((https?:\/\/[^)\s]+)\))/g
    let last = 0
    let m: RegExpExecArray | null
    let n = 0
    while ((m = re.exec(s))) {
      if (m.index > last) out.push(s.slice(last, m.index))
      const t = m[0]
      if (t.startsWith('**')) out.push(<strong key={`${k}${n++}`} className="font-medium text-fg-1">{t.slice(2, -2)}</strong>)
      else if (t.startsWith('[')) out.push(<a key={`${k}${n++}`} href={m[2]} target="_blank" rel="noreferrer noopener" className="text-accent-text underline decoration-[color-mix(in_oklab,var(--accent)_40%,transparent)] underline-offset-4">{t.slice(1, t.indexOf(']'))}</a>)
      else out.push(<em key={`${k}${n++}`}>{t.slice(1, -1)}</em>)
      last = m.index + t.length
    }
    if (last < s.length) out.push(s.slice(last))
    return out
  }
  const blocks = text.split(/\n{2,}/)
  return (
    <div className="flex flex-col gap-2 px-4 py-3.5 text-md leading-6 text-fg-2">
      {blocks.map((b, i) => {
        const lines = b.split('\n')
        if (lines.every((l) => /^\s*[-*] /.test(l)))
          return (
            <ul key={i} className="list-disc pl-5">
              {lines.map((l, j) => (
                <li key={j}>{inline(l.replace(/^\s*[-*] /, ''), `${i}-${j}-`)}</li>
              ))}
            </ul>
          )
        const h = /^(#{1,3}) (.*)/.exec(b)
        if (h) return <h3 key={i} className="text-md font-medium text-fg-1">{inline(h[2], `${i}-`)}</h3>
        return (
          <p key={i} className="text-pretty">
            {lines.map((l, j) => (
              <Fragment key={j}>
                {j > 0 && <br />}
                {inline(l, `${i}-${j}-`)}
              </Fragment>
            ))}
          </p>
        )
      })}
    </div>
  )
}

/* ── insight tiles ───────────────────────────────────── */

/** only asks its question once it is near the screen, so long dashboards load top first */
function useNearScreen<T extends Element>() {
  const ref = useRef<T>(null)
  const [near, setNear] = useState(false)
  useEffect(() => {
    if (near || !ref.current) return
    const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && setNear(true), { rootMargin: '300px' })
    io.observe(ref.current)
    return () => io.disconnect()
  }, [near])
  return [ref, near] as const
}

function InsightTile({ project, tile, insight, preset, tz, pinned }: { project: Project; tile: Tile; insight?: SavedInsight; preset: Preset | null; tz: string; pinned: boolean }) {
  const [ref, near] = useNearScreen<HTMLDivElement>()
  if (!insight)
    return (
      <div ref={ref} className="flex min-h-[220px] items-center justify-center">
        <Loading size="inline" label="Loading this tile" />
      </div>
    )
  if (insight.deleted_at)
    return (
      <EmptyState size="inline" art="notfound" title="Insight deleted" body={`${insight.name}, deleted ${insight.deleted_by ? `by ${insight.deleted_by} ` : ''}${ago(insight.deleted_at)}.`} />
    )
  const own = (insight.def.preset as Preset | undefined) ?? '30d'
  const p = preset ?? own
  const open = () => navigate(`/p/${project.id}/insights?${insight.kind === 'trends' ? '' : `kind=${insight.kind}&`}insight=${insight.id}`)
  return (
    <div ref={ref} className="flex h-full flex-col">
      <header className="flex items-start gap-2 px-4 pt-3.5">
        <div className="min-w-0 flex-1">
          <button onClick={open} className="group flex max-w-full items-center gap-1.5 text-left text-md font-medium text-fg-1">
            <span className="truncate">{insight.name}</span>
            <ExternalLink className="size-3.5 shrink-0 text-fg-4 opacity-0 transition-opacity group-hover:opacity-100" />
          </button>
          <p className="mt-0.5 flex items-center gap-1.5 truncate text-sm text-fg-3">
            {KIND_LABEL[insight.kind]}, {RANGES.find((r) => r.id === p)?.label.toLowerCase()}
            {pinned && <span className="rounded-[5px] bg-[var(--neutral-3)] px-1 text-xs leading-5 text-fg-2">pinned</span>}
          </p>
        </div>
      </header>
      <div className="flex min-h-[200px] flex-1 flex-col px-4 pt-2 pb-3">{near && <TileBody project={project} insight={insight} preset={p} tz={tz} wide={tile.w > 1} />}</div>
    </div>
  )
}

function TileBody({ project, insight, preset, tz, wide }: { project: Project; insight: SavedInsight; preset: Preset; tz: string; wide: boolean }) {
  const range = useMemo(() => rangeFor(preset, tz), [preset, tz])
  if (insight.kind === 'funnels') return <FunnelTile project={project} def={{ ...FUNNEL_DEFAULT, ...(insight.def as Partial<FunnelDef>) }} range={range} />
  if (insight.kind === 'paths') return <PathsTile project={project} def={{ ...PATHS_DEFAULT, ...(insight.def as Partial<PathsDef>) }} range={range} />
  if (insight.kind === 'retention') return <RetentionTile project={project} def={{ ...RETENTION_DEFAULT, ...(insight.def as Partial<RetentionDef>) }} range={range} wide={wide} />
  return <TrendTile project={project} def={{ ...TREND_DEFAULT, ...(insight.def as Partial<TrendDef>) }} range={range} tz={tz} />
}

function Stamp({ loading, at }: { loading: boolean; at: number | null }) {
  const [, tick] = useState(0)
  useEffect(() => {
    const t = setInterval(() => tick((v) => v + 1), 30_000)
    return () => clearInterval(t)
  }, [])
  return (
    <span className="flex items-center gap-1.5 text-xs text-fg-4" title="How old these numbers are">
      <span className={`size-1.5 rounded-full ${loading ? 'animate-pulse bg-[var(--neutral-7)]' : 'bg-positive'}`} />
      {loading ? 'Updating' : at ? `Updated ${ago(new Date(at).toISOString())}` : ''}
    </span>
  )
}

function useStamp(data: unknown, loading: boolean) {
  const [at, setAt] = useState<number | null>(null)
  useEffect(() => {
    if (data && !loading) setAt(Date.now())
  }, [data, loading])
  return at
}

function TrendTile({ project, def, range, tz }: { project: Project; def: TrendDef; range: { from: string; to: string; timezone?: string }; tz: string }) {
  const q = useQuery<{ t: string; value: number; key?: string }[][]>(project.id, trendSpec(def, range))
  const at = useStamp(q.data, q.loading)
  const lines = trendLines(def, q.data)
  const times = [...new Set(lines.flatMap((l) => l.rows.map((r) => r.t)))].sort()
  const total = def.breakdown === 'none' ? Number((q.data?.[def.series.length] as unknown as { value: number }[] | undefined)?.[0]?.value ?? 0) : null
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-baseline justify-between gap-2">
        <span className="tabular text-2xl leading-8 tracking-[-0.01em] text-fg-1">{q.data ? (total ?? lines[0]?.rows.reduce((a, r) => a + Number(r.value), 0) ?? 0).toLocaleString() : ' '}</span>
        <Stamp loading={q.loading} at={at} />
      </div>
      {q.error && <ErrorNote error={q.error} />}
      {lines.length > 0 && (
        <div className="mt-1">
          {def.viz === 'bar' ? <BarChart compact lines={lines} times={times} interval={def.interval} tz={tz} stacked={def.stack ?? true} height={170} /> : <MultiLine compact lines={lines} times={times} interval={def.interval} tz={tz} range={range} height={170} />}
        </div>
      )}
    </div>
  )
}

type Overall = { steps: number[] }
function FunnelTile({ project, def, range }: { project: Project; def: FunnelDef; range: { from: string; to: string; timezone?: string } }) {
  const q = useQuery<[Overall[]]>(project.id, funnelSpec(def, range))
  const at = useStamp(q.data, q.loading)
  const counts = q.data?.[0]?.[0]?.steps.map(Number) ?? []
  const first = counts[0] ?? 0
  const last = counts[counts.length - 1] ?? 0
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-baseline justify-between gap-2">
        <span className="tabular text-2xl leading-8 tracking-[-0.01em] text-fg-1">{q.data ? `${first ? Math.round((100 * last) / first) : 0}%` : ' '}</span>
        <Stamp loading={q.loading} at={at} />
      </div>
      <p className="text-sm text-fg-3">converted from first to last step</p>
      {q.error && <ErrorNote error={q.error} />}
      <ol className="mt-3 flex flex-col gap-2">
        {def.steps.map((s, i) => {
          const v = counts[i] ?? 0
          const w = first ? (100 * v) / first : 0
          return (
            <li key={i} className="text-sm">
              <div className="mb-1 flex items-center justify-between gap-2">
                <span className="truncate text-fg-2">{i + 1}. {s.events.map(eventLabel).join(' or ')}</span>
                <span className="tabular shrink-0 text-fg-3">
                  {v.toLocaleString()} <span className="text-fg-4">· {Math.round(w)}%</span>
                </span>
              </div>
              <div className="h-2.5 overflow-hidden rounded-[4px] bg-[var(--neutral-3)]">
                <motion.div
                  className="h-full rounded-[4px]"
                  style={{ backgroundColor: 'var(--accent)', backgroundImage: 'repeating-linear-gradient(115deg, oklch(1 0 0 / 0.22) 0 1.5px, transparent 1.5px 7px)' }}
                  initial={{ width: 0 }}
                  animate={{ width: `${w}%` }}
                  transition={{ duration: 0.5, ease: EASE, delay: i * 0.06 }}
                />
              </div>
            </li>
          )
        })}
      </ol>
    </div>
  )
}

type Cohort = { cohort: string; size: number; kept: number[] }
function RetentionTile({ project, def, range, wide }: { project: Project; def: RetentionDef; range: { from: string; to: string; timezone?: string }; wide: boolean }) {
  const q = useQuery<[Cohort[]]>(project.id, retentionSpec(def, range))
  const at = useStamp(q.data, q.loading)
  const n = Math.min(Number(def.count), wide ? 12 : 6)
  const cohorts = (q.data?.[0] ?? []).map((c) => ({ ...c, size: Number(c.size), kept: c.kept.map(Number) }))
  const end = (c: string, k: number) => {
    const d = new Date(c)
    if (def.period === 'month') d.setUTCMonth(d.getUTCMonth() + k)
    else d.setTime(d.getTime() + k * (def.period === 'week' ? 7 : 1) * 86_400_000)
    return d.getTime()
  }
  const avg = Array.from({ length: n }, (_, k) => {
    let size = 0
    let kept = 0
    for (const c of cohorts) if (end(c.cohort, k + 2) <= Date.now()) (size += c.size), (kept += c.kept[k] ?? 0)
    return size ? (100 * kept) / size : null
  })
  const head = def.period[0].toUpperCase() + def.period.slice(1)
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-baseline justify-between gap-2">
        <span className="tabular text-2xl leading-8 tracking-[-0.01em] text-fg-1">{q.data ? (avg[0] === null ? '–' : `${Math.round(avg[0] ?? 0)}%`) : ' '}</span>
        <Stamp loading={q.loading} at={at} />
      </div>
      <p className="text-sm text-fg-3">came back in {def.period} 1, on average</p>
      {q.error && <ErrorNote error={q.error} />}
      {/* the average, then (on wide tiles) the latest cohorts under it */}
      <div className="mt-3 grid items-center gap-1" style={{ gridTemplateColumns: `${wide ? '64px ' : ''}repeat(${n}, minmax(0, 1fr))` }}>
        {wide && <span />}
        {avg.map((_, k) => (
          <span key={`h${k}`} className="text-center text-xs text-fg-4">
            {head[0]}
            {k + 1}
          </span>
        ))}
        {wide && <span className="text-sm text-fg-1">Average</span>}
        {avg.map((v, k) => <RetCell key={`a${k}`} v={v} />)}
        {wide &&
          cohorts.slice(-4).reverse().map((c) => (
            <Fragment key={c.cohort}>
              <span className="truncate text-sm text-fg-3">{new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' }).format(new Date(c.cohort))}</span>
              {Array.from({ length: n }, (_, k) => (end(c.cohort, k + 2) <= Date.now() ? <RetCell key={k} v={c.size ? (100 * (c.kept[k] ?? 0)) / c.size : 0} /> : end(c.cohort, k + 1) <= Date.now() ? <RetCell key={k} v={null} /> : <span key={k} />))}
            </Fragment>
          ))}
      </div>
    </div>
  )
}

function RetCell({ v }: { v: number | null }) {
  return v === null ? (
    <span className="h-7 w-full rounded-[6px]" style={{ background: 'repeating-linear-gradient(115deg, var(--neutral-4) 0 1.5px, var(--neutral-2) 1.5px 8px)', boxShadow: 'inset 0 0 0 1px var(--neutral-5)' }} />
  ) : (
    <span className="tabular flex h-7 w-full items-center justify-center rounded-[6px] text-xs" style={shade(v)}>
      {Math.round(v)}%
    </span>
  )
}

/* ── dialogs and the changes bar ─────────────────────── */

function AddInsight({ project, dashboardId, open, taken, onClose, onPick }: { project: Project; dashboardId: number; open: boolean; taken: Set<number>; onClose: () => void; onPick: (i: SavedInsight) => void }) {
  const r = useResource<{ insights: SavedInsight[] }>(open ? `/api/projects/${project.id}/insights` : null)
  const [q, setQ] = useState('')
  useEffect(() => {
    if (open) setQ('')
  }, [open])
  const list = (r.data?.insights ?? []).filter((i) => !q || i.name.toLowerCase().includes(q.toLowerCase()))
  return (
    <Dialog
      open={open}
      title="Add a saved insight"
      help="Pick one to place at the end of the dashboard."
      onClose={onClose}
      width={520}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" leading={<Plus />} onClick={() => (onClose(), navigate(`/p/${project.id}/insights?dashboard=${dashboardId}`))}>
            New insight
          </Button>
        </>
      }
    >
      <Input inputSize="lg" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search saved insights" />
      <ul className="-mx-1.5 mt-2 max-h-[320px] overflow-y-auto">
        {r.loading && !r.data && (
          <li>
            <Loading size="inline" label="Loading insights" />
          </li>
        )}
        {r.data && !list.length && (
          <li>
            <EmptyState size="inline" art={q ? 'search' : 'chart'} title={q ? `Nothing matches "${q}"` : 'No saved insights yet'} body={q ? undefined : 'Save one from Insights first.'} />
          </li>
        )}
        {list.map((i) => {
          const Icon = KIND_ICON[i.kind]
          const on = taken.has(i.id)
          return (
            <li key={i.id}>
              <button onClick={() => onPick(i)} className="flex h-11 w-full items-center gap-2.5 rounded-[8px] px-2 text-left text-md hover-fine:bg-surface">
                <span className="flex size-7 shrink-0 items-center justify-center rounded-[7px] bg-[var(--neutral-3)] text-fg-3">
                  <Icon className="size-3.5" />
                </span>
                <span className="min-w-0 flex-1 truncate text-fg-1">{i.name}</span>
                <span className="shrink-0 text-sm text-fg-4">{on ? 'already here' : KIND_LABEL[i.kind]}</span>
              </button>
            </li>
          )
        })}
      </ul>
    </Dialog>
  )
}

function TextDialog({ open, initial, onClose, onSave }: { open: boolean; initial: string; onClose: () => void; onSave: (t: string) => void }) {
  const [text, setText] = useState('')
  useEffect(() => {
    if (open) setText(initial)
  }, [open, initial])
  return (
    <Dialog
      open={open}
      title={initial ? 'Edit note' : 'Add a note'}
      help="Write context for whoever reads this dashboard."
      note={
        <>
          Supports <span className="font-mono">**bold**</span>, <span className="font-mono">*italic*</span>, <span className="font-mono"># headings</span>, <span className="font-mono">- lists</span> and <span className="font-mono">[links](https://…)</span>.
        </>
      }
      onClose={onClose}
      width={540}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={!text.trim()} onClick={() => onSave(text)}>
            {initial ? 'Save note' : 'Add note'}
          </Button>
        </>
      }
    >
      <textarea
        value={text}
        onChange={(e) => setText(e.target.value)}
        rows={8}
        placeholder="Activation dipped after the 12 Nov release. See the funnel below."
        className="w-full resize-y rounded-[8px] bg-raised px-3 py-2.5 text-md leading-6 text-fg-1 shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none placeholder:text-fg-4 focus:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.18)]"
      />
    </Dialog>
  )
}

function DetailsDialog({ open, dashboard, onClose, onSave, onDelete }: { open: boolean; dashboard: Dashboard; onClose: () => void; onSave: (b: Record<string, unknown>) => Promise<void>; onDelete: () => void }) {
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [tags, setTags] = useState('')
  const [certified, setCertified] = useState(false)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (open) (setName(dashboard.name), setDescription(dashboard.description), setTags(dashboard.tags.join(', ')), setCertified(dashboard.certified))
  }, [open, dashboard])
  return (
    <Dialog
      open={open}
      title="Dashboard details"
      help={`Owned by ${dashboard.owner}.`}
      onClose={onClose}
      width={500}
      footer={
        <>
          <Button variant="ghost" leading={<Trash2 />} onClick={onDelete} className="mr-auto text-danger-text">
            Delete
          </Button>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            disabled={!name.trim() || busy}
            onClick={async () => {
              setBusy(true)
              await onSave({ name, description, certified, tags: tags.split(',').map((t) => t.trim()).filter(Boolean) }).finally(() => setBusy(false))
            }}
          >
            {busy ? 'Saving' : 'Save'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Name">
          <Input inputSize="lg" value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Description">
          <Input inputSize="lg" value={description} onChange={(e) => setDescription(e.target.value)} placeholder="What this dashboard is for" />
        </Field>
        <Field label="Tags" hint="Separate tags with commas.">
          <Input inputSize="lg" value={tags} onChange={(e) => setTags(e.target.value)} placeholder="growth, weekly review" />
        </Field>
        <label className="flex cursor-pointer items-start gap-3 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3">
          <input type="checkbox" checked={certified} onChange={(e) => setCertified(e.target.checked)} className="mt-1 size-4 accent-[var(--accent)]" />
          <span>
            <span className="flex items-center gap-1.5 text-md font-medium text-fg-1">
              Certified <BadgeCheck className="size-4 text-accent-text" />
            </span>
            <span className="text-sm text-fg-3">Official dashboards are listed first.</span>
          </span>
        </label>
      </div>
    </Dialog>
  )
}

/** the dark bar from the bottom: what is waiting, and the two ways out (red to undo, green to keep) */
function ChangesBar({ show, saving, onReset, onSave }: { show: boolean; saving: boolean; onReset: () => void; onSave: () => void }) {
  return (
    <AnimatePresence>
      {show && (
        <motion.div
          role="status"
          initial={{ opacity: 0, y: 12, scale: 0.98, filter: 'blur(4px)' }}
          animate={{ opacity: 1, y: 0, scale: 1, filter: 'blur(0px)', transition: { duration: 0.3, ease: EASE } }}
          exit={{ opacity: 0, y: 8, transition: { duration: 0.16 } }}
          className="fixed bottom-[calc(var(--dock-lift)+20px)] left-1/2 z-50 flex -translate-x-1/2 items-center gap-2 rounded-[14px] bg-[oklch(0.2_0.008_255)] py-1.5 pr-1.5 pl-3 text-md text-white shadow-[0_12px_32px_-8px_oklch(0_0_0/0.45),0_0_0_1px_oklch(1_0_0/0.08),inset_0_1px_0_oklch(1_0_0/0.08)]"
        >
          <Info className="size-4 shrink-0 text-white/60" />
          <span className="mr-2 whitespace-nowrap">Unsaved changes</span>
          <button
            onClick={onReset}
            className="press h-8 rounded-[9px] px-3.5 text-md font-medium text-white shadow-[inset_0_0_0_1px_oklch(0.5_0.18_25),inset_0_1px_0_oklch(1_0_0/0.2)] [background:linear-gradient(180deg,oklch(0.66_0.18_25),oklch(0.58_0.19_25))] hover-fine:brightness-105"
          >
            Reset
          </button>
          <button
            onClick={onSave}
            disabled={saving}
            className="press h-8 rounded-[9px] px-3.5 text-md font-medium text-white shadow-[inset_0_0_0_1px_oklch(0.52_0.15_150),inset_0_1px_0_oklch(1_0_0/0.22)] [background:linear-gradient(180deg,oklch(0.7_0.16_150),oklch(0.6_0.16_150))] hover-fine:brightness-105 disabled:opacity-60"
          >
            {saving ? 'Saving' : 'Save'}
          </button>
        </motion.div>
      )}
    </AnimatePresence>
  )
}


/** a saved paths insight on a dashboard: the five busiest first steps and where they mostly go */
function PathsTile({ project, def, range }: { project: Project; def: PathsDef; range: QRange }) {
  const { kind: _k, ...spec } = pathsSpec(def, range)
  const q = useQuery<{ step: number; node: string; next: string; visits: number }[][]>(project.id, { kind: 'paths', ...spec } as never)
  const rows = (q.data?.[0] ?? []).map((r) => ({ ...r, step: Number(r.step), visits: Number(r.visits) }))
  const route = topRoute(rows)
  const first = new Map<string, number>()
  for (const r of rows) if (r.step === 1) first.set(r.node, (first.get(r.node) ?? 0) + r.visits)
  const top = [...first.entries()].sort((a, b) => b[1] - a[1]).slice(0, 5)
  const max = Math.max(1, ...top.map(([, v]) => v))
  if (q.error) return <p className="text-sm text-danger-text">{q.error.message}</p>
  if (!q.data) return <Loading size="inline" label="Following visits" />
  if (!rows.length) return <EmptyState size="inline" art="funnel" title="No routes yet" />
  return (
    <div className="flex flex-1 flex-col gap-3">
      <p className="text-md text-pretty text-fg-1">{route.nodes.join(' → ')}</p>
      <ul className="flex flex-col gap-1.5">
        {top.map(([node, v]) => (
          <li key={node} className="relative flex h-7 items-center justify-between rounded-[6px] px-2 text-sm">
            <span className="absolute inset-y-0 left-0 rounded-[6px] bg-[var(--neutral-3)]" style={{ width: `${(100 * v) / max}%` }} />
            <span className="relative truncate text-fg-1">{node}</span>
            <span className="relative tabular-nums text-fg-3">{v.toLocaleString()}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}
