import { AnimatePresence, motion } from 'motion/react'
import { SendToAgent, type AgentFeature } from '../components/SendToAgent'
import { GoalSuggestions } from '../components/MakeGoal'
import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { ArrowRight, Check, CornerUpLeft, Download, Eye, Footprints, GitCommitHorizontal, Plus, Share2, StickyNote, Table2, Timer, TrendingDown, TrendingUp, Users, X, LineChart as LineIcon, LayoutGrid, RotateCcw } from 'lucide-react'
import type { Filter, Dimension, GoalDef, Range, WebMetric } from '@platform/query'
import { cn } from '@platform/ui/components/cn'
import { Switch } from '@platform/ui/components/controls'
import { ActionMenu, PillSelect, TextTabs } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, useQuery, useResource, useShare, type ApiError, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { PRESETS, customDays, rangeFor, previous, formatDuration, presetLabel, type Preset } from '../lib/dates'
import { DateRange } from '../components/DateRange'
import { flag, countryName } from '../lib/geo'
import { TimeChart, type ChartMark, type ChartSeries } from '../components/TimeChart'
import { FilterChip } from '../components/FilterChip'
import { DataTable } from '../components/DataTable'
import { ChartCard } from '../components/ChartCard'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { EmptyState } from '../components/EmptyState'
import { FunnelColumns } from '../components/WebTile'
import { useLive } from '../lib/live'
import { GoalDialog } from '../components/GoalDialog'
import { ShareDialog } from '../components/ShareDialog'
import { AddToDashboard } from '../components/AddToDashboard'
import { WebFunnelDialog, type WebFunnel } from '../components/WebFunnelDialog'
import { Button } from '@platform/ui/components/primitives'
import { DockLayout, showCard, useDockLayout, type DockCard } from '../components/DockLayout'
import { Card } from '../components/Card'

/* ─────────────────────────────────────────────────────────
 * WEB (PRD 9.3 screen A)
 *
 *   sticky toolbar   range · compare · filter chips (always reachable)
 *   summary + five numbers on dotted rules; one drives the chart
 *   chart            full width, Liveline, previous period as a second line
 *   cards            right now · sources · pages · locations · devices · events
 *
 * A row you pick stays picked in its own card; pick it again,
 * or press its ×, to drop the filter without scrolling.
 * ───────────────────────────────────────────────────────── */

const METRICS: { id: WebMetric; label: string; format: (n: number) => string; better: 'up' | 'down' }[] = [
  { id: 'visitors', label: 'Visitors', format: (n) => Math.round(n).toLocaleString(), better: 'up' },
  { id: 'visits', label: 'Visits', format: (n) => Math.round(n).toLocaleString(), better: 'up' },
  { id: 'pageviews', label: 'Pageviews', format: (n) => Math.round(n).toLocaleString(), better: 'up' },
  { id: 'bounce_rate', label: 'Bounce rate', format: (n) => `${n.toFixed(1)}%`, better: 'down' },
  { id: 'visit_duration', label: 'Duration', format: formatDuration, better: 'up' },
]


type Overview = Record<WebMetric, number> & { approx?: boolean }

/** numbers divided by visits: with no visits they have no value, so they read "·", not 0 */
const RATIO = new Set<WebMetric>(['bounce_rate', 'visit_duration', 'views_per_visit'])
// ≈: visitors over days kept as daily sketches (each person once, within about 1%)
/* ── revenue as a metric (Databuddy PRD RV-6): one tile beside the five; picked, the chart shows
 * money per day and every panel shows what its rows brought in, with paying customers ── */

type Pick = WebMetric | 'revenue'
type RevDimRow = { key: string; revenue: number; customers: number; payments: number }
type RevBy = { currency: string; revenue: number; customers: number; payments: number; any_payment: boolean; rows: RevDimRow[] }
/** panels read this: set while the Web page's metric is Revenue */
const RevenueMode = createContext<{ tz: string } | null>(null)
// what revenue can be split by: the visitor's touch (source, campaign, landing page) or their first event
const REV_DIMS = new Set(['channel', 'referrer_domain', 'utm_source', 'utm_medium', 'utm_campaign', 'entry_page', 'pathname', 'country_code', 'region_code', 'city', 'device_type', 'browser', 'browser_version', 'os', 'screen', 'language', 'timezone'])

const cashOf = (cur: string) => (v: number) => {
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: cur, currencyDisplay: 'narrowSymbol', maximumFractionDigits: Math.abs(v) < 100 ? 2 : 0 }).format(v)
  } catch {
    return Math.round(v).toLocaleString()
  }
}
// tiles: short like the other numbers (₦1.02M, $8.4K); the full amount is in the chart and panels
const shortCash = (cur: string, v: number) => {
  try {
    return new Intl.NumberFormat(Math.abs(v) >= 10_000 ? 'en-US' : undefined, { style: 'currency', currency: cur, currencyDisplay: 'narrowSymbol', notation: Math.abs(v) >= 10_000 ? 'compact' : 'standard', maximumFractionDigits: Math.abs(v) >= 10_000 ? 2 : 0 }).format(v)
  } catch {
    return Math.round(v).toLocaleString()
  }
}
const dayIn = (iso: string, tz: string) => new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso))

function useRevenueBy(projectId: number, range: Range | undefined, dim: string, tz: string, on = true) {
  const qs = range ? new URLSearchParams({ dimension: dim, from: dayIn(range.from, tz), to: dayIn(new Date(Date.parse(range.to) - 1).toISOString(), tz), tz }) : null
  return useResource<RevBy>(on && qs ? `/api/projects/${projectId}/revenue/by?${qs}` : null)
}

const show = (m: (typeof METRICS)[number], row: { visits: number; approx?: boolean } & Partial<Record<WebMetric, number>>) =>
  RATIO.has(m.id) && !Number(row.visits) ? '·' : (m.id === 'visitors' && row.approx ? '≈' : '') + m.format(Number(row[m.id] ?? 0))

/** Compare stays off until someone turns it on; their choice is remembered on this device. */
const COMPARE_KEY = 'web.compare'
function rememberedCompare() {
  try {
    return localStorage.getItem(COMPARE_KEY) === '1'
  } catch {
    return false
  }
}
function setCompare(on: boolean) {
  try {
    localStorage.setItem(COMPARE_KEY, on ? '1' : '0')
  } catch {
    /* private mode: the address still holds it */
  }
  setParams({ compare: on ? '1' : '0' })
}

function useWebState(project: Project) {
  const loc = useLocation()
  const q = new URLSearchParams(loc.search)
  const preset = (PRESETS.some((p) => p.id === q.get('range')) || customDays(q.get('range') ?? '') ? q.get('range') : '7d') as Preset
  const compare = q.get('compare') === null ? rememberedCompare() : q.get('compare') === '1'
  const metric = (METRICS.some((m) => m.id === q.get('metric')) || q.get('metric') === 'revenue' ? q.get('metric') : 'visitors') as Pick
  const filters: Filter[] = q.getAll('f').flatMap((s) => {
    const [dimension, op, ...rest] = s.split(':')
    return dimension && op ? [{ dimension: dimension as Dimension, op: op as Filter['op'], value: rest.join(':') }] : []
  })
  const range = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone, loc.search])
  const setFilters = (fs: Filter[]) => {
    const p = new URLSearchParams(location.search)
    p.delete('f')
    for (const f of fs) p.append('f', `${f.dimension}:${f.op}:${f.value}`)
    history.replaceState(null, '', `${location.pathname}${p.size ? `?${p}` : ''}`)
    dispatchEvent(new Event('app:navigate'))
  }
  /** pick a row: add its filter, or remove it if it is already the active one */
  const toggle = (f: Filter) => {
    const same = filters.find((x) => x.dimension === f.dimension && x.value === f.value)
    setFilters(same ? filters.filter((x) => x !== same) : [...filters.filter((x) => x.dimension !== f.dimension), f])
  }
  return { preset, compare, metric, filters, range, setFilters, toggle }
}

export function WebPage({ project }: { project: Project }) {
  const s = useWebState(project)
  const prev = s.compare ? previous(s.range) : undefined
  // revenue: per day for the tile and the chart; the earlier period for the tile's change
  const rev = useRevenueBy(project.id, s.range, 'day', project.timezone)
  const revBefore = useRevenueBy(project.id, prev, 'day', project.timezone, !!prev && !!rev.data?.any_payment)
  const hasRevenue = !!rev.data?.any_payment
  const revenueOn = s.metric === 'revenue' && hasRevenue
  const overview = useQuery<Overview[][]>(project.id, { kind: 'web_overview', range: s.range, compare: prev, filters: s.filters })
  const cur = overview.data?.[0]?.[0]
  const old = overview.data?.[1]?.[0]
  const card = { projectId: project.id, range: s.range, filters: s.filters, onPick: s.toggle }
  const [view, setView] = useState<'chart' | 'table'>('chart')
  const daily = new URLSearchParams(useLocation().search).get('by') === 'day' && severalDays(s.preset)
  const shared = useShare()
  const [topVisible, setTopVisible] = useState(true)
  const [customising, setCustomising] = useState(false)

  return (
    <div className="pt-4 pb-36">
      <TopBar s={s} tz={project.timezone} onVisible={setTopVisible} project={project} customising={customising} onCustomise={setCustomising} />
      <FilterDock s={s} show={!topVisible} />

      <div className="mx-auto max-w-[1120px] px-4 sm:px-8">
        {overview.error && <ErrorNote error={overview.error} />}

        {/* the answer in one line, then the numbers */}
        <p className="mt-5 max-w-[760px] text-lg text-fg-2" aria-live="polite">
          {cur ? summary(cur, old) : '\u00a0'}
        </p>
        <div role="tablist" aria-label="Chart metric" className="dotted-rules mt-5 grid grid-cols-2 gap-x-6 gap-y-5 sm:grid-cols-3 lg:grid-cols-5">
          {/* five tiles: with revenue, Revenue takes Visits' place (Visitors says nearly the same) */}
          {METRICS.filter((m) => !(hasRevenue && m.id === 'visits' && s.metric !== 'visits')).map((m) => {
            const v = cur?.[m.id] ?? 0
            const p = old?.[m.id]
            const on = s.metric === m.id
            const noRatio = RATIO.has(m.id) && (!cur?.visits || !old?.visits)
            const change = p && !noRatio ? ((v - p) / p) * 100 : null
            const good = change === null ? null : Math.abs(change) < 0.5 ? null : m.better === 'up' ? change > 0 : change < 0
            return (
              <button key={m.id} role="tab" aria-selected={on} onClick={() => setParams({ metric: m.id })} className="group relative flex flex-col items-start rounded-sm pb-3 text-left outline-none focus-visible:shadow-[0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.2)]">
                <span className={cn('flex items-center gap-2 text-md transition-colors duration-[var(--dur-1)]', on ? 'text-fg-1' : 'text-fg-3 group-hover:text-fg-2')}>
                  {m.label}
                  <span aria-hidden className={cn('size-1.5 rounded-full bg-accent transition-[scale,opacity,filter] duration-200 ease-[cubic-bezier(0.2,0,0,1)] motion-reduce:transition-none', on ? 'scale-100 opacity-100 blur-0' : 'scale-25 opacity-0 blur-[4px]')} />
                </span>
                <span className={cn('tabular mt-1 text-[32px] leading-[38px] font-medium tracking-[-0.02em] transition-colors duration-[var(--dur-1)]', on ? 'text-fg-1' : 'text-fg-2')}>
                  {cur ? show(m, cur) : <span className="text-fg-4">·</span>}
                </span>
                <span className="mt-1.5 h-5">
                  {change !== null && (
                    <span
                      className={cn(
                        'tabular rounded-2xs px-1.5 py-px text-xs font-medium',
                        good === null ? 'bg-forecast-soft text-forecast-text' : good ? 'bg-positive-soft text-positive-text' : 'bg-danger-soft text-danger-text',
                      )}
                    >
                      {change >= 0 ? '+' : ''}
                      {Math.round(change)}%
                    </span>
                  )}
                </span>
                {on && <motion.span layoutId="metric-on" className="absolute right-6 bottom-0 left-0 h-[2px] rounded-full bg-fg-1" transition={{ type: 'spring', duration: 0.3, bounce: 0 }} />}
              </button>
            )
          })}
          {hasRevenue && rev.data && <RevenueTile now={rev.data} before={revBefore.data ?? undefined} on={revenueOn} />}
        </div>

        {/* chart header: what it shows, hourly or daily (ranges of several days), and chart or table */}
        <div className="mt-8 flex items-center justify-between">
          <h2 className="text-md text-fg-3">
            {revenueOn ? 'Revenue' : (METRICS.find((x) => x.id === s.metric) ?? METRICS[0]).label}
            <span className="text-fg-4"> · {presetLabel(s.preset)}, {revenueOn ? `per day, ${rev.data!.customers.toLocaleString()} paying ${rev.data!.customers === 1 ? 'customer' : 'customers'}` : daily ? 'per day' : isRolling(s.preset) ? 'each hour shows the 24 hours before it' : `per ${chartInterval(s.preset)}`}</span>
          </h2>
          <span className="flex items-center gap-2">
            {!shared && <AddToDashboard projectId={project.id} web={{ card: 'overview' }} />}
            {severalDays(s.preset) && !revenueOn && (
              <IconToggle
                value={daily ? 'day' : 'hour'}
                onChange={(v) => setParams({ by: v === 'day' ? 'day' : null })}
                items={[
                  { id: 'hour', label: 'Hourly' },
                  { id: 'day', label: 'Daily' },
                ]}
              />
            )}
            <IconToggle
              value={view}
              onChange={setView}
              items={[
                { id: 'chart', label: 'Chart', icon: <LineIcon /> },
                { id: 'table', label: 'Table', icon: <Table2 /> },
              ]}
            />
          </span>
        </div>
      </div>

      {revenueOn && rev.data ? (
        <RevenueChart data={rev.data} range={s.range} tz={project.timezone} view={view} />
      ) : (
        <MainChart daily={daily} view={view} canEdit={project.role !== 'viewer'} projectId={project.id} range={s.range} compare={prev} metric={s.metric === 'revenue' ? 'visitors' : s.metric} preset={s.preset} filters={s.filters} tz={project.timezone} />
      )}
      <ChartNotes projectId={project.id} range={s.range} tz={project.timezone} canEdit={project.role !== 'viewer'} />

      <div className="mx-auto mt-10 max-w-[1120px] px-4 sm:px-8">
        <RevenueMode.Provider value={revenueOn ? { tz: project.timezone } : null}>
          <OverviewCards project={project} card={card} filters={s.filters} customising={customising} />
        </RevenueMode.Provider>
      </div>
      <ImportedNote projectId={project.id} filtered={s.filters.length > 0} />
      <p className="mx-auto mt-8 max-w-[1120px] px-4 text-sm text-fg-4 sm:px-8">
        A visit ends after 30 minutes without activity. A bounce is a visit with one pageview and nothing else. Bots are left out. Times in {project.timezone}.{' '}
        <a href="https://db-ip.com" target="_blank" rel="noopener" className="underline decoration-[var(--neutral-6)] underline-offset-2 hover-fine:text-fg-2">IP geolocation by DB-IP</a>
      </p>
    </div>
  )
}

/* ── the cards under the chart, arranged by each person (DockLayout) ── */
const DEFAULT_ROWS = [['now', 'sources'], ['revenue', 'pages'], ['locations', 'devices'], ['speed', 'goals'], ['events', 'funnels']]

function OverviewCards({ project, card, filters, customising }: { project: Project; card: { projectId: number; range: Range; filters: Filter[]; onPick: (f: Filter) => void }; filters: Filter[]; customising: boolean }) {
  const canEdit = project.role !== 'viewer'
  const cards: DockCard[] = [
    { id: 'now', title: 'Right now', render: () => <RightNow projectId={project.id} filters={filters} /> },
    { id: 'sources', title: 'Sources', render: () => <Breakdown title="Sources" {...card} tabs={[{ id: 'channel', label: 'Channels' }, { id: 'referrer_domain', label: 'Referrers' }, { id: 'utm_source', label: 'UTM' }, { id: 'utm_campaign', label: 'Campaigns' }]} /> },
    { id: 'pages', title: 'Pages', render: () => <Breakdown title="Pages" {...card} tabs={[{ id: 'pathname', label: 'Top' }, { id: 'entry_page', label: 'Entered', filterAs: 'pathname' }, { id: 'exit_page', label: 'Exited', filterAs: 'pathname' }]} /> },
    {
      id: 'locations',
      title: 'Locations',
      render: () => (
        <Breakdown
          title="Locations"
          {...card}
          tabs={[{ id: 'country_code', label: 'Countries' }, { id: 'region_code', label: 'Regions' }, { id: 'city', label: 'Cities' }]}
          render={(k, dim) => (dim === 'country_code' ? <span className="flex items-center gap-2"><span className="text-[15px] leading-none">{flag(k)}</span>{countryName(k)}</span> : k)}
          emptyHint="Countries appear after your first visits."
          devNote="Countries come from the DB-IP Lite file built into the server, a file you set with GEO_MMDB_PATH, or a country header from a proxy you trust (such as CF-IPCountry). The IP is never stored."
        />
      ),
    },
    {
      id: 'languages',
      title: 'Languages',
      render: () => (
        <Breakdown
          title="Languages"
          {...card}
          tabs={[{ id: 'language', label: 'Languages' }, { id: 'timezone', label: 'Time zones' }]}
          render={(k, dim) => (dim === 'language' ? languageName(k) : k.replace(/_/g, ' '))}
          emptyHint="Sites on script 0.3.10 or later send languages and time zones."
        />
      ),
    },
    { id: 'devices', title: 'Devices', render: () => <Breakdown title="Devices" {...card} tabs={[{ id: 'device_type', label: 'Device' }, { id: 'browser', label: 'Browser' }, { id: 'browser_version', label: 'Version' }, { id: 'os', label: 'OS' }, { id: 'screen', label: 'Screen' }]} /> },
    { id: 'speed', title: 'Page speed', render: () => <SpeedCard {...card} /> },
    { id: 'goals', title: 'Goals', render: () => <GoalsCard {...card} canEdit={canEdit} /> },
    { id: 'events', title: 'Events', render: () => <Breakdown title="Events" {...card} tabs={[{ id: 'event', label: 'Custom' }]} exclude={(k) => k.startsWith('$')} emptyHint="Custom events you send will list here." agent={canEdit ? 'events' : undefined} /> },
    { id: 'funnels', title: 'Funnels', render: () => <FunnelsCard {...card} canEdit={canEdit} /> },
    { id: 'revenue', title: 'Revenue by source', render: () => <RevenueCard projectId={project.id} range={card.range} /> },
  ]
  const { layout, set, reset } = useDockLayout(`web-layout:${project.id}`, cards, DEFAULT_ROWS)
  const shared = useShare()
  return (
    <>
      <AnimatePresence initial={false}>
        {!shared && customising && (
          <motion.div
            initial={{ opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            exit={{ opacity: 0, height: 0 }}
            transition={{ duration: 0.2, ease: EASE }}
            className="overflow-hidden"
          >
            <div className="mb-3 flex flex-wrap items-center justify-end gap-2">
              <span className="hidden text-sm text-fg-4 lg:inline">Drag a card by its title to move it</span>
              <ActionMenu
                label="Hidden cards and reset"
                text="Cards"
                icon={<LayoutGrid />}
                actions={[
                  ...layout.hidden.map((h) => ({ id: `show-${h}`, label: `Show ${cards.find((c) => c.id === h)?.title ?? h}`, icon: <Eye />, run: () => set(showCard(layout, h)) })),
                  { id: 'reset', label: 'Reset the layout', icon: <RotateCcw />, run: reset },
                ]}
              />
            </div>
          </motion.div>
        )}
      </AnimatePresence>
      <DockLayout cards={cards} layout={layout} onChange={set} editing={!shared && customising} />
    </>
  )
}

/* ── revenue by source (revenue PRD 3.5): the money each source brought, first touch ── */
type RevRow = { source: string; revenue: number; customers: number; paid_via: Record<string, number> }
function RevenueCard({ projectId, range }: { projectId: number; range: Range }) {
  const q = new URLSearchParams({ from: range.from.slice(0, 10), to: range.to.slice(0, 10) })
  const r = useResource<{ currency: string; revenue: number; sources: RevRow[]; any_payment: boolean }>(`/api/projects/${projectId}/revenue/report?${q}`)
  const rows = (r.data?.sources ?? []).slice(0, 6)
  const top = Math.max(1, ...rows.map((x) => x.revenue))
  const cash = (v: number) => {
    try {
      return new Intl.NumberFormat(undefined, { style: 'currency', currency: r.data!.currency, currencyDisplay: 'narrowSymbol', maximumFractionDigits: 0 }).format(v)
    } catch {
      return Math.round(v).toLocaleString()
    }
  }
  return (
    <Card
      label="Revenue by source"
      title="Revenue by source"
      action={
        <button onClick={() => navigate(`/p/${projectId}/revenue`)} className="text-sm text-fg-3 transition-colors duration-150 hover-fine:text-fg-1">
          Open
        </button>
      }
    >
      {r.data && !r.data.any_payment && (
        <EmptyState size="inline" art="noresults" title="No payments yet" body="Connect Paystack or Stripe to see which sources bring paying customers.">
          <Button size="sm" onClick={() => navigate(`/p/${projectId}/revenue`)}>
            Connect payments
          </Button>
        </EmptyState>
      )}
      {r.data?.any_payment && !rows.length && <p className="px-3.5 py-4 text-sm text-fg-3">No confirmed payments in this range.</p>}
      <ul className="flex flex-col">
        {rows.map((x, i) => (
          <li key={x.source} className="border-b border-[var(--neutral-5)] last:border-0">
            <div className="relative isolate flex h-11 items-center gap-3 px-3.5">
              <span aria-hidden className="pointer-events-none absolute inset-[5px] -z-10">
                <motion.span className="block h-full rounded-[5px] bg-[var(--neutral-3)]" initial={{ width: 0 }} animate={{ width: `${(100 * x.revenue) / top}%` }} transition={{ duration: 0.5, ease: EASE, delay: i * 0.02 }} />
              </span>
              <span className="min-w-0 flex-1 truncate text-md text-fg-2">{x.source}</span>
              <span className="text-sm text-fg-4">{x.customers} paid</span>
              <span className="tabular w-24 text-right text-md text-fg-1">{cash(x.revenue)}</span>
            </div>
          </li>
        ))}
      </ul>
    </Card>
  )
}

/** Ranges of several days plot a rolling 24 hours at every hour: smooth, textured, and the head is a real number. */
function isRolling(p: Preset) {
  return p === '7d' || p === '30d' || p === 'mtd'
}

type Bucket = { t: string } & Record<WebMetric, number>

/** Rolling 24 hours at each hour: counts are summed, rates are weighted by visits. Drops the warm-up day. */
function roll(b: Bucket[]): Bucket[] {
  const out: Bucket[] = []
  for (let i = 24; i < b.length; i++) {
    const w = b.slice(i - 23, i + 1)
    const visits = w.reduce((a, x) => a + Number(x.visits), 0)
    const wavg = (k: WebMetric) => (visits ? w.reduce((a, x) => a + Number(x[k]) * Number(x.visits), 0) / visits : 0)
    out.push({
      t: b[i].t,
      visitors: w.reduce((a, x) => a + Number(x.visitors), 0),
      visits,
      pageviews: w.reduce((a, x) => a + Number(x.pageviews), 0),
      bounce_rate: Math.round(wavg('bounce_rate') * 10) / 10,
      visit_duration: Math.round(wavg('visit_duration')),
      views_per_visit: Math.round(wavg('views_per_visit') * 100) / 100,
    })
  }
  return out
}

/** Fine-grained points give the line real texture: minutes for live, hours up to a month, days beyond. */
/** "Tue 18 Nov, 14:00" across several days; the hour alone within one day. */
function timeLabel(t: string, interval: string, range: Range, tz: string) {
  const days = (Date.parse(range.to) - Date.parse(range.from)) / 86_400_000
  const d = new Date(t)
  const o: Intl.DateTimeFormatOptions =
    interval === 'day' || interval === 'week' || interval === 'month'
      ? { weekday: 'short', day: 'numeric', month: 'short' }
      : days > 1.5
        ? { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
        : { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
  return new Intl.DateTimeFormat('en-GB', { ...o, timeZone: tz }).format(d)
}

/** ranges of several days can show each day instead of rolling hours */
function severalDays(p: Preset) {
  const c = customDays(p)
  if (c) return (Date.parse(c.to) - Date.parse(c.from)) / 86_400_000 >= 2 && (Date.parse(c.to) - Date.parse(c.from)) / 86_400_000 <= 35
  return p === '7d' || p === '30d' || p === 'mtd'
}

function chartInterval(p: Preset) {
  const c = customDays(p)
  if (c) return (Date.parse(c.to) - Date.parse(c.from)) / 86_400_000 > 35 ? ('day' as const) : ('hour' as const)
  return p === '30m' ? ('minute' as const) : p === '12mo' ? ('day' as const) : ('hour' as const)
}

const visitors = (n: number) => `${n.toLocaleString()} ${n === 1 ? 'visitor' : 'visitors'}`

function summary(cur: Overview, old: Overview | undefined) {
  if (!old || !old.visitors) return `${visitors(cur.visitors)}, ${cur.pageviews.toLocaleString()} ${cur.pageviews === 1 ? 'pageview' : 'pageviews'}.`
  const ch = Math.round(((cur.visitors - old.visitors) / old.visitors) * 100)
  if (Math.abs(ch) > 300) return `${cur.visitors > old.visitors ? 'Up' : 'Down'} from ${visitors(old.visitors)} the period before.`
  return ch === 0 ? 'The same number of visitors as the period before.' : `${Math.abs(ch)}% ${ch > 0 ? 'more' : 'fewer'} visitors than the period before.`
}

/* ── top bar: the controls where the page starts. When it scrolls
 *    out of view, the floating dock takes over (see below). ───── */

function TopBar({ s, tz, onVisible, project, customising, onCustomise }: { s: ReturnType<typeof useWebState>; tz: string; onVisible: (v: boolean) => void; project: Project; customising: boolean; onCustomise: (on: boolean) => void }) {
  const ref = useRef<HTMLDivElement>(null)
  const share = useShare()
  const [sharing, setSharing] = useState(false)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    // the dock takes over only once the bar has gone off the top, never while any of it shows
    const io = new IntersectionObserver(([e]) => onVisible(e.isIntersecting || e.boundingClientRect.bottom > 0), { threshold: 0 })
    io.observe(el)
    return () => io.disconnect()
  }, [onVisible])
  return (
    <div ref={ref} className="mx-auto flex max-w-[1120px] flex-wrap items-center gap-2 px-4 pt-2 sm:px-8">
      <DateRange tz={tz} value={s.preset} onChange={(v) => setParams({ range: v })} options={PRESETS} />
      <AnimatePresence initial={false}>
        {s.filters.map((f) => (
          <FilterChip key={f.dimension} f={f} size={'md'} onRemove={() => s.setFilters(s.filters.filter((x) => x !== f))} />
        ))}
      </AnimatePresence>
      {s.filters.length > 1 && (
        <Button variant="ghost" onClick={() => s.setFilters([])}>
          Clear all
        </Button>
      )}
      <span className="flex-1" />
      {/* only worth saying when the project's clock is not yours */}
      {tz !== Intl.DateTimeFormat().resolvedOptions().timeZone && <span className="text-sm text-fg-4">in {tz}</span>}
      <label className="flex h-8 items-center gap-2 rounded-full pr-1 pl-2 text-base text-fg-2">
        <Switch size="sm" checked={s.compare} onChange={(e) => setCompare(e.target.checked)} aria-label="Compare with the previous period" />
        <span className="select-none">Compare</span>
      </label>
      {!share && (
        <Button size="sm" variant={customising ? 'primary' : undefined} leading={customising ? <Check /> : <LayoutGrid />} aria-pressed={customising} onClick={() => onCustomise(!customising)}>
          {customising ? 'Done' : 'Customise'}
        </Button>
      )}
      {!share && project.role !== 'viewer' && (
        <>
          <Button size="sm" leading={<Share2 />} onClick={() => setSharing(true)}>
            Share
          </Button>
          <ShareDialog open={sharing} projectId={project.id} onClose={() => setSharing(false)} />
        </>
      )}
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * FLOATING DOCK — STORYBOARD
 *
 *  Appears once the top bar has scrolled away (rises y 120% → 0),
 *  and tucks away again when the top bar comes back into view.
 *  A white bar floats at the bottom of the page, always in reach:
 *  the date range as quick segments, and Compare.
 *  When a filter is on, an accent band rises out from behind the
 *  bar and lists every filter as a chip with its own ×.
 *
 *    first filter   band slides up from behind the bar (y 100% → 0)
 *    add / remove   chips glide into place (layout spring)
 *    last removed   band tucks back down
 * ───────────────────────────────────────────────────────── */

const DOCK_RANGES: { id: Preset; label: string }[] = [
  { id: '30m', label: '30m' },
  { id: 'today', label: 'Today' },
  { id: '7d', label: '7d' },
  { id: '30d', label: '30d' },
  { id: 'mtd', label: 'MTD' },
  { id: '12mo', label: '12m' },
]

const EASE = [0.32, 0.72, 0, 1] as const

function FilterDock({ s, show }: { s: ReturnType<typeof useWebState>; show: boolean }) {
  const has = s.filters.length > 0
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-5 z-40 flex justify-center px-3">
      <AnimatePresence>
      {show && (
      <motion.div
        key="dock"
        initial={{ y: '140%', opacity: 0, filter: 'blur(4px)' }}
        animate={{ y: 0, opacity: 1, filter: 'blur(0px)', transition: { duration: 0.45, ease: EASE } }}
        exit={{ y: '140%', opacity: 0, transition: { duration: 0.24, ease: [0.4, 0, 1, 1] } }}
        className="pointer-events-auto flex max-w-full flex-col items-stretch"
        // one colour for the band and the ring around the bar, so they read as one piece
        style={{ ['--dock-tint' as string]: 'color-mix(in oklab, var(--accent) 24%, var(--raised))' }}
      >
        {/* the band: only when something is filtered */}
        <AnimatePresence initial={false}>
          {has && (
            <motion.div
              key="band"
              // the ring stretches up into the band: same tint, unrolled from the bar's top edge, no fade
              initial={{ clipPath: 'inset(100% 0 0 0 round 18px 18px 0 0)' }}
              animate={{ clipPath: 'inset(0% 0 0 0 round 18px 18px 0 0)', transition: { duration: 0.46, ease: EASE } }}
              exit={{ clipPath: 'inset(100% 0 0 0 round 18px 18px 0 0)', transition: { duration: 0.26, ease: [0.4, 0, 1, 1], delay: 0.06 } }}
              className="relative z-0 -mb-[18px] rounded-t-[18px] bg-[var(--dock-tint)] px-3 pt-2 pb-[26px] text-accent-text"
            >
              <motion.div
                className="flex flex-wrap items-center justify-center gap-1.5"
                initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
                animate={{ opacity: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.3, ease: EASE, delay: 0.16 } }}
                exit={{ opacity: 0, transition: { duration: 0.1 } }}
              >
                <span className="px-1 text-sm">Filtered by</span>
                <AnimatePresence initial={false} mode="popLayout">
                  {s.filters.map((f) => (
          <FilterChip key={f.dimension} f={f} size={'sm'} plain onRemove={() => s.setFilters(s.filters.filter((x) => x !== f))} />
        ))}
                </AnimatePresence>
                <button onClick={() => s.setFilters([])} className="px-1 text-sm underline decoration-[oklch(from_var(--accent)_l_c_h/0.5)] decoration-dotted underline-offset-4 hover-fine:decoration-solid">
                  Clear all
                </button>
              </motion.div>
            </motion.div>
          )}
        </AnimatePresence>

        {/* the bar */}
        <motion.div
          layout
          transition={{ duration: 0.36, ease: EASE }}
          className="relative z-10 flex items-center gap-1 rounded-[18px] bg-raised p-1.5 shadow-[0_0_0_3px_var(--dock-tint),0_12px_32px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.22),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.12)]"
        >
          <div role="radiogroup" aria-label="Date range" className="flex items-center">
            {DOCK_RANGES.map((r) => {
              const on = s.preset === r.id
              return (
                <button
                  key={r.id}
                  role="radio"
                  aria-checked={on}
                  onClick={() => setParams({ range: r.id })}
                  className={cn('press relative h-10 rounded-[12px] px-3 text-base transition-colors duration-[var(--dur-1)]', on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1')}
                >
                  {on && <motion.span layoutId="dock-range" className="absolute inset-0 rounded-[12px] bg-pressed" transition={{ duration: 0.32, ease: EASE }} />}
                  <span className="relative">{r.label}</span>
                </button>
              )
            })}
          </div>
          <span className="mx-1 h-6 w-px bg-line-strong" aria-hidden />
          <label className="flex h-10 items-center gap-2 rounded-[12px] pr-3 pl-2 text-base text-fg-2 hover-fine:bg-surface">
            <Switch size="sm" checked={s.compare} onChange={(e) => setCompare(e.target.checked)} aria-label="Compare with the previous period" />
            <span className="select-none">Compare</span>
          </label>
        </motion.div>
      </motion.div>
      )}
      </AnimatePresence>
    </div>
  )
}

/* ── main chart, full width, with a table alternative (PP-21) ── */

function MainChart(p: { daily?: boolean; view: 'chart' | 'table'; canEdit?: boolean; projectId: number; range: Range; compare?: Range; metric: WebMetric; preset: Preset; filters: Filter[]; tz: string }) {
  const view = p.view
  const interval = p.daily ? ('day' as const) : chartInterval(p.preset)
  const rolling = !p.daily && isRolling(p.preset)
  // rolling charts fetch one extra day first, so the first point already has 24 hours behind it
  const qRange = rolling ? { ...p.range, from: new Date(Date.parse(p.range.from) - 86_400_000).toISOString() } : p.range
  const q = useQuery<Bucket[][]>(p.projectId, { kind: 'web_buckets', range: qRange, compare: p.compare, interval, filters: p.filters })
  const m = METRICS.find((x) => x.id === p.metric)!
  const buckets = useMemo(() => (rolling ? roll(q.data?.[0] ?? []) : (q.data?.[0] ?? [])), [q.data, rolling])
  const prevBuckets = q.data?.[1]
  const cur = buckets.map((b) => ({ t: b.t, value: Number(b[p.metric]), visits: Number(b.visits) }))
  const prev = rolling ? undefined : prevBuckets?.map((b) => ({ t: b.t, value: Number(b[p.metric]), visits: Number(b.visits) }))
  const series: ChartSeries[] = [{ id: 'now', label: m.label, points: cur, tone: 'accent' }]
  const share = useShare()
  const rq = new URLSearchParams({ from: new Date(p.range.from).toISOString().slice(0, 19) + 'Z', to: new Date(p.range.to).toISOString().slice(0, 19) + 'Z' })
  // deploys, notes, outages, incidents and campaigns, drawn where they happened (DD-10)
  const ann = useResource<{ annotations: { kind: ChartMark['kind']; at: string; label: string; detail?: string; href?: string }[] }>(share ? null : `/api/projects/${p.projectId}/annotations?${rq}`)
  useEffect(() => {
    const on = () => ann.reload()
    window.addEventListener('clearlook:notes', on)
    return () => window.removeEventListener('clearlook:notes', on)
  }, [ann])
  const marks: ChartMark[] = (ann.data?.annotations ?? []).slice(-60).map((a) => ({ t: a.at, label: a.label, detail: a.detail, href: a.href, kind: a.kind }))
  const [hover, setHover] = useState<{ time: number; x: number; y: number } | null>(null)
  const box = useRef<HTMLDivElement>(null)
  // drag across the chart to note what happened there (people who can edit)
  const [drag, setDrag] = useState<{ from: number; to: number; x: number; width: number } | null>(null)
  const canNote = !share && p.canEdit
  return (
    <section className="mx-auto mt-2 max-w-[1120px] px-4 sm:px-8" aria-label={`${m.label} over time`}>
      {q.error && <ErrorNote error={q.error} />}
      {view === 'chart' ? (
        <div ref={box} className="relative">
          <TimeChart series={series} range={p.range} interval={interval} tz={p.tz} format={m.format} height={280} onHover={setHover} loading={!q.data && !q.error} marks={marks} onSelect={canNote ? (x) => setDrag(x) : undefined} />
          {drag && <DragNote projectId={p.projectId} from={drag.from} to={drag.to} tz={p.tz} x={drag.x} width={drag.width} onDone={() => setDrag(null)} />}
          <HoverCard hover={drag ? null : hover} buckets={buckets} metric={p.metric} interval={interval} rolling={rolling} tz={p.tz} width={box.current?.offsetWidth ?? 0} />
        </div>
      ) : (
        <DataTable
          caption={`${m.label} by ${interval}`}
          rows={cur.map((r, i) => ({ t: r.t, v: r.value, n: r.visits, b: prev?.[i]?.value, bn: prev?.[i]?.visits }))}
          rowKey={(r) => r.t}
          columns={[
            { key: 't', label: 'Time', width: '2fr', cell: (r) => timeLabel(r.t, interval, p.range, p.tz) },
            { key: 'v', label: m.label, cell: (r) => <span className="text-fg-1">{show(m, { visits: r.n, [m.id]: r.v })}</span> },
            ...(prev ? [{ key: 'b', label: 'Before', cell: (r: { b?: number; bn?: number }) => (r.b === undefined ? '' : show(m, { visits: r.bn ?? 0, [m.id]: r.b })) }] : []),
          ]}
        />
      )}
    </section>
  )
}

/** the Revenue tile: built exactly like the other five (label, number, change) */
function RevenueTile({ now, before, on }: { now: RevBy; before?: RevBy; on: boolean }) {
  const change = before && before.revenue ? ((now.revenue - before.revenue) / Math.abs(before.revenue)) * 100 : null
  const flat = change !== null && Math.abs(change) < 0.5
  return (
    <button role="tab" aria-selected={on} onClick={() => setParams({ metric: 'revenue' })} title={`${cashOf(now.currency)(now.revenue)} from ${now.customers.toLocaleString()} ${now.customers === 1 ? 'customer' : 'customers'}`} className="group relative flex flex-col items-start rounded-sm pb-3 text-left outline-none focus-visible:shadow-[0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.2)]">
      <span className={cn('flex items-center gap-2 text-md transition-colors duration-[var(--dur-1)]', on ? 'text-fg-1' : 'text-fg-3 group-hover:text-fg-2')}>
        Revenue
        <span aria-hidden className={cn('size-1.5 rounded-full bg-accent transition-[scale,opacity,filter] duration-200 ease-[cubic-bezier(0.2,0,0,1)] motion-reduce:transition-none', on ? 'scale-100 opacity-100 blur-0' : 'scale-25 opacity-0 blur-[4px]')} />
      </span>
      <span className={cn('tabular mt-1 text-[32px] leading-[38px] font-medium tracking-[-0.02em] transition-colors duration-[var(--dur-1)]', on ? 'text-fg-1' : 'text-fg-2')}>{shortCash(now.currency, now.revenue)}</span>
      <span className="mt-1.5 h-5">
        {change !== null && (
          <span className={cn('tabular rounded-2xs px-1.5 py-px text-xs font-medium', flat ? 'bg-forecast-soft text-forecast-text' : change > 0 ? 'bg-positive-soft text-positive-text' : 'bg-danger-soft text-danger-text')}>
            {change >= 0 ? '+' : ''}
            {Math.round(change)}%
          </span>
        )}
      </span>
      {on && <motion.span layoutId="metric-on" className="absolute right-6 bottom-0 left-0 h-[2px] rounded-full bg-fg-1" transition={{ type: 'spring', duration: 0.3, bounce: 0 }} />}
    </button>
  )
}

/** revenue per day across the range, every day shown, days without payments at zero */
function RevenueChart({ data, range, tz, view }: { data: RevBy; range: Range; tz: string; view: 'chart' | 'table' }) {
  const cash = cashOf(data.currency)
  const byDay = new Map(data.rows.map((r) => [r.key, r]))
  const points: { t: string; value: number; customers: number }[] = []
  for (let d = Date.parse(range.from); d < Date.parse(range.to) && points.length < 400; d += 86_400_000) {
    const k = dayIn(new Date(d).toISOString(), tz)
    if (points.length && points[points.length - 1].t.startsWith(k)) continue
    const r = byDay.get(k)
    points.push({ t: `${k} 00:00:00`, value: r?.revenue ?? 0, customers: r?.customers ?? 0 })
  }
  const series: ChartSeries[] = [{ id: 'revenue', label: 'Revenue', points, tone: 'accent' }]
  return (
    <section className="mx-auto mt-2 max-w-[1120px] px-4 sm:px-8" aria-label="Revenue over time">
      {view === 'chart' ? (
        <TimeChart series={series} range={range} interval="day" tz={tz} format={cash} height={280} />
      ) : (
        <DataTable
          caption="Revenue by day"
          rows={points}
          rowKey={(r) => r.t}
          columns={[
            { key: 't', label: 'Day', width: '2fr', cell: (r) => r.t.slice(0, 10) },
            { key: 'c', label: 'Customers', cell: (r) => r.customers.toLocaleString() },
            { key: 'v', label: 'Revenue', cell: (r) => <span className="text-fg-1">{cash(r.value)}</span> },
          ]}
        />
      )}
      <p className="mt-2 text-sm text-fg-4">Confirmed payments, net of refunds, credited to the visit that first brought each customer.</p>
    </section>
  )
}

/* ── shared card shell ──────────────────────────────────── */


/* ── goals (PRD 9.11): conversions, rate and revenue ─────────
 *   rows     in the order the goals were made; a tap edits one
 *   numbers  people who converted, the share of all visitors in the
 *            same range and filters, revenue when a goal names it
 * ───────────────────────────────────────────────────────── */

type GoalRow = { id: string; uniques: number; total: number; revenue: number | null }

/* ── page speed (Core Web Vitals) at a chosen percentile, an experience score, and a breakdown ──
 * score   the share of loads rated good for each metric, weighted FCP 15, LCP 30, INP 30, CLS 25
 *         (metrics a browser didn't report are left out and the rest re-weighted), 0 to 100
 * rows    FCP, LCP, INP, CLS, TTFB and FPS (higher is better), graded on web.dev's lines */
type Vitals = { key?: string; loads: number; lcp: number | null; inp: number | null; cls: number | null; fcp: number | null; ttfb: number | null; fps: number | null; good_fcp: number | null; good_lcp: number | null; good_inp: number | null; good_cls: number | null }
type VitalKey = 'fcp' | 'lcp' | 'inp' | 'cls' | 'ttfb' | 'fps'
const VITALS: { k: VitalKey; name: string; says: string; good: number; poor: number; higher?: boolean; fmt: (v: number) => string }[] = [
  { k: 'lcp', name: 'Largest paint', says: 'when the main content shows', good: 2500, poor: 4000, fmt: (v) => `${(v / 1000).toFixed(1)} s` },
  { k: 'inp', name: 'Response', says: 'the slowest reaction to a click or tap', good: 200, poor: 500, fmt: (v) => `${Math.round(v)} ms` },
  { k: 'cls', name: 'Layout shift', says: 'how much the page jumps while loading', good: 0.1, poor: 0.25, fmt: (v) => v.toFixed(2) },
  { k: 'fcp', name: 'First paint', says: 'when anything first shows', good: 1800, poor: 3000, fmt: (v) => `${(v / 1000).toFixed(1)} s` },
  { k: 'ttfb', name: 'Server response', says: 'when the first byte arrives', good: 800, poor: 1800, fmt: (v) => `${Math.round(v)} ms` },
  { k: 'fps', name: 'Smoothness', says: 'frames a second while it loads', good: 55, poor: 30, higher: true, fmt: (v) => `${Math.round(v)} fps` },
]
const grade = (v: number, good: number, poor: number, higher = false) =>
  (higher ? v >= good : v <= good) ? { word: 'Good', dot: 'var(--positive)' } : (higher ? v >= poor : v <= poor) ? { word: 'Needs work', dot: 'var(--warning)' } : { word: 'Poor', dot: 'var(--danger)' }
const WEIGHTS = { fcp: 15, lcp: 30, inp: 30, cls: 25 } as const
function experience(v: Vitals): number | null {
  let sum = 0, w = 0
  for (const [k, weight] of Object.entries(WEIGHTS) as [keyof typeof WEIGHTS, number][]) {
    const g = v[`good_${k}`]
    if (g == null) continue
    sum += Number(g) * weight
    w += weight
  }
  return w ? Math.round((sum / w) * 100) : null
}
const PERCENTILES = [50, 75, 90, 95, 99] as const
const SPEED_BY = [
  { id: 'pathname', label: 'Pages' },
  { id: 'country_code', label: 'Countries' },
  { id: 'region_code', label: 'Regions' },
  { id: 'city', label: 'Cities' },
  { id: 'browser', label: 'Browsers' },
] as const

/** "en-gb" as "British English"; anything the browser can't name stays as it came */
function languageName(code: string) {
  try {
    return new Intl.DisplayNames(['en'], { type: 'language' }).of(code) ?? code
  } catch {
    return code
  }
}

function SpeedCard(p: { projectId: number; range: Range; filters: Filter[] }) {
  const [pct, setPct] = useState<(typeof PERCENTILES)[number]>(75)
  const [by, setBy] = useState<(typeof SPEED_BY)[number]['id']>('pathname')
  const q = useQuery<[Vitals[], Vitals[]]>(p.projectId, { kind: 'web_vitals', range: p.range, filters: p.filters, percentile: pct, dimension: by })
  const site = q.data?.[0]?.[0]
  const rows = q.data?.[1] ?? []
  const score = site ? experience(site) : null
  const sg = score == null ? null : grade(score, 75, 50, true)
  const label = (k: string) => (by === 'country_code' ? `${flag(k)}  ${countryName(k)}` : k || '/')
  return (
    <Card
      label="Page speed"
      title="Page speed"
      action={<PillSelect size="sm" label="Percentile" value={String(pct)} options={PERCENTILES.map((x) => ({ id: String(x), label: `p${x}` }))} onChange={(v) => setPct(Number(v) as (typeof PERCENTILES)[number])} align="end" />}
    >
      {q.error && <ErrorNote error={q.error} />}
      {q.data && (!site || !Number(site.loads)) && (
        <EmptyState size="inline" art="linechart" title="No page speed yet" body="Sites using script 0.3.3 or later send it. Copy the current tag from Settings › Connect your site." />
      )}
      {site && Number(site.loads) > 0 && (
        <div className="flex flex-col px-3.5 pt-3 pb-3.5">
          {score != null && sg && (
            <div className="flex items-end justify-between gap-3 border-b border-[var(--neutral-4)] pb-3">
              <div>
                <div className="text-sm text-fg-3">Real experience score</div>
                <div className="tabular text-2xl leading-8 font-medium tracking-[-0.01em] text-fg-1">{score}</div>
              </div>
              <span className="flex items-center gap-1.5 pb-1 text-sm text-fg-3">
                <span className="size-2 rounded-full" style={{ background: sg.dot }} />
                {sg.word}
              </span>
            </div>
          )}
          <ul className="flex flex-col">
            {VITALS.map((m) => {
              const v = site[m.k]
              if (v == null) return null
              const g = grade(Number(v), m.good, m.poor, m.higher)
              return (
                <li key={m.k} className="flex items-center gap-3 border-b border-[var(--neutral-4)] py-2 last:border-b-0">
                  <span className="min-w-0 flex-1">
                    <span className="block text-md text-fg-1">{m.name}</span>
                    <span className="block text-sm text-fg-4">{m.says}</span>
                  </span>
                  <span className="tabular text-md text-fg-1">{m.fmt(Number(v))}</span>
                  <span className="flex w-[92px] items-center gap-1.5 text-sm text-fg-3">
                    <span className="size-2 rounded-full" style={{ background: g.dot }} />
                    {g.word}
                  </span>
                </li>
              )
            })}
          </ul>
          <div className="mt-4 mb-1 flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm text-fg-4">Slowest to show, by</span>
            <TextTabs items={SPEED_BY.map((x) => ({ id: x.id, label: x.label }))} value={by} onChange={(v) => setBy(v as typeof by)} />
          </div>
          {rows.length ? (
            <ul className="flex flex-col">
              {rows.slice(0, 6).map((r) => {
                const s = experience(r)
                return (
                  <li key={r.key} className="flex items-center gap-3 py-1.5 text-md">
                    <span className="min-w-0 flex-1 truncate text-fg-2">{label(String(r.key ?? ''))}</span>
                    {r.lcp != null && <span className="tabular text-fg-1">{(Number(r.lcp) / 1000).toFixed(1)} s</span>}
                    {s != null && <span className="tabular w-9 text-right text-sm text-fg-3" title="Experience score">{s}</span>}
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className="py-1.5 text-sm text-fg-4">Each needs 10 page loads in this range.</p>
          )}
          <p className="mt-3 text-sm text-fg-4">
            The {pct === 50 ? 'median' : `${pct}th percentile`} of {Number(site.loads).toLocaleString()} page {Number(site.loads) === 1 ? 'load' : 'loads'}, measured by visitors' browsers. Safari reports only some of these.
          </p>
        </div>
      )}
    </Card>
  )
}

function GoalsCard(p: { projectId: number; range: Range; filters: Filter[]; canEdit: boolean }) {
  const share = useShare()
  const goals = useResource<{ goals: GoalDef[] }>(share ? `/api/share/${share}/goals` : `/api/projects/${p.projectId}/goals`)
  const list = goals.data?.goals ?? []
  const q = useQuery<[GoalRow[], { visitors: number }[]]>(p.projectId, list.length ? { kind: 'web_goals', range: p.range, filters: p.filters, goals: list } : null)
  const [edit, setEdit] = useState<GoalDef | 'new' | null>(null)
  const byId = new Map((q.data?.[0] ?? []).map((r) => [r.id, r]))
  const visitors = Number(q.data?.[1]?.[0]?.visitors ?? 0)
  const money = list.some((g) => g.revenue_prop)
  const fmtMoney = (v: number, cur?: string) => {
    try {
      return new Intl.NumberFormat(undefined, { style: cur ? 'currency' : 'decimal', currency: cur || undefined, maximumFractionDigits: v >= 1000 ? 0 : 2 }).format(v)
    } catch {
      return v.toLocaleString()
    }
  }
  const csv = () => {
    const body = ['goal,converted,conversions,rate,revenue', ...list.map((g) => {
      const r = byId.get(g.id)
      const u = Number(r?.uniques ?? 0)
      return `"${g.name.replace(/"/g, '""')}",${u},${Number(r?.total ?? 0)},${visitors ? ((u / visitors) * 100).toFixed(2) : 0},${r?.revenue ?? ''}`
    })].join('\n')
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([body], { type: 'text/csv' }))
    a.download = 'goals.csv'
    a.click()
    URL.revokeObjectURL(a.href)
  }
  const cols = money ? 'grid-cols-[minmax(0,1fr)_64px_64px_84px]' : 'grid-cols-[minmax(0,1fr)_64px_64px]'
  return (
    <Card
      label="Goals"
      title="Goals"
      action={
        <span className="-mr-[9px] flex items-center">
          {p.canEdit && (
            <button onClick={() => setEdit('new')} aria-label="Add a goal" title="Add a goal" className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
              <Plus className="size-4" strokeWidth={1.75} />
            </button>
          )}
          {list.length > 0 && !share && <AddToDashboard projectId={p.projectId} web={{ card: 'goals' }} />}
          {list.length > 0 && (
            <button onClick={csv} aria-label="Download Goals as CSV" title="Download CSV" className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
              <Download className="size-3.5" strokeWidth={1.75} />
            </button>
          )}
        </span>
      }
    >
      {goals.data && !list.length && (
        <EmptyState size="inline" art="kpi" title="No goals yet" body="Count sign-ups, purchases or a thank-you page. Goals count past visits too.">
          {p.canEdit && <Button size="sm" leading={<Plus />} onClick={() => setEdit('new')}>Add a goal</Button>}
          {p.canEdit && !share && <GoalSuggestions projectId={p.projectId} taken={[]} onMade={goals.reload} />}
        </EmptyState>
      )}
      {q.error && <div className="p-3"><ErrorNote error={q.error} /></div>}
      {list.length > 0 && (
        <>
          <div className={cn('grid h-8 items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 text-xs text-fg-4', cols)}>
            <span>Goal</span>
            <span className="text-right">Converted</span>
            <span className="text-right">Rate</span>
            {money && <span className="text-right">Revenue</span>}
          </div>
          <ul className="flex flex-col">
            {list.map((g, i) => {
              const r = byId.get(g.id)
              const u = Number(r?.uniques ?? 0)
              return (
                <motion.li key={g.id} className="border-b border-[var(--neutral-5)] last:border-0" initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.25, delay: i * 0.02 }}>
                  <button
                    onClick={() => p.canEdit && setEdit(g)}
                    disabled={!p.canEdit}
                    aria-label={`${g.name}: ${u} converted${p.canEdit ? ', edit' : ''}`}
                    className={cn('group grid h-11 w-full items-center gap-3 px-3.5 text-left transition-colors duration-[var(--dur-1)] enabled:hover-fine:bg-surface', cols)}
                  >
                    <span className="min-w-0 truncate text-md text-fg-2 group-enabled:group-hover:text-fg-1">
                      {g.name}
                      {g.kind === 'path' && g.name !== g.match && <span className="ml-2 font-mono text-sm text-fg-4">{g.match}</span>}
                    </span>
                    <span className="tabular text-right text-md text-fg-2">{q.data ? u.toLocaleString() : '·'}</span>
                    <span className="tabular text-right text-sm text-fg-3">{!q.data ? '·' : visitors ? `${((u / visitors) * 100).toFixed(u / visitors < 0.1 ? 1 : 0)}%` : '·'}</span>
                    {money && <span className="tabular text-right text-sm text-fg-3">{g.revenue_prop && r?.revenue != null ? fmtMoney(Number(r.revenue), g.currency) : ''}</span>}
                  </button>
                </motion.li>
              )
            })}
          </ul>
        </>
      )}
      <GoalDialog open={edit !== null} projectId={p.projectId} goal={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onSaved={goals.reload} />
    </Card>
  )
}

/* ── funnels (PRD 9.11, WA-22) ──────────────────────────────
 *   steps    your goals in order, within one visit; each row has the
 *            visits, the share of the first step and a striped bar
 *   several  tabs, one per funnel; + adds one, a tap on the name edits
 * ───────────────────────────────────────────────────────── */

function FunnelsCard(p: { projectId: number; range: Range; filters: Filter[]; canEdit: boolean }) {
  const share = useShare()
  const root = share ? `/api/share/${share}` : `/api/projects/${p.projectId}`
  const goals = useResource<{ goals: GoalDef[] }>(`${root}/goals`)
  const funnels = useResource<{ funnels: WebFunnel[] }>(`${root}/web-funnels`)
  const [pick, setPick] = useState<string | null>(null)
  const [edit, setEdit] = useState<WebFunnel | 'new' | null>(null)
  const gs = goals.data?.goals ?? []
  const list = funnels.data?.funnels ?? []
  const cur = list.find((f) => f.id === pick) ?? list[0]
  const byId = new Map(gs.map((g) => [g.id, g]))
  const steps = (cur?.goal_ids ?? []).map((id) => byId.get(id)).filter((g): g is GoalDef => !!g)
  const broken = !!cur && steps.length !== cur.goal_ids.length
  const q = useQuery<[{ step: number; visits: number }[]]>(p.projectId, cur && !broken && steps.length >= 2 ? { kind: 'web_funnel', range: p.range, filters: p.filters, goals: steps } : null)
  const counts = steps.map((_, i) => Number(q.data?.[0]?.find((r) => Number(r.step) === i)?.visits ?? 0))
  const first = counts[0] ?? 0
  return (
    <Card
      label="Funnels"
      title="Funnels"
      action={
        <span className="flex items-center gap-3">
          {list.length > 1 && <TextTabs value={cur?.id ?? ''} onChange={setPick} items={list.map((f) => ({ id: f.id, label: f.name.length > 18 ? f.name.slice(0, 17) + '…' : f.name }))} />}
          {cur && !broken && !share && <span className="-mr-[9px]"><AddToDashboard projectId={p.projectId} web={{ card: 'funnel', funnel_id: cur.id, title: cur.name }} /></span>}
          {p.canEdit && gs.length >= 2 && (
            <button onClick={() => setEdit('new')} aria-label="Add a funnel" title="Add a funnel" className="hit press -mr-[9px] flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
              <Plus className="size-4" strokeWidth={1.75} />
            </button>
          )}
        </span>
      }
    >
      {goals.data && funnels.data && !list.length && (
        <EmptyState size="inline" art="funnel" title={gs.length < 2 ? 'Funnels use your goals' : 'No funnels yet'} body={gs.length < 2 ? 'Add two or more goals, then put them in order here.' : 'Put your goals in order to see where visits drop off.'}>
          {p.canEdit && gs.length >= 2 && <Button size="sm" leading={<Plus />} onClick={() => setEdit('new')}>Add a funnel</Button>}
        </EmptyState>
      )}
      {broken && <EmptyState size="inline" art="funnel" title="A step was removed" body="One of this funnel's goals was deleted. Edit the funnel to pick another." />}
      {q.error && <div className="p-3"><ErrorNote error={q.error} /></div>}
      {cur && !broken && (
        <div className="flex flex-1 flex-col px-3.5 pt-3 pb-3.5">
          <button onClick={() => p.canEdit && setEdit(cur)} disabled={!p.canEdit} className="group -mx-1 flex items-baseline justify-between gap-3 rounded-[6px] px-1 text-left enabled:hover-fine:bg-surface">
            <span className="tabular text-2xl leading-8 tracking-[-0.01em] text-fg-1">{q.data ? (first ? `${Math.round((100 * counts[counts.length - 1]) / first)}%` : '·') : '\u00a0'}</span>
            <span className="truncate text-sm text-fg-3 group-enabled:group-hover:text-fg-1">{cur.name}</span>
          </button>
          <p className="text-sm text-fg-3">of visits that start go all the way</p>
          {q.data && first > 0 ? (
            <FunnelColumns names={steps.map((g) => g.name)} counts={counts} />
          ) : q.data ? (
            <EmptyState size="inline" art="funnel" title="No one started this funnel" body="Nobody reached the first step in this range." />
          ) : null}
        </div>
      )}
      {/* goal funnels count visits; event funnels in Insights count people across visits */}
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 border-t border-[var(--neutral-5)] px-3.5 py-2.5 text-sm text-fg-3">
        <span>Steps are your goals, reached within one visit.</span>
        {!share && (
          <button onClick={() => navigate(`/p/${p.projectId}/insights?kind=funnels`)} className="group inline-flex items-center gap-1 text-fg-2 underline decoration-[var(--neutral-7)] decoration-dotted underline-offset-4 hover-fine:text-fg-1 hover-fine:decoration-solid">
            Build a funnel from any events
            <ArrowRight className="size-3.5 transition-transform duration-150 group-hover:translate-x-0.5" strokeWidth={1.75} />
          </button>
        )}
      </p>
      <WebFunnelDialog open={edit !== null} projectId={p.projectId} goals={gs} funnel={edit === 'new' ? null : edit} onClose={() => setEdit(null)} onSaved={(id) => (funnels.reload(), id && setPick(id))} />
    </Card>
  )
}

/* ── chart notes: moments the team marked ("Launched pricing page"), by hand or by an AI app ──
 *   shown     the notes inside the chosen range, oldest first, under the chart
 *   editors   add one for today (or a picked day), remove any
 * ───────────────────────────────────────────────────────── */
type ChartNote = { id: string; at: string; text: string; source: 'app' | 'ai'; by?: string }

/** the note box after a drag across the chart: what happened in that stretch */
function DragNote({ projectId, from, to, tz, x, width, onDone }: { projectId: number; from: number; to: number; tz: string; x: number; width: number; onDone: () => void }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const fmt = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz })
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!text.trim()) return
    setBusy(true)
    try {
      await api(`/api/projects/${projectId}/notes`, { text, at: new Date(Math.min(from * 1000, Date.now())).toISOString().slice(0, 19) + 'Z' })
      window.dispatchEvent(new Event('clearlook:notes'))
      onDone()
    } catch (x) {
      setErr(x as ApiError)
      setBusy(false)
    }
  }
  const left = Math.max(8, Math.min(x - 150, width - 308))
  return (
    <form
      onSubmit={save}
      onPointerDown={(e) => e.stopPropagation()}
      className="absolute top-6 z-20 flex w-[300px] flex-col gap-2 rounded-[12px] bg-panel p-3 shadow-[0_0_0_1px_var(--neutral-6),0_8px_24px_rgba(0,0,0,0.10)]"
      style={{ left }}
    >
      <p className="text-sm text-fg-3">
        {fmt.format(new Date(from * 1000))} to {fmt.format(new Date(to * 1000))}
      </p>
      <input autoFocus value={text} maxLength={140} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => e.key === 'Escape' && onDone()} placeholder="What happened here?" aria-label="Note" className="h-9 rounded-[8px] bg-panel px-2.5 text-[16px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] placeholder:text-fg-4 sm:text-sm" />
      <FormError error={err} />
      <div className="flex justify-end gap-1.5">
        <Button type="button" size="sm" variant="ghost" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" size="sm" variant="primary" disabled={busy || !text.trim()}>
          {busy ? 'Adding' : 'Add note'}
        </Button>
      </div>
    </form>
  )
}

function ChartNotes({ projectId, range, tz, canEdit }: { projectId: number; range: Range; tz: string; canEdit: boolean }) {
  const share = useShare()
  const q = new URLSearchParams({ from: new Date(range.from).toISOString().slice(0, 19) + 'Z', to: new Date(range.to).toISOString().slice(0, 19) + 'Z' })
  const r = useResource<{ notes: ChartNote[] }>(share ? null : `/api/projects/${projectId}/notes?${q}`)
  useEffect(() => {
    const on = () => r.reload()
    window.addEventListener('clearlook:notes', on)
    return () => window.removeEventListener('clearlook:notes', on)
  }, [r])
  const rel = useResource<{ releases: { version: string; at: string; commit_message?: string; url?: string; provider: string }[] }>(share ? null : `/api/projects/${projectId}/releases?${q}&environment=production`)
  const deploys = (rel.data?.releases ?? []).slice(0, 8).reverse()
  const [adding, setAdding] = useState(false)
  const [text, setText] = useState('')
  const [day, setDay] = useState(() => new Date().toISOString().slice(0, 10))
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  if (share) return null
  const list = r.data?.notes ?? []
  if (!list.length && !deploys.length && !canEdit) return null
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!text.trim()) return
    setBusy(true)
    setErr(null)
    try {
      const today = new Date().toISOString().slice(0, 10)
      await api(`/api/projects/${projectId}/notes`, { text, at: day === today ? '' : day })
      setText('')
      setAdding(false)
      r.reload()
      window.dispatchEvent(new Event('clearlook:notes'))
    } catch (x) {
      setErr(x as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const remove = async (id: string) => {
    setErr(null)
    try {
      await del(`/api/projects/${projectId}/notes/${id}`)
      r.reload()
      window.dispatchEvent(new Event('clearlook:notes'))
    } catch (x) {
      setErr(x as ApiError)
    }
  }
  const when = (iso: string) => new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', timeZone: tz })
  // a full commit id (what the script sends as data-release) reads as its first 7 characters
  const short = (v: string) => (/^[0-9a-f]{12,40}$/i.test(v) ? v.slice(0, 7) : v)
  return (
    <div className="mx-auto mt-3 flex max-w-[1120px] flex-wrap items-center gap-2 px-4 text-sm sm:px-8">
      {deploys.map((d) => {
        const body = (
          <>
            <GitCommitHorizontal className="size-3.5 shrink-0 text-fg-4" aria-hidden />
            <span className="tabular-nums text-fg-3">{when(d.at)}</span>
            <span className="truncate font-mono text-[12px] text-fg-1">{short(d.version)}</span>
            {d.commit_message && <span className="truncate text-fg-3">{d.commit_message}</span>}
          </>
        )
        const cls = 'inline-flex max-w-full items-center gap-1.5 rounded-full py-1 pr-2.5 pl-2.5 text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]'
        return d.url ? (
          <a key={d.version} href={d.url} target="_blank" rel="noopener noreferrer" title={`Deploy ${d.version}`} className={cls + ' hover-fine:bg-[var(--neutral-2)]'}>
            {body}
          </a>
        ) : (
          <span key={d.version} title={`Deploy ${d.version}`} className={cls}>
            {body}
          </span>
        )
      })}
      {list.map((n) => (
        <span key={n.id} className="group inline-flex max-w-full items-center gap-1.5 rounded-full bg-[var(--neutral-2)] py-1 pr-1.5 pl-2.5 text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          <StickyNote className="size-3.5 shrink-0 text-fg-4" aria-hidden />
          <span className="tabular-nums text-fg-3">{when(n.at)}</span>
          <span className="truncate text-fg-1">{n.text}</span>
          {n.source === 'ai' && <span className="text-fg-4">by an AI app</span>}
          {canEdit && (
            <button type="button" aria-label={`Remove the note ${n.text}`} onClick={() => remove(n.id)} className="relative flex size-5 items-center justify-center rounded-full text-fg-4 after:absolute after:-inset-2.5 hover-fine:bg-[var(--neutral-4)] hover-fine:text-fg-1">
              <X className="size-3" />
            </button>
          )}
        </span>
      ))}
      {canEdit &&
        (adding ? (
          <form onSubmit={save} className="flex flex-wrap items-center gap-2">
            <input type="date" value={day} max={new Date().toISOString().slice(0, 10)} onChange={(e) => setDay(e.target.value)} aria-label="Day" className="h-8 rounded-[8px] bg-panel px-2 text-[16px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] sm:text-sm" />
            <input autoFocus value={text} maxLength={140} onChange={(e) => setText(e.target.value)} onKeyDown={(e) => e.key === 'Escape' && setAdding(false)} placeholder="Launched pricing page" aria-label="Note" className="h-8 w-64 max-w-full rounded-[8px] bg-panel px-2.5 text-[16px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] placeholder:text-fg-4 sm:text-sm" />
            <Button type="submit" size="sm" variant="primary" disabled={busy || !text.trim()}>
              {busy ? 'Adding' : 'Add'}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setAdding(false)}>
              Cancel
            </Button>
          </form>
        ) : (
          <Button size="sm" variant="ghost" leading={<Plus />} onClick={() => setAdding(true)}>
            Add a note
          </Button>
        ))}
      {err && <span className="text-negative-text">{err.message}</span>}
    </div>
  )
}

/** says when imported history is in the numbers (PRD 9.13), and that filters leave it out */
function ImportedNote({ projectId, filtered }: { projectId: number; filtered: boolean }) {
  const share = useShare()
  const r = useResource<{ imports: { from: string; to: string; source: string; kind: string }[] }>(share ? null : `/api/projects/${projectId}/imports`)
  const list = (r.data?.imports ?? []).filter((x) => x.kind === 'daily' && x.to)
  if (!list.length) return null
  const last = list.map((x) => x.to).sort().at(-1)!
  const tools = [...new Set(list.map((x) => (x.source === 'ga4' ? 'Google Analytics' : 'Plausible')))].join(' and ')
  const day = new Date(last + 'T00:00:00Z').toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
  return (
    <p className="mx-auto mt-8 max-w-[1120px] px-4 text-sm text-fg-3 sm:px-8">
      {filtered
        ? `Imported ${tools} history is left out while a filter is on: it cannot be filtered the same way.`
        : `Includes ${tools} history to ${day}. Its visitors are summed per day.`}
    </p>
  )
}

/* ── right now: Liveline in real time ───────────────────── */

function RightNow({ projectId, filters }: { projectId: number; filters: Filter[] }) {
  // unfiltered, it reads the very answer the live chip in the top bar reads (one request, one
  // moment), so the two never disagree; a filter asks its own question
  const shared = useLive(filters.length ? null : projectId)
  const own = useQuery<[{ visitors: number }[], unknown, unknown, unknown, { t: string; value: number }[]]>(projectId, filters.length ? { kind: 'web_live', filters } : null, 10_000)
  const q = filters.length ? own : shared
  const now = Number(q.data?.[0]?.[0]?.visitors ?? 0)
  const pts = q.data?.[4] ?? []
  const range = useMemo(() => ({ from: new Date(Date.now() - 30 * 60_000).toISOString(), to: new Date().toISOString(), timezone: 'UTC' }), [q.data])
  return (
    <Card
      label="Right now"
      title={
        <span>
          <span className="tabular">{now}</span> {now === 1 ? 'visitor' : 'visitors'} <span className="font-normal text-fg-3">{filters.length ? 'matching your filters, last 5 minutes' : 'in the last 5 minutes'}</span>
        </span>
      }
      action={<span className="flex items-center gap-1.5 text-sm text-fg-3"><span className="size-1.5 animate-pulse rounded-full bg-positive motion-reduce:animate-none" />Live</span>}
    >
      <div className="relative min-h-[220px] flex-1 px-3.5 pt-3 pb-1">
        <TimeChart live compact series={[{ id: 'live', label: 'People per minute', points: pts, tone: 'accent' }]} range={range} interval="minute" tz={Intl.DateTimeFormat().resolvedOptions().timeZone} format={(n) => String(Math.round(n))} height="fill" />
      </div>
    </Card>
  )
}

/* ── breakdown card ─────────────────────────────────────── */

type Tab = { id: Dimension | 'entry_page' | 'exit_page'; label: string; filterAs?: Dimension }
type BRow = { key: string; visitors: number; approx?: boolean }

function Breakdown(p: {
  title: string
  projectId: number
  range: Range
  filters: Filter[]
  tabs: Tab[]
  onPick: (f: Filter) => void
  render?: (k: string, dim: string) => React.ReactNode
  emptyHint?: string
  /** a technical note for developers, behind a small disclosure under the empty state */
  devNote?: string
  exclude?: (k: string) => boolean
  /** an empty card offers to set its feature up with a coding agent */
  agent?: AgentFeature
}) {
  const [tab, setTab] = useState(p.tabs[0].id)
  const [more, setMore] = useState(false)
  const share = useShare()
  const t = p.tabs.find((x) => x.id === tab)!
  const dim = t.filterAs ?? (tab as Dimension)
  const active = p.filters.find((f) => f.dimension === dim)
  // this card ignores its own filter, so its other rows stay visible and one click switches
  const q = useQuery<BRow[][]>(p.projectId, { kind: 'web_breakdown', range: p.range, dimension: tab, filters: p.filters.filter((f) => f !== active), limit: more ? 50 : 6 })
  // the Revenue metric: what each row brought in, and its paying customers
  const rm = useContext(RevenueMode)
  const revTab = !!rm && REV_DIMS.has(tab)
  const rq = useRevenueBy(p.projectId, p.range, tab, rm?.tz ?? 'UTC', revTab)
  const cash = cashOf(rq.data?.currency ?? 'USD')
  const revRows: (BRow & { customers?: number })[] = (rq.data?.rows ?? []).filter((r) => !p.exclude?.(r.key)).slice(0, more ? 50 : 6).map((r) => ({ key: r.key, visitors: r.revenue, customers: r.customers }))
  const rows: (BRow & { customers?: number })[] = rm ? revRows : (q.data?.[0] ?? []).filter((r) => !p.exclude?.(r.key))
  const top = Math.max(1, ...rows.map((r) => Number(r.visitors)))
  // a quiet grey share bar behind each row: proportion at a glance, no colour meaning
  const csv = () => {
    const body = ['key,visitors', ...rows.map((r) => `"${String(r.key).replace(/"/g, '""')}",${r.visitors}`)].join('\n')
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([body], { type: 'text/csv' }))
    a.download = `${p.title.toLowerCase()}-${tab}.csv`
    a.click()
    URL.revokeObjectURL(a.href)
  }
  return (
    <Card
      label={p.title}
      title={p.title}
      action={
        <>
          {p.tabs.length > 1 && <TextTabs value={tab} onChange={(v) => (setTab(v as Tab['id']), setMore(false))} items={p.tabs.map((x) => ({ id: x.id, label: x.label }))} />}
          <span className="-mr-[9px] flex items-center">
            {!share && <AddToDashboard projectId={p.projectId} web={{ card: 'breakdown', dimension: tab }} />}
            <button onClick={csv} aria-label={`Download ${p.title} as CSV`} title="Download CSV" className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
              <Download className="size-3.5" strokeWidth={1.75} />
            </button>
          </span>
        </>
      }
    >
      {!rm && q.error && <div className="p-3"><ErrorNote error={q.error} /></div>}
      {rm && !revTab && <p className="px-3.5 py-4 text-sm text-pretty text-fg-3">Revenue isn’t split by {(p.tabs.find((x) => x.id === tab)?.label ?? 'this').toLowerCase()}. Pick another tab, or switch back to Visitors.</p>}
      {rm && revTab && rq.data && !rows.length && <p className="px-3.5 py-4 text-sm text-fg-3">No confirmed payments in this range.</p>}
      {!rm && !q.loading && !rows.length && !q.error && (
        <EmptyState size="inline" art="noresults" title="Nothing in this range" body={p.emptyHint ?? 'Try a longer date range.'}>
          {p.agent && !share && <SendToAgent projectId={p.projectId} feature={p.agent} compact />}
          {p.devNote && (
            <details className="group max-w-[340px] text-sm text-fg-4">
              <summary className="cursor-pointer list-none rounded-[6px] px-1.5 py-0.5 hover-fine:text-fg-2 [&::-webkit-details-marker]:hidden">For developers</summary>
              <p className="mt-1.5 text-pretty text-fg-3">{p.devNote}</p>
            </details>
          )}
        </EmptyState>
      )}
      <ul className="flex flex-col">
        {rows.map((r, i) => {
          const on = active?.value === r.key
          return (
            <motion.li
              key={r.key}
              className="border-b border-[var(--neutral-5)] last:border-0"
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              transition={{ duration: 0.25, delay: i * 0.02 }}
            >
              <button
                onClick={() => p.onPick({ dimension: dim, op: 'is', value: r.key })}
                aria-pressed={on}
                aria-label={on ? `Remove filter ${r.key}` : rm ? `Filter by ${r.key}, ${cash(r.visitors)} from ${r.customers ?? 0} customers` : `Filter by ${r.key}, ${r.visitors} ${r.visitors === 1 ? 'visitor' : 'visitors'}`}
                className={cn(
                  'group relative isolate flex h-11 w-full items-center gap-3 px-3.5 text-left transition-colors duration-[var(--dur-1)]',
                  on ? 'bg-accent-soft' : 'hover-fine:bg-surface',
                )}
              >
                <span aria-hidden className="pointer-events-none absolute inset-[5px] -z-10">
                  <motion.span
                    className="block h-full rounded-[5px]"
                    style={{ backgroundColor: on ? 'var(--neutral-4)' : 'var(--neutral-3)' }}
                    initial={{ width: '0%' }}
                    animate={{ width: `${(100 * Number(r.visitors)) / top}%` }}
                    transition={{ duration: 0.5, ease: EASE, delay: i * 0.02 }}
                  />
                </span>
                <span className={cn('min-w-0 flex-1 truncate text-md transition-colors', on ? 'text-fg-1' : active ? 'text-fg-3 group-hover:text-fg-1' : 'text-fg-2 group-hover:text-fg-1')}>
                  {p.render ? p.render(r.key, tab) : r.key}
                </span>
                {rm ? (
                  <span className="flex shrink-0 items-baseline gap-2">
                    <span className="tabular text-sm text-fg-4">{(r.customers ?? 0).toLocaleString()} {r.customers === 1 ? 'customer' : 'customers'}</span>
                    <span className={cn('tabular text-right text-md', on ? 'text-fg-1' : 'text-fg-2')}>{cash(r.visitors)}</span>
                  </span>
                ) : (
                  <span className={cn('tabular shrink-0 text-right text-md', on ? 'text-fg-1' : 'text-fg-2')}>{r.approx ? '≈' : ''}{r.visitors.toLocaleString()}</span>
                )}
                {/* only the picked row carries a mark, so every row keeps 14px on both sides */}
                {on && (
                  <span className="relative -ml-1 flex size-4 shrink-0 items-center justify-center">
                    <Check className="size-3.5 text-accent-text transition-opacity group-hover:opacity-0" strokeWidth={2.25} />
                    <X className="absolute size-3.5 text-fg-2 opacity-0 transition-opacity group-hover:opacity-100" strokeWidth={2} />
                  </span>
                )}
              </button>
            </motion.li>
          )
        })}
      </ul>
      {rows.length >= 6 && (
        <button onClick={() => setMore((m) => !m)} className="mt-auto h-10 border-t border-[var(--neutral-5)] text-sm text-fg-3 transition-colors hover-fine:bg-surface hover-fine:text-fg-1">
          {more ? 'Show fewer' : 'Show more'}
        </button>
      )}
    </Card>
  )
}

/* ─────────────────────────────────────────────────────────
 * HOVER CARD
 * Wherever the pointer is on the chart, every number for that
 * moment: a dark card with an icon, a label and a value per row,
 * a hairline, then how it compares with the same time a day
 * before. It glides after the pointer on a spring and flips
 * sides near the right edge. Not interactive: it never steals
 * the pointer from the chart.
 * ───────────────────────────────────────────────────────── */

const ROWS: { id: WebMetric; icon: React.ReactNode; tone: string }[] = [
  { id: 'visitors', icon: <Users />, tone: 'text-inverse-accent' },
  { id: 'visits', icon: <Footprints />, tone: 'text-[oklch(0.74_0.13_285)]' },
  { id: 'pageviews', icon: <Eye />, tone: 'text-[oklch(0.76_0.12_250)]' },
  { id: 'bounce_rate', icon: <CornerUpLeft />, tone: 'text-[oklch(0.78_0.14_60)]' },
  { id: 'visit_duration', icon: <Timer />, tone: 'text-[oklch(0.78_0.1_200)]' },
]

function HoverCard({ hover, buckets, metric, interval, rolling, tz, width }: {
  hover: { time: number; x: number; y: number } | null
  buckets: Bucket[]
  metric: WebMetric
  interval: string
  rolling: boolean
  tz: string
  width: number
}) {
  let i = -1
  if (hover && buckets.length) {
    let best = Infinity
    for (let k = 0; k < buckets.length; k++) {
      const d = Math.abs(Date.parse(buckets[k].t) / 1000 - hover.time)
      if (d < best) (best = d), (i = k)
    }
  }
  const b = i >= 0 ? buckets[i] : null
  const before = i >= 24 ? buckets[i - 24] : i >= 1 && !rolling ? buckets[i - 1] : null
  const m = METRICS.find((x) => x.id === metric)!
  const change = b && before && Number(before[metric]) && !(RATIO.has(metric) && (!Number(b.visits) || !Number(before.visits))) ? ((Number(b[metric]) - Number(before[metric])) / Number(before[metric])) * 100 : null
  const good = change === null ? null : m.better === 'up' ? change >= 0 : change <= 0
  const when = b
    ? new Intl.DateTimeFormat('en-GB', interval === 'day' ? { weekday: 'short', day: 'numeric', month: 'short', timeZone: tz } : { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz }).format(new Date(b.t))
    : ''
  return (
    <ChartCard
      hover={hover && b ? hover : null}
      width={width}
      title={when}
      note={rolling ? 'last 24 h' : undefined}
      rows={
        b
          ? ROWS.map((r) => {
              const x = METRICS.find((mm) => mm.id === r.id)!
              return { key: r.id, label: x.label, value: show(x, b), icon: r.icon, iconClass: r.tone, on: r.id === metric }
            })
          : []
      }
      footer={
        change !== null ? (
          <div className="flex h-8 items-center gap-2.5 px-2.5 text-base">
            <span className={cn('flex [&_svg]:size-4', good ? 'text-inverse-accent' : 'text-[oklch(0.72_0.16_25)]')}>{change >= 0 ? <TrendingUp /> : <TrendingDown />}</span>
            <span className="flex-1 text-inverse-fg-2">{rolling ? 'Same time yesterday' : 'Previous ' + interval}</span>
            <span className={cn('tabular', good ? 'text-inverse-accent' : 'text-[oklch(0.72_0.16_25)]')}>
              {change >= 0 ? '+' : ''}
              {Math.round(change)}%
            </span>
          </div>
        ) : undefined
      }
    />
  )
}
