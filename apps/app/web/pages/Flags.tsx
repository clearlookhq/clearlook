import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { ArrowDown, ArrowLeft, ArrowUp, Archive, CreditCard, FilePlus, Globe, Megaphone, Power, SlidersHorizontal, Smartphone, Sparkles, Split, Tag, TrendingUp, UserPlus, Users, Braces, Check, Copy, FlaskConical, Layers, ListFilter, Plus, RotateCcw, Skull, Trash2, Undo2, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { ActionMenu, PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, put, useQuery, useResource, type ApiError, type Me, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { rangeFor } from '../lib/dates'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { ChoiceCard, Pill } from '../components/SettingsKit'
import { Crumbs, Fact } from '../components/Profile'
import { Block } from '../components/Block'
import { PALETTE } from '../components/WebTile'

/* ─────────────────────────────────────────────────────────
 * FEATURE FLAGS (feature flags PRD FX-8; main PRD FF-42, FF-43, FF-45, FF-48)
 *   list   Active · Stale · Archived; each flag with who saw it in
 *          30 days; Add flag (key, name, kind)
 *   flag   on or off, kill with a reason, archive; the line for your
 *          code; variants; rules in order (conditions, rollout, what
 *          they serve) and the default; who saw which variant; a test
 *          that explains one person's result; history with revert
 * A flag starts switched off: nobody sees it until it's turned on.
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const PANEL = 'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07)]'
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'

type Variant = { key: string; weight: number; payload?: unknown }
type Condition = { scope: 'person' | 'device' | 'account' | 'group'; property: string; op: string; value?: unknown; ignoreCase?: boolean }
type Rule = { id: string; conditions: Condition[]; rollout: number; variant?: string }
type FlagRow = {
  id: string
  key: string
  name: string
  description: string
  kind: 'boolean' | 'multivariate' | 'config'
  enabled: boolean
  variants: Variant[]
  default_variant: string
  bucket_by: 'device' | 'account'
  rules: Rule[]
  prerequisites: { flag: string; variant: string }[]
  killed_at?: string
  kill_reason?: string
  archived_at?: string
  version: number
  created_at: string
  updated_at: string
}
type GroupRow = {
  id: string
  name: string
  description: string
  kind: 'rules' | 'cohort'
  conditions: Condition[]
  cohort_id?: number
  cohort_name?: string
  used_by: string[]
  people?: number
  people_up_to?: boolean
  people_estimated?: boolean
  too_big?: boolean
}
type Exposure = { flag: string; variant: string; people: number; exposures: number; last_seen: string }

const KIND: Record<FlagRow['kind'], string> = { boolean: 'On or off', multivariate: 'Variants', config: 'Config' }
const OPS: { id: string; label: string; noValue?: boolean; list?: boolean }[] = [
  { id: 'equals', label: 'is' },
  { id: 'not_equals', label: 'is not' },
  { id: 'in', label: 'is one of', list: true },
  { id: 'not_in', label: 'is none of', list: true },
  { id: 'contains', label: 'contains' },
  { id: 'not_contains', label: 'does not contain' },
  { id: 'starts_with', label: 'starts with' },
  { id: 'ends_with', label: 'ends with' },
  { id: 'regex', label: 'matches pattern' },
  { id: 'gt', label: 'is more than' },
  { id: 'gte', label: 'is at least' },
  { id: 'lt', label: 'is less than' },
  { id: 'lte', label: 'is at most' },
  { id: 'before', label: 'is before' },
  { id: 'after', label: 'is after' },
  { id: 'semver_gte', label: 'version at least' },
  { id: 'semver_lt', label: 'version below' },
  { id: 'is_set', label: 'is set', noValue: true },
  { id: 'is_not_set', label: 'is not set', noValue: true },
]
const SCOPES = [
  { id: 'person', label: 'Person' },
  { id: 'account', label: 'Account' },
  { id: 'device', label: 'Device' },
] as const
const REASON: Record<string, string> = {
  TARGETING_MATCH: 'A rule matched and served this variant.',
  SPLIT: 'A rule matched and the split placed them here.',
  DEFAULT: 'No rule matched, so they get the default.',
  DISABLED: 'The flag is off (or killed), so everyone gets the default.',
  PREREQUISITE_FAILED: 'A flag this one depends on did not serve what it needs.',
  TARGETING_KEY_MISSING: 'There is no device id to place them by (a visitor who has not consented), so they get the default.',
  FLAG_NOT_FOUND: 'This flag is not in the published rules.',
}
const pct = (n: number) => `${(n / 100).toLocaleString(undefined, { maximumFractionDigits: 2 })}%`
const ago = (iso?: string) => {
  if (!iso) return ''
  const s = (Date.now() - Date.parse(iso)) / 1000
  return s < 90 ? 'just now' : s < 5400 ? `${Math.round(s / 60)} min ago` : s < 129600 ? `${Math.round(s / 3600)} h ago` : `${Math.round(s / 86400)} days ago`
}
const status = (f: FlagRow) =>
  f.killed_at ? { word: 'Killed', dot: 'var(--danger)' } : f.archived_at ? { word: 'Archived', dot: 'var(--fg-4)' } : f.enabled ? { word: 'On', dot: 'var(--positive)' } : { word: 'Off', dot: 'var(--fg-4)' }
const Dot = ({ color }: { color: string }) => <span className="size-2 shrink-0 rounded-full" style={{ background: color }} aria-hidden />

/** a flag's rules in one line, for the list */
function summary(f: FlagRow) {
  if (!f.rules.length) return f.kind === 'config' ? 'Everyone gets the payload' : `Everyone gets ${f.default_variant}`
  const r = f.rules[0]
  const who = r.conditions.length ? `${r.conditions.length} ${r.conditions.length === 1 ? 'condition' : 'conditions'}` : 'Everyone'
  const what = r.variant ? (f.kind === 'boolean' ? (r.variant === 'true' ? 'on' : 'off') : r.variant) : 'split'
  return `${who}, ${pct(r.rollout)}, ${what}${f.rules.length > 1 ? `, +${f.rules.length - 1} more ${f.rules.length === 2 ? 'rule' : 'rules'}` : ''}`
}

export function FlagsPage({ project }: { project: Project }) {
  const { path } = useLocation()
  const id = path.split('/')[4]
  return id ? <FlagView project={project} id={decodeURIComponent(id)} /> : <FlagsHome project={project} />
}

/* ── the list ─────────────────────────────────────────── */

function FlagsHome({ project }: { project: Project }) {
  const still = useReducedMotion()
  const { search } = useLocation()
  const params = new URLSearchParams(search)
  const view = (params.get('view') as 'active' | 'stale' | 'archived') || 'active'
  const tab = params.get('tab') === 'groups' ? 'groups' : 'flags'
  const groups = useResource<{ groups: GroupRow[] }>(`/api/projects/${project.id}/flag-groups`)
  const [editing, setEditing] = useState<GroupRow | 'new' | null>(null)
  const live = useResource<{ flags: FlagRow[] }>(`/api/projects/${project.id}/flags`)
  const old = useResource<{ flags: FlagRow[] }>(view === 'archived' ? `/api/projects/${project.id}/flags?archived=1` : null)
  const range = useMemo(() => rangeFor('30d', project.timezone), [project.timezone])
  const ex = useQuery<Exposure[][]>(project.id, { kind: 'flag_exposures', range })
  const [adding, setAdding] = useState(false)
  const canEdit = project.role !== 'viewer'
  const seen = useMemo(() => {
    const m: Record<string, { people: number; variants: number; last: string }> = {}
    for (const r of ex.data?.[0] ?? []) {
      const x = (m[r.flag] ??= { people: 0, variants: 0, last: '' })
      x.people += Number(r.people)
      x.variants++
      if (r.last_seen > x.last) x.last = r.last_seen
    }
    return m
  }, [ex.data])
  // stale (FF-43): live for 30 days and either read by nobody, or serving one variant to everyone
  const isStale = (f: FlagRow) => Date.now() - Date.parse(f.created_at) > 30 * 86400e3 && (!seen[f.key] || (f.kind === 'multivariate' && seen[f.key].variants === 1))
  const all = live.data?.flags ?? []
  const rows = view === 'archived' ? (old.data?.flags ?? []) : view === 'stale' ? all.filter(isStale) : all
  const loading = view === 'archived' ? old.loading && !old.data : live.loading && !live.data

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-end justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Feature flags</h1>
          <p className="mt-0.5 text-md text-fg-3">Turn features on for some people, roll them out slowly, switch them off in seconds.</p>
        </div>
        {canEdit && (
          <Button leading={<Plus />} onClick={() => (tab === 'groups' ? setEditing('new') : setAdding(true))}>
            {tab === 'groups' ? 'Add group' : 'Add flag'}
          </Button>
        )}
      </header>
      <div className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-6`}>
        <IconToggle
          value={tab}
          onChange={(v) => setParams({ tab: v === 'flags' ? null : v, view: null })}
          items={[
            { id: 'flags', label: 'Flags', count: live.data ? all.length : undefined },
            { id: 'groups', label: 'Target groups', count: groups.data ? groups.data.groups.length : undefined },
          ]}
        />
        {tab === 'flags' && (
          <PillSelect
            label="Show"
            size="sm"
            align="end"
            value={view}
            onChange={(v) => setParams({ view: v === 'active' ? null : v })}
            options={[
              { id: 'active', label: 'Active' },
              { id: 'stale', label: `Stale${live.data && ex.data ? ` (${all.filter(isStale).length})` : ''}` },
              { id: 'archived', label: 'Archived' },
            ]}
          />
        )}
      </div>
      {tab === 'groups' && (
        <div className={`${COLUMN} pt-4`}>
          <GroupsList project={project} r={groups} canEdit={canEdit} onOpen={setEditing} />
        </div>
      )}
      {editing && (
        <GroupDialog
          project={project}
          group={editing === 'new' ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={() => (setEditing(null), groups.reload())}
        />
      )}
      <div className={`${COLUMN} pt-4 ${tab === 'groups' ? 'hidden' : ''}`}>
        {loading && <Loading label="Loading flags" />}
        {(live.error || old.error) && <EmptyState art="error500" title="Flags could not load" body={(live.error ?? old.error)!.message} />}
        {!loading && !rows.length && !live.error && (
          <EmptyState
            art="report"
            title={view === 'archived' ? 'Nothing archived' : view === 'stale' ? 'No stale flags' : 'No flags yet'}
            body={view === 'active' ? 'Add a flag, then read it in your code with clearlook.flag(). It starts off, so nobody sees it until you turn it on.' : view === 'stale' ? 'A flag shows here after 30 days with no one reading it, or with everyone on one variant.' : 'Archived flags leave the rules and this list.'}
          >
            {view === 'active' && canEdit && (
              <Button leading={<Plus />} onClick={() => setAdding(true)}>
                Add flag
              </Button>
            )}
          </EmptyState>
        )}
        {rows.length > 0 && (
          <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
            {rows.map((f, i) => {
              const s = status(f)
              const n = seen[f.key]
              return (
                <motion.li key={f.id} initial={still ? false : { opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3, ease: EASE, delay: Math.min(i, 8) * 0.03 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
                  <button
                    onClick={() => navigate(`/p/${project.id}/flags/${f.id}`)}
                    className="grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 px-4 py-3.5 text-left transition-colors duration-150 hover-fine:bg-hover md:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_120px_80px]"
                  >
                    <span className="flex min-w-0 items-center gap-3">
                      <Dot color={s.dot} />
                      <span className="min-w-0">
                        <span className="block truncate text-md text-fg-1">{f.name}</span>
                        <span className="block truncate font-mono text-sm text-fg-4">{f.key}</span>
                      </span>
                    </span>
                    <span className="hidden truncate text-sm text-fg-3 md:block">{f.killed_at ? `Killed: ${f.kill_reason}` : summary(f)}</span>
                    <span className="hidden text-right md:block">
                      <span className="tabular block text-md text-fg-1">{n ? n.people.toLocaleString() : '0'}</span>
                      <span className="block text-xs text-fg-4">saw it, 30 days</span>
                    </span>
                    <span className="text-right text-sm text-fg-3">{s.word}</span>
                  </button>
                </motion.li>
              )
            })}
          </ul>
        )}
      </div>
      {adding && <AddFlag project={project} onClose={() => setAdding(false)} />}
    </div>
  )
}

/* ── templates (FX-9) ─────────────────────────────────────
 *   twelve ready setups; each opens the Add flag form filled in and
 *   says what it will set up, never a hidden default. Every flag still
 *   starts off, and everything stays editable on the flag's page.
 * ───────────────────────────────────────────────────────── */

type TplField = { id: string; label: string; placeholder: string; help?: string; initial?: string }
type Tpl = {
  id: string
  icon: ReactNode
  title: string
  detail: string
  name: string
  key: string
  kind: FlagRow['kind']
  fields?: TplField[]
  make: (v: Record<string, string>) => Partial<Pick<FlagRow, 'rules' | 'variants' | 'default_variant'>>
  says: (v: Record<string, string>) => string[]
}

const rule = (conditions: Condition[], variant?: string, rollout = 10000): Rule => ({ id: `r_${Math.random().toString(36).slice(2, 8)}`, conditions, rollout, variant })
const list = (t: string) => t.split(',').map((x) => x.trim()).filter(Boolean)

const TEMPLATES = (domain: string): Tpl[] => [
  {
    id: 'kill', icon: <Power />, title: 'Kill switch', detail: 'Wrap a risky feature so you can pull it in seconds.', name: 'Kill switch', key: 'kill-switch', kind: 'boolean',
    make: () => ({ rules: [rule([], 'true')] }),
    says: () => ['Everyone gets the feature while the flag is on.', 'Turn the flag off and everyone loses it within seconds, no deploy.'],
  },
  {
    id: 'gradual', icon: <TrendingUp />, title: 'Gradual rollout', detail: '5%, then 25, 50 and 100%, watching as you go.', name: 'Gradual rollout', key: 'gradual-rollout', kind: 'boolean',
    make: () => ({ rules: [rule([], 'true', 500)] }),
    says: () => ['Starts with 5% of visitors.', 'Raise it to 25, 50 and 100% on the flag’s page; people already in stay in.'],
  },
  {
    id: 'team', icon: <Users />, title: 'Team only', detail: 'People signed in with an email at your domain.', name: 'Team only', key: 'team-only', kind: 'boolean',
    fields: [{ id: 'domain', label: 'Your email domain', placeholder: 'shop.example', initial: domain }],
    make: (v) => ({ rules: [rule([{ scope: 'person', property: 'email', op: 'ends_with', value: `@${v.domain.replace(/^@/, '')}`, ignoreCase: true }], 'true')] }),
    says: (v) => [`People whose email ends with @${(v.domain || 'your domain').replace(/^@/, '')}.`, 'Their email comes from clearlook.identify(id, { email }).'],
  },
  {
    id: 'beta', icon: <Sparkles />, title: 'Beta group', detail: 'People you’ve marked as beta testers.', name: 'Beta', key: 'beta', kind: 'boolean',
    make: () => ({ rules: [rule([{ scope: 'person', property: 'beta', op: 'equals', value: 'true' }], 'true')] }),
    says: () => ['People whose beta property is true.', 'Mark them with clearlook.identify(id, { beta: true }), or swap this rule for a target group.'],
  },
  {
    id: 'new', icon: <UserPlus />, title: 'New visitors only', detail: 'First-time visitors, in their first 30 minutes.', name: 'New visitors', key: 'new-visitors', kind: 'boolean',
    make: () => ({ rules: [rule([{ scope: 'device', property: 'new_visitor', op: 'equals', value: 'true' }], 'true')] }),
    says: () => ['Visitors in their first 30 minutes on this device.', 'Needs identified mode: consent-free visits aren’t remembered, so nobody counts as new there.'],
  },
  {
    id: 'country', icon: <Globe />, title: 'One country first', detail: 'Launch in one market before the rest.', name: 'Country launch', key: 'country-launch', kind: 'boolean',
    fields: [{ id: 'countries', label: 'Countries', placeholder: 'NG', help: 'Two-letter codes, separated by commas.', initial: 'NG' }],
    make: (v) => ({ rules: [rule([{ scope: 'device', property: 'country', op: 'in', value: list(v.countries.toUpperCase()) }], 'true')] }),
    says: (v) => [`Visitors in ${list(v.countries.toUpperCase()).join(', ') || 'the countries you name'}, from their address.`],
  },
  {
    id: 'mobile', icon: <Smartphone />, title: 'Mobile only', detail: 'Phones and small screens.', name: 'Mobile only', key: 'mobile-only', kind: 'boolean',
    make: () => ({ rules: [rule([{ scope: 'device', property: 'screen_width', op: 'lt', value: 768 }], 'true')] }),
    says: () => ['Screens narrower than 768 pixels.'],
  },
  {
    id: 'paying', icon: <CreditCard />, title: 'Paying customers only', detail: 'Anyone on a paid plan.', name: 'Paying customers', key: 'paying-customers', kind: 'boolean',
    fields: [{ id: 'free', label: 'Plans that don’t pay', placeholder: 'free, trial', initial: 'free, trial' }],
    make: (v) => ({ rules: [rule([{ scope: 'person', property: 'plan', op: 'is_set' }, { scope: 'person', property: 'plan', op: 'not_in', value: list(v.free), ignoreCase: true }], 'true')] }),
    says: (v) => [`People with a plan that isn’t ${list(v.free).join(' or ') || 'free'}.`, 'Their plan comes from clearlook.identify(id, { plan }).'],
  },
  {
    id: 'ab', icon: <Split />, title: 'A/B test, two variants', detail: 'Control and test, half each.', name: 'A/B test', key: 'ab-test', kind: 'multivariate',
    make: () => ({ variants: [{ key: 'control', weight: 5000 }, { key: 'test', weight: 5000 }], default_variant: 'control', rules: [rule([])] }),
    says: () => ['Everyone is split: half control, half test, and each person keeps theirs.', 'Your code asks clearlook.flag() for control or test.'],
  },
  {
    id: 'pricing', icon: <Tag />, title: 'Pricing page test', detail: 'Two versions of the pricing page.', name: 'Pricing page test', key: 'pricing-test', kind: 'multivariate',
    fields: [{ id: 'path', label: 'Pricing page path', placeholder: '/pricing', initial: '/pricing' }],
    make: (v) => ({ variants: [{ key: 'control', weight: 5000 }, { key: 'test', weight: 5000 }], default_variant: 'control', rules: [rule([{ scope: 'device', property: 'pathname', op: 'starts_with', value: v.path || '/pricing' }])] }),
    says: (v) => [`Visitors on ${v.path || '/pricing'} are split half control, half test.`, 'Everyone else gets control.'],
  },
  {
    id: 'config', icon: <SlidersHorizontal />, title: 'Remote config', detail: 'Settings your code reads, changed without a deploy.', name: 'Remote config', key: 'remote-config', kind: 'config',
    make: () => ({ variants: [{ key: 'on', weight: 0, payload: { theme: 'light' } }] }),
    says: () => ['Sends a JSON payload your code reads with clearlook.flagPayload().', 'Write the settings on the next page.'],
  },
  {
    id: 'banner', icon: <Megaphone />, title: 'Maintenance banner', detail: 'Show a message to everyone, then take it down.', name: 'Maintenance banner', key: 'maintenance-banner', kind: 'boolean',
    fields: [{ id: 'message', label: 'Message', placeholder: 'We’re updating tonight from 22:00 to 23:00.', initial: 'We’re updating tonight from 22:00 to 23:00.' }],
    make: (v) => ({ variants: [{ key: 'true', weight: 0, payload: { message: v.message } }, { key: 'false', weight: 0 }], rules: [rule([], 'true')] }),
    says: () => ['Turn the flag on to show the banner to everyone, off to take it down.', 'Your code reads the message with clearlook.flagPayload().'],
  },
]

function AddFlag({ project, onClose }: { project: Project; onClose: () => void }) {
  const me = useResource<Me>('/api/auth/me')
  const domain = me.data?.user.email.split('@')[1] ?? ''
  const templates = useMemo(() => TEMPLATES(domain), [domain])
  const [tpl, setTpl] = useState<Tpl | 'blank' | null>(null)
  const [key, setKey] = useState('')
  const [name, setName] = useState('')
  const [kind, setKind] = useState<FlagRow['kind']>('boolean')
  const [vals, setVals] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 64)
  const pick = (t: Tpl | 'blank') => {
    setTpl(t)
    setErr(null)
    if (t === 'blank') return setName(''), setKey(''), setKind('boolean'), setVals({})
    setName(t.name)
    setKey('')
    setKind(t.kind)
    setVals(Object.fromEntries((t.fields ?? []).map((f) => [f.id, f.initial ?? ''])))
  }
  const t = tpl && tpl !== 'blank' ? tpl : null
  const missing = (t?.fields ?? []).some((f) => !vals[f.id]?.trim())
  const finalKey = key || slug(name) || t?.key || ''
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      const f = await api<FlagRow>(`/api/projects/${project.id}/flags`, { key: finalKey, name: name || finalKey, kind, ...(t ? t.make(vals) : {}) })
      navigate(`/p/${project.id}/flags/${f.id}`)
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      width={tpl ? 520 : 680}
      title={t ? t.title : 'Add a flag'}
      help={tpl ? 'It starts off. Turn it on when you’re ready.' : 'Start from a template or from blank.'}
      onClose={onClose}
      footer={
        tpl ? (
          <>
            <Button variant="ghost" className="mr-auto" leading={<ArrowLeft />} onClick={() => setTpl(null)}>
              Templates
            </Button>
            <Button onClick={onClose}>Cancel</Button>
            <Button variant="primary" disabled={busy || !finalKey || missing} onClick={save}>
              {busy ? 'Adding' : 'Add flag'}
            </Button>
          </>
        ) : (
          <Button onClick={onClose}>Cancel</Button>
        )
      }
    >
      {!tpl ? (
        <div className="grid gap-2 sm:grid-cols-2">
          <ChoiceCard icon={<FilePlus />} title="Start blank" detail="On or off, variants, or config, with no rules yet." onClick={() => pick('blank')} />
          {templates.map((x) => (
            <ChoiceCard key={x.id} icon={x.icon} title={x.title} detail={x.detail} onClick={() => pick(x)} />
          ))}
        </div>
      ) : (
        <form className="flex flex-col gap-4" onSubmit={(e) => (e.preventDefault(), !missing && finalKey && save())}>
          <Field label="Name">
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="New checkout" autoFocus />
          </Field>
          <Field label="Key" description={<>What your code asks for: <code className="font-mono">clearlook.flag('{finalKey || 'new-checkout'}')</code></>}>
            <Input value={key} onChange={(e) => setKey(slug(e.target.value))} placeholder={slug(name) || t?.key || 'new-checkout'} spellCheck={false} className="font-mono" />
          </Field>
          {t?.fields?.map((f) => (
            <Field key={f.id} label={f.label} description={f.help}>
              <Input value={vals[f.id] ?? ''} onChange={(e) => setVals({ ...vals, [f.id]: e.target.value })} placeholder={f.placeholder} spellCheck={false} />
            </Field>
          ))}
          {t ? (
            <div className="rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
              <div className="text-sm font-medium text-fg-3">What it sets up</div>
              <ul className="mt-1.5 flex flex-col gap-1">
                {t.says(vals).map((line) => (
                  <li key={line} className="flex gap-2 text-md text-pretty text-fg-1">
                    <Check className="mt-[3px] size-3.5 shrink-0 text-fg-4" aria-hidden />
                    {line}
                  </li>
                ))}
              </ul>
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              <span className="text-md font-medium text-fg-1">Kind</span>
              <ChoiceCard picked={kind === 'boolean'} onClick={() => setKind('boolean')} title="On or off" detail="Show a feature to some people. Returns true or false." />
              <ChoiceCard picked={kind === 'multivariate'} onClick={() => setKind('multivariate')} title="Variants" detail="Split people across control, test and more. For A/B tests." />
              <ChoiceCard picked={kind === 'config'} onClick={() => setKind('config')} title="Config" detail="Send settings (JSON) your code reads, changeable without a deploy." />
            </div>
          )}
          <FormError error={err} />
          <button type="submit" hidden />
        </form>
      )}
    </Dialog>
  )
}

/* ── one flag ─────────────────────────────────────────────
 *   header   name, status, kind (the switch, Test and the menu sit in the bar above)
 *   left     Variants, then Targeting: one Block each, the house Settings panel, so
 *            every part of the editor shares one surface; "Everyone else" is the
 *            last row of Targeting, not a box of its own
 *   right    the facts: who saw it, the line for your code, details, activity
 * ───────────────────────────────────────────────────────── */

const variantColor = (i: number) => PALETTE[i % PALETTE.length]
const label = (f: Pick<FlagRow, 'kind'>, v: string) => (f.kind === 'boolean' ? (v === 'true' ? 'On' : 'Off') : v)

function FlagView({ project, id }: { project: Project; id: string }) {
  const r = useResource<FlagRow>(`/api/projects/${project.id}/flags/${id}`)
  const [draft, setDraft] = useState<FlagRow | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [killing, setKilling] = useState(false)
  const [testing, setTesting] = useState(false)
  const [historyKey, setHistoryKey] = useState(0)
  const canEdit = project.role !== 'viewer'
  useEffect(() => {
    if (r.data) setDraft(structuredClone(r.data))
  }, [r.data])
  const range = useMemo(() => rangeFor('30d', project.timezone), [project.timezone])
  const ex = useQuery<Exposure[][]>(project.id, { kind: 'flag_exposures', range })
  const groups = useResource<{ groups: GroupRow[] }>(`/api/projects/${project.id}/flag-groups`)
  if (r.loading && !r.data) return <Loading size="screen" label="Loading the flag" />
  if (r.error || !r.data || !draft)
    return (
      <div className={`${COLUMN} pt-16`}>
        <EmptyState art={r.error?.code === 'not_found' ? 'notfound' : 'error500'} title="This flag could not load" body={r.error?.message}>
          <Button onClick={() => navigate(`/p/${project.id}/flags`)}>All flags</Button>
        </EmptyState>
      </div>
    )
  const f = r.data
  const s = status(f)
  const editable = canEdit && !f.archived_at
  const dirty = JSON.stringify(draft) !== JSON.stringify(f)
  const reload = () => (r.reload(), setHistoryKey((k) => k + 1))

  const run = async (path: string, body: unknown = {}) => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/flags/${f.id}/${path}`, body)
      reload()
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  const save = async (next: FlagRow = draft) => {
    setBusy(true)
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/flags/${f.id}`, { ...next, version: f.version })
      reload()
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  const set = (patch: Partial<FlagRow>) => setDraft({ ...draft, ...patch })
  const options = draft.variants.map((v) => ({ id: v.key, label: label(draft, v.key) }))

  return (
    <div className="pb-28">
      <Crumbs project={project} trail={[{ label: 'Feature flags', to: `/p/${project.id}/flags` }]} here={f.name} avatar={<Dot color={s.dot} />}>
        <span className="flex items-center gap-2">
          <Button size="sm" leading={<FlaskConical />} onClick={() => setTesting(true)}>
            Test
          </Button>
          {editable && !f.killed_at && (
            <label className="flex h-8 items-center gap-2 rounded-[8px] px-2 text-md text-fg-2">
              <Switch size="sm" checked={f.enabled} disabled={busy} onChange={(e) => save({ ...f, enabled: e.target.checked })} aria-label={f.enabled ? 'Turn the flag off' : 'Turn the flag on'} />
              <span className="w-6">{f.enabled ? 'On' : 'Off'}</span>
            </label>
          )}
          {editable && (
            <ActionMenu
              label="More for this flag"
              actions={[
                f.killed_at
                  ? { id: 'revive', label: 'Undo the kill', icon: <Undo2 />, run: () => run('revive') }
                  : { id: 'kill', label: 'Kill switch', icon: <Skull />, danger: true, run: () => setKilling(true) },
                { id: 'archive', label: 'Archive', icon: <Archive />, run: () => run('archive') },
              ]}
            />
          )}
          {canEdit && f.archived_at && (
            <Button size="sm" leading={<RotateCcw />} onClick={() => run('restore')}>
              Restore
            </Button>
          )}
        </span>
      </Crumbs>

      <div className={`${COLUMN} pt-8`}>
        <header>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-balance text-fg-1">{f.name}</h1>
          <div className="mt-1.5 flex flex-wrap items-center gap-2 text-md text-fg-3">
            <Pill tone={f.killed_at ? 'bad' : f.enabled && !f.archived_at ? 'ok' : 'busy'}>
              <Dot color={s.dot} />
              {s.word}
            </Pill>
            <span>{KIND[f.kind]}</span>
            {f.name !== f.key && (
              <>
                <span className="text-fg-4" aria-hidden>·</span>
                <code className="font-mono text-sm text-fg-3">{f.key}</code>
              </>
            )}
          </div>
          {f.killed_at && (
            <p className="mt-3 max-w-[640px] text-md text-pretty text-fg-2">
              Killed {ago(f.killed_at)}: {f.kill_reason}. Everyone gets {label(f, f.default_variant)} until you undo it.
            </p>
          )}
        </header>

        <div className="grid items-start gap-x-8 lg:grid-cols-[minmax(0,1fr)_300px]">
          <div className="min-w-0">
            {f.kind !== 'boolean' && <Variants draft={draft} set={set} canEdit={editable} />}
            <Targeting draft={draft} set={set} options={options} canEdit={editable} groups={groups.data?.groups ?? []} />
            <AnimatePresence initial={false}>
            {editable && (dirty || err) && (
              <motion.div
                key="save"
                initial={{ opacity: 0, y: 8 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: 4, transition: { duration: 0.12 } }}
                transition={{ duration: 0.2, ease: EASE }}
                className="sticky bottom-4 z-10 mt-4 flex items-center justify-end gap-2 rounded-[12px] bg-raised px-3 py-2.5 shadow-[0_0_0_1px_var(--neutral-6),0_8px_24px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]">
                <span className="mr-auto min-w-0 pl-1 text-md text-fg-2">{err ? <FormError error={err} /> : 'Unpublished changes'}</span>
                {dirty && (
                  <Button onClick={() => (setDraft(structuredClone(f)), setErr(null))} disabled={busy}>
                    Discard
                  </Button>
                )}
                <Button variant="primary" onClick={() => save()} disabled={busy || !dirty}>
                  {busy ? 'Publishing' : 'Publish'}
                </Button>
              </motion.div>
            )}
            </AnimatePresence>
          </div>

          <aside className="min-w-0 lg:sticky lg:top-[64px]">
            <Seen f={f} rows={(ex.data?.[0] ?? []).filter((x) => x.flag === f.key)} loading={ex.loading && !ex.data} />
            <Code f={f} />
            <Block title="Details">
              <dl className="grid grid-cols-2 gap-x-4 gap-y-3">
                <Fact label="Placed by" value={f.bucket_by === 'account' ? 'Account' : 'Device'} />
                <Fact label="Version" value={String(f.version)} />
                <Fact label="Created" value={ago(f.created_at)} />
                <Fact label="Updated" value={ago(f.updated_at)} />
              </dl>
            </Block>
            <Activity key={historyKey} project={project} id={f.id} canEdit={editable} onRevert={reload} />
          </aside>
        </div>
      </div>
      {killing && <Kill onClose={() => setKilling(false)} onKill={(reason) => (setKilling(false), run('kill', { reason }))} name={f.name} fallback={label(f, f.default_variant)} />}
      {testing && <TestFlag project={project} f={f} groups={groups.data?.groups ?? []} onClose={() => setTesting(false)} />}
    </div>
  )
}

/* ── variants ─────────────────────────────────────────── */

function Variants({ draft, set, canEdit }: { draft: FlagRow; set: (p: Partial<FlagRow>) => void; canEdit: boolean }) {
  const vs = draft.variants
  const sum = vs.reduce((a, v) => a + v.weight, 0)
  const split = draft.kind === 'multivariate'
  const change = (i: number, p: Partial<Variant>) => set({ variants: vs.map((v, j) => (j === i ? { ...v, ...p } : v)) })
  return (
    <Block
      title="Variants"
      help={
        split ? (
          sum === 10000 ? (
            'What the flag can return, and how a split shares people out.'
          ) : (
            <span className="text-danger-text">The shares add up to {pct(sum)}. They need to make 100%.</span>
          )
        ) : (
          'The settings your code reads. Change them here without a deploy.'
        )
      }
      action={
        canEdit && split && vs.length < 20 ? (
          <Button size="sm" leading={<Plus />} onClick={() => set({ variants: [...vs, { key: `variant-${vs.length + 1}`, weight: 0 }] })}>
            Add variant
          </Button>
        ) : undefined
      }
    >
      {vs.map((v, i) => (
        <VariantRow key={i} v={v} i={i} split={split} config={draft.kind === 'config'} canEdit={canEdit} removable={canEdit && vs.length > (split ? 2 : 1)} onChange={(p) => change(i, p)} onRemove={() => set({ variants: vs.filter((_, j) => j !== i) })} />
      ))}
      {split && (
        <div className="!py-3" aria-hidden>
          <div className="flex h-1.5 gap-0.5 overflow-hidden rounded-full">
            {vs.map((v, i) => (
              <span key={i} className="h-full transition-[flex-grow] duration-300" style={{ flexGrow: v.weight, background: variantColor(i) }} />
            ))}
          </div>
        </div>
      )}
    </Block>
  )
}

function VariantRow({ v, i, split, config, canEdit, removable, onChange, onRemove }: { v: Variant; i: number; split: boolean; config: boolean; canEdit: boolean; removable: boolean; onChange: (p: Partial<Variant>) => void; onRemove: () => void }) {
  const [open, setOpen] = useState(config || v.payload !== undefined)
  const [text, setText] = useState(v.payload === undefined ? '' : JSON.stringify(v.payload, null, 2))
  const [bad, setBad] = useState(false)
  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center gap-3">
        <span className="size-2.5 shrink-0 rounded-full" style={{ background: variantColor(i) }} aria-hidden />
        <Input value={v.key} disabled={!canEdit} onChange={(e) => onChange({ key: e.target.value.toLowerCase().replace(/[^a-z0-9_-]/g, '') })} aria-label="Variant key" className="min-w-0 flex-1 font-mono" spellCheck={false} />
        {split && <Percent value={v.weight} disabled={!canEdit} label={`Share for ${v.key}`} onChange={(w) => onChange({ weight: w })} />}
        {!config && (
          <IconButton label={open ? 'Hide the payload' : 'Add a payload'} pressed={open} onClick={() => setOpen(!open)}>
            <Braces />
          </IconButton>
        )}
        {removable && (
          <IconButton label={`Remove ${v.key}`} onClick={onRemove}>
            <Trash2 />
          </IconButton>
        )}
      </div>
      {open && (
        <div className="pl-[22px]">
          <textarea
            value={text}
            disabled={!canEdit}
            rows={config ? 5 : 3}
            spellCheck={false}
            placeholder={config ? '{ "banner": "Free shipping this week" }' : 'JSON your code gets with flagPayload()'}
            aria-label={`Payload for ${v.key}`}
            onChange={(e) => {
              const t = e.target.value
              setText(t)
              if (!t.trim()) return setBad(false), onChange({ payload: undefined })
              try {
                onChange({ payload: JSON.parse(t) })
                setBad(false)
              } catch {
                setBad(true)
              }
            }}
            className={`block w-full resize-y rounded-[8px] bg-[var(--neutral-2)] px-3 py-2 font-mono text-sm text-fg-1 outline-none ${bad ? 'shadow-[inset_0_0_0_1px_var(--danger)]' : 'shadow-[inset_0_0_0_1px_var(--neutral-5)] focus:shadow-[inset_0_0_0_1px_var(--accent)]'}`}
          />
          {bad && <p className="mt-1 text-sm text-danger-text">Not JSON yet, so it isn't saved.</p>}
        </div>
      )}
    </div>
  )
}

/* ── targeting ────────────────────────────────────────── */

function Targeting({ draft, set, options, canEdit, groups }: { draft: FlagRow; set: (p: Partial<FlagRow>) => void; options: { id: string; label: string }[]; canEdit: boolean; groups: GroupRow[] }) {
  const rules = draft.rules
  const put = (i: number, r: Rule) => set({ rules: rules.map((x, j) => (j === i ? r : x)) })
  const move = (i: number, d: number) => {
    const next = [...rules]
    const [x] = next.splice(i, 1)
    next.splice(i + d, 0, x)
    set({ rules: next })
  }
  const serve = draft.kind === 'multivariate' ? [{ id: '', label: 'the split' }, ...options] : options
  const add = () => set({ rules: [...rules, { id: `r_${Math.random().toString(36).slice(2, 10)}`, conditions: [], rollout: 10000, variant: draft.kind === 'boolean' ? 'true' : draft.kind === 'config' ? draft.variants[0]?.key : undefined }] })
  return (
    <Block
      title="Targeting"
      help="Rules are checked top to bottom. The first one that matches and lets the person in decides what they get."
      action={
        canEdit ? (
          <Button size="sm" leading={<Plus />} onClick={add}>
            Add rule
          </Button>
        ) : undefined
      }
    >
      {rules.map((r, i) => (
        <div key={r.id} className="flex flex-col gap-3">
          <div className="flex h-8 items-center gap-2">
            <span className="text-sm font-medium text-fg-3">Rule {i + 1}</span>
            <span className="flex-1" />
            {canEdit && (
              <>
                <IconButton label="Move up" disabled={i === 0} onClick={() => move(i, -1)}>
                  <ArrowUp />
                </IconButton>
                <IconButton label="Move down" disabled={i === rules.length - 1} onClick={() => move(i, 1)}>
                  <ArrowDown />
                </IconButton>
                <IconButton label="Remove the rule" onClick={() => set({ rules: rules.filter((_, j) => j !== i) })}>
                  <Trash2 />
                </IconButton>
              </>
            )}
          </div>
          <div className="flex flex-col gap-2">
            {r.conditions.map((c, k) => (
              <ConditionRow key={k} c={c} first={k === 0} canEdit={canEdit} groups={groups} onChange={(nc) => put(i, { ...r, conditions: r.conditions.map((x, j) => (j === k ? nc : x)) })} onRemove={() => put(i, { ...r, conditions: r.conditions.filter((_, j) => j !== k) })} />
            ))}
            <div className="flex items-center gap-2">
              <span className="w-10 shrink-0 text-sm text-fg-4">{r.conditions.length ? '' : 'Who'}</span>
              {!r.conditions.length && <span className="text-md text-fg-1">Everyone</span>}
              {canEdit && (
                <Button size="sm" variant="ghost" leading={<Plus />} onClick={() => put(i, { ...r, conditions: [...r.conditions, { scope: 'person', property: 'email', op: 'ends_with', value: '' }] })}>
                  {r.conditions.length ? 'And' : 'Only some people'}
                </Button>
              )}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-2 rounded-[10px] bg-[var(--neutral-2)] px-3 py-2 text-md text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
            <span className="w-10 shrink-0 text-sm text-fg-4">Then</span>
            <span>serve</span>
            <PillSelect label="Serve" size="sm" value={r.variant ?? ''} options={serve} onChange={(v) => canEdit && put(i, { ...r, variant: v || undefined })} />
            <span>to</span>
            <Percent value={r.rollout} disabled={!canEdit} label="Rollout" onChange={(v) => put(i, { ...r, rollout: v })} />
            <span>of them</span>
          </div>
        </div>
      ))}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0">
          <div className="text-md font-medium text-fg-1">{rules.length ? 'Everyone else' : 'Everyone'}</div>
          <div className="text-sm text-fg-3">{rules.length ? 'Anyone no rule lets in.' : 'Add a rule to give some people something different.'}</div>
        </div>
        <PillSelect label="Default variant" size="sm" align="end" value={draft.default_variant} options={options} onChange={(v) => canEdit && set({ default_variant: v })} />
      </div>
    </Block>
  )
}

/** a share in hundredths of a percent, typed as a percent; its own text so "12." can be typed */
function Percent({ value, disabled, label, onChange }: { value: number; disabled?: boolean; label: string; onChange: (v: number) => void }) {
  const [text, setText] = useState(String(value / 100))
  useEffect(() => {
    if (Math.round((Number(text) || 0) * 100) !== value) setText(String(value / 100))
  }, [value])
  return (
    <span className="relative inline-flex">
      <Input
        value={text}
        disabled={disabled}
        inputMode="decimal"
        aria-label={label}
        className="w-[76px] pr-6 text-right tabular-nums"
        onChange={(e) => {
          const t = e.target.value.replace(/[^0-9.]/g, '')
          setText(t)
          onChange(Math.round(Math.max(0, Math.min(100, Number(t) || 0)) * 100))
        }}
      />
      <span className="pointer-events-none absolute top-1/2 right-2.5 -translate-y-1/2 text-md text-fg-4">%</span>
    </span>
  )
}

function ConditionRow({ c, first, canEdit, groups, onChange, onRemove }: { c: Condition; first: boolean; canEdit: boolean; groups: GroupRow[]; onChange: (c: Condition) => void; onRemove: () => void }) {
  const scopes = [...SCOPES.map((s) => ({ ...s })), ...(groups.length || c.scope === 'group' ? [{ id: 'group', label: 'Target group' }] : [])]
  const pickScope = (v: string) => {
    if (v === c.scope) return
    if (v === 'group') return onChange({ scope: 'group', property: groups[0]?.id ?? '', op: 'in_group' })
    onChange(c.scope === 'group' ? { scope: v as Condition['scope'], property: 'email', op: 'ends_with', value: '' } : { ...c, scope: v as Condition['scope'] })
  }
  if (c.scope === 'group')
    return (
      <div className="flex flex-wrap items-center gap-2">
        <span className="w-10 shrink-0 text-sm text-fg-4">{first ? 'If' : 'and'}</span>
        <PillSelect label="Whose property" size="sm" value="group" options={scopes} onChange={(v) => canEdit && pickScope(v)} />
        <PillSelect label="In or not" size="sm" value={c.op} options={[{ id: 'in_group', label: 'is in' }, { id: 'not_in_group', label: 'is not in' }]} onChange={(v) => canEdit && onChange({ ...c, op: v })} />
        <PillSelect
          label="Target group"
          size="sm"
          value={c.property}
          placeholder="Pick a group"
          options={groups.length ? groups.map((g) => ({ id: g.id, label: g.name })) : [{ id: c.property, label: 'A deleted group' }]}
          onChange={(v) => canEdit && onChange({ ...c, property: v })}
        />
        <span className="flex-1" />
        {canEdit && (
          <IconButton label="Remove the condition" onClick={onRemove}>
            <X />
          </IconButton>
        )}
      </div>
    )
  const op = OPS.find((o) => o.id === c.op) ?? OPS[0]
  const value = Array.isArray(c.value) ? c.value.join(', ') : c.value == null ? '' : String(c.value)
  const parse = (t: string): unknown => {
    if (op.list) return t.split(',').map((x) => x.trim()).filter(Boolean)
    if (['gt', 'gte', 'lt', 'lte'].includes(op.id) && /^-?\d+(\.\d+)?$/.test(t.trim())) return Number(t)
    return t
  }
  return (
    <div className="flex flex-wrap items-center gap-2">
      <span className="w-10 shrink-0 text-sm text-fg-4">{first ? 'If' : 'and'}</span>
      <PillSelect label="Whose property" size="sm" value={c.scope} options={scopes} onChange={(v) => canEdit && pickScope(v)} />
      <Input value={c.property} disabled={!canEdit} onChange={(e) => onChange({ ...c, property: e.target.value })} aria-label="Property" placeholder="email" className="w-28 font-mono" spellCheck={false} />
      <PillSelect label="Operator" size="sm" value={c.op} options={OPS.map((o) => ({ id: o.id, label: o.label }))} onChange={(v) => canEdit && onChange({ ...c, op: v, value: OPS.find((o) => o.id === v)?.noValue ? undefined : c.value })} />
      {!op.noValue && <Input value={value} disabled={!canEdit} onChange={(e) => onChange({ ...c, value: parse(e.target.value) })} aria-label="Value" placeholder={op.list ? 'NG, GH, KE' : '@shop.example'} className="min-w-[120px] flex-1" spellCheck={false} />}
      {canEdit && (
        <IconButton label="Remove the condition" onClick={onRemove}>
          <X />
        </IconButton>
      )}
    </div>
  )
}

function IconButton({ label, onClick, disabled, pressed, children }: { label: string; onClick: () => void; disabled?: boolean; pressed?: boolean; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
      className={`press hit flex size-8 shrink-0 items-center justify-center rounded-[8px] transition-colors duration-150 disabled:opacity-35 [&_svg]:size-4 ${pressed ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-4 hover-fine:enabled:bg-hover hover-fine:enabled:text-fg-1'}`}
    >
      {children}
    </button>
  )
}

/* ── the rail ─────────────────────────────────────────── */

function Seen({ f, rows, loading }: { f: FlagRow; rows: Exposure[]; loading: boolean }) {
  const total = rows.reduce((a, x) => a + Number(x.people), 0)
  const max = Math.max(1, ...rows.map((x) => Number(x.people)))
  const order = (v: string) => {
    const i = f.variants.findIndex((x) => x.key === v)
    return i < 0 ? 99 : i
  }
  return (
    <Block title="Who saw it" help={loading ? 'Last 30 days' : `${total.toLocaleString()} ${total === 1 ? 'person' : 'people'} in the last 30 days`}>
      {rows.length ? (
        <div>
        <ul className="flex flex-col gap-3">
          {[...rows]
            .sort((a, b) => order(a.variant) - order(b.variant))
            .map((x) => (
              <li key={x.variant}>
                <div className="flex items-baseline justify-between gap-3 text-md">
                  <span className="truncate text-fg-1">{label(f, x.variant)}</span>
                  <span className="tabular shrink-0 text-fg-2">{Number(x.people).toLocaleString()}</span>
                </div>
                <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-[var(--neutral-3)]">
                  <div className="h-full rounded-full" style={{ width: `${(Number(x.people) / max) * 100}%`, background: variantColor(order(x.variant) === 99 ? 0 : order(x.variant)) }} />
                </div>
              </li>
            ))}
        </ul>
        </div>
      ) : (
        <p className="text-md text-pretty text-fg-3">{loading ? 'Loading' : 'Nobody yet. Each person who reads the flag counts once per variant.'}</p>
      )}
    </Block>
  )
}

function Code({ f }: { f: FlagRow }) {
  const [done, setDone] = useState(false)
  const code = f.kind === 'config' ? `clearlook.flagPayload('${f.key}')` : `clearlook.flag('${f.key}')`
  return (
    <Block title="In your code" help={f.kind === 'boolean' ? 'Returns true or false. Checked in the browser, so it makes no request.' : f.kind === 'config' ? 'Returns the variant’s JSON. Checked in the browser.' : `Returns ${f.variants.map((v) => v.key).join(' or ')}. Checked in the browser.`}>
      <div className="relative !p-0">
        <pre className="px-5 py-4 pr-12 font-mono text-[12.5px] leading-5 whitespace-pre-wrap [overflow-wrap:anywhere] text-fg-1">{code}</pre>
        <button
          type="button"
          aria-label="Copy the code"
          onClick={() => (navigator.clipboard?.writeText(code).catch(() => {}), setDone(true), setTimeout(() => setDone(false), 1500))}
          className="press hit absolute top-2.5 right-2.5 flex size-8 items-center justify-center rounded-[7px] text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1"
        >
          <AnimatePresence initial={false} mode="popLayout">
            <motion.span
              key={done ? 'done' : 'copy'}
              initial={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }}
              animate={{ scale: 1, opacity: 1, filter: 'blur(0px)' }}
              exit={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }}
              transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
              className="flex"
            >
              {done ? <Check className="size-4 text-positive-text" /> : <Copy className="size-4" />}
            </motion.span>
          </AnimatePresence>
        </button>
      </div>
    </Block>
  )
}

function Activity({ project, id, canEdit, onRevert }: { project: Project; id: string; canEdit: boolean; onRevert: () => void }) {
  const r = useResource<{ changes: { id: number; at: string; who?: string; source: string; summary: string; comment?: string; before?: unknown }[] }>(`/api/projects/${project.id}/flags/${id}/history`)
  const [all, setAll] = useState(false)
  const list = r.data?.changes ?? []
  const shown = all ? list : list.slice(0, 5)
  return (
    <Block
      title="Activity"
      action={
        list.length > 5 ? (
          <Button size="sm" variant="ghost" onClick={() => setAll(!all)}>
            {all ? 'Fewer' : `All ${list.length}`}
          </Button>
        ) : undefined
      }
    >
      {!r.data ? (
        <Loading size="inline" label="Loading activity" />
      ) : (
        <div>
        <ul className="flex flex-col gap-3.5">
          {shown.map((c, i) => (
            <li key={c.id} className="group flex items-start gap-2.5">
              <span className={`mt-[7px] size-1.5 shrink-0 rounded-full ${i === 0 ? 'bg-fg-2' : 'bg-[var(--neutral-7)]'}`} aria-hidden />
              <span className="min-w-0 flex-1">
                <span className="block text-md text-pretty text-fg-1">{c.summary}</span>
                {c.comment && <span className="block text-sm text-pretty text-fg-3">{c.comment}</span>}
                <span className="block text-sm text-fg-4">
                  {[c.who, c.source !== 'app' ? c.source.toUpperCase() : '', ago(c.at)].filter(Boolean).join(', ')}
                </span>
              </span>
              {canEdit && c.before != null && (
                <IconButton label="Undo this change" onClick={() => api(`/api/projects/${project.id}/flags/${id}/revert/${c.id}`, {}).then(() => (r.reload(), onRevert()))}>
                  <Undo2 />
                </IconButton>
              )}
            </li>
          ))}
        </ul>
        </div>
      )}
    </Block>
  )
}

/* ── dialogs ──────────────────────────────────────────── */

function Kill({ name, fallback, onClose, onKill }: { name: string; fallback: string; onClose: () => void; onKill: (reason: string) => void }) {
  const [reason, setReason] = useState('')
  return (
    <Dialog
      open
      width={480}
      tone="danger"
      title={`Kill ${name}`}
      help={`Everyone gets ${fallback} within seconds, whatever the rules say. You can undo it.`}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="danger" disabled={!reason.trim()} onClick={() => onKill(reason.trim())}>
            Kill it
          </Button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), reason.trim() && onKill(reason.trim()))}>
        <Field label="Why" description="Kept in the activity and the audit log.">
          <Input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Checkout errors after the new release" autoFocus />
        </Field>
      </form>
    </Dialog>
  )
}

type TestResult = { variant: string; value: unknown; reason: string; ruleId?: string; bucket?: number; missingProperties?: string[]; outOfRollout?: { ruleId: string; bucket: number; rollout: number }[] }

/** one person through the published rules: the properties the rules read are listed to fill in */
function TestFlag({ project, f, groups, onClose }: { project: Project; f: FlagRow; groups: GroupRow[]; onClose: () => void }) {
  // a group's own conditions count as properties the rules read; a cohort group needs the user id
  const byId = useMemo(() => new Map(groups.map((g) => [g.id, g])), [groups])
  const cohortUsed = f.rules.some((r) => r.conditions.some((c) => c.scope === 'group' && byId.get(c.property)?.kind === 'cohort'))
  const [user, setUser] = useState('')
  const read = useMemo(() => {
    const seen = new Map<string, Condition['scope']>()
    const add = (c: Condition) => c.property && c.scope !== 'group' && seen.set(`${c.scope}.${c.property}`, c.scope)
    for (const r of f.rules)
      for (const c of r.conditions) {
        if (c.scope === 'group') byId.get(c.property)?.conditions.forEach(add)
        else add(c)
      }
    const props = [...seen.keys()].map((k) => ({ scope: seen.get(k)!, property: k.slice(k.indexOf('.') + 1), value: '', fixed: true }))
    return props.length ? props : [{ scope: 'person' as const, property: 'email', value: '', fixed: false }]
  }, [f])
  const [props, setProps] = useState(read)
  const [device, setDevice] = useState('')
  const [res, setRes] = useState<TestResult | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const run = async () => {
    setBusy(true)
    setErr(null)
    const properties: Record<string, Record<string, unknown>> = {}
    for (const p of props) if (p.property.trim() && p.value.trim()) (properties[p.scope] ??= {})[p.property.trim()] = /^-?\d+(\.\d+)?$/.test(p.value.trim()) ? Number(p.value) : p.value.trim()
    try {
      setRes(await api<TestResult>(`/api/projects/${project.id}/flags/${f.id}/test`, { device_id: device.trim() || 'test-device', user_id: user.trim() || undefined, properties }))
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  const ruleNo = (id?: string) => {
    const i = f.rules.findIndex((r) => r.id === id)
    return i < 0 ? '' : `Rule ${i + 1}`
  }
  const why = (x: TestResult) => {
    if (x.reason === 'DEFAULT' && x.outOfRollout?.length) {
      const m = x.outOfRollout[0]
      return `${ruleNo(m.ruleId)} matched, but its rollout of ${pct(m.rollout)} left them out (they're at ${pct(m.bucket)}). So they get the default.`
    }
    if (x.reason === 'TARGETING_MATCH' || x.reason === 'SPLIT') return `${ruleNo(x.ruleId)} matched. ${REASON[x.reason]}`
    return REASON[x.reason] ?? x.reason
  }
  return (
    <Dialog
      open
      width={520}
      title="Test a person"
      help="See what one person gets from the published rules, and why."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          <Button variant="primary" disabled={busy} onClick={run}>
            {busy ? 'Testing' : 'Test'}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => (e.preventDefault(), run())}>
        <div className="flex flex-col gap-2">
          <span className="text-md font-medium text-fg-1">Their properties</span>
          {props.map((p, i) => (
            <div key={i} className="flex items-center gap-2">
              {p.fixed ? (
                <span className="flex h-8 w-40 shrink-0 items-center gap-1.5 truncate text-md">
                  <span className="text-fg-4 capitalize">{p.scope}</span>
                  <code className="truncate font-mono text-fg-1">{p.property}</code>
                </span>
              ) : (
                <Input value={p.property} onChange={(e) => setProps(props.map((x, j) => (j === i ? { ...x, property: e.target.value } : x)))} aria-label="Property" placeholder="property" className="w-40 shrink-0 font-mono" spellCheck={false} />
              )}
              <Input value={p.value} onChange={(e) => setProps(props.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)))} aria-label={`Value of ${p.property || 'the property'}`} placeholder={p.property === 'email' ? 'ada@shop.example' : 'Value'} className="min-w-0 flex-1" spellCheck={false} autoFocus={i === 0} />
            </div>
          ))}
          <div>
            <Button size="sm" variant="ghost" leading={<Plus />} type="button" onClick={() => setProps([...props, { scope: 'person', property: '', value: '', fixed: false }])}>
              Property
            </Button>
          </div>
        </div>
        {cohortUsed && (
          <Field label="User id" description="A rule uses a cohort group: who's in it is decided by their user id.">
            <Input value={user} onChange={(e) => setUser(e.target.value)} placeholder="usr_123" className="font-mono" spellCheck={false} />
          </Field>
        )}
        <Field label="Device id" description="Decides where they fall in rollouts and splits. Leave it empty for a test device.">
          <Input value={device} onChange={(e) => setDevice(e.target.value)} placeholder="test-device" className="font-mono" spellCheck={false} />
        </Field>
        <FormError error={err} />
        {res && (
          <motion.div
            key={`${res.variant}${res.reason}${res.bucket ?? ''}`}
            role="status"
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.18, ease: EASE }}
            className="rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]"
          >
            <div className="text-md text-fg-1">
              They get <span className="font-medium">{f.kind === 'config' ? res.variant : label(f, res.variant)}</span>
            </div>
            <p className="mt-0.5 text-sm text-pretty text-fg-3">{why(res)}</p>
            {res.missingProperties?.length ? <p className="mt-1 text-sm text-fg-3">Not given: {res.missingProperties.join(', ')}.</p> : null}
          </motion.div>
        )}
        <button type="submit" hidden />
      </form>
    </Dialog>
  )
}

/* ── target groups (FX-6) ─────────────────────────────────
 *   a named audience flags point at: rules (all must hold) or a cohort
 *   from People. The list says who's in it, about how many people, and
 *   which flags use it; a group in use can't be deleted.
 * ───────────────────────────────────────────────────────── */

function groupSummary(g: GroupRow) {
  if (g.kind === 'cohort') return `Cohort: ${g.cohort_name || 'deleted'}`
  const c = g.conditions[0]
  const op = OPS.find((o) => o.id === c?.op)?.label ?? ''
  const v = Array.isArray(c?.value) ? c.value.join(', ') : c?.value == null ? '' : String(c.value)
  const first = c ? `${c.property} ${op}${v ? ` ${v}` : ''}` : ''
  return g.conditions.length > 1 ? `${first}, +${g.conditions.length - 1} more` : first
}

function peopleText(g: GroupRow) {
  if (g.too_big) return 'Too big to target'
  if (g.people == null) return 'Not counted'
  const n = g.people.toLocaleString()
  const word = g.people === 1 ? 'person' : 'people'
  return g.people_up_to ? `Up to ${n} ${word}` : g.people_estimated ? `About ${n} ${word}` : `${n} ${word}`
}

function GroupsList({ project, r, canEdit, onOpen }: { project: Project; r: { data: { groups: GroupRow[] } | null; error: ApiError | null; loading: boolean }; canEdit: boolean; onOpen: (g: GroupRow | 'new') => void }) {
  const still = useReducedMotion()
  if (r.loading && !r.data) return <Loading label="Loading target groups" />
  if (r.error) return <EmptyState art="error500" title="Target groups could not load" body={r.error.message} />
  const gs = r.data?.groups ?? []
  if (!gs.length)
    return (
      <EmptyState art="report" title="No target groups yet" body="Name an audience once, like your team or paying customers, then point any flag at it. Build it from rules or from a cohort in People.">
        {canEdit && (
          <Button leading={<Plus />} onClick={() => onOpen('new')}>
            Add group
          </Button>
        )}
      </EmptyState>
    )
  return (
    <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
      {gs.map((g, i) => (
        <motion.li key={g.id} initial={still ? false : { opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3, ease: EASE, delay: Math.min(i, 8) * 0.03 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
          <button
            onClick={() => onOpen(g)}
            className="grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 px-4 py-3.5 text-left transition-colors duration-150 hover-fine:bg-hover md:grid-cols-[minmax(0,1.3fr)_minmax(0,1fr)_140px_110px]"
          >
            <span className="flex min-w-0 items-center gap-3">
              <span className="flex size-8 shrink-0 items-center justify-center rounded-[8px] bg-[var(--neutral-2)] text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-5)] [&_svg]:size-4">{g.kind === 'cohort' ? <Layers /> : <ListFilter />}</span>
              <span className="min-w-0">
                <span className="block truncate text-md text-fg-1">{g.name}</span>
                <span className="block truncate text-sm text-fg-4">{g.description || (g.kind === 'cohort' ? 'From a cohort' : 'From rules')}</span>
              </span>
            </span>
            <span className="hidden truncate text-sm text-fg-3 md:block">{groupSummary(g)}</span>
            <span className={`hidden text-right text-md md:block ${g.too_big ? 'text-danger-text' : 'tabular text-fg-1'}`}>{peopleText(g)}</span>
            <span className="text-right text-sm text-fg-3">{g.used_by.length ? `${g.used_by.length} ${g.used_by.length === 1 ? 'flag' : 'flags'}` : 'Not used'}</span>
          </button>
        </motion.li>
      ))}
    </ul>
  )
}

function GroupDialog({ project, group, onClose, onSaved }: { project: Project; group: GroupRow | null; onClose: () => void; onSaved: () => void }) {
  const canEdit = project.role !== 'viewer'
  const [name, setName] = useState(group?.name ?? '')
  const [description, setDescription] = useState(group?.description ?? '')
  const [kind, setKind] = useState<GroupRow['kind']>(group?.kind ?? 'rules')
  const [conds, setConds] = useState<Condition[]>(group?.conditions?.length ? group.conditions : [{ scope: 'person', property: 'email', op: 'ends_with', value: '' }])
  const [cohort, setCohort] = useState(group?.cohort_id ? String(group.cohort_id) : '')
  const cohorts = useResource<{ cohorts: { id: number; name: string; members: number }[] } | { id: number; name: string; members: number }[]>(`/api/projects/${project.id}/cohorts`)
  const cohortList = Array.isArray(cohorts.data) ? cohorts.data : (cohorts.data?.cohorts ?? [])
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const used = group?.used_by ?? []
  const save = async () => {
    setBusy(true)
    setErr(null)
    const body = { name, description, kind, conditions: kind === 'rules' ? conds : [], cohort_id: kind === 'cohort' ? Number(cohort) : 0 }
    try {
      await (group ? put(`/api/projects/${project.id}/flag-groups/${group.id}`, body) : api(`/api/projects/${project.id}/flag-groups`, body))
      onSaved()
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  const remove = async () => {
    if (!group) return
    setBusy(true)
    setErr(null)
    try {
      await del(`/api/projects/${project.id}/flag-groups/${group.id}`)
      onSaved()
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      width={640}
      title={group ? group.name : 'Add a target group'}
      help={group ? `${peopleText(group)}. ${used.length ? `Used by ${used.join(', ')}.` : 'No flag uses it yet.'}` : 'An audience you name once and point any flag at.'}
      onClose={onClose}
      footer={
        <>
          {group && canEdit && (
            <Button variant="ghost" className="mr-auto" leading={<Trash2 />} disabled={busy || used.length > 0} title={used.length ? 'Take it out of the flags that use it first' : undefined} onClick={remove}>
              Delete
            </Button>
          )}
          <Button onClick={onClose}>Cancel</Button>
          {canEdit && (
            <Button variant="primary" disabled={busy || !name.trim() || (kind === 'cohort' && !cohort)} onClick={save}>
              {busy ? 'Saving' : group ? 'Save' : 'Add group'}
            </Button>
          )}
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => (e.preventDefault(), save())}>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label="Name">
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Our team" disabled={!canEdit} autoFocus />
          </Field>
          <Field label="Note" description="Optional">
            <Input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Staff, for dogfooding" disabled={!canEdit} />
          </Field>
        </div>
        <div className="flex flex-col gap-2">
          <span className="text-md font-medium text-fg-1">Who's in it</span>
          <div className="grid gap-2 sm:grid-cols-2">
            <ChoiceCard icon={<ListFilter />} picked={kind === 'rules'} disabled={!canEdit} onClick={() => setKind('rules')} title="Rules" detail="People whose properties match, checked on every visit." />
            <ChoiceCard icon={<Layers />} picked={kind === 'cohort'} disabled={!canEdit} onClick={() => setKind('cohort')} title="A cohort" detail="The people in a cohort from People, kept in step every 5 minutes." />
          </div>
        </div>
        {kind === 'rules' ? (
          <div className="flex flex-col gap-2 rounded-[10px] px-3.5 py-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            {conds.map((c, k) => (
              <ConditionRow key={k} c={c} first={k === 0} canEdit={canEdit} groups={[]} onChange={(nc) => setConds(conds.map((x, j) => (j === k ? nc : x)))} onRemove={() => setConds(conds.filter((_, j) => j !== k))} />
            ))}
            {canEdit && conds.length < 20 && (
              <div className="pl-12">
                <Button size="sm" variant="ghost" type="button" leading={<Plus />} onClick={() => setConds([...conds, { scope: 'person', property: '', op: 'equals', value: '' }])}>
                  And
                </Button>
              </div>
            )}
          </div>
        ) : cohorts.loading && !cohorts.data ? (
          <Loading size="inline" label="Loading cohorts" />
        ) : cohortList.length ? (
          <Field label="Cohort">
            <PillSelect label="Cohort" value={cohort} placeholder="Pick a cohort" onChange={(v) => canEdit && setCohort(v)} options={cohortList.map((c) => ({ id: String(c.id), label: `${c.name} (${Number(c.members).toLocaleString()})` }))} />
          </Field>
        ) : (
          <p className="text-md text-pretty text-fg-3">
            This project has no cohorts yet.{' '}
            <button type="button" className="text-accent-text underline-offset-2 hover-fine:underline" onClick={() => navigate(`/p/${project.id}/people?tab=cohorts`)}>
              Make one in People
            </button>
            .
          </p>
        )}
        <FormError error={err} />
        <button type="submit" hidden />
      </form>
    </Dialog>
  )
}
