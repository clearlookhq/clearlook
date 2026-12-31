import { CohortList, CohortPage } from './Cohorts'
import { LeadsTab } from './Leads'
import { CompaniesTab } from './Companies'
import { useResource } from '../lib/api'
import type { Cohort } from '../lib/cohorts'
import { PersonRecordings } from './Replays'
import { AnimatePresence, motion } from 'motion/react'
import { Loading } from '../components/Loading'
import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Briefcase, Inbox, Layers, Clock, Globe2, Eye, ListFilter, LogIn, LogOut, Zap, ArrowDownRight, ArrowUpRight, Building2, Calendar, ChevronRight, Copy, Download, Link2, Search, Trash2, Unlink, User, UserRound, Repeat, X } from 'lucide-react'
import type { AccountSort, Interval, PersonFilter } from '@platform/query'
import { Avatar, Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, CheckMenu, FilterChips, PillSelect, type CheckOption } from '@platform/ui/components/product'
import { Dialog } from '../components/Dialog'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, useQuery, type ApiError, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { countryName, flag } from '../lib/geo'
import { friendlyName } from '../lib/friendlyName'
import { formatBucket, rangeFor } from '../lib/dates'
import { EmptyState } from '../components/EmptyState'
import { Chip, Chips, Crumbs, Fact, List, ListRow, READING, Section } from '../components/Profile'
import { Activity, Breakdown, Spark } from '../components/MiniCharts'
import { ErrorNote } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { TimeChart } from '../components/TimeChart'
import { ChartCard } from '../components/ChartCard'

/* ─────────────────────────────────────────────────────────
 * PEOPLE (PRD 10.9, 10.10)
 *   /people                     people · accounts · duplicates
 *   /people/person/<id>          a person's profile
 *   /people/account/<type>/<id>  an account's profile
 * Everything lives in the URL, so any view is a link.
 *
 * LAYOUT
 *   list      one centred column (1120). Title left, the segmented view
 *             toggle right, then overview, toolbar, table
 *   profile   a breadcrumb bar, then a centred reading column (760):
 *             title, a joined row of fact chips, then sections stacked
 *             with hairlines between (Overview, Properties, Accounts,
 *             Devices, Activity), each folding from its heading
 *
 * MOTION
 *   view toggle     the shared IconToggle (pill slides, label opens)
 *   view change     content rises 6px out of a 3px blur, 0.3s
 *   section fold    height + opacity, 0.32s, iOS curve; caret turns
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
/** white card on the grey band: hairline, lit top edge, soft drop */
const PANEL = 'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'

const json = (s?: string | null): Record<string, unknown> => {
  try {
    return s ? (JSON.parse(s) as Record<string, unknown>) : {}
  } catch {
    return {}
  }
}
const val = (v: unknown) => (v === null || v === undefined || v === '' ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v))
const ago = (iso?: string) => {
  if (!iso) return ''
  const s = (Date.now() - Date.parse(iso)) / 1000
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  const d = Math.floor(s / 86400)
  return d === 1 ? 'yesterday' : `${d} days ago`
}
/** "1 company", "18 companies", "3 teams" */
const plural = (n: number, word: string) => {
  const many = /[^aeiou]y$/i.test(word) ? word.slice(0, -1) + 'ies' : /(s|x|z|ch|sh)$/i.test(word) ? word + 'es' : word + 's'
  return `${n.toLocaleString()} ${n === 1 ? word : many}`
}
/** code for the people who wire it up, folded away from everyone else */
function ForDevelopers({ children }: { children: ReactNode }) {
  return (
    <details className="group mt-1 text-sm text-fg-3">
      <summary className="cursor-pointer list-none text-fg-3 hover-fine:text-fg-1 [&::-webkit-details-marker]:hidden">For developers</summary>
      <p className="mt-2 max-w-[44ch] text-balance">{children}</p>
    </details>
  )
}
const dateOf = (iso: string | undefined, tz: string, time = false) =>
  iso ? new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric', ...(time ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' as const } : {}), timeZone: tz }).format(new Date(iso)) : ''
const shortDate = (iso: string | undefined, tz: string) => (iso ? new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: tz }).format(new Date(iso)) : '')
const money = (n: unknown) => (typeof n === 'number' ? new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }).format(n) : '')
const personPath = (pid: number, id: string) => `/p/${pid}/people/person/${encodeURIComponent(id)}`
const accountPath = (pid: number, type: string, id: string) => `/p/${pid}/people/account/${encodeURIComponent(type)}/${encodeURIComponent(id)}`
const eventLabel = (e: string) => (e === '$pageview' ? 'Viewed' : e === '$pageleave' ? 'Left' : e === '$identify' ? 'Signed in' : e === '$groupidentify' ? 'Account details' : e)

const VIEWS = [
  { id: 'people', label: 'People', icon: User },
  { id: 'accounts', label: 'Accounts', icon: Building2 },
  { id: 'duplicates', label: 'Duplicates', icon: Copy },
  { id: 'cohorts', label: 'Cohorts', icon: Layers },
  { id: 'leads', label: 'Leads', icon: Inbox },
  { id: 'organisations', label: 'Organisations', icon: Briefcase },
] as const

export function PeoplePage({ project }: { project: Project }) {
  const { path, search } = useLocation()
  const rest = path
    .replace(/^\/p\/\d+\/people\/?/, '')
    .split('/')
    .filter(Boolean)
    .map(decodeURIComponent)
  if (rest[0] === 'person' && rest[1]) return <PersonProfile key={rest[1]} project={project} id={rest[1]} />
  if (rest[0] === 'account' && rest[1] && rest[2]) return <AccountProfile key={rest[2]} project={project} type={rest[1]} id={rest[2]} />
  const tab = new URLSearchParams(search).get('tab')
  const view = tab === 'accounts' || tab === 'duplicates' || tab === 'cohorts' || tab === 'leads' || tab === 'organisations' ? tab : 'people'
  const cohort = Number(new URLSearchParams(search).get('cohort')) || 0
  if (view === 'cohorts' && cohort)
    return (
      <div className={`${COLUMN} pb-20`}>
        <CohortPage key={cohort} project={project} id={cohort} />
      </div>
    )
  return (
    <div className="pb-20">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">People</h1>
        <div className="-mx-4 max-w-[calc(100%+2rem)] overflow-x-auto px-4 [scrollbar-width:none] sm:mx-0 sm:max-w-full sm:px-0">
          <IconToggle value={view} onChange={(v) => setParams({ tab: v === 'people' ? null : v, q: null, type: null, sort: null, cohort: null })} items={VIEWS.map((v) => ({ id: v.id, label: v.label, icon: <v.icon /> }))} />
        </div>
      </header>
      <motion.div key={view} className={`${COLUMN} pt-8`} initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.3, ease: EASE }}>
        {view === 'people' && <PeopleList project={project} />}
        {view === 'accounts' && <AccountList project={project} />}
        {view === 'duplicates' && <Duplicates project={project} />}
        {view === 'cohorts' && <CohortList project={project} />}
        {view === 'leads' && <LeadsTab project={project} />}
        {view === 'organisations' && <CompaniesTab project={project} />}
      </motion.div>
    </div>
  )
}

/* ── overview: four numbers and a line, on the grey band ── */

type Overview = [{ total: number; new_7d: number; new_prev: number }[], { active_7d: number; active_prev: number; active_30d?: number }[], { t: string; value: number }[], { t: string; value: number }[]?]

function PeopleOverview({ project }: { project: Project }) {
  const range = useMemo(() => rangeFor('30d', project.timezone), [project.timezone])
  const r = useQuery<Overview>(project.id, { kind: 'people_overview', range })
  const types = useQuery<{ type: string; accounts: number }[][]>(project.id, { kind: 'account_types' })
  const countries = useQuery<{ country: string; n: number }[][]>(project.id, { kind: 'person_countries' })
  const newDaily = (r.data?.[3] ?? []).map((x) => Number(x.value))
  const a = r.data?.[0]?.[0]
  const b = r.data?.[1]?.[0]
  const accts = types.data?.[0] ?? []
  const n = (v: unknown) => (r.data ? Number(v ?? 0).toLocaleString() : '')
  return (
    <section aria-label="Overview">
      <div className="mb-3 flex h-7 items-center justify-between">
        <h2 className="text-md text-fg-1">Overview</h2>
        <span className="flex items-center gap-2 text-sm text-fg-3">Last 30 days</span>
      </div>
      {r.error && <ErrorNote error={r.error} />}
      {/* a failed overview shows its one error, not four empty cards under it */}
      <div className={`rounded-[12px] bg-[var(--neutral-3)] p-[3px] ${r.error ? 'hidden' : ''}`}>
        <div className="grid grid-cols-2 gap-[3px] lg:grid-cols-4">
          <Stat label="People, all time" value={n(a?.total)} note={b ? `${Number(b.active_30d ?? 0).toLocaleString()} active in 30 days` : 'recognised across visits'} spark={running(newDaily)} />
          <Stat label="New this week" value={n(a?.new_7d)} now={Number(a?.new_7d ?? 0)} before={a ? Number(a.new_prev) : undefined} spark={newDaily} />
          <Stat label="Active this week" value={n(b?.active_7d)} now={Number(b?.active_7d ?? 0)} before={b ? Number(b.active_prev) : undefined} spark={(r.data?.[2] ?? []).map((x) => Number(x.value))} />
          <Stat label="Accounts" value={types.data ? accts.reduce((s, t) => s + Number(t.accounts), 0).toLocaleString() : ''} note={accts.length ? accts.map((t) => plural(Number(t.accounts), t.type)).join(', ') : 'none yet'} />
        </div>
        <div className={`mt-[3px] rounded-[9px] ${PANEL} px-3.5 pt-3 pb-2`}>
          <div className="text-sm text-fg-3">People active each day</div>
          <SmallChart rows={r.data?.[2] ?? []} interval="day" tz={project.timezone} range={range} label="Active people" height={180} />
        </div>
        {(countries.data?.[0]?.length ?? 0) > 0 && (
          <div className={`mt-[3px] rounded-[9px] ${PANEL} px-3.5 pt-3 pb-2`}>
            <div className="text-sm text-fg-3">Where people are</div>
            <div className="mt-1 mb-4 flex items-baseline gap-2">
              <span className="tabular text-2xl leading-8 tracking-[-0.01em] text-fg-1">{n(a?.total)}</span>
              <span className="text-md text-fg-3">people in {(countries.data?.[0] ?? []).length >= 12 ? 'more than 12' : (countries.data?.[0] ?? []).length} countries</span>
            </div>
            <Breakdown items={(countries.data?.[0] ?? []).map((c) => ({ key: c.country, label: `${flag(c.country)}  ${countryName(c.country)}`, value: Number(c.n) }))} total={Number(a?.total ?? 0)} />
          </div>
        )}
      </div>
      {/* why this is lower than Web and Insights, which count every visitor */}
      {!r.error && <p className="mt-3 text-sm text-pretty text-fg-4">People are the visitors we can recognise: signed in, or agreed to be remembered. Web and Insights also count anonymous visits, so their numbers are higher.</p>}
    </section>
  )
}

/** a running total, so the People card's line climbs as people arrive */
const running = (v: number[]) => v.reduce<number[]>((acc, x) => [...acc, (acc[acc.length - 1] ?? 0) + x], [])

function Stat({ label, value, now, before, note, spark }: { label: string; value: string; now?: number; before?: number; note?: string; spark?: number[] }) {
  const change = before === undefined || now === undefined ? null : before === 0 ? (now ? Infinity : 0) : (now - before) / before
  const up = change !== null && change > 0
  const flat = change === 0
  return (
    <div className={`min-w-0 rounded-[9px] ${PANEL} px-3.5 pt-3 pb-3`}>
      <div className="truncate text-sm text-fg-3">{label}</div>
      <div className="tabular mt-1 h-8 text-2xl leading-8 tracking-[-0.01em] text-fg-1">{value}</div>
      <div className="mt-1 flex h-5 items-center gap-1 truncate text-sm">
        {change === null ? (
          <span className="truncate text-fg-4">{note}</span>
        ) : flat ? (
          <span className="text-fg-4">Same as last week</span>
        ) : (
          <>
            <span className={`flex items-center gap-0.5 ${up ? 'text-positive-text' : 'text-danger-text'}`}>
              {up ? <ArrowUpRight className="size-3.5" /> : <ArrowDownRight className="size-3.5" />}
              <span className="tabular">{change === Infinity ? 'new' : `${up ? '+' : ''}${Math.round(change * 100)}%`}</span>
            </span>
            <span className="truncate text-fg-4">vs last week</span>
          </>
        )}
      </div>
      {/* small multiples: every card's line covers the same 30 days */}
      <div className="mt-2">{spark && spark.length > 1 ? <Spark values={spark} /> : <div className="h-7" />}</div>
    </div>
  )
}

/** one line in the shared chart style, with the shared hover card */
function SmallChart({ rows, interval, tz, range, label, height }: { rows: { t: string; value: number }[]; interval: Interval; tz: string; range: { from: string; to: string; timezone?: string }; label: string; height: number }) {
  const box = useRef<HTMLDivElement>(null)
  const [hover, setHover] = useState<{ time: number; x: number; y: number } | null>(null)
  if (!rows.length) return <div style={{ height }} />
  const points = rows.map((r) => ({ t: r.t, value: Number(r.value) }))
  let i = -1
  if (hover) {
    let best = Infinity
    points.forEach((p, k) => {
      const d = Math.abs(Date.parse(p.t) / 1000 - hover.time)
      if (d < best) ((best = d), (i = k))
    })
  }
  const pt = i >= 0 ? points[i] : null
  return (
    <div ref={box} className="relative">
      <TimeChart compact fit series={[{ id: 'a', label, points, tone: 'accent' }]} range={range} interval={interval} tz={tz} format={(v) => Math.round(v).toLocaleString()} height={height} onHover={setHover} />
      <ChartCard
        hover={pt ? hover : null}
        width={box.current?.offsetWidth ?? 0}
        height={height}
        title={pt ? (interval === 'week' ? `Week of ${formatBucket(pt.t, 'day', tz)}` : formatBucket(pt.t, interval, tz)) : ''}
        rows={pt ? [{ key: 'a', label, value: pt.value.toLocaleString(), color: 'var(--accent)', on: true }] : []}
      />
    </div>
  )
}

/* ── search box that writes to the URL after a short pause ── */

function SearchBox({ placeholder, label }: { placeholder: string; label: string }) {
  const { search } = useLocation()
  const [q, setQ] = useState(() => new URLSearchParams(search).get('q') ?? '')
  useEffect(() => {
    const t = setTimeout(() => setParams({ q: q.trim() || null }), 250)
    return () => clearTimeout(t)
  }, [q])
  return (
    <Input
      aria-label={label}
      className="w-full"
      leading={<Search className="size-4 text-fg-4" />}
      trailing={
        q ? (
          <button aria-label="Clear search" onClick={() => setQ('')} className="hit flex size-5 items-center justify-center rounded-[5px] text-fg-4 hover-fine:text-fg-1">
            <X className="size-3.5" />
          </button>
        ) : undefined
      }
      value={q}
      onChange={(e) => setQ(e.target.value)}
      placeholder={placeholder}
    />
  )
}

/* ── people list ─────────────────────────────────────── */

const paidIn = (v: number, currency: string) => {
  try {
    return new Intl.NumberFormat('en-GB', { style: 'currency', currency, currencyDisplay: 'narrowSymbol', notation: v >= 10_000 ? 'compact' : 'standard', maximumFractionDigits: v >= 10_000 ? 1 : 0 }).format(v)
  } catch {
    return `${currency} ${Math.round(v).toLocaleString()}`
  }
}

/** time-ordered ids (UUIDv7) share their start for people seen close together, so the tail tells them apart */
const shortId = (id: string) => (/^[0-9a-f]{8}-[0-9a-f]{4}-7/i.test(id) ? `…${id.slice(-12)}` : id.length > 18 ? `${id.slice(0, 17)}…` : id)

type PersonRow = { id: string; first_seen: string; last_seen: string; events: number; sessions?: number; country: string; identified: number; accounts: string[]; props: string | null }

/* the list's filter: ticks from our own check menu, kept in the URL as ?f=a,b,c
 * Last seen and Accounts take one tick each; countries add up */
const SEEN: { id: NonNullable<PersonFilter['seen']>; label: string }[] = [
  { id: 'active_7d', label: 'Active this week' },
  { id: 'active_30d', label: 'Active this month' },
  { id: 'new_7d', label: 'New this week' },
  { id: 'quiet_30d', label: 'Quiet for 30 days or more' },
]
const toFilter = (ticks: string[]): PersonFilter | undefined => {
  const f: PersonFilter = {}
  for (const t of ticks) {
    if (SEEN.some((x) => x.id === t)) f.seen = t as PersonFilter['seen']
    else if (t === 'in_account') f.account = 'any'
    else if (t === 'no_account') f.account = 'none'
    else if (/^country:[A-Z]{2}$/.test(t)) f.countries = [...(f.countries ?? []), t.slice(8)]
    else if (t === 'identified' || t === 'anonymous') f.identified = t === 'identified' ? 'yes' : 'no'
    else if (t === 'sessions_1' || t === 'sessions_2' || t === 'sessions_3') f.sessions = ({ sessions_1: '1', sessions_2: '2+', sessions_3: '3+' } as const)[t]
  }
  return Object.keys(f).length ? f : undefined
}

function usePersonFilterOptions(project: Project, value: string[]) {
  const c = useQuery<{ country: string; n: number }[][]>(project.id, { kind: 'person_countries' })
  const options: CheckOption[] = [
    ...SEEN.map((x) => ({ ...x, group: 'Last seen', one: true })),
    { id: 'in_account', label: 'In an account', group: 'Accounts', one: true },
    { id: 'no_account', label: 'Not in an account', group: 'Accounts', one: true },
    { id: 'identified', label: 'Signed in', group: 'Who', one: true },
    { id: 'anonymous', label: 'Not signed in', group: 'Who', one: true },
    { id: 'sessions_1', label: 'One visit', group: 'Visits', one: true },
    { id: 'sessions_2', label: '2 visits or more', group: 'Visits', one: true },
    { id: 'sessions_3', label: '3 visits or more', group: 'Visits', one: true },
    ...(c.data?.[0] ?? []).map((r) => ({ id: `country:${r.country}`, label: `${flag(r.country)} ${countryName(r.country)}`, hint: Number(r.n).toLocaleString(), group: 'Country' })),
  ]
  // a country from the URL stays tickable before the list has loaded
  for (const v of value) if (v.startsWith('country:') && !options.some((o) => o.id === v)) options.push({ id: v, label: countryName(v.slice(8)), group: 'Country' })
  return options
}
const setTicks = (v: string[]) => setParams({ f: v.length ? v.join(',') : null })

function PeopleList({ project }: { project: Project }) {
  const { search } = useLocation()
  const params = new URLSearchParams(search)
  const q = params.get('q') ?? ''
  const f = params.get('f') ?? ''
  const ticks = f ? f.split(',') : []
  const filter = toFilter(ticks)
  const options = usePersonFilterOptions(project, ticks)
  const [openSignal, setOpenSignal] = useState(0)
  const [pages, setPages] = useState(1)
  const [total, setTotal] = useState<{ n: number; loading: boolean } | null>(null)
  useEffect(() => setPages(1), [q, f])
  return (
    <div>
      <PeopleOverview project={project} />
      <Toolbar
        search={<SearchBox label="Search people" placeholder="Search by id, email, name or any property" />}
        count={total && (q || filter) ? `${total.n.toLocaleString()} ${total.n === 1 ? 'person' : 'people'}` : ''}
        loading={total?.loading}
        end={
          <CheckMenu
            label="Filters"
            icon={<ListFilter />}
            placeholder="Search"
            options={options}
            value={ticks}
            onChange={setTicks}
            openSignal={openSignal}
            groupIcons={{ 'Last seen': <Clock />, Accounts: <Building2 />, Who: <UserRound />, Visits: <Repeat />, Country: <Globe2 /> }}
          />
        }
      />
      {ticks.length > 0 && (
        <div className="-mt-1 mb-3">
          <FilterChips
            items={ticks.map((v) => {
              const o = options.find((x) => x.id === v)
              return { id: v, kind: o?.group, label: o?.label ?? v }
            })}
            onRemove={(id) => setTicks(ticks.filter((x) => x !== id))}
            onAdd={() => setOpenSignal((n) => n + 1)}
            onClear={() => setTicks([])}
          />
        </div>
      )}
      {Array.from({ length: pages }, (_, i) => (
        <PeoplePage50 key={`${q}-${f}-${i}`} project={project} q={q} filter={filter} offset={i * 50} first={i === 0} onTotal={i === 0 ? setTotal : undefined} onMore={i === pages - 1 ? () => setPages(pages + 1) : undefined} />
      ))}
    </div>
  )
}

/** search on the left, how many on the right, extra controls between */
function Toolbar({ search, count, loading, children, first, end }: { search: ReactNode; count?: ReactNode; loading?: boolean; children?: ReactNode; first?: boolean; /** sits at the far right, after the count */ end?: ReactNode }) {
  return (
    <div className={`${first ? '' : 'mt-10'} mb-3 flex flex-wrap items-center gap-2`}>
      <div className="w-full sm:w-[320px]">{search}</div>
      {children}
      <span className="flex-1" />
      <span className="tabular flex items-center gap-2 text-sm text-fg-3" aria-live="polite">
        {count}
      </span>
      {end}
    </div>
  )
}

function PeoplePage50({
  project,
  q,
  filter,
  offset,
  first,
  onMore,
  onTotal,
}: {
  project: Project
  q: string
  filter?: PersonFilter
  offset: number
  first: boolean
  onMore?: () => void
  onTotal?: (t: { n: number; loading: boolean }) => void
}) {
  const r = useQuery<[PersonRow[], { total: number }[]]>(project.id, { kind: 'persons', search: q || undefined, filter, offset })
  const rows = (r.data?.[0] ?? []).slice(0, 50)
  const more = (r.data?.[0]?.length ?? 0) > 50
  const total = Number(r.data?.[1]?.[0]?.total ?? 0)
  useEffect(() => {
    if (r.data || r.loading) onTotal?.({ n: total, loading: r.loading })
  }, [total, r.loading, r.data])
  // what each person on this page has paid (lifetime value), from Revenue
  const [ltv, setLtv] = useState<{ currency: string; values: Record<string, number> } | null>(null)
  const ids = rows.map((p) => p.id).join('|')
  useEffect(() => {
    if (!ids) return
    let live = true
    api<{ currency: string; values: Record<string, number> }>(`/api/projects/${project.id}/revenue/ltv`, { ids: ids.split('|') })
      .then((v) => live && setLtv(v))
      .catch(() => {})
    return () => {
      live = false
    }
  }, [ids, project.id])
  const paid = ltv && Object.values(ltv.values).some((v) => v > 0)
  return (
    <>
      {r.error && <ErrorNote error={r.error} />}
      {first &&
        r.data &&
        !rows.length &&
        (q || filter ? (
          <EmptyState art="noresults" title="Nobody matches that" body="Try fewer filters, or search by email, name or any property." />
        ) : (
          <EmptyState art="people" title="No people yet" body="People appear here when someone signs in on your site.">
            <ForDevelopers>
              After sign in, call <code className="font-mono text-fg-1">identify(userId, &#123; email, name &#125;)</code> with the SDK.
            </ForDevelopers>
          </EmptyState>
        ))}
      {rows.length > 0 && (
        <div className={first ? '' : 'mt-2'}>
          <DataTable
            caption="People"
            maxHeight={100_000}
            rows={rows}
            rowKey={(p) => p.id}
            onRowClick={(p) => navigate(personPath(project.id, p.id))}
            rowLabel={(p) => `Open ${json(p.props).name ?? p.id}`}
            columns={[
              {
                key: 'p',
                label: 'Person',
                width: '2.4fr',
                cell: (p) => {
                  const pr = json(p.props)
                  return (
                    <span className="flex min-w-0 items-center gap-2.5">
                      <Avatar name={String(pr.name || pr.email || p.id)} size="md" anonymous={!val(pr.name) && !val(pr.email)} />
                      <span className="min-w-0 truncate text-fg-1" title={p.id}>
                        {val(pr.name) || friendlyName(p.id)}
                      </span>
                      {!val(pr.name) && !val(pr.email) && <span className="min-w-0 truncate font-mono text-sm text-fg-4">{shortId(p.id)}</span>}
                      {val(pr.email) && <span className="min-w-0 truncate text-fg-4">{val(pr.email)}</span>}
                    </span>
                  )
                },
              },
              { key: 'c', label: 'Country', cell: (p) => (p.country && p.country.charCodeAt(0) ? `${flag(p.country)} ${countryName(p.country)}` : '') },
              { key: 'a', label: 'Accounts', cell: (p) => <span className="text-fg-3">{p.accounts.length ? p.accounts.join(', ') : ''}</span> },
              { key: 's', label: 'Visits', width: '0.6fr', cell: (p) => (p.sessions != null ? Number(p.sessions).toLocaleString() : '') },
              { key: 'e', label: 'Events', width: '0.7fr', cell: (p) => Number(p.events).toLocaleString() },
              ...(paid ? [{ key: 'v', label: 'Paid', width: '0.8fr', cell: (p: PersonRow) => (ltv!.values[p.id] ? <span className="tabular">{paidIn(ltv!.values[p.id], ltv!.currency)}</span> : '') }] : []),
              { key: 'f', label: 'First seen', cell: (p) => <span className="text-fg-3">{dateOf(p.first_seen, project.timezone)}</span> },
              { key: 'l', label: 'Last seen', cell: (p) => <span className="text-fg-3">{ago(p.last_seen)}</span> },
            ]}
          />
        </div>
      )}
      {onMore && more && (
        <div className="mt-3 flex justify-center">
          <Button size="sm" onClick={onMore}>
            Show 50 more
          </Button>
        </div>
      )}
    </>
  )
}

/* ── accounts: the health list ───────────────────────── */

type AccountRow = { id: string; name: string | null; props: string | null; members: number; active_7d: number; events_30d: number; first_seen: string; last_seen: string; days_since_key: number }

const SORTS: { id: AccountSort; label: string; desc: boolean }[] = [
  { id: 'days_since_key', label: 'Quiet the longest', desc: true },
  { id: 'active_7d', label: 'Most active this week', desc: true },
  { id: 'members', label: 'Most members', desc: true },
  { id: 'events_30d', label: 'Most events in 30 days', desc: true },
  { id: 'last_seen', label: 'Seen most recently', desc: true },
  { id: 'first_seen', label: 'Newest', desc: true },
  { id: 'name', label: 'Name', desc: false },
]

function AccountList({ project }: { project: Project }) {
  const { search } = useLocation()
  const params = new URLSearchParams(search)
  const q = params.get('q') ?? ''
  const types = useQuery<{ type: string; accounts: number }[][]>(project.id, { kind: 'account_types' })
  const list = types.data?.[0] ?? []
  const type = params.get('type') ?? list[0]?.type ?? ''
  const sort = SORTS.find((s) => s.id === params.get('sort')) ?? SORTS[0]
  const [offset, setOffset] = useState(0)
  useEffect(() => setOffset(0), [q, type, sort.id])
  const r = useQuery<[AccountRow[], { total: number }[]]>(project.id, type ? { kind: 'accounts', type, search: q || undefined, sort: sort.id, desc: sort.desc, offset } : null)
  const rows = (r.data?.[0] ?? []).slice(0, 50)
  const more = (r.data?.[0]?.length ?? 0) > 50
  const total = Number(r.data?.[1]?.[0]?.total ?? 0)
  if (types.data && !list.length)
    return (
      <EmptyState art="org" title="No accounts yet" body="Companies appear here when people who sign in belong to one.">
        <ForDevelopers>
          After sign in, call <code className="font-mono text-fg-1">group('company', id, traits)</code> with the SDK.
        </ForDevelopers>
      </EmptyState>
    )
  return (
    <div>
      <div>
        <Toolbar first search={<SearchBox label="Search accounts" placeholder="Search by id, name, plan or any property" />} count={r.data ? `${total.toLocaleString()} ${type} accounts` : ''} loading={r.loading}>
          {list.length > 1 && <PillSelect label="Account type" value={type} onChange={(v) => setParams({ type: v })} options={list.map((t) => ({ id: t.type, label: t.type }))} />}
          <PillSelect label="Sort by" value={sort.id} onChange={(v) => setParams({ sort: v })} options={SORTS} />
        </Toolbar>
      </div>
      {r.error && <ErrorNote error={r.error} />}
      {rows.length > 0 && (
        <DataTable
          caption="Accounts"
          maxHeight={100_000}
          rows={rows}
          rowKey={(a) => a.id}
          onRowClick={(a) => navigate(accountPath(project.id, type, a.id))}
          rowLabel={(a) => `Open ${a.name || a.id}`}
          columns={[
            {
              key: 'n',
              label: 'Account',
              width: '2fr',
              cell: (a) => (
                <span className="flex min-w-0 items-center gap-2.5">
                  <Avatar name={a.name || a.id} size="md" square />
                  <span className="truncate text-fg-1">{a.name || a.id}</span>
                </span>
              ),
            },
            { key: 'p', label: 'Plan', cell: (a) => <span className="capitalize">{val(json(a.props).plan)}</span> },
            { key: 'm', label: 'MRR', cell: (a) => money(json(a.props).mrr) },
            { key: 'mb', label: 'Members', cell: (a) => Number(a.members).toLocaleString() },
            { key: 'a7', label: 'Active this week', cell: (a) => <span className={Number(a.active_7d) ? 'text-fg-1' : 'text-fg-4'}>{Number(a.active_7d).toLocaleString()}</span> },
            { key: 'e', label: 'Events, 30 days', cell: (a) => Number(a.events_30d).toLocaleString() },
            {
              key: 'q',
              label: 'Quiet for',
              cell: (a) => {
                const d = Number(a.days_since_key)
                const risk = d >= 14
                return (
                  <span className={risk ? 'flex items-center gap-1.5 text-danger-text' : 'text-fg-2'} title={risk ? 'No real activity for two weeks or more' : undefined}>
                    {risk && <span className="size-1.5 rounded-full bg-danger" aria-hidden />}
                    {d >= 10000 ? 'never active' : d === 0 ? 'active today' : `${d} ${d === 1 ? 'day' : 'days'}`}
                    {risk && <span className="sr-only">, at risk</span>}
                  </span>
                )
              },
            },
          ]}
        />
      )}
      {rows.length > 0 && <p className="mt-3 text-sm text-fg-4">Quiet: days since more than a page view. Two weeks is at risk.</p>}
      {(offset > 0 || more) && (
        <div className="mt-3 flex items-center justify-center gap-2">
          <Button size="sm" disabled={!offset} onClick={() => setOffset(Math.max(0, offset - 50))}>
            Previous 50
          </Button>
          <Button size="sm" disabled={!more} onClick={() => setOffset(offset + 50)}>
            Next 50
          </Button>
        </div>
      )}
    </div>
  )
}

/* ── possible duplicates ─────────────────────────────── */

function Duplicates({ project }: { project: Project }) {
  const [version, setVersion] = useState(0)
  const r = useQuery<{ email: string; ids: string[]; names: string[] }[][]>(project.id, { kind: 'duplicates', v: version } as never)
  const groups = r.data?.[0] ?? []
  const [linking, setLinking] = useState<{ ids: string[]; names: string[] } | null>(null)
  return (
    <div>
      <p className="mb-4 flex items-center gap-2 text-md text-fg-3">{r.data ? `${groups.length} ${groups.length === 1 ? 'email is' : 'emails are'} shared by more than one person.` : ' '}</p>
      {r.loading && !r.data && <Loading label="Looking for duplicates" />}
      {r.error && <ErrorNote error={r.error} />}
      {r.data && !groups.length && <EmptyState art="duplicate" title="No duplicates" body="No two people share an email." />}
      <div className="flex flex-col gap-3">
        {groups.map((g) => (
          <section key={g.email} aria-label={g.email} className="rounded-[10px] bg-[var(--neutral-3)] p-[3px] pt-0">
            <header className="flex h-10 items-center gap-3 pr-1.5 pl-3">
              <h2 className="flex-1 truncate text-md text-fg-2">{g.email}</h2>
              <Button size="sm" leading={<Link2 />} onClick={() => setLinking(g)}>
                Link
              </Button>
            </header>
            <ul className="rounded-[7px] bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
              {g.ids.map((id, i) => (
                <li key={id} className="border-b border-[var(--neutral-5)] last:border-b-0">
                  <button onClick={() => navigate(personPath(project.id, id))} className="flex h-11 w-full items-center gap-2.5 px-3.5 text-left text-md hover-fine:bg-hover">
                    <Avatar name={g.names[i] || id} size="md" anonymous={!g.names[i]} />
                    <span className="text-fg-1">{g.names[i] || 'No name'}</span>
                    <span className="min-w-0 flex-1 truncate font-mono text-base text-fg-4">{id}</span>
                    <ChevronRight className="size-4 text-fg-4" />
                  </button>
                </li>
              ))}
            </ul>
          </section>
        ))}
      </div>
      <AnimatePresence>
        {linking && (
          <LinkDialog project={project} choices={linking.ids.map((id, i) => ({ id, name: linking.names[i] }))} onClose={() => setLinking(null)} onDone={() => (setLinking(null), setTimeout(() => setVersion((v) => v + 1), 6000))} />
        )}
      </AnimatePresence>
    </div>
  )
}

/* ── link two people: pick who stays, preview, confirm ── */

type Preview = { from: { id: string; events: number }; to: { id: string; events: number }; combined: number; redirected: boolean }

function LinkDialog({ project, choices, onClose, onDone }: { project: Project; choices: { id: string; name?: string }[]; onClose: () => void; onDone: () => void }) {
  const [keep, setKeep] = useState(choices[0]?.id ?? '')
  const [other, setOther] = useState(choices[1]?.id ?? '')
  const [preview, setPreview] = useState<Preview | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const swapped = useRef(false)
  // keep whoever has more events by default (usually the real account)
  useEffect(() => {
    if (!preview || swapped.current) return
    swapped.current = true
    if (Number(preview.from.events) > Number(preview.to.events)) (setKeep(preview.from.id), setOther(preview.to.id))
  }, [preview])
  useEffect(() => {
    if (!keep || !other || keep === other) return
    setPreview(null)
    setErr(null)
    api<Preview>(`/api/projects/${project.id}/persons/link-preview?from=${encodeURIComponent(other)}&to=${encodeURIComponent(keep)}`)
      .then(setPreview)
      .catch(setErr)
  }, [keep, other, project.id])
  useEffect(() => {
    box.current?.focus()
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    addEventListener('keydown', k)
    return () => removeEventListener('keydown', k)
  }, [onClose])
  const name = (id: string) => choices.find((c) => c.id === id)?.name || id
  const link = async () => {
    setBusy(true)
    try {
      await api(`/api/projects/${project.id}/persons/link`, { from_user_id: other, to_user_id: keep })
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <motion.div className="fixed inset-0 z-40 bg-[oklch(from_var(--shadow-ink)_l_c_h/0.16)]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onClick={onClose} />
      <motion.div
        ref={box}
        role="dialog"
        aria-modal="true"
        aria-label="Link two people"
        tabIndex={-1}
        initial={{ opacity: 0, scale: 0.97, y: 8, filter: 'blur(4px)' }}
        animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.3, ease: EASE } }}
        exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.14 } }}
        className="fixed top-[18vh] left-1/2 z-50 w-[min(480px,calc(100vw-32px))] -translate-x-1/2 rounded-[12px] bg-[var(--neutral-3)] p-[3px] pt-0 shadow-[0_24px_48px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.3),0_0_0_1px_var(--line)] outline-none"
      >
        <header className="flex h-11 items-center pr-1.5 pl-3">
          <h2 className="flex-1 text-md text-fg-1">Link two people</h2>
          <button onClick={onClose} aria-label="Close" className="hit flex size-8 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            <X className="size-4" />
          </button>
        </header>
        <div className="rounded-[9px] bg-panel p-4 shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi)]">
          <div className="flex flex-col gap-3 text-md">
            <label className="flex items-center justify-between gap-3">
              <span className="text-fg-3">Keep</span>
              <PillSelect
                size="sm"
                align="end"
                label="Person to keep"
                value={keep}
                onChange={(v) => (setKeep(v), v === other && setOther(choices.find((c) => c.id !== v)?.id ?? ''))}
                options={choices.map((c) => ({ id: c.id, label: c.name ? `${c.name} · ${c.id}` : c.id }))}
              />
            </label>
            <label className="flex items-center justify-between gap-3">
              <span className="text-fg-3">Link into it</span>
              <PillSelect size="sm" align="end" label="Person to link" value={other} onChange={setOther} options={choices.filter((c) => c.id !== keep).map((c) => ({ id: c.id, label: c.name ? `${c.name} · ${c.id}` : c.id }))} />
            </label>
          </div>
          <div className="mt-4 rounded-[8px] bg-surface px-3.5 py-3 text-md text-fg-2">
            {preview ? (
              <>
                <p>
                  {name(preview.to.id)} has {Number(preview.to.events).toLocaleString()} events, {name(preview.from.id)} has {Number(preview.from.events).toLocaleString()}. After linking, one profile shows{' '}
                  <span className="text-fg-1">{preview.combined.toLocaleString()}</span>.
                </p>
                <p className="mt-1.5 text-sm text-fg-3">Nothing is overwritten, and you can unlink any time.</p>
              </>
            ) : err ? null : (
              <Loading size="inline" label="Counting events" />
            )}
          </div>
          {err && <ErrorNote error={err} />}
          <div className="mt-4 flex justify-end gap-2">
            <Button onClick={onClose}>Cancel</Button>
            <Button variant="primary" disabled={!preview || busy} onClick={link}>
              {busy ? 'Linking' : 'Link them'}
            </Button>
          </div>
        </div>
      </motion.div>
    </>
  )
}

/* ── a person's profile ──────────────────────────────── */

type Summary = {
  first_seen: string
  last_seen: string
  events: number
  visits: number
  uid: string
  country: string
  city_now: string
  device: string
  browser_now: string
  os_now: string
  first_channel: string
  referrer: string
  first_page: string
}
type Ev = { timestamp: string; event: string; pathname: string; session_id: string; device_id: string; user_id: string; props: string }
type Prop = { user_id: string; key: string; value: string; set_at: string; source_event: string; mode: string }
type Device = { device_id: string; linked_user: string; first_linked: string; last_linked: string; users: number; owner: string }
type Acct = { type: string; id: string; name: string; last_seen: string; events: number }

function PersonProfile({ project, id }: { project: Project; id: string }) {
  const [filter, setFilter] = useState<string[]>([])
  const [offset, setOffset] = useState(0)
  const [older, setOlder] = useState<Ev[]>([])
  const [linking, setLinking] = useState(false)
  const [erasing, setErasing] = useState(false)
  const [rev, setRev] = useState(0)
  const r = useQuery<[Summary[], Ev[], Prop[], Device[], Acct[], { event: string; n: number }[]]>(project.id, { kind: 'person', id, offset, events: filter, v: rev } as never)
  const links = useLinks(project.id, id, rev)
  const tz = project.timezone
  const s = r.data?.[0]?.[0]
  const props = r.data?.[2] ?? []
  const own = Object.fromEntries(props.filter((p) => p.user_id === id).map((p) => [p.key, json(`{"v":${p.value}}`).v]))
  const name = val(own.name)
  const email = val(own.email)
  const page = (r.data?.[1] ?? []).slice(0, 200)
  const events = offset ? [...older, ...page] : page
  const accounts = r.data?.[4] ?? []
  const devices = r.data?.[3] ?? []
  const shared = devices.filter((d) => Number(d.users) > 1)
  const title = name || email || id
  const country = s?.country && s.country.charCodeAt(0) ? s.country : ''

  const bar = (
    <Crumbs project={project} trail={[{ label: 'People', to: `/p/${project.id}/people` }]} here={title} avatar={<Avatar name={title} size="xs" anonymous={!name && !email} />} loading={r.loading}>
      {s?.uid && (
        <Button size="sm" leading={<Link2 />} onClick={() => setLinking(true)}>
          Link to another person
        </Button>
      )}
      {project.role === 'admin' && (
        <ActionMenu
          label="More for this person"
          actions={[
            { id: 'export', label: 'Download their data', icon: <Download />, run: () => void window.open(`/api/projects/${project.id}/persons/${encodeURIComponent(id)}/export${s?.uid ? '' : '?kind=device_id'}`) },
            { id: 'erase', label: 'Erase this person', icon: <Trash2 />, danger: true, run: () => setErasing(true) },
          ]}
        />
      )}
      <EraseDialog open={erasing} project={project} id={id} device={!s?.uid} name={title} onClose={() => setErasing(false)} />
    </Crumbs>
  )

  if (r.data && s && !Number(s.events) && !props.length)
    return (
      <div>
        {bar}
        <div className={READING}>
          <EmptyState art="notfound" title="Nobody by that id" body={`No events have arrived for ${id}.`} />
        </div>
      </div>
    )

  return (
    <div className="pb-24">
      {bar}
      <div className={`${READING} pt-12`}>
        <motion.div initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.34, ease: EASE }}>
          <Avatar name={title} size="xl" anonymous={!name && !email} />
          <h1 className="mt-4 text-2xl leading-8 font-medium tracking-[-0.015em] text-balance text-fg-1">{title}</h1>
          <p className="mt-1 flex flex-wrap items-center gap-x-2 text-md text-fg-3">
            {/* the email once: not again when it is the title or the id */}
            {email && email !== title && email !== id && <span>{email}</span>}
            {email && email !== title && email !== id && id !== title && (
              <span className="text-fg-4" aria-hidden>
                ·
              </span>
            )}
            {id !== title && <span className="font-mono text-base text-fg-4">{id}</span>}
          </p>
          <Chips>
            <Chip icon={<span className={`size-2 rounded-full ${s?.uid ? 'bg-accent' : 'bg-[var(--neutral-8)]'}`} />}>{s ? (s.uid ? 'Identified' : 'Anonymous device') : ' '}</Chip>
            {s && (
              <Chip icon={<Calendar />}>
                {shortDate(s.first_seen, tz)} <span className="text-fg-4">to</span> {ago(s.last_seen)}
              </Chip>
            )}
            {country && <Chip icon={<span className="text-[13px] leading-none">{flag(country)}</span>}>{[s?.city_now, countryName(country)].filter(Boolean).join(', ')}</Chip>}
            {accounts.slice(0, 2).map((a) => (
              <Chip key={a.type + a.id} icon={<Avatar name={a.name || a.id} size="xs" square />} onClick={() => navigate(accountPath(project.id, a.type, a.id))}>
                {a.name || a.id}
              </Chip>
            ))}
          </Chips>
        </motion.div>

        {r.error && (
          <div className="mt-6">
            <ErrorNote error={r.error} />
          </div>
        )}

        <Section title="Overview">
          <dl className="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3">
            <Fact label="Visits" value={s ? Number(s.visits).toLocaleString() : ''} />
            <Fact label="Events" value={s ? Number(s.events).toLocaleString() : ''} />
            <Fact label="First seen" value={dateOf(s?.first_seen, tz)} />
            <Fact label="Came from" value={[s?.first_channel, s?.referrer].filter(Boolean).join(', ')} />
            <Fact label="First page" value={s?.first_page} />
            <Fact label="Device" value={[s?.device, s?.browser_now, s?.os_now].filter(Boolean).join(', ')} />
          </dl>
        </Section>

        {s && events.length > 0 && (
          <Section title="Activity">
            <Activity
              tz={tz}
              since={s.first_seen}
              chipsLabel="Show one kind of event"
              items={[...new Set(events.map((e) => e.event))]
                .map((ev) => ({ key: ev, label: eventLabel(ev), times: events.filter((e) => e.event === ev).map((e) => Date.parse(e.timestamp)) }))
                .sort((x, y) => y.times.length - x.times.length)
                .slice(0, 10)}
            />
          </Section>
        )}

        <PersonCohorts project={project} person={id} />
        <Section title="Recordings">
          <PersonRecordings project={project} person={id} />
        </Section>

        <Section title="Properties" count={props.length}>
          <Properties props={props} id={id} links={links} tz={tz} project={project} onChange={() => setTimeout(() => setRev((v) => v + 1), 6000)} />
        </Section>

        {accounts.length > 0 && (
          <Section title="Accounts" count={accounts.length}>
            <List>
              {accounts.map((a) => (
                <ListRow key={a.type + a.id} onClick={() => navigate(accountPath(project.id, a.type, a.id))}>
                  <Avatar name={a.name || a.id} size="sm" square />
                  <span className="truncate text-fg-1">{a.name || a.id}</span>
                  <span className="text-fg-4">{a.type}</span>
                  <span className="flex-1" />
                  <span className="tabular shrink-0 text-sm text-fg-3">
                    {Number(a.events).toLocaleString()} events, {ago(a.last_seen)}
                  </span>
                </ListRow>
              ))}
            </List>
          </Section>
        )}

        <Section title="Devices" count={devices.length} closed={!shared.length}>
          {shared.length > 0 && <p className="mb-3 text-md text-fg-3">{shared.length === 1 ? 'One device is' : `${shared.length} devices are`} shared. Its anonymous events stay with the first person to sign in.</p>}
          {devices.length ? (
            <List>
              {devices.map((d) => (
                <ListRow key={d.device_id}>
                  <span className="min-w-0 truncate font-mono text-base text-fg-1">{d.device_id}</span>
                  <span className="flex-1" />
                  {Number(d.users) > 1 && <span className="shrink-0 text-sm text-warning-text">{d.owner === id ? `shared with ${Number(d.users) - 1} more` : 'shared'}</span>}
                  <span className="shrink-0 text-sm text-fg-3">linked {dateOf(d.first_linked, tz)}</span>
                </ListRow>
              ))}
            </List>
          ) : (
            <EmptyState size="inline" art="fingerprint" title="No devices linked" body="A device links when someone signs in on it." />
          )}
        </Section>

        <Section
          title="Activity"
          count={s ? Number(s.events) : undefined}
          action={
            (r.data?.[5]?.length ?? 0) > 1 && (
              <CheckMenu
                label="Filters"
                icon={<ListFilter />}
                placeholder="Search events"
                options={(r.data?.[5] ?? []).map((k) => ({ id: k.event, label: k.event === '$pageview' ? 'Page views' : eventLabel(k.event), hint: Number(k.n).toLocaleString(), group: 'Events' }))}
                value={filter}
                onChange={(f) => (setFilter(f), setOffset(0), setOlder([]))}
              />
            )
          }
        >
          <Timeline events={events} tz={tz} more={(r.data?.[1]?.length ?? 0) > 200} onMore={() => (setOlder(events), setOffset(offset + 200))} />
        </Section>
      </div>
      <AnimatePresence>{linking && <LinkSearch project={project} keep={id} keepName={name || email} onClose={() => setLinking(false)} onDone={() => (setLinking(false), setTimeout(() => setRev((v) => v + 1), 6000))} />}</AnimatePresence>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * ACTIVITY LOG (people and accounts)
 *   no card: the log sits on the page; one rail down the left joins every row
 *   day rows     grey calendar disc + a day chip ("Today")
 *   event rows   a soft disc tinted by kind of event, then one
 *                sentence: who, did what, on a page chip, · time
 *   open a row   its properties drop in as a quote block under it
 * ───────────────────────────────────────────────────────── */

const KINDS: Record<string, { icon: typeof Eye; hue: string }> = {
  $pageview: { icon: Eye, hue: 'blue' },
  $pageleave: { icon: LogOut, hue: 'neutral' },
  $identify: { icon: LogIn, hue: 'green' },
  $groupidentify: { icon: Building2, hue: 'violet' },
}
const kindOf = (e: string) => KINDS[e] ?? (e.startsWith('$') ? { icon: Zap, hue: 'neutral' } : { icon: Zap, hue: 'orange' })

function Disc({ hue, children }: { hue: string; children: ReactNode }) {
  return (
    <span className="relative z-[1] flex size-7 shrink-0 items-center justify-center rounded-full [&_svg]:size-3.5" style={{ background: `var(--${hue}-3)`, color: `var(--${hue}-11)`, boxShadow: `inset 0 0 0 1px var(--${hue}-5)` }}>
      {children}
    </span>
  )
}

const dayName = (iso: string, tz: string) => {
  const key = (d: Date) => new Intl.DateTimeFormat('en-CA', { timeZone: tz }).format(d)
  const k = key(new Date(iso))
  if (k === key(new Date())) return 'Today'
  if (k === key(new Date(Date.now() - 86_400_000))) return 'Yesterday'
  return new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', timeZone: tz }).format(new Date(iso))
}

/** a rail row: the disc on the left, the line on to the next row under it */
function RailRow({ disc, last, children }: { disc: ReactNode; last: boolean; children: ReactNode }) {
  return (
    <li className="flex gap-3">
      <div className="flex w-7 shrink-0 flex-col items-center">
        {disc}
        {!last && <span aria-hidden className="my-1 min-h-2 w-px flex-1 bg-[var(--neutral-5)]" />}
      </div>
      <div className={`min-w-0 flex-1 ${last ? '' : 'pb-4'}`}>{children}</div>
    </li>
  )
}

function PageChip({ path }: { path: string }) {
  if (!path) return null
  return (
    <span className="inline-flex h-6 max-w-[260px] items-center rounded-[6px] bg-raised px-1.5 font-mono text-sm text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      <span className="truncate">{path}</span>
    </span>
  )
}

type LogItem<E> = { day: string } | { e: E; i: number }
function byDay<E extends { timestamp: string }>(events: E[], tz: string): LogItem<E>[] {
  const out: LogItem<E>[] = []
  let day = ''
  events.forEach((e, i) => {
    const d = dayName(e.timestamp, tz)
    if (d !== day) (out.push({ day: d }), (day = d))
    out.push({ e, i })
  })
  return out
}

function LogCard({ children }: { children: ReactNode }) {
  return <div>{children}</div>
}

export function Timeline({ events, tz, more, onMore }: { events: Ev[]; tz: string; more: boolean; onMore: () => void }) {
  const [open, setOpen] = useState<number | null>(null)
  const items = byDay(events, tz)
  const clock = (iso: string) => new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz }).format(new Date(iso))
  return (
    <div>
      <LogCard>
        {!events.length && <EmptyState size="inline" art="activity" title="No events" body="Nothing has happened here in this view." />}
        <ol>
          {items.map((it, n) => {
            const last = n === items.length - 1
            if ('day' in it)
              return (
                <RailRow
                  key={`d${n}`}
                  last={last}
                  disc={
                    <Disc hue="neutral">
                      <Calendar />
                    </Disc>
                  }
                >
                  <span className="inline-flex h-7 items-center rounded-[8px] bg-raised px-2.5 text-sm text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]">{it.day}</span>
                </RailRow>
              )
            const { e, i } = it
            const k = kindOf(e.event)
            const Icon = k.icon
            const on = open === i
            const props = Object.entries(json(e.props))
            return (
              <RailRow
                key={i}
                last={last}
                disc={
                  <Disc hue={k.hue}>
                    <Icon />
                  </Disc>
                }
              >
                <button aria-expanded={on} onClick={() => setOpen(on ? null : i)} className="group flex min-h-7 w-full flex-wrap items-center gap-x-1.5 gap-y-1 text-left text-md">
                  <span className={e.event.startsWith('$') ? 'text-fg-2' : 'font-medium text-fg-1'}>{eventLabel(e.event)}</span>
                  {e.pathname && e.event !== '$pageview' && e.event !== '$pageleave' && <span className="text-fg-3">on</span>}
                  <PageChip path={e.pathname} />
                  <span className="tabular text-fg-4">· {clock(e.timestamp)}</span>
                  {!e.user_id && <span className="rounded-[5px] bg-[var(--neutral-3)] px-1.5 text-xs leading-5 text-fg-3">before sign in</span>}
                  <ChevronRight className={`ml-auto size-3.5 shrink-0 text-fg-4 opacity-0 transition-[opacity,transform] duration-200 group-hover:opacity-100 ${on ? 'rotate-90 opacity-100' : ''}`} />
                </button>
                <AnimatePresence initial={false}>
                  {on && (
                    <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.26, ease: EASE }} className="overflow-hidden">
                      <dl className="mt-2 grid grid-cols-[minmax(110px,auto)_1fr] gap-x-6 gap-y-1 rounded-[8px] border-l-2 border-accent bg-surface py-2.5 pr-3 pl-3 text-base">
                        {props.length ? (
                          props.map(([key, value]) => (
                            <Fragment key={key}>
                              <dt className="truncate font-mono text-fg-4">{key}</dt>
                              <dd className="min-w-0 font-mono break-all text-fg-2">{val(value)}</dd>
                            </Fragment>
                          ))
                        ) : (
                          <dd className="text-fg-4">No properties</dd>
                        )}
                      </dl>
                    </motion.div>
                  )}
                </AnimatePresence>
              </RailRow>
            )
          })}
        </ol>
        {more && (
          <div className="mt-4 pl-10">
            <Button size="sm" onClick={onMore}>
              Show older
            </Button>
          </div>
        )}
      </LogCard>
    </div>
  )
}

/* properties: current values, when and by which event; linked ids can be unlinked */

type LinkRow = { id: number; from_user_id: string; to_user_id: string; created_at: string }

function useLinks(projectId: number, id: string, rev: number) {
  const [links, setLinks] = useState<LinkRow[]>([])
  useEffect(() => {
    api<{ links: LinkRow[] }>(`/api/projects/${projectId}/persons/links?user=${encodeURIComponent(id)}`)
      .then((r) => setLinks(r.links))
      .catch(() => setLinks([]))
  }, [projectId, id, rev])
  return links
}

function Properties({ props, id, links, tz, project, onChange }: { props: Prop[]; id: string; links: LinkRow[]; tz: string; project: Project; onChange: () => void }) {
  const [busy, setBusy] = useState<number | null>(null)
  const users = [...new Set(props.map((p) => p.user_id))]
  const unlink = async (l: LinkRow) => {
    setBusy(l.id)
    try {
      await del(`/api/projects/${project.id}/persons/links/${l.id}`)
      onChange()
    } finally {
      setBusy(null)
    }
  }
  const into = links.filter((l) => l.to_user_id === id)
  const outOf = links.find((l) => l.from_user_id === id)
  return (
    <div className="flex flex-col gap-6">
      {outOf && (
        <p className="rounded-[8px] bg-surface px-3.5 py-3 text-md text-fg-2">
          This id is linked into{' '}
          <button
            className="text-fg-1 underline decoration-[var(--neutral-7)] decoration-dotted underline-offset-4 transition-colors duration-[var(--dur-1)] hover-fine:decoration-current"
            onClick={() => navigate(personPath(project.id, outOf.to_user_id))}
          >
            {outOf.to_user_id}
          </button>
          , so its events show on that profile.
        </p>
      )}
      {into.length > 0 && (
        <section aria-label="Linked ids">
          <h2 className="mb-2 text-md text-fg-2">Linked into this person</h2>
          <DataTable
            caption="Linked ids"
            rows={into}
            rowKey={(l) => String(l.id)}
            columns={[
              { key: 'f', label: 'Id', width: '2fr', cell: (l) => <span className="font-mono text-base text-fg-1">{l.from_user_id}</span> },
              { key: 'w', label: 'Linked', cell: (l) => dateOf(l.created_at, tz, true) },
              {
                key: 'u',
                label: '',
                cell: (l) => (
                  <Button size="sm" leading={<Unlink />} disabled={busy === l.id} onClick={() => unlink(l)}>
                    {busy === l.id ? 'Unlinking' : 'Unlink'}
                  </Button>
                ),
              },
            ]}
          />
        </section>
      )}
      {!props.length && <EmptyState size="inline" art="segment" title="No properties yet" body="identify(id, traits) and $set add them." />}
      {users.map((u) => (
        <section key={u} aria-label={`Properties of ${u}`}>
          {users.length > 1 && <h2 className="mb-2 text-md text-fg-2">{u === id ? 'This id' : `From ${u}`}</h2>}
          <DataTable
            caption={`Properties of ${u}`}
            maxHeight={100_000}
            rows={props.filter((p) => p.user_id === u)}
            rowKey={(p) => p.key}
            columns={[
              { key: 'k', label: 'Property', width: '1.3fr', cell: (p) => <span className="font-mono text-base text-fg-2">{p.key}</span> },
              { key: 'v', label: 'Value', width: '1.6fr', cell: (p) => <span className="text-fg-1">{val(json(`{"v":${p.value}}`).v)}</span> },
              {
                key: 'w',
                label: 'Set',
                cell: (p) => (
                  <span className="text-fg-3" title={dateOf(p.set_at, tz, true)}>
                    {dateOf(p.set_at, tz)}
                  </span>
                ),
              },
              {
                key: 's',
                label: 'By',
                cell: (p) => (
                  <span className="text-fg-3">
                    {p.source_event === '$identify' ? 'identify' : p.source_event}
                    {p.mode === 'once' ? ', once' : ''}
                  </span>
                ),
              },
            ]}
          />
        </section>
      ))}
    </div>
  )
}

/* link from a profile: search for the other person */

function LinkSearch({ project, keep, keepName, onClose, onDone }: { project: Project; keep: string; keepName: string; onClose: () => void; onDone: () => void }) {
  const [q, setQ] = useState('')
  const [debounced, setDebounced] = useState('')
  const [picked, setPicked] = useState<{ id: string; name?: string } | null>(null)
  useEffect(() => {
    const t = setTimeout(() => setDebounced(q.trim()), 250)
    return () => clearTimeout(t)
  }, [q])
  const r = useQuery<[PersonRow[]]>(project.id, debounced.length >= 2 ? { kind: 'persons', search: debounced } : null)
  const found = (r.data?.[0] ?? []).filter((p) => p.id !== keep && Number(p.identified)).slice(0, 6)
  if (picked) return <LinkDialog project={project} choices={[{ id: keep, name: keepName }, picked]} onClose={onClose} onDone={onDone} />
  return (
    <>
      <motion.div className="fixed inset-0 z-40 bg-[oklch(from_var(--shadow-ink)_l_c_h/0.16)]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onClick={onClose} />
      <motion.div
        role="dialog"
        aria-modal="true"
        aria-label="Find the other person"
        initial={{ opacity: 0, scale: 0.97, y: 8, filter: 'blur(4px)' }}
        animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.3, ease: EASE } }}
        exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.14 } }}
        className="fixed top-[18vh] left-1/2 z-50 w-[min(480px,calc(100vw-32px))] -translate-x-1/2 rounded-[12px] bg-[var(--neutral-3)] p-[3px] pt-0 shadow-[0_24px_48px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.3),0_0_0_1px_var(--line)]"
        onKeyDown={(e) => e.key === 'Escape' && onClose()}
      >
        <header className="flex h-11 items-center pr-1.5 pl-3">
          <h2 className="flex-1 text-md text-fg-1">Link {keepName || keep} with</h2>
          <button onClick={onClose} aria-label="Close" className="hit flex size-8 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            <X className="size-4" />
          </button>
        </header>
        <div className="rounded-[9px] bg-panel p-3 shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi)]">
          <Input autoFocus aria-label="Search people" leading={<Search className="size-4 text-fg-4" />} value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search by id, email or name" />
          <ul className="mt-2 min-h-[120px]">
            {debounced.length < 2 && <li className="px-1 py-3 text-md text-fg-4">Type at least two letters.</li>}
            {r.loading && debounced.length >= 2 && (
              <li>
                <Loading size="inline" label="Searching" />
              </li>
            )}
            {r.data && debounced.length >= 2 && !found.length && <li className="px-1 py-3 text-md text-fg-4">Nobody identified matches that.</li>}
            {found.map((p) => {
              const pr = json(p.props)
              return (
                <li key={p.id}>
                  <button onClick={() => setPicked({ id: p.id, name: val(pr.name) })} className="flex h-11 w-full items-center gap-2.5 rounded-[7px] px-2 text-left text-md hover-fine:bg-hover">
                    <Avatar name={val(pr.name) || p.id} size="md" anonymous={!val(pr.name)} />
                    <span className="text-fg-1">{val(pr.name) || 'No name'}</span>
                    <span className="min-w-0 flex-1 truncate text-fg-4">{val(pr.email) || p.id}</span>
                    <ChevronRight className="size-4 text-fg-4" />
                  </button>
                </li>
              )
            })}
          </ul>
        </div>
      </motion.div>
    </>
  )
}

/* ── an account's profile ────────────────────────────── */

type AcctHead = { name: string | null; props: string | null; first_seen: string; last_seen: string; members: number; events: number }
type Member = { id: string; events: number; last_seen: string; identified: number; props: string | null }
type AcctEv = { timestamp: string; event: string; pathname: string; session_id: string; person: string }

function AccountProfile({ project, type, id }: { project: Project; type: string; id: string }) {
  const r = useQuery<[AcctHead[], Member[], AcctEv[], { t: string; value: number }[]]>(project.id, { kind: 'account', type, id })
  const tz = project.timezone
  const h = r.data?.[0]?.[0]
  const pr = json(h?.props)
  const members = r.data?.[1] ?? []
  const names = useMemo(() => new Map(members.map((m) => [m.id, json(m.props)])), [members])
  const nameOf = (pid: string) => val(names.get(pid)?.name) || pid
  const title = h?.name || id
  const weeks = (r.data?.[3] ?? []).map((w) => ({ t: new Date(w.t + 'T00:00:00Z').toISOString(), value: Number(w.value) }))
  const range = { from: weeks[0]?.t ?? new Date().toISOString(), to: new Date().toISOString(), timezone: tz }
  const plan = val(pr.plan)
  return (
    <div className="pb-24">
      <Crumbs
        project={project}
        trail={[
          { label: 'People', to: `/p/${project.id}/people` },
          { label: 'Accounts', to: `/p/${project.id}/people?tab=accounts` },
        ]}
        here={title}
        avatar={<Avatar name={title} size="xs" square />}
        loading={r.loading}
      />
      <div className={`${READING} pt-12`}>
        <motion.div initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.34, ease: EASE }}>
          <Avatar name={title} size="xl" square />
          <h1 className="mt-4 text-2xl leading-8 font-medium tracking-[-0.015em] text-balance text-fg-1">{title}</h1>
          <p className="mt-1 flex flex-wrap items-center gap-x-2 text-md text-fg-3">
            <span className="capitalize">{type}</span>
            <span className="text-fg-4" aria-hidden>
              ·
            </span>
            <span className="font-mono text-base text-fg-4">{id}</span>
          </p>
          {h && (
            <Chips>
              {plan && (
                <Chip icon={<span className="size-2 rounded-full bg-accent" />}>
                  <span className="capitalize">{plan}</span>
                </Chip>
              )}
              {money(pr.mrr) && (
                <Chip icon={<span className="text-xs text-fg-3">$</span>}>
                  {money(pr.mrr)} <span className="text-fg-4">a month</span>
                </Chip>
              )}
              <Chip icon={<User />}>
                {Number(h.members).toLocaleString()} {Number(h.members) === 1 ? 'member' : 'members'}
                {val(pr.seats) && <span className="text-fg-4"> of {val(pr.seats)} seats</span>}
              </Chip>
              <Chip icon={<Calendar />}>
                {shortDate(h.first_seen, tz)} <span className="text-fg-4">to</span> {ago(h.last_seen)}
              </Chip>
            </Chips>
          )}
        </motion.div>
        {r.error && (
          <div className="mt-6">
            <ErrorNote error={r.error} />
          </div>
        )}

        <Section title="Activity">
          <div className={`rounded-[10px] ${PANEL} px-3.5 pt-3 pb-2`}>
            <div className="text-sm text-fg-3">Members active each week, last 12 weeks</div>
            {weeks.length ? (
              <SmallChart rows={weeks} interval="week" tz={tz} range={range} label="Active members" height={200} />
            ) : (
              <EmptyState size="inline" art="linechart" title="Quiet for 12 weeks" body="Nobody here did anything in the last 12 weeks." />
            )}
          </div>
        </Section>

        {(r.data?.[2]?.length ?? 0) > 1 && h && (
          <Section title="Who is active when">
            <Activity
              tz={tz}
              since={h.first_seen}
              chipsLabel="Show one member"
              items={[...new Set((r.data?.[2] ?? []).map((e) => e.person))]
                .map((pid) => ({ key: pid, label: nameOf(pid), times: (r.data?.[2] ?? []).filter((e) => e.person === pid).map((e) => Date.parse(e.timestamp)) }))
                .sort((x, y) => y.times.length - x.times.length)
                .slice(0, 8)}
            />
          </Section>
        )}

        <Section title="Members" count={members.length}>
          <List>
            {members.map((m) => (
              <ListRow key={m.id} onClick={() => navigate(personPath(project.id, m.id))}>
                <Avatar name={nameOf(m.id)} size="sm" />
                <span className="truncate text-fg-1">{nameOf(m.id)}</span>
                <span className="hidden min-w-0 truncate text-fg-4 sm:inline">{val(names.get(m.id)?.email)}</span>
                <span className="flex-1" />
                {val(names.get(m.id)?.role) && <span className="shrink-0 text-sm text-fg-3 capitalize">{val(names.get(m.id)?.role)}</span>}
                <span className="tabular w-[92px] shrink-0 text-right text-sm text-fg-4">{ago(m.last_seen)}</span>
              </ListRow>
            ))}
          </List>
        </Section>

        <Section title="Properties" count={Object.keys(pr).length}>
          {Object.keys(pr).length ? (
            <DataTable
              caption="Properties"
              rows={Object.entries(pr)}
              rowKey={([k]) => k}
              columns={[
                { key: 'k', label: 'Property', cell: ([k]) => <span className="font-mono text-base text-fg-2">{k}</span> },
                { key: 'v', label: 'Value', width: '2fr', cell: ([k, v]) => <span className="text-fg-1">{k === 'mrr' ? money(v) : val(v)}</span> },
              ]}
            />
          ) : (
            <EmptyState size="inline" art="segment" title="No properties yet" body="group(type, id, traits) sets them." />
          )}
        </Section>

        <Section title="Recent events" count={r.data?.[2]?.length}>
          <AccountEvents events={r.data?.[2]?.slice(0, 200) ?? []} tz={tz} nameOf={nameOf} project={project} />
        </Section>
      </div>
    </div>
  )
}

/** who did what, on the same log as a person's activity */
function AccountEvents({ events, tz, nameOf, project }: { events: AcctEv[]; tz: string; nameOf: (id: string) => string; project: Project }) {
  if (!events.length) return <EmptyState size="inline" art="activity" title="No events yet" body="Events from anyone in this account show here." />
  const items = byDay(events, tz)
  const clock = (iso: string) => new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz }).format(new Date(iso))
  return (
    <LogCard>
      <ol>
        {items.map((it, n) => {
          const last = n === items.length - 1
          if ('day' in it)
            return (
              <RailRow
                key={`d${n}`}
                last={last}
                disc={
                  <Disc hue="neutral">
                    <Calendar />
                  </Disc>
                }
              >
                <span className="inline-flex h-7 items-center rounded-[8px] bg-raised px-2.5 text-sm text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]">{it.day}</span>
              </RailRow>
            )
          const { e, i } = it
          const k = kindOf(e.event)
          const Icon = k.icon
          const who = nameOf(e.person)
          return (
            <RailRow
              key={i}
              last={last}
              disc={
                <Disc hue={k.hue}>
                  <Icon />
                </Disc>
              }
            >
              <div className="flex min-h-7 flex-wrap items-center gap-x-1.5 gap-y-1 text-md">
                <button className="flex items-center gap-1.5 text-fg-1 hover-fine:underline hover-fine:decoration-dotted hover-fine:underline-offset-4" onClick={() => navigate(personPath(project.id, e.person))}>
                  <Avatar name={who} size="sm" />
                  {who}
                </button>
                <span className={e.event.startsWith('$') ? 'text-fg-3' : 'font-medium text-fg-1'}>{e.event === '$pageview' ? 'viewed' : e.event === '$identify' ? 'signed in on' : eventLabel(e.event)}</span>
                {e.pathname && e.event !== '$pageview' && e.event !== '$identify' && <span className="text-fg-3">on</span>}
                <PageChip path={e.pathname} />
                <span className="tabular text-fg-4">· {clock(e.timestamp)}</span>
              </div>
            </RailRow>
          )
        })}
      </ol>
    </LogCard>
  )
}

/** erase one person from their profile: everything goes, the ledger keeps the proof */
function EraseDialog({ open, project, id, device, name, onClose }: { open: boolean; project: Project; id: string; device: boolean; name: string; onClose: () => void }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  return (
    <Dialog
      open={open}
      title={`Erase ${name}?`}
      help="Their events, profile and links go. This can't be undone."
      tone="danger"
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="danger"
            leading={<Trash2 />}
            disabled={busy}
            onClick={async () => {
              setBusy(true)
              try {
                await api(`/api/projects/${project.id}/erasures`, { kind: device ? 'device_id' : 'user_id', subject: id, block_future: true })
                onClose()
                navigate(`/p/${project.id}/settings?tab=project`)
              } catch (e) {
                setErr(e as ApiError)
              } finally {
                setBusy(false)
              }
            }}
          >
            Erase
          </Button>
        </>
      }
    >
      {err && <ErrorNote error={err} />}
    </Dialog>
  )
}

/** the cohorts a person is in, on their profile */
function PersonCohorts({ project, person }: { project: Project; person: string }) {
  const r = useResource<{ cohorts: Cohort[] }>(`/api/projects/${project.id}/cohorts?person=${encodeURIComponent(person)}`)
  const list = r.data?.cohorts ?? []
  if (!list.length) return null
  return (
    <Section title="Cohorts" count={list.length}>
      <div className="flex flex-wrap gap-1.5">
        {list.map((c) => (
          <button
            key={c.id}
            type="button"
            onClick={() => navigate(`/p/${project.id}/people?tab=cohorts&cohort=${c.id}`)}
            className="press flex h-8 items-center gap-1.5 rounded-[8px] px-2.5 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] hover-fine:bg-pressed"
          >
            <Layers className="size-3.5 text-fg-3" />
            {c.name}
          </button>
        ))}
      </div>
    </Section>
  )
}
