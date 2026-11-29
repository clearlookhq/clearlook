import { motion } from 'motion/react'
import { Loading } from '../components/Loading'
import { useState } from 'react'
import { CalendarClock, ChevronDown, Copy, ExternalLink, Globe, Layers, Lock, Mail, Plus, RefreshCw, Trash2, Zap } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { ActionMenu, CheckBox, PillSelect } from '@platform/ui/components/product'
import { api, del, patch, useResource, type ApiError, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { Dialog, Field } from '../components/Dialog'
import { Chip, Chips, Crumbs, FormCard, List, Mark, READING, Row, Section, Title } from '../components/Profile'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'

/* ─────────────────────────────────────────────────────────
 * STATUS PAGES (PRD 27.10)
 *   list     each page with its address, overall state, subscribers
 *   editor   left: Components, Posts, Look, Address, Who can see it;
 *            right: the real public page in a frame, reloaded after
 *            each change, so what you see is what customers see
 *   posts    a draft made from an outage shows first with Publish;
 *            the composer offers plain templates per state
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

const COLOUR: Record<string, string> = { operational: 'var(--positive)', degraded: 'var(--warning)', partial_outage: 'oklch(0.7 0.17 50)', major_outage: 'var(--danger)', maintenance: 'var(--accent)', unknown: 'var(--neutral-8)' }
const WORDS: Record<string, string> = { operational: 'Operational', degraded: 'Degraded performance', partial_outage: 'Partial outage', major_outage: 'Major outage', maintenance: 'Under maintenance', unknown: 'Not rendered yet' }
const STATES: Record<string, string> = { draft: 'Draft', investigating: 'Investigating', identified: 'Identified', monitoring: 'Monitoring', resolved: 'Resolved', scheduled: 'Scheduled', in_progress: 'In progress', completed: 'Completed' }
const TEMPLATES: Record<string, string> = {
  investigating: 'We are looking into reports of problems. We will post again within 30 minutes.',
  identified: 'We found the cause and are working on a fix.',
  monitoring: 'A fix is in place. We are watching to make sure it holds.',
  resolved: 'This is fixed. Thank you for your patience.',
  scheduled: 'The maintenance is planned as described.',
  in_progress: 'The maintenance has started.',
  completed: 'The maintenance is complete.',
}
const MAINTENANCE_NOTE = 'We will be doing planned maintenance. You may see short interruptions while it runs.'

// how bad it is, in the words a customer reads (IN: severity picker)
const IMPACTS = [
  { id: 'minor', label: 'Minor', hint: 'Some people notice; things mostly work' },
  { id: 'major', label: 'Major', hint: 'A main feature is down for many people' },
  { id: 'critical', label: 'Critical', hint: 'The whole product is down' },
]
const when = (iso?: string) => (iso ? new Date(iso).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) : '')

type PageRow = { id: string; name: string; slug: string; url: string; visibility: string; subscribers: number; components: number; overall: string; domain?: string }

export function StatusPagesList({ project }: { project: Project }) {
  const r = useResource<{ pages: PageRow[] }>(`/api/projects/${project.id}/status-pages`)
  const [making, setMaking] = useState(false)
  const [name, setName] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const pages = r.data?.pages ?? []
  const make = async () => {
    try {
      const x = await api<{ id: string }>(`/api/projects/${project.id}/status-pages`, { name })
      navigate(`/p/${project.id}/uptime/pages/${x.id}`)
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <div className="mx-auto w-full max-w-[1120px] px-4 pt-6 sm:px-8">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <p className="text-md text-fg-3">A public page that shows your customers whether things work.</p>
        {project.role !== 'viewer' && (
          <Button leading={<Plus />} onClick={() => setMaking(true)}>
            New page
          </Button>
        )}
      </div>
      {r.error && !r.data && (
        <EmptyState art="error500" title="Status pages could not load" body={r.error.message}>
          <Button onClick={r.reload}>Try again</Button>
        </EmptyState>
      )}
      {r.data && !pages.length && <EmptyState art="report" title="No status page yet" body="Watch your website and a page is made for you, or make one now." />}
      {pages.length > 0 && (
        <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
          {pages.map((p, i) => (
            <motion.li key={p.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: i * 0.04 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
              <button onClick={() => navigate(`/p/${project.id}/uptime/pages/${p.id}`)} className="flex w-full flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3.5 text-left transition-colors duration-150 hover-fine:bg-hover">
                <span className="size-2.5 shrink-0 rounded-full" style={{ background: COLOUR[p.overall] ?? COLOUR.unknown }} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-md text-fg-1">{p.name}</span>
                  <span className="block truncate font-mono text-sm text-fg-3">{p.domain ?? p.url.replace(/^https?:\/\//, '')}</span>
                </span>
                <span className="text-sm text-fg-3">
                  {WORDS[p.overall] ?? ''} · {p.components} {p.components === 1 ? 'component' : 'components'} · {p.subscribers} {p.subscribers === 1 ? 'subscriber' : 'subscribers'}
                  {p.visibility === 'password' && ' · Private'}
                </span>
              </button>
            </motion.li>
          ))}
        </ul>
      )}
      <Dialog
        open={making}
        title="New status page"
        help="Name it the way your customers know you."
        onClose={() => (setMaking(false), setErr(null))}
        footer={
          <>
            <Button onClick={() => setMaking(false)}>Cancel</Button>
            <Button variant="primary" disabled={!name.trim()} onClick={make}>
              Make it
            </Button>
          </>
        }
      >
        <Field label="Name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Acme" autoFocus />
        </Field>
        <FormError error={err} className="mt-2" />
      </Dialog>
    </div>
  )
}

/* ── the editor ───────────────────────────────────────── */

type Detail = {
  page: { id: string; name: string; slug: string; url: string; visibility: 'public' | 'password'; has_password: boolean; theme: { colour: string; mode: string; logo_url: string; website: string; footer: string }; custom_css: string; show_powered_by: boolean; auto_post_mode: string }
  overall: string
  components: { id: string; name: string; description: string; group: string; rule: string; status: string; manual: boolean; monitor_ids: string[]; uptime_90d: number | null }[]
  incidents: { id: string; title: string; impact: string; state: string; components: string[]; created_at: string; resolved_at: string; starts_at?: string; ends_at?: string; updates: { state: string; body: string; at: string }[] }[]
  domains: { hostname: string; state: string; method: string; record: { type: string; name: string; value: string }; error: string; https?: { state: 'issuing' | 'ready' | 'failed'; message: string } }[]
  subscribers: number
  email_ready: boolean
}
type Monitor = { id: string; name: string; type: string; status: string }

export function StatusPageEditor({ project, id }: { project: Project; id: string }) {
  const r = useResource<Detail>(`/api/projects/${project.id}/status-pages/${id}`)
  const mons = useResource<{ monitors: Monitor[] }>(`/api/projects/${project.id}/monitors`)
  const [frame, setFrame] = useState(0)
  const changed = () => (r.reload(), setTimeout(() => setFrame((n) => n + 1), 400))
  const d = r.data
  const base = `/api/projects/${project.id}/status-pages/${id}`
  const canEdit = project.role !== 'viewer'
  if (r.error)
    return (
      <div className="pt-10">
        <EmptyState art="notfound" title="No such status page" body={r.error.message}>
          <Button onClick={() => navigate(`/p/${project.id}/uptime?tab=pages`)}>Back</Button>
        </EmptyState>
      </div>
    )
  if (!d) return <Loading label="Loading this status page" />
  const path = new URL(d.page.url).pathname
  const tone = COLOUR[d.overall]
  const MODE: Record<string, string> = { draft: 'Drafts on outages', publish: 'Posts on outages', colour_only: 'Colour only on outages' }
  return (
    <div className="pb-24">
      <Crumbs project={project} trail={[{ label: 'Uptime', to: `/p/${project.id}/uptime` }, { label: 'Status pages', to: `/p/${project.id}/uptime?tab=pages` }]} here={d.page.name} avatar={<span className="size-2 rounded-full" style={{ background: tone }} />} loading={r.loading}>
        <span className="flex items-center gap-1.5">
          <Button size="sm" leading={<Copy />} onClick={() => navigator.clipboard?.writeText(d.page.url)}>
            Copy link
          </Button>
          <Button size="sm" variant="primary" leading={<ExternalLink />} onClick={() => window.open(path, '_blank', 'noopener')}>
            Open page
          </Button>
          {project.role === 'admin' && (
            <ActionMenu label="More for this page" actions={[{ id: 'delete', label: 'Delete page', icon: <Trash2 />, danger: true, run: async () => (await del(base), navigate(`/p/${project.id}/uptime?tab=pages`)) }]} />
          )}
        </span>
      </Crumbs>

      <div className={`${READING} pt-12`}>
        <Title mark={<Mark icon={<Globe />} tone={tone} />} title={d.page.name}>
          <span>{WORDS[d.overall]}</span>
          <span className="text-fg-4" aria-hidden>·</span>
          <span className="font-mono text-base text-fg-4">{d.page.url.replace(/^https?:\/\//, '')}</span>
        </Title>
        <Chips>
          <Chip icon={<span className="size-2 rounded-full" style={{ background: tone }} />}>{WORDS[d.overall]}</Chip>
          <Chip icon={<Layers />}>
            {d.components.length} {d.components.length === 1 ? 'component' : 'components'}
          </Chip>
          <Chip icon={<Mail />}>
            {d.subscribers} {d.subscribers === 1 ? 'subscriber' : 'subscribers'}
          </Chip>
          <Chip icon={d.page.visibility === 'password' ? <Lock /> : <Globe />}>{d.page.visibility === 'password' ? 'Private' : 'Public'}</Chip>
          <Chip icon={<Zap />}>{MODE[d.page.auto_post_mode]}</Chip>
        </Chips>

        <Posts d={d} base={base} canEdit={canEdit} onChanged={changed} />
        <Components d={d} base={base} monitors={mons.data?.monitors ?? []} canEdit={canEdit} onChanged={changed} />
        <Section title="What customers see" action={<Button size="sm" leading={<RefreshCw />} onClick={() => setFrame((n) => n + 1)}>Reload</Button>}>
          <div className={`overflow-hidden rounded-[12px] ${PANEL}`}>
            <div className="flex items-center gap-2 border-b border-[var(--neutral-5)] px-3 py-2 text-sm text-fg-3">
              <Globe className="size-3.5" />
              <span className="truncate font-mono">{d.page.url.replace(/^https?:\/\//, '')}</span>
            </div>
            <iframe key={frame} src={path} title="Preview of the public page" className="block h-[560px] w-full bg-white" />
          </div>
        </Section>
        <Look d={d} base={base} canEdit={canEdit} onChanged={changed} />
        <Address d={d} base={base} canEdit={project.role === 'admin'} onChanged={changed} />
        <Access d={d} base={base} canEdit={canEdit} onChanged={changed} />
      </div>
    </div>
  )
}


/* posts: drafts first, then what is live, then the composer */
function Posts({ d, base, canEdit, onChanged }: { d: Detail; base: string; canEdit: boolean; onChanged: () => void }) {
  const [composing, setComposing] = useState<{ incident?: Detail['incidents'][number]; maintenance?: boolean } | null>(null)
  const [looking, setLooking] = useState<string | null>(null)
  const open = d.incidents.filter((i) => i.state !== 'resolved' && i.state !== 'completed')
  const done = d.incidents.filter((i) => i.state === 'resolved' || i.state === 'completed').slice(0, 5)
  const names = Object.fromEntries(d.components.map((c) => [c.id, c.name]))
  return (
    <Section title="Posts" count={open.length || undefined} action={canEdit && (
      <span className="flex items-center gap-2">
        <Button size="sm" leading={<CalendarClock />} onClick={() => setComposing({ maintenance: true })}>Plan maintenance</Button>
        <Button size="sm" leading={<Plus />} onClick={() => setComposing({})}>Post an update</Button>
      </span>
    )}>
      {!open.length && !done.length && <EmptyState size="inline" art="report" title="Nothing posted" body={d.page.auto_post_mode === 'draft' ? 'When something goes down we write a draft here for you to publish.' : 'Your page says all is well.'} />}
      {(open.length > 0 || done.length > 0) && <List>
        {[...open, ...done].map((i) => (
          <li key={i.id} className="border-b border-[var(--neutral-5)] px-3.5 py-3 last:border-b-0">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="min-w-0">
                <span className="block text-md text-fg-1">{i.title}</span>
                <span className="block text-sm text-fg-3">
                  <span className={i.state === 'draft' ? 'text-warning-text' : ''}>{STATES[i.state]}</span>
                  {i.impact === 'maintenance' ? ` · ${when(i.starts_at)} to ${when(i.ends_at)}` : i.impact !== 'none' && ` · ${IMPACTS.find((x) => x.id === i.impact)?.label ?? 'Minor'}`}
                  {i.components.length > 0 && ` · ${i.components.map((c) => names[c] ?? 'removed').join(', ')}`}
                </span>
              </span>
              {canEdit && i.state !== 'resolved' && i.state !== 'completed' && (
                <span className="flex items-center gap-2">
                  <Button size="sm" variant={i.state === 'draft' ? 'primary' : undefined} onClick={() => setComposing({ incident: i })}>
                    {i.state === 'draft' ? 'Publish' : 'Update'}
                  </Button>
                  <ActionMenu label={`More for ${i.title}`} actions={[{ id: 'del', label: 'Delete', icon: <Trash2 />, danger: true, run: async () => (await del(`${base}/incidents/${i.id}`), onChanged()) }]} />
                </span>
              )}
            </div>
            {i.updates[0] && <p className="mt-1.5 text-md text-pretty text-fg-2">{i.updates[0].body}</p>}
            {i.impact !== 'maintenance' && i.state !== 'draft' && (
              <button type="button" onClick={() => setLooking(looking === i.id ? null : i.id)} aria-expanded={looking === i.id} className="press mt-2 -ml-1.5 flex h-7 items-center gap-1 rounded-[7px] px-1.5 text-sm text-fg-3 hover-fine:text-fg-1">
                What happened <span className="text-fg-4">· only you see this</span>
                <ChevronDown className={`size-3.5 transition-transform duration-200 ${looking === i.id ? 'rotate-180' : ''}`} />
              </button>
            )}
            {looking === i.id && <Evidence url={`${base}/incidents/${i.id}/evidence`} project={base.split('/')[3]} />}
          </li>
        ))}
      </List>}
      <Composer d={d} base={base} target={composing} onClose={() => setComposing(null)} onDone={onChanged} />
    </Section>
  )
}

function Composer({ d, base, target, onClose, onDone }: { d: Detail; base: string; target: { incident?: Detail['incidents'][number]; maintenance?: boolean } | null; onClose: () => void; onDone: () => void }) {
  const inc = target?.incident
  const planning = !!target?.maintenance
  const [impact, setImpact] = useState('minor')
  const [starts, setStarts] = useState('')
  const [ends, setEnds] = useState('')
  const [title, setTitle] = useState('')
  const [state, setState] = useState('investigating')
  const [body, setBody] = useState(TEMPLATES.investigating)
  const [comps, setComps] = useState<string[]>([])
  const [tell, setTell] = useState(true)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [seen, setSeen] = useState<typeof target>(null)
  if (target !== seen) {
    setSeen(target)
    if (target) {
      const next = inc?.impact === 'maintenance' ? (inc.state === 'scheduled' ? 'in_progress' : 'completed') : inc ? (inc.state === 'draft' ? 'investigating' : inc.state === 'investigating' ? 'identified' : inc.state === 'identified' ? 'monitoring' : 'resolved') : 'investigating'
      setTitle(inc?.title ?? '')
      setState(next)
      setBody(inc?.state === 'draft' ? inc.updates[0]?.body ?? TEMPLATES.investigating : TEMPLATES[next])
      setComps(inc?.components ?? [])
      setImpact(inc && inc.impact !== 'maintenance' && inc.impact !== 'none' ? inc.impact : 'minor')
      if (target.maintenance) {
        // tomorrow at 02:00 for an hour: a quiet hour is the usual pick
        const s0 = new Date()
        s0.setDate(s0.getDate() + 1)
        s0.setHours(2, 0, 0, 0)
        const local = (t: Date) => new Date(t.getTime() - t.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
        setStarts(local(s0))
        setEnds(local(new Date(s0.getTime() + 3_600_000)))
        setBody(MAINTENANCE_NOTE)
      }
      setErr(null)
    }
  }
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      if (inc) await api(`${base}/incidents/${inc.id}/updates`, { state, body, notify: tell, ...(inc.impact !== 'maintenance' ? { impact } : {}) })
      else if (planning) await api(`${base}/incidents`, { title, body, components: comps, impact: 'maintenance', starts_at: new Date(starts).toISOString(), ends_at: new Date(ends).toISOString(), notify: tell })
      else await api(`${base}/incidents`, { title, state, body, components: comps, impact, notify: tell })
      onDone()
      onClose()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={!!target}
      width={520}
      title={planning ? 'Plan maintenance' : inc ? (inc.state === 'draft' ? 'Publish this post' : 'Post an update') : 'Post an update'}
      help={planning ? 'Shown on your page ahead of time; it does not count as downtime.' : inc?.title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={busy || !body.trim() || (!inc && !title.trim()) || (planning && (!starts || !ends || ends <= starts))} onClick={save}>
            {busy ? 'Posting…' : planning ? 'Schedule' : 'Post'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        {!inc && (
          <Field label="Title">
            <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={planning ? 'Database upgrade' : 'Checkout is slow'} autoFocus />
          </Field>
        )}
        {planning && (
          <div className="grid grid-cols-2 gap-3">
            <Field label="Starts">
              <Input type="datetime-local" value={starts} onChange={(e) => setStarts(e.target.value)} />
            </Field>
            <Field label="Ends">
              <Input type="datetime-local" value={ends} onChange={(e) => setEnds(e.target.value)} aria-invalid={!!starts && !!ends && ends <= starts} />
            </Field>
          </div>
        )}
        {!planning && (!inc || inc.impact !== 'maintenance') && (
          <Field label="How bad is it">
            <PillSelect variant="field" label="How bad is it" value={impact} onChange={setImpact} options={IMPACTS.map((x) => ({ id: x.id, label: x.label, hint: x.hint }))} />
          </Field>
        )}
        {!planning && <Field label="Where things stand">
          <PillSelect
            variant="field"
            label="Where things stand"
            value={state}
            onChange={(v) => (setState(v), setBody(TEMPLATES[v] ?? body))}
            options={(inc?.impact === 'maintenance' ? ['scheduled', 'in_progress', 'completed'] : ['investigating', 'identified', 'monitoring', 'resolved']).map((s) => ({ id: s, label: STATES[s] }))}
          />
        </Field>}
        <Field label="Message">
          <textarea value={body} onChange={(e) => setBody(e.target.value)} rows={4} className="w-full resize-y rounded-[8px] bg-panel px-3 py-2 text-md text-fg-1 shadow-[0_0_0_1px_var(--neutral-6)] outline-none hover-fine:not-focus-visible:shadow-[0_0_0_1px_var(--neutral-8)] focus-visible:shadow-[0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.2)]" />
        </Field>
        {!inc && d.components.length > 0 && (
          <Field label="Affected">
            <div className="flex flex-wrap gap-1.5">
              {d.components.map((c) => {
                const on = comps.includes(c.id)
                return (
                  <button key={c.id} type="button" onClick={() => setComps(on ? comps.filter((x) => x !== c.id) : [...comps, c.id])} className={`h-7 rounded-[8px] px-2.5 text-sm transition-colors duration-150 ${on ? 'bg-[oklch(from_var(--accent)_l_c_h/0.1)] text-accent-text shadow-[inset_0_0_0_1px_oklch(from_var(--accent)_l_c_h/0.35)]' : 'text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)] hover-fine:bg-hover hover-fine:text-fg-1'}`}>
                    {c.name}
                  </button>
                )
              })}
            </div>
          </Field>
        )}
        <button type="button" role="checkbox" aria-checked={tell} onClick={() => setTell(!tell)} className="group flex items-center gap-2.5 text-left text-md text-fg-1">
          <CheckBox on={tell} /> Email subscribers{!d.email_ready && <span className="text-fg-4"> (email is not set up on this server)</span>}
        </button>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

/* the private side of a post (IN-5): what shipped just before, what broke, who it reached */
type Ev = { from: string; to: string; releases?: { version: string; first_seen: string }[]; errors?: { id: string; short_id: number; title: string; events: number; visitors: number; new: boolean }[]; visitors?: number; visitors_week_ago?: number; visitors_with_errors?: number }
function Evidence({ url, project }: { url: string; project: string }) {
  const r = useResource<Ev>(url)
  const e = r.data
  if (r.error) return <p className="mt-2 text-sm text-danger-text">{r.error.message}</p>
  if (!e) return <p className="mt-2 text-sm text-fg-4">Reading what happened…</p>
  const change = e.visitors_week_ago ? Math.round(((e.visitors ?? 0) - e.visitors_week_ago) / e.visitors_week_ago * 100) : null
  return (
    <div className="mt-2 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3 text-md">
      <div className="text-sm text-fg-4">{when(e.from)} to {when(e.to)}</div>
      <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5">
        <dt className="text-fg-3">Visitors</dt>
        <dd className="tabular text-fg-1">{(e.visitors ?? 0).toLocaleString()}{change !== null && <span className="text-fg-3"> · {change >= 0 ? '+' : ''}{change}% on the same hours a week before</span>}</dd>
        <dt className="text-fg-3">Hit an error</dt>
        <dd className="tabular text-fg-1">{(e.visitors_with_errors ?? 0).toLocaleString()} {e.visitors_with_errors === 1 ? 'visitor' : 'visitors'}</dd>
        <dt className="text-fg-3">Released</dt>
        <dd className="text-fg-1">{e.releases?.length ? e.releases.map((x) => <span key={x.version} className="mr-3 inline-block"><span className="font-mono text-sm">{x.version}</span> <span className="text-fg-3">{when(x.first_seen)}</span></span>) : <span className="text-fg-3">Nothing in the 6 hours before</span>}</dd>
      </dl>
      {!!e.errors?.length && (
        <ul className="mt-2.5 flex flex-col">
          {e.errors.map((x) => (
            <li key={x.id}>
              <a href={`/p/${project}/errors/${x.id}`} onClick={(ev) => (ev.preventDefault(), navigate(`/p/${project}/errors/${x.id}`))} className="flex items-baseline gap-2 rounded-[6px] py-1 hover-fine:text-fg-1">
                <span className="min-w-0 flex-1 truncate text-fg-2">{x.title || `Issue ${x.short_id}`}</span>
                {x.new && <span className="rounded-2xs bg-danger-soft px-1.5 py-px text-xs font-medium text-danger-text">New</span>}
                <span className="tabular shrink-0 text-sm text-fg-3">{x.events.toLocaleString()} · {x.visitors.toLocaleString()} {x.visitors === 1 ? 'visitor' : 'visitors'}</span>
              </a>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/* components: name, the checks behind it, and how it turns red */
function Components({ d, base, monitors, canEdit, onChanged }: { d: Detail; base: string; monitors: Monitor[]; canEdit: boolean; onChanged: () => void }) {
  const [edit, setEdit] = useState<Detail['components'][number] | 'new' | null>(null)
  const byId = Object.fromEntries(monitors.map((m) => [m.id, m]))
  return (
    <Section title="Components" count={d.components.length} action={canEdit && <Button size="sm" leading={<Plus />} onClick={() => setEdit('new')}>Add</Button>}>
      {!d.components.length ? (
        <EmptyState size="inline" art="kpi" title="No components" body="Add Website, Checkout or API, and pick the checks behind each." />
      ) : (
        <List>
          {d.components.map((c) => (
            <li key={c.id} className="flex items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-b-0">
              <span className="size-2.5 shrink-0 rounded-full" style={{ background: COLOUR[c.status] }} />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-md text-fg-1">
                  {c.group && <span className="text-fg-4">{c.group} / </span>}
                  {c.name}
                </span>
                <span className="block truncate text-sm text-fg-3">
                  {c.manual ? `Set by hand: ${WORDS[c.status]}` : c.monitor_ids.length ? c.monitor_ids.map((m) => byId[m]?.name ?? 'removed check').join(', ') : 'No checks: set by hand only'}
                </span>
              </span>
              {canEdit && (
                <Button size="sm" onClick={() => setEdit(c)}>
                  Edit
                </Button>
              )}
            </li>
          ))}
        </List>
      )}
      <ComponentDialog target={edit} base={base} monitors={monitors} onClose={() => setEdit(null)} onDone={onChanged} />
    </Section>
  )
}

function ComponentDialog({ target, base, monitors, onClose, onDone }: { target: Detail['components'][number] | 'new' | null; base: string; monitors: Monitor[]; onClose: () => void; onDone: () => void }) {
  const c = target && target !== 'new' ? target : null
  const [f, setF] = useState({ name: '', group: '', description: '', rule: 'any_down', monitor_ids: [] as string[], manual: '' })
  const [seen, setSeen] = useState<typeof target>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  if (target !== seen) {
    setSeen(target)
    if (target) setF(c ? { name: c.name, group: c.group, description: c.description, rule: c.rule, monitor_ids: c.monitor_ids, manual: c.manual ? c.status : '' } : { name: '', group: '', description: '', rule: 'any_down', monitor_ids: [], manual: '' })
    setErr(null)
  }
  const save = async () => {
    try {
      const body = { name: f.name, group: f.group, description: f.description, rule: f.rule, monitor_ids: f.monitor_ids, manual_status: f.manual }
      if (c) await patch(`${base}/components/${c.id}`, body)
      else await api(`${base}/components`, body)
      onDone()
      onClose()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Dialog
      open={!!target}
      width={520}
      title={c ? `Edit ${c.name}` : 'Add a component'}
      onClose={onClose}
      footer={
        <>
          {c && (
            <Button className="mr-auto" leading={<Trash2 />} onClick={async () => (await del(`${base}/components/${c.id}`), onDone(), onClose())}>
              Remove
            </Button>
          )}
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={!f.name.trim()} onClick={save}>
            Save
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Name">
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder="Checkout" />
        </Field>
        <Field label="Group" description="Optional, like Platform or Payments.">
          <Input value={f.group} onChange={(e) => setF({ ...f, group: e.target.value })} />
        </Field>
        <Field label="The checks behind it">
          {monitors.length ? (
            <div className="flex flex-col gap-1">
              {monitors.map((m) => {
                const on = f.monitor_ids.includes(m.id)
                return (
                  <button key={m.id} type="button" role="checkbox" aria-checked={on} onClick={() => setF({ ...f, monitor_ids: on ? f.monitor_ids.filter((x) => x !== m.id) : [...f.monitor_ids, m.id] })} className="flex items-center gap-2.5 rounded-[8px] px-1 py-1 text-left text-md text-fg-1 hover-fine:bg-hover">
                    <CheckBox on={on} />
                    {m.name}
                  </button>
                )
              })}
            </div>
          ) : (
            <EmptyState size="inline" art="radar" title="No checks yet" body="Add one on the Checks tab and it can show here." />
          )}
        </Field>
        {f.monitor_ids.length > 1 && (
          <Field label="It turns red when">
            <PillSelect variant="field" label="It turns red when" value={f.rule} onChange={(v) => setF({ ...f, rule: v })} options={[{ id: 'any_down', label: 'All of them are down (some down is a partial outage)' }, { id: 'majority', label: 'More than half are down' }, { id: 'all_down', label: 'All of them are down (nothing before that)' }]} />
          </Field>
        )}
        {c && (
          <Field label="Set by hand" description="Overrides the checks until you clear it.">
            <PillSelect variant="field" label="Set by hand" value={f.manual || 'auto'} onChange={(v) => setF({ ...f, manual: v === 'auto' ? '' : v })} options={[{ id: 'auto', label: 'Follow the checks' }, ...['operational', 'degraded', 'partial_outage', 'major_outage', 'maintenance'].map((s) => ({ id: s, label: WORDS[s] }))]} />
          </Field>
        )}
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

/* a text setting: the field, and Save only once it has changed (as in Settings) */
function TextSetting({ value, placeholder, mono, onSave, disabled, type }: { value: string; placeholder?: string; mono?: boolean; onSave: (v: string) => Promise<void>; disabled?: boolean; type?: string }) {
  const [v, setV] = useState(value)
  const [busy, setBusy] = useState(false)
  const [seen, setSeen] = useState(value)
  if (value !== seen) (setSeen(value), setV(value))
  const dirty = v !== value
  return (
    <form className="flex w-full items-center gap-2 sm:w-auto" onSubmit={async (e) => (e.preventDefault(), dirty && (setBusy(true), await onSave(v).finally(() => setBusy(false))))}>
      <Input value={v} onChange={(e) => setV(e.target.value)} placeholder={placeholder} disabled={disabled} type={type} className={`w-full sm:w-64 ${mono ? 'font-mono' : ''}`} />
      {dirty && !disabled && (
        <Button type="submit" variant="primary" disabled={busy}>
          Save
        </Button>
      )}
    </form>
  )
}

/* look: name, colour, theme, logo, links, footer; each row saves on its own, like Settings */
function Look({ d, base, canEdit, onChanged }: { d: Detail; base: string; canEdit: boolean; onChanged: () => void }) {
  const [err, setErr] = useState<ApiError | null>(null)
  const t = d.page.theme
  const save = async (body: Record<string, unknown>) => {
    setErr(null)
    try {
      await patch(base, body)
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const theme = (patchT: Partial<typeof t>) => save({ theme: { ...t, ...patchT } })
  const SWATCH = ['#2563eb', '#0f766e', '#7c3aed', '#db2777', '#ea580c', '#111827']
  return (
    <Section title="Look">
      <FormCard>
        <Row title="Name" help="Shown at the top of the page.">
          <TextSetting value={d.page.name} disabled={!canEdit} onSave={(v) => save({ name: v })} />
        </Row>
        <Row title="Brand colour" help="Buttons and links.">
          <div className="flex items-center gap-2">
            {SWATCH.map((c) => (
              <button key={c} type="button" disabled={!canEdit} aria-label={`Colour ${c}`} aria-pressed={t.colour === c} onClick={() => theme({ colour: c })} className="size-6 rounded-full transition-transform duration-150 active:scale-[0.94]" style={{ background: c, boxShadow: t.colour === c ? `0 0 0 2px var(--panel), 0 0 0 4px ${c}` : 'inset 0 0 0 1px oklch(0 0 0 / 0.1)' }} />
            ))}
          </div>
        </Row>
        <Row title="Light or dark">
          <PillSelect align="end" label="Light or dark" value={t.mode || 'auto'} onChange={(v) => theme({ mode: v })} options={[{ id: 'auto', label: 'Follow the visitor' }, { id: 'light', label: 'Always light' }, { id: 'dark', label: 'Always dark' }]} />
        </Row>
        <Row title="Logo" help="An https link to an SVG or PNG.">
          <TextSetting value={t.logo_url} placeholder="https://example.com/logo.svg" disabled={!canEdit} onSave={(v) => theme({ logo_url: v })} />
        </Row>
        <Row title="Your website" help="Where the logo links to.">
          <TextSetting value={t.website} placeholder="https://example.com" disabled={!canEdit} onSave={(v) => theme({ website: v })} />
        </Row>
        <Row title="Footer">
          <TextSetting value={t.footer} placeholder="© Acme Ltd" disabled={!canEdit} onSave={(v) => theme({ footer: v })} />
        </Row>
        <Row title="Powered by Clearlook" help="Free to turn off.">
          <Switch size="sm" checked={d.page.show_powered_by} disabled={!canEdit} onChange={(e) => save({ show_powered_by: e.target.checked })} aria-label="Show powered by" />
        </Row>
      </FormCard>
      <FormError error={err} className="mt-3" />
    </Section>
  )
}

/* address: the default link and a custom domain with its one DNS record */
function Address({ d, base, canEdit, onChanged }: { d: Detail; base: string; canEdit: boolean; onChanged: () => void }) {
  const [err, setErr] = useState<ApiError | null>(null)
  const [checks, setChecks] = useState<Record<string, string>>({})
  const run = async (fn: () => Promise<unknown>) => {
    setErr(null)
    try {
      await fn()
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const check = async (h: string) => {
    const x = await api<{ verified: boolean; message: string }>(`${base}/domains/${h}/check`, {})
    setChecks((c) => ({ ...c, [h]: x.verified ? 'Verified. Visitors can use it once its certificate is issued.' : x.message }))
    onChanged()
  }
  return (
    <Section title="Address">
      <FormCard>
        <Row title="Default link" help={d.page.url}>
          <TextSetting value={d.page.slug} mono disabled={!canEdit} onSave={(v) => run(() => patch(base, { slug: v }))} />
        </Row>
        {d.domains.map((x) => (
          <Row key={x.hostname} stack title={<span className="font-mono">{x.hostname}</span>} help={x.state === 'pending' ? checks[x.hostname] || x.error || 'Add this record where you manage your domain.' : x.https?.state === 'failed' ? x.https.message : x.https?.state === 'issuing' ? 'Verified. Getting its certificate.' : 'Verified.'}>
            {x.state === 'pending' && (
              <div className="grid grid-cols-[64px_1fr] gap-x-3 gap-y-1 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 font-mono text-sm text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
                <span className="text-fg-4">Type</span>
                <span>{x.record.type}</span>
                <span className="text-fg-4">Name</span>
                <span className="break-all">{x.record.name}</span>
                <span className="text-fg-4">Value</span>
                <span className="break-all">{x.record.value}</span>
              </div>
            )}
            {canEdit && (
              <div className="flex gap-2">
                {x.state === 'pending' && <Button size="sm" onClick={() => check(x.hostname)}>Check now</Button>}
                <Button size="sm" onClick={() => run(() => del(`${base}/domains/${x.hostname}`))}>Remove</Button>
              </div>
            )}
          </Row>
        ))}
        {canEdit && (
          <Row title="Your own address" help="Like status.example.com. We show the one DNS record to add.">
            <AddDomain onAdd={(h) => run(() => api(`${base}/domains`, { hostname: h }))} />
          </Row>
        )}
      </FormCard>
      <FormError error={err} className="mt-3" />
    </Section>
  )
}

function AddDomain({ onAdd }: { onAdd: (h: string) => Promise<void> }) {
  const [h, setH] = useState('')
  return (
    <form className="flex w-full items-center gap-2 sm:w-auto" onSubmit={async (e) => (e.preventDefault(), await onAdd(h), setH(''))}>
      <Input value={h} onChange={(e) => setH(e.target.value)} placeholder="status.example.com" className="w-full font-mono sm:w-64" />
      <Button type="submit" disabled={!h.trim()}>
        Add
      </Button>
    </form>
  )
}

/* who can see it, and what happens when something breaks */
function Access({ d, base, canEdit, onChanged }: { d: Detail; base: string; canEdit: boolean; onChanged: () => void }) {
  const [err, setErr] = useState<ApiError | null>(null)
  const [wantPassword, setWantPassword] = useState(false)
  const save = async (body: Record<string, unknown>) => {
    setErr(null)
    try {
      await patch(base, body)
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const vis = wantPassword ? 'password' : d.page.visibility
  return (
    <Section title="Who can see it">
      <FormCard>
        <Row title="Visibility" help={vis === 'password' ? 'People type a password once; it lasts 30 days.' : 'Anyone with the link, and search engines.'}>
          <PillSelect
            align="end"
            label="Visibility"
            value={vis}
            onChange={(v) => (v === 'password' && !d.page.has_password ? setWantPassword(true) : (setWantPassword(false), save({ visibility: v })))}
            options={[
              { id: 'public', label: 'Anyone with the link' },
              { id: 'password', label: 'Only with a password' },
            ]}
          />
        </Row>
        {vis === 'password' && (
          <Row title={d.page.has_password ? 'Change the password' : 'Password'} help="At least 8 characters.">
            <TextSetting value="" type="password" disabled={!canEdit} onSave={(v) => save({ visibility: 'password', password: v }).then(() => setWantPassword(false))} />
          </Row>
        )}
        <Row title="When something goes down" help="Drafts wait for you to publish them.">
          <PillSelect
            align="end"
            label="When something goes down"
            value={d.page.auto_post_mode}
            onChange={(v) => save({ auto_post_mode: v })}
            options={[
              { id: 'draft', label: 'Write me a draft' },
              { id: 'publish', label: 'Post at once' },
              { id: 'colour_only', label: 'Only change the colour' },
            ]}
          />
        </Row>
      </FormCard>
      <FormError error={err} className="mt-3" />
    </Section>
  )
}
