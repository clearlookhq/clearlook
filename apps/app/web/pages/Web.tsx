import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { rowIcon, siteOf } from '../components/SourceIcon'
import { SendToAgent, type AgentFeature } from '../components/SendToAgent'
import { GoalSuggestions } from '../components/MakeGoal'
import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { ArrowRight, Check, CornerUpLeft, Download, Eye, Footprints, Image as ImageIcon, Link2, GitCommitHorizontal, Plus, Share2, StickyNote, Table2, Timer, TrendingDown, TrendingUp, Users, X, LineChart as LineIcon, LayoutGrid, ArrowUpRight, Target, Banknote, ChevronLeft, ChevronRight } from 'lucide-react'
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
import { CardButton } from '../components/sharecards/CardButton'
import { MilestonePrompt } from '../components/sharecards/Milestone'
import { cardFrom, openCard, useCards } from '../components/sharecards/open'
import { AddToDashboard } from '../components/AddToDashboard'
import { WebFunnelDialog, type WebFunnel } from '../components/WebFunnelDialog'
import { Button } from '@platform/ui/components/primitives'
import { DockLayout, hideCard, showCard, useDockLayout, useDockSlot, type DockCard } from '../components/DockLayout'
import { DotGlobe } from '../components/DotGlobe'
import { CardGallery, PreviewHead, PreviewRows, type GalleryCard, type GalleryGroup } from '../components/CardGallery'
import { Card, CardHeight } from '../components/Card'
import { ListRow } from '../components/Profile'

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
const REV_DIMS = new Set(['source', 'channel', 'referrer_domain', 'utm_source', 'utm_medium', 'utm_campaign', 'entry_page', 'pathname', 'country_code', 'region_code', 'city', 'device_type', 'browser', 'browser_version', 'os', 'screen', 'language', 'timezone'])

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
  const [gallery, setGallery] = useState(false)
  // Customise opens the card gallery; Done in the top bar ends customising
  const customise = (on: boolean) => (setCustomising(on), setGallery(on))

  return (
    <div className="pt-4 pb-36">
      <TopBar s={s} tz={project.timezone} onVisible={setTopVisible} project={project} customising={customising} onCustomise={customise} />
      <FilterDock s={s} show={!topVisible} />

      <div className="mx-auto max-w-[1120px] px-4 sm:px-8">
        {overview.error && <ErrorNote error={overview.error} />}

        <MilestonePrompt project={project} />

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
        <div className="mt-8 flex flex-wrap items-center justify-between gap-x-3 gap-y-2.5">
          <h2 className="min-w-0 text-md text-pretty text-fg-3 max-sm:basis-full">
            {revenueOn ? 'Revenue' : (METRICS.find((x) => x.id === s.metric) ?? METRICS[0]).label}
            <span className="text-fg-4"> · {presetLabel(s.preset)}, {revenueOn ? `per day, ${rev.data!.customers.toLocaleString()} paying ${rev.data!.customers === 1 ? 'customer' : 'customers'}` : daily ? 'per day' : isRolling(s.preset) ? 'each hour shows the 24 hours before it' : `per ${chartInterval(s.preset)}`}</span>
          </h2>
          <span className="flex items-center gap-2">
            {!shared && <CardButton project={project} start={revenueOn ? { type: 'revenue' } : cardFrom(onCard(s.metric), s.preset)} what="this chart" />}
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
          <OverviewCards project={project} card={card} filters={s.filters} customising={customising} gallery={gallery} setGallery={setGallery} />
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
// header 32, six rows of 44 with five 1px rules between, the pager 44 (exact px: the kit's spacing scale is not Tailwind's)
const CARD_BODY = 32 + 6 * 44 + 5 + 44
// Locations gets a row of its own, so the globe sits beside the list (Databuddy)
const DEFAULT_ROWS = [['now', 'sources'], ['stories'], ['contacts', 'reading'], ['revenue', 'pages'], ['stuck'], ['locations'], ['browsers', 'systems'], ['devices', 'languages'], ['speed', 'goals'], ['events', 'funnels']]

function OverviewCards({ project, card, filters, customising, gallery, setGallery }: { project: Project; card: { projectId: number; range: Range; filters: Filter[]; onPick: (f: Filter) => void }; filters: Filter[]; customising: boolean; gallery: boolean; setGallery: (on: boolean) => void }) {
  const canEdit = project.role !== 'viewer'
  const shared = useShare()
  const cards: DockCard[] = [
    { id: 'now', title: 'Right now', render: () => <RightNow projectId={project.id} filters={filters} /> },
    { id: 'sources', title: 'Sources', render: () => <Breakdown title="Sources" {...card} tabs={[{ id: 'source', label: 'Sources' }, { id: 'channel', label: 'Channels' }, { id: 'referrer_domain', label: 'Referrers' }, { id: 'utm_source', label: 'UTM' }, { id: 'utm_campaign', label: 'Campaigns' }]} /> },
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
          aside={(tab, rows, hovered, pick) => (tab === 'country_code' ? <DotGlobe rows={rows} focus={hovered} onPick={pick} /> : null)}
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
    // Databuddy keeps browsers and systems as cards of their own: each with its logos, all rows a page away
    { id: 'browsers', title: 'Browsers', render: () => <Breakdown title="Browsers" {...card} tabs={[{ id: 'browser', label: 'Browsers' }, { id: 'browser_version', label: 'Versions' }]} /> },
    { id: 'systems', title: 'Operating systems', render: () => <Breakdown title="Operating systems" {...card} tabs={[{ id: 'os', label: 'Systems' }]} /> },
    { id: 'devices', title: 'Devices', render: () => <Breakdown title="Devices" {...card} tabs={[{ id: 'device_type', label: 'Device' }, { id: 'screen', label: 'Screen' }]} /> },
    { id: 'stories', title: 'Last week', render: () => <StoriesCard projectId={project.id} /> },
    { id: 'contacts', title: 'Contacts', render: () => <ContactsCard {...card} /> },
    { id: 'reading', title: 'Reading', render: () => <ReadingCard {...card} /> },
    // never on a public share: its rows open recordings
    ...(shared ? [] : [{ id: 'stuck', title: 'Where people got stuck', render: () => <StuckCard {...card} /> }]),
    { id: 'speed', title: 'Page speed', render: () => <SpeedCard {...card} /> },
    { id: 'goals', title: 'Goals', render: () => <GoalsCard {...card} canEdit={canEdit} project={project} /> },
    { id: 'events', title: 'Events', render: () => <Breakdown title="Events" {...card} tabs={[{ id: 'event', label: 'Custom' }]} exclude={(k) => k.startsWith('$')} emptyHint="Custom events you send will list here." agent={canEdit ? 'events' : undefined} /> },
    { id: 'funnels', title: 'Funnels', render: () => <FunnelsCard {...card} canEdit={canEdit} /> },
    { id: 'revenue', title: 'Revenue by source', render: () => <RevenueCard projectId={project.id} range={card.range} /> },
  ]
  const { layout, set, reset } = useDockLayout(`web-layout:${project.id}`, cards, DEFAULT_ROWS)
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
              <Button size="sm" leading={<Plus />} onClick={() => setGallery(true)}>
                Cards
              </Button>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
      {/* every card the same height: a header row, six rows and the pager */}
      <CardHeight.Provider value={CARD_BODY}>
        <DockLayout cards={cards} layout={layout} onChange={set} editing={!shared && customising} />
      </CardHeight.Provider>
      {!shared && (
        <CardGallery
          open={gallery}
          cards={GALLERY}
          groups={GALLERY_GROUPS}
          hidden={layout.hidden}
          onToggle={(id, show) => set(show ? showCard(layout, id) : hideCard(layout, id))}
          onReset={reset}
          onClose={() => setGallery(false)}
        />
      )}
    </>
  )
}

/* ── the card gallery's catalogue: every Web card, its group, one line, a preview ── */
const GALLERY_GROUPS: GalleryGroup[] = [
  { id: 'traffic', label: 'Traffic', icon: <Footprints />, hue: 255 },
  { id: 'audience', label: 'Audience', icon: <Users />, hue: 25 },
  { id: 'performance', label: 'Performance', icon: <Timer />, hue: 50 },
  { id: 'conversions', label: 'Conversions', icon: <Target />, hue: 350 },
  { id: 'revenue', label: 'Revenue', icon: <Banknote />, hue: 150 },
]

const rowsOf = (dim: string, r: [string, string, number][]) => r.map(([label, value, share]) => ({ icon: rowIcon(dim, label), label, value, share }))

const GALLERY: GalleryCard[] = [
  {
    id: 'now',
    hue: 255,
    title: 'Right now',
    group: 'traffic',
    blurb: 'People on your site in the last five minutes, live.',
    keywords: 'live realtime visitors',
    preview: (
      <>
        <PreviewHead title="12 visitors" tabs={['Live']} />
        <svg viewBox="0 0 200 70" className="mt-2 h-[70px] w-full" preserveAspectRatio="none" aria-hidden>
          <path d="M0 55 C 20 50, 30 58, 50 45 S 80 30, 100 38 S 140 18, 160 24 S 190 10, 200 12" fill="none" stroke="var(--tint)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
          <path d="M0 55 C 20 50, 30 58, 50 45 S 80 30, 100 38 S 140 18, 160 24 S 190 10, 200 12 V70 H0Z" fill="var(--tint)" opacity="0.14" />
        </svg>
      </>
    ),
  },
  {
    id: 'sources',
    hue: 300,
    title: 'Sources',
    group: 'traffic',
    blurb: 'Where visitors come from: X, Google, Instagram and your campaigns.',
    keywords: 'referrers channels utm campaigns social',
    preview: (
      <>
        <PreviewHead title="Sources" tabs={['Sources', 'Channels']} />
        <PreviewRows rows={rowsOf('source', [['Direct', '3,654', 92], ['Google', '1,365', 52], ['X', '245', 26], ['Instagram', '210', 20]])} />
      </>
    ),
  },
  {
    id: 'pages',
    hue: 185,
    title: 'Pages',
    group: 'traffic',
    blurb: 'Your most visited pages, and where people enter and leave.',
    keywords: 'top entry exit paths',
    preview: (
      <>
        <PreviewHead title="Pages" tabs={['Top', 'Entered']} />
        <PreviewRows rows={rowsOf('pathname', [['/', '2,319', 90], ['/pricing', '1,597', 64], ['/signup', '1,435', 56], ['/blog', '946', 38]])} />
      </>
    ),
  },
  {
    id: 'locations',
    hue: 225,
    title: 'Locations',
    group: 'audience',
    blurb: 'Countries, regions and cities, with flags.',
    keywords: 'countries geo map cities',
    preview: (
      <>
        <PreviewHead title="Locations" tabs={['Countries', 'Cities']} />
        <PreviewRows rows={[['US', '1,769', 88], ['GB', '514', 40], ['NG', '467', 36], ['DE', '407', 30]].map(([cc, v, sh]) => ({ icon: <span className="text-[11px] leading-none">{flag(cc as string)}</span>, label: countryName(cc as string), value: v as string, share: sh as number }))} />
      </>
    ),
  },
  {
    id: 'browsers',
    hue: 205,
    title: 'Browsers',
    group: 'audience',
    blurb: 'Chrome, Safari, Firefox, and in-app browsers like Instagram and X, with their logos.',
    keywords: 'browser chrome safari firefox edge instagram in-app',
    preview: (
      <>
        <PreviewHead title="Devices" tabs={['Browser', 'OS']} />
        <PreviewRows rows={rowsOf('browser', [['Chrome', '2,521', 86], ['Mobile Safari', '1,451', 54], ['Instagram app', '391', 22], ['Firefox', '333', 18]])} />
      </>
    ),
  },
  {
    id: 'systems',
    hue: 270,
    title: 'Operating systems',
    group: 'audience',
    blurb: 'macOS, Windows, iOS, Android and Linux, with their logos.',
    keywords: 'os macos windows ios android linux',
    preview: (
      <>
        <PreviewHead title="Operating systems" tabs={['Systems']} />
        <PreviewRows rows={rowsOf('os', [['macOS', '2,017', 88], ['iOS', '1,451', 62], ['Windows', '1,384', 58], ['Android', '519', 24]])} />
      </>
    ),
  },
  {
    id: 'devices',
    hue: 25,
    title: 'Devices',
    group: 'audience',
    blurb: 'Desktop, phone or tablet, and the screen sizes people use.',
    keywords: 'browser os screen mobile desktop',
    preview: (
      <>
        <PreviewHead title="Devices" tabs={['Device', 'Screen']} />
        <PreviewRows rows={rowsOf('device_type', [['Desktop', '3,305', 90], ['Mobile', '1,665', 46], ['Tablet', '364', 12]])} />
      </>
    ),
  },
  {
    id: 'languages',
    hue: 85,
    title: 'Languages',
    group: 'audience',
    blurb: 'The languages and time zones your visitors use.',
    keywords: 'locale timezone',
    preview: (
      <>
        <PreviewHead title="Languages" tabs={['Languages', 'Time zones']} />
        <PreviewRows rows={[['English', '3,912', 90], ['French', '402', 24], ['Spanish', '318', 20], ['German', '201', 14]].map(([l, v, sh]) => ({ label: l as string, value: v as string, share: sh as number }))} />
      </>
    ),
  },
  {
    id: 'stories',
    hue: 280,
    title: 'Last week',
    group: 'traffic',
    blurb: 'What happened last week, in plain words: who reached out, what they read, what changed.',
    keywords: 'stories summary insights digest plain english weekly',
    preview: (
      <>
        <PreviewHead title="Last week" tabs={[]} />
        <div className="flex flex-col gap-2 px-3 pt-3 text-[10px] leading-4">
          {[['24 people reached out', '18 on WhatsApp. Most came from Instagram.'], ['41% read /pricing to the end', '120 reads.'], ['Google sent more visitors', '+32% on the week before.']].map(([t, d]) => (
            <div key={t}>
              <div className="text-fg-1">{t}</div>
              <div className="text-fg-3">{d}</div>
            </div>
          ))}
        </div>
      </>
    ),
  },
  {
    id: 'contacts',
    hue: 150,
    title: 'Contacts',
    group: 'conversions',
    blurb: 'Who tapped to WhatsApp, call, text or email you, and from which page and source.',
    keywords: 'whatsapp phone call email telegram messenger dm form leads contact',
    preview: (
      <>
        <PreviewHead title="38 contacts" tabs={['Channels', 'Sources']} />
        <PreviewRows rows={[{ label: 'WhatsApp', value: '24', share: 90 }, { label: 'Phone', value: '9', share: 34 }, { label: 'Email', value: '5', share: 19 }]} />
      </>
    ),
  },
  {
    id: 'reading',
    hue: 200,
    title: 'Reading',
    group: 'conversions',
    blurb: 'How far people read each page, and how many read to the end.',
    keywords: 'scroll depth read time on page engagement',
    preview: (
      <>
        <PreviewHead title="41% read to the end" tabs={['Pages']} />
        <PreviewRows rows={[{ label: '/pricing', value: '58%', share: 58 }, { label: '/blog/launch', value: '44%', share: 44 }, { label: '/about', value: '21%', share: 21 }]} />
      </>
    ),
  },
  {
    id: 'stuck',
    hue: 25,
    title: 'Where people got stuck',
    group: 'performance',
    blurb: 'Rage clicks, clicks that did nothing and quick backs, page by page, with the replays.',
    keywords: 'frustration rage dead clicks quick back bounce stuck errors replay ux',
    preview: (
      <>
        <PreviewHead title="Where people got stuck" tabs={['Pages']} />
        <PreviewRows rows={[{ label: 'Rage clicks on "Pay now"', value: '14', share: 80 }, { label: 'Went back to /pricing', value: '9', share: 52 }, { label: 'Clicks that did nothing', value: '4', share: 24 }]} />
      </>
    ),
  },
  {
    id: 'speed',
    hue: 50,
    title: 'Page speed',
    group: 'performance',
    blurb: 'Core Web Vitals from real visits, page by page.',
    keywords: 'web vitals lcp inp cls performance',
    preview: (
      <>
        <PreviewHead title="Page speed" tabs={['p75']} />
        <div className="flex items-center gap-3 px-3 pt-3">
          <svg viewBox="0 0 36 36" className="size-14 -rotate-90" aria-hidden>
            <circle cx="18" cy="18" r="15" fill="none" stroke="var(--neutral-4)" strokeWidth="3" />
            <circle cx="18" cy="18" r="15" fill="none" stroke="var(--tint)" strokeWidth="3" strokeLinecap="round" strokeDasharray="94.2" strokeDashoffset="8" />
          </svg>
          <div className="flex flex-1 flex-col gap-1.5 text-[10px] text-fg-3">
            {[['LCP', '1.8s'], ['INP', '96ms'], ['CLS', '0.04']].map(([k, v]) => (
              <span key={k} className="flex justify-between"><span>{k}</span><span className="tabular text-fg-1">{v}</span></span>
            ))}
          </div>
        </div>
      </>
    ),
  },
  {
    id: 'goals',
    hue: 350,
    title: 'Goals',
    group: 'conversions',
    blurb: 'The pages and events that count as a win, and how often people reach them.',
    keywords: 'conversions targets',
    preview: (
      <>
        <PreviewHead title="Goals" />
        <PreviewRows rows={[['Signed up', '8.4%', 70], ['Visited /pricing', '24%', 90], ['Paid', '2.1%', 30]].map(([l, v, sh]) => ({ label: l as string, value: v as string, share: sh as number }))} />
      </>
    ),
  },
  {
    id: 'events',
    hue: 275,
    title: 'Events',
    group: 'conversions',
    blurb: 'The custom events your site sends, counted.',
    keywords: 'custom tracking clicks',
    preview: (
      <>
        <PreviewHead title="Events" tabs={['Custom']} />
        <PreviewRows rows={[['signup_clicked', '1,204', 88], ['plan_selected', '642', 52], ['invite_sent', '311', 30], ['doc_opened', '190', 18]].map(([l, v, sh]) => ({ label: l as string, value: v as string, share: sh as number }))} />
      </>
    ),
  },
  {
    id: 'funnels',
    hue: 320,
    title: 'Funnels',
    group: 'conversions',
    blurb: 'Steps people take in order, and where they drop off.',
    keywords: 'drop off steps conversion',
    preview: (
      <>
        <PreviewHead title="Funnels" />
        <div className="flex h-[78px] items-end gap-2 px-3 pt-3">
          {[100, 64, 38, 21].map((h, i) => (
            <div key={i} className="flex flex-1 flex-col justify-end rounded-[4px] bg-[color-mix(in_oklab,var(--tint)_12%,var(--raised))]" style={{ height: '100%' }}>
              <div className="rounded-[4px]" style={{ height: `${h}%`, background: 'var(--tint)', opacity: 1 - i * 0.18 }} />
            </div>
          ))}
        </div>
      </>
    ),
  },
  {
    id: 'revenue',
    hue: 150,
    title: 'Revenue by source',
    group: 'revenue',
    blurb: 'The money each source brought in, from its first visit.',
    keywords: 'sales payments money stripe paystack',
    preview: (
      <>
        <PreviewHead title="Revenue by source" />
        <PreviewRows rows={rowsOf('source', [['Instagram', '₦420k', 88], ['Google', '₦310k', 64], ['X', '₦160k', 34], ['Direct', '₦130k', 26]])} />
      </>
    ),
  },
]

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

/** the chart's number if a card can show it, else visitors */
const onCard = (m: string) => (m === 'visits' || m === 'pageviews' ? m : 'visitors')

/* ── top bar: the controls where the page starts. When it scrolls
 *    out of view, the floating dock takes over (see below). ───── */

function TopBar({ s, tz, onVisible, project, customising, onCustomise }: { s: ReturnType<typeof useWebState>; tz: string; onVisible: (v: boolean) => void; project: Project; customising: boolean; onCustomise: (on: boolean) => void }) {
  const ref = useRef<HTMLDivElement>(null)
  const share = useShare()
  const [sharing, setSharing] = useState(false)
  const cards = useCards(project)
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
      {tz !== Intl.DateTimeFormat().resolvedOptions().timeZone && <span className="text-sm text-fg-4 max-sm:hidden">in {tz}</span>}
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
          {cards ? (
            <ActionMenu
              label="Share"
              text="Share"
              icon={<Share2 />}
              actions={[
                { id: 'card', label: 'Make a picture to post', icon: <ImageIcon />, run: () => openCard(cardFrom(onCard(s.metric), s.preset)) },
                { id: 'link', label: 'Share this page as a link', icon: <Link2 />, run: () => setSharing(true) },
              ]}
            />
          ) : (
            <Button size="sm" leading={<Share2 />} onClick={() => setSharing(true)}>
              Share
            </Button>
          )}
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
    <div className="pointer-events-none fixed inset-x-0 bottom-[calc(var(--dock-lift)+20px)] z-40 flex justify-center px-3 transition-[bottom] duration-300 ease-[cubic-bezier(0.32,0.72,0,1)]">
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
                  className={cn('press relative h-10 rounded-[12px] px-2.5 text-base transition-colors duration-[var(--dur-1)] sm:px-3', on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1')}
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
            <span className="select-none max-sm:sr-only">Compare</span>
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

/* ── visit stories: last week in plain words (the Monday email's findings) ── */
type Story = { Title: string; Detail: string; Link: string; Next: string }

function StoriesCard({ projectId }: { projectId: number }) {
  const r = useResource<{ headline: string; stories: Story[] }>(`/api/projects/${projectId}/stories`)
  const stories = r.data?.stories ?? []
  return (
    <Card label="Last week" title="Last week">
      {r.error && <ErrorNote error={r.error} />}
      {r.data && stories.length === 0 && <EmptyState size="inline" art="report" title="Nothing to tell yet" body="After a week of visits, what changed shows here in plain words, the same as your Monday email." />}
      {stories.length > 0 && (
        <div className="flex flex-col">
          {r.data?.headline && <p className="px-3.5 pt-3 pb-1 text-md text-fg-1">{r.data.headline}</p>}
          <ul className="flex flex-col px-3.5 pb-2">
            {stories.map((x) => (
              <li key={x.Title} className="flex flex-col gap-0.5 border-b border-[var(--neutral-4)] py-2.5 last:border-b-0">
                <span className="text-md text-fg-1">{x.Title}</span>
                {x.Detail && <span className="text-sm text-fg-3">{x.Detail}</span>}
                {x.Next && <span className="text-sm text-fg-4">{x.Next}</span>}
              </li>
            ))}
          </ul>
        </div>
      )}
    </Card>
  )
}

/* ── contacts and reading (script 0.4.0) ── */
const CHANNEL_NAMES: Record<string, string> = { whatsapp: 'WhatsApp', phone: 'Phone call', sms: 'Text message', email: 'Email', telegram: 'Telegram', messenger: 'Messenger', instagram: 'Instagram DM', x: 'X DM', viber: 'Viber', form: 'Contact form' }
type ContactRow = { key: string; contacts: number; visitors: number }

function BarRows({ rows, value, label, onPick }: { rows: { key: string; n: number }[]; value: (n: number) => string; label?: (k: string) => string; onPick?: (k: string) => void }) {
  const top = Math.max(1, ...rows.map((r) => r.n))
  return (
    <ul className="flex flex-col">
      {rows.map((r, i) => (
        <li key={r.key} className="border-b border-[var(--neutral-5)] last:border-0">
          <button
            type="button"
            disabled={!onPick}
            onClick={() => onPick?.(r.key)}
            className="group relative isolate flex h-[44px] w-full items-center gap-3 px-3.5 text-left transition-colors duration-[var(--dur-1)] enabled:hover-fine:bg-surface"
          >
            <span aria-hidden className="pointer-events-none absolute inset-[5px] -z-10">
              <motion.span className="block h-full rounded-[5px] bg-[var(--neutral-3)]" initial={{ width: '0%' }} animate={{ width: `${(100 * r.n) / top}%` }} transition={{ duration: 0.5, ease: EASE, delay: i * 0.02 }} />
            </span>
            <span className="min-w-0 flex-1 truncate text-md text-fg-2 group-enabled:group-hover:text-fg-1">{label ? label(r.key) : r.key}</span>
            <span className="tabular shrink-0 text-right text-md text-fg-2">{value(r.n)}</span>
          </button>
        </li>
      ))}
    </ul>
  )
}

const CONTACT_BY = [
  { id: 'channel', label: 'Channels' },
  { id: 'page', label: 'Pages' },
  { id: 'source', label: 'Sources' },
] as const

function ContactsCard(p: { projectId: number; range: Range; filters: Filter[]; onPick: (f: Filter) => void }) {
  const [by, setBy] = useState<(typeof CONTACT_BY)[number]['id']>('channel')
  const q = useQuery<[{ contacts: number; contacted: number; visitors: number }[], ContactRow[], ContactRow[], ContactRow[]]>(p.projectId, { kind: 'web_contacts', range: p.range, filters: p.filters })
  const t = q.data?.[0]?.[0]
  const rows = (by === 'channel' ? q.data?.[1] : by === 'page' ? q.data?.[2] : q.data?.[3]) ?? []
  const contacts = Number(t?.contacts ?? 0)
  const rate = t && Number(t.visitors) ? (100 * Number(t.contacted)) / Number(t.visitors) : 0
  return (
    <Card label="Contacts" title="Contacts" action={contacts > 0 ? <TextTabs items={CONTACT_BY.map((x) => ({ id: x.id, label: x.label }))} value={by} onChange={(v) => setBy(v as typeof by)} /> : undefined}>
      {q.error && <ErrorNote error={q.error} />}
      {q.data && contacts === 0 && (
        <EmptyState size="inline" art="linechart" title="No contacts yet" body="When a visitor taps a WhatsApp, phone, email or chat link, or sends a contact form, it shows here. Sites on script 0.4.0 or later count them on their own." />
      )}
      {contacts > 0 && t && (
        <div className="flex flex-col">
          <div className="flex items-end justify-between gap-3 px-3.5 pt-3 pb-2">
            <div>
              <div className="tabular text-2xl leading-8 font-medium tracking-[-0.01em] text-fg-1">{contacts.toLocaleString()}</div>
              <div className="text-sm text-fg-3">
                from {Number(t.contacted).toLocaleString()} {Number(t.contacted) === 1 ? 'visitor' : 'visitors'}
              </div>
            </div>
            <div className="text-right">
              <div className="tabular text-md text-fg-1">{rate < 10 ? rate.toFixed(1) : Math.round(rate)}%</div>
              <div className="text-sm text-fg-3">of visitors reached out</div>
            </div>
          </div>
          <BarRows
            rows={rows.slice(0, 6).map((r) => ({ key: r.key, n: Number(r.contacts) }))}
            value={(n) => n.toLocaleString()}
            label={by === 'channel' ? (k) => CHANNEL_NAMES[k] ?? k : undefined}
            onPick={by === 'page' ? (k) => p.onPick({ dimension: 'pathname', op: 'is', value: k }) : undefined}
          />
          <p className="px-3.5 pt-2 pb-3 text-sm text-fg-4">Only the channel is kept: never the number, the address or the message.</p>
        </div>
      )}
    </Card>
  )
}

type ReadRow = { key?: string; reads: number; read_to_end: number; depth: number; seconds: number; d25: number; d50: number; d75: number; d100: number }

function ReadingCard(p: { projectId: number; range: Range; filters: Filter[]; onPick: (f: Filter) => void }) {
  const q = useQuery<[ReadRow[], ReadRow[]]>(p.projectId, { kind: 'web_reading', range: p.range, filters: p.filters })
  const site = q.data?.[0]?.[0]
  const rows = q.data?.[1] ?? []
  const reads = Number(site?.reads ?? 0)
  return (
    <Card label="Reading" title="Reading">
      {q.error && <ErrorNote error={q.error} />}
      {q.data && reads === 0 && (
        <EmptyState size="inline" art="linechart" title="No reading yet" body="Sites on script 0.4.0 or later send how far each visitor scrolled and how long the page was open." />
      )}
      {reads > 0 && site && (
        <div className="flex flex-col">
          <div className="flex items-end justify-between gap-3 px-3.5 pt-3 pb-2">
            <div>
              <div className="tabular text-2xl leading-8 font-medium tracking-[-0.01em] text-fg-1">{Math.round(Number(site.read_to_end))}%</div>
              <div className="text-sm text-fg-3">read to the end</div>
            </div>
            <div className="flex gap-4 text-right">
              <div>
                <div className="tabular text-md text-fg-1">{Math.round(Number(site.depth))}%</div>
                <div className="text-sm text-fg-3">scrolled, on average</div>
              </div>
              <div>
                <div className="tabular text-md text-fg-1">{formatDuration(Number(site.seconds))}</div>
                <div className="text-sm text-fg-3">typical time</div>
              </div>
            </div>
          </div>
          {/* how many got past each quarter of the page */}
          <div className="grid grid-cols-4 gap-1.5 px-3.5 pb-3" aria-label="Share of readers past each quarter of the page">
            {(['d25', 'd50', 'd75', 'd100'] as const).map((k, i) => (
              <div key={k} className="flex flex-col gap-1">
                <div className="h-1.5 overflow-hidden rounded-full bg-[var(--neutral-4)]">
                  <motion.div className="h-full rounded-full bg-accent" initial={{ width: '0%' }} animate={{ width: `${Number(site[k])}%` }} transition={{ duration: 0.5, ease: EASE, delay: i * 0.04 }} />
                </div>
                <span className="tabular text-xs text-fg-3">{['¼', '½', '¾', 'End'][i]} · {Math.round(Number(site[k]))}%</span>
              </div>
            ))}
          </div>
          {rows.length ? (
            <BarRows rows={rows.slice(0, 6).map((r) => ({ key: String(r.key), n: Number(r.read_to_end) }))} value={(n) => `${Math.round(n)}%`} onPick={(k) => p.onPick({ dimension: 'pathname', op: 'is', value: k })} />
          ) : (
            <p className="px-3.5 pb-1.5 text-sm text-fg-4">Pages show here once each has 5 reads in this range.</p>
          )}
          <p className="px-3.5 pt-2 pb-3 text-sm text-fg-4">Read to the end: reached 90% of the page and stayed 15 seconds or more.</p>
        </div>
      )}
    </Card>
  )
}

/* ── where people got stuck: rage and dead clicks (replays), quick backs (pageviews) ── */
type StuckRow = { page: string; kind: 'rage' | 'dead' | 'quick_back'; target: string; what: string; visitors: number; times: number; errors: number; replays: string[] }

function StuckCard(p: { projectId: number; range: Range; filters: Filter[]; onPick: (f: Filter) => void }) {
  const q = useQuery<[StuckRow[]]>(p.projectId, { kind: 'web_stuck', range: p.range, filters: p.filters })
  const rules = useResource<{ enabled: boolean }>(`/api/projects/${p.projectId}/replay-settings`)
  const rows = q.data?.[0] ?? []
  const replaysOff = rules.data?.enabled === false
  // a row opens its newest recording; with none, it filters the dashboard to the page
  const open = (r: StuckRow) => (r.replays?.length ? navigate(`/p/${p.projectId}/replays/${r.replays[0]}`) : p.onPick({ dimension: 'pathname', op: 'is', value: r.page }))
  return (
    <Card label="Where people got stuck" title="Where people got stuck">
      {q.error && <ErrorNote error={q.error} />}
      {q.data && rows.length === 0 && (
        <EmptyState size="inline" art="linechart" title="No one got stuck" body={replaysOff ? 'Quick backs show here: a visitor who opens a page and goes straight back. Rage and dead clicks need replays on.' : 'Rage clicks, clicks that did nothing and quick backs show here.'} />
      )}
      {rows.length > 0 && (
        <div className="flex flex-col">
          <ul className="flex flex-col">
            {rows.slice(0, 6).map((r) => (
              <ListRow key={`${r.page} ${r.kind} ${r.target}`} onClick={() => open(r)}>
                <span className="min-w-0 flex-1 truncate">
                  <span className="text-fg-1">{r.page}</span>
                  <span className="ml-2 text-fg-3">{r.what}</span>
                </span>
                {r.replays?.length > 0 && (
                  <span className="shrink-0 text-sm text-fg-4">
                    {r.replays.length} {r.replays.length === 1 ? 'replay' : 'replays'}
                  </span>
                )}
                <span className="tabular shrink-0 text-right text-md text-fg-2" title="Visitors affected">
                  {Number(r.visitors).toLocaleString()}
                </span>
              </ListRow>
            ))}
          </ul>
          {replaysOff && <p className="px-3.5 pt-2 pb-3 text-sm text-fg-4">Rage and dead clicks need replays on.</p>}
        </div>
      )}
    </Card>
  )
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
              {/* the same 92px column as the ratings below, so the words line up */}
              <span className="flex w-[92px] shrink-0 items-center gap-1.5 pb-1 text-sm text-fg-3">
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
                  <span className="flex w-[92px] shrink-0 items-center gap-1.5 text-sm text-fg-3">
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

function GoalsCard(p: { project: Project; projectId: number; range: Range; filters: Filter[]; canEdit: boolean }) {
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
          {list.length > 0 && <CardButton project={p.project} start={cardFrom(`goal:${[...list].sort((a, b) => Number(byId.get(b.id)?.uniques ?? 0) - Number(byId.get(a.id)?.uniques ?? 0))[0].id}`, new URLSearchParams(location.search).get('range') ?? '7d')} what="this goal" />}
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
      {cur && !broken && !q.error && (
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
      <p className="mt-auto flex flex-wrap items-center gap-x-2 gap-y-1 border-t border-[var(--neutral-5)] px-3.5 py-2.5 text-sm text-fg-3">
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
      {err && <span className="text-danger-text">{err.message}</span>}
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
// the first column's heading in each panel
const HEAD: Record<string, string> = {
  source: 'Source', channel: 'Channel', referrer_domain: 'Referrer', utm_source: 'UTM source', utm_medium: 'UTM medium', utm_campaign: 'Campaign',
  pathname: 'Page', entry_page: 'Page', exit_page: 'Page', country_code: 'Country', region_code: 'Region', city: 'City',
  device_type: 'Device', browser: 'Browser', browser_version: 'Version', os: 'Operating system', screen: 'Screen', language: 'Language', timezone: 'Time zone',
}

type BRow = { key: string; visitors: number; pageviews?: number; total?: number; approx?: boolean }

/* ── a card's pager (after Cloudflare): ‹ › and "1 to 6 of 23 items"; the rows slide ── */
function Pager({ from, to, of, onPrev, onNext }: { from: number; to: number; of: number; onPrev?: () => void; onNext?: () => void }) {
  const btn = 'hit press flex size-7 items-center justify-center rounded-[7px] bg-raised text-fg-2 shadow-[0_0_0_1px_var(--neutral-6),0_1px_1px_oklch(from_var(--shadow-ink)_l_c_h/0.05)] transition-[color,box-shadow,opacity] duration-150 hover-fine:text-fg-1 hover-fine:shadow-[0_0_0_1px_var(--neutral-7),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.08)] disabled:pointer-events-none disabled:opacity-40'
  return (
    <div className="flex h-[44px] shrink-0 items-center gap-1.5 border-t border-[var(--neutral-5)] px-3">
      <button onClick={onPrev} disabled={!onPrev} aria-label="Previous rows" className={btn}>
        <ChevronLeft className="size-4" strokeWidth={1.75} />
      </button>
      <button onClick={onNext} disabled={!onNext} aria-label="Next rows" className={btn}>
        <ChevronRight className="size-4" strokeWidth={1.75} />
      </button>
      <span className="tabular ml-1.5 text-sm text-fg-3" aria-live="polite">
        <span className="font-medium text-fg-1">{from}</span> to <span className="font-medium text-fg-1">{to}</span> of <span className="font-medium text-fg-1">{of}</span> {of === 1 ? 'item' : 'items'}
      </span>
    </div>
  )
}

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
  /** something drawn beside the list on some tabs (the globe beside countries); hovered is the row under the pointer */
  aside?: (tab: string, rows: BRow[], hovered: string | null, pick: (key: string) => void) => React.ReactNode
}) {
  const [tab, setTab] = useState(p.tabs[0].id)
  // pages of rows (Cloudflare's pager): a page slides in from the side it was asked for
  const slot = useDockSlot()
  const per = slot?.maximised ? 15 : 6
  const [page, setPage] = useState(0)
  const [dir, setDir] = useState(1)
  const [hovered, setHovered] = useState<string | null>(null)
  const reduce = useReducedMotion()
  const share = useShare()
  const t = p.tabs.find((x) => x.id === tab)!
  const dim = t.filterAs ?? (tab as Dimension)
  const active = p.filters.find((f) => f.dimension === dim)
  // this card ignores its own filter, so its other rows stay visible and one click switches
  const q = useQuery<BRow[][]>(p.projectId, { kind: 'web_breakdown', range: p.range, dimension: tab, filters: p.filters.filter((f) => f !== active), limit: 60 })
  // the Revenue metric: what each row brought in, and its paying customers
  const rm = useContext(RevenueMode)
  const revTab = !!rm && REV_DIMS.has(tab)
  const rq = useRevenueBy(p.projectId, p.range, tab, rm?.tz ?? 'UTC', revTab)
  const cash = cashOf(rq.data?.currency ?? 'USD')
  const revRows: (BRow & { customers?: number })[] = (rq.data?.rows ?? []).filter((r) => !p.exclude?.(r.key)).slice(0, 60).map((r) => ({ key: r.key, visitors: r.revenue, customers: r.customers }))
  const rows: (BRow & { customers?: number })[] = rm ? revRows : (q.data?.[0] ?? []).filter((r) => !p.exclude?.(r.key))
  const top = Math.max(1, ...rows.map((r) => Number(r.visitors)))
  const pages = Math.max(1, Math.ceil(rows.length / per))
  const at = Math.min(page, pages - 1)
  const view = rows.slice(at * per, at * per + per)
  const go = (d: number) => (setDir(d), setPage(Math.max(0, Math.min(pages - 1, at + d))))
  const filterKey = JSON.stringify(p.filters)
  useEffect(() => setPage(0), [tab, filterKey, p.range.from, p.range.to, !!rm])
  const aside = !rm && rows.length > 0 ? p.aside?.(tab, rows, hovered, (key) => p.onPick({ dimension: dim, op: 'is', value: key })) : null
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
          {p.tabs.length > 1 && <TextTabs value={tab} onChange={(v) => setTab(v as Tab['id'])} items={p.tabs.map((x) => ({ id: x.id, label: x.label }))} />}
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
      <div className="@container/card flex min-h-0 flex-1">
      {aside && <div className="relative hidden w-[40%] max-w-[320px] shrink-0 border-r border-[var(--neutral-5)] bg-[var(--neutral-1)] @[480px]/card:block">{aside}</div>}
      <div className="@container/list flex min-w-0 flex-1 flex-col">
      {!rm && rows.length > 0 && (
        <div className="flex h-[32px] shrink-0 items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 text-xs text-fg-4">
          <span className="min-w-0 flex-1">{HEAD[tab] ?? t.label}</span>
          <span className="w-[64px] text-right">Visitors</span>
          {tab !== 'event' && <span className="hidden w-[56px] text-right @[400px]/list:block">Views</span>}
          <span className="w-[58px] text-right">Share</span>
        </div>
      )}
      <div className="relative min-h-0 flex-1 overflow-hidden">
      <AnimatePresence initial={false} custom={dir} mode="popLayout">
      <motion.ul
        key={`${tab}:${at}`}
        custom={dir}
        variants={{
          enter: (d: number) => (reduce ? { opacity: 0 } : { x: d * 32, opacity: 0, filter: 'blur(4px)' }),
          shown: { x: 0, opacity: 1, filter: 'blur(0px)' },
          leave: (d: number) => (reduce ? { opacity: 0 } : { x: d * -32, opacity: 0, filter: 'blur(4px)' }),
        }}
        initial="enter"
        animate="shown"
        exit="leave"
        transition={{ duration: 0.32, ease: EASE }}
        className="flex flex-col"
        onPointerLeave={() => setHovered(null)}
      >
        {view.map((r, i) => {
          const on = active?.value === r.key
          const icon = p.render ? null : rowIcon(tab, r.key)
          const site = siteOf(tab, r.key)
          const all = Number(r.total) || rows.reduce((a, x) => a + Number(x.visitors), 0) || 1
          return (
            <li key={r.key} className="border-b border-[var(--neutral-5)] last:border-0" onPointerEnter={() => setHovered(r.key)}>
              <button
                onClick={() => p.onPick({ dimension: dim, op: 'is', value: r.key })}
                aria-pressed={on}
                aria-label={on ? `Remove filter ${r.key}` : rm ? `Filter by ${r.key}, ${cash(r.visitors)} from ${r.customers ?? 0} customers` : `Filter by ${r.key}, ${r.visitors} ${r.visitors === 1 ? 'visitor' : 'visitors'}`}
                className={cn(
                  'group relative isolate flex h-[44px] w-full items-center gap-3 px-3.5 text-left transition-colors duration-[var(--dur-1)]',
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
                <span className={cn('flex min-w-0 flex-1 items-center gap-2.5 text-md transition-colors', on ? 'text-fg-1' : active ? 'text-fg-3 group-hover:text-fg-1' : 'text-fg-2 group-hover:text-fg-1')}>
                  {icon}
                  <span className="truncate">{p.render ? p.render(r.key, tab) : r.key}</span>
                  {site && (
                    <span
                      role="link"
                      onClick={(e) => (e.stopPropagation(), window.open(`https://${site}`, '_blank', 'noopener,noreferrer'))}
                      aria-label={`Open ${site}`}
                      title={`Open ${site}`}
                      className="flex size-5 shrink-0 items-center justify-center rounded-[5px] text-fg-4 opacity-0 transition-opacity duration-150 group-hover:opacity-100 hover-fine:bg-hover hover-fine:text-fg-1 focus-visible:opacity-100"
                    >
                      <ArrowUpRight className="size-3.5" strokeWidth={2} />
                    </span>
                  )}
                </span>
                {rm ? (
                  <span className="flex shrink-0 items-baseline gap-2">
                    <span className="tabular text-sm text-fg-4">{(r.customers ?? 0).toLocaleString()} {r.customers === 1 ? 'customer' : 'customers'}</span>
                    <span className={cn('tabular text-right text-md', on ? 'text-fg-1' : 'text-fg-2')}>{cash(r.visitors)}</span>
                  </span>
                ) : (
                  <>
                    <span className={cn('tabular w-[64px] shrink-0 text-right text-md', on ? 'text-fg-1' : 'text-fg-2')}>{r.approx ? '≈' : ''}{r.visitors.toLocaleString()}</span>
                    {/* custom events are not page views: no Views column there */}
                    {tab !== 'event' && <span className="tabular hidden w-[56px] shrink-0 text-right text-md text-fg-3 @[400px]/list:block">{r.pageviews != null ? Number(r.pageviews).toLocaleString() : ''}</span>}
                    <span className="flex w-[58px] shrink-0 justify-end">
                      <span className="tabular rounded-full bg-raised px-2 py-0.5 text-xs text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{((100 * Number(r.visitors)) / all).toFixed(1)}%</span>
                    </span>
                  </>
                )}
                {/* only the picked row carries a mark, so every row keeps 14px on both sides */}
                {on && (
                  <span className="relative -ml-1 flex size-4 shrink-0 items-center justify-center">
                    <Check className="size-3.5 text-accent-text transition-opacity group-hover:opacity-0" strokeWidth={2.25} />
                    <X className="absolute size-3.5 text-fg-2 opacity-0 transition-opacity group-hover:opacity-100" strokeWidth={2} />
                  </span>
                )}
              </button>
            </li>
          )
        })}
      </motion.ul>
      </AnimatePresence>
      </div>
      {rows.length > 0 && (
        <Pager from={at * per + 1} to={at * per + view.length} of={rows.length} onPrev={at > 0 ? () => go(-1) : undefined} onNext={at < pages - 1 ? () => go(1) : undefined} />
      )}
      </div>
      </div>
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
