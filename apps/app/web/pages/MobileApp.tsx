import { useEffect, useState, type ReactNode } from 'react'
import { motion } from 'motion/react'
import { Activity, AppWindow, Bug, Cpu, Download, Link2, Mail, MemoryStick, MessageSquare, Phone, Share, ShieldCheck, Signal, Smartphone, Snowflake, Tag, Timer, UsersRound, Wifi, WifiOff, Zap } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { PillSelect, TextTabs } from '@platform/ui/components/product'
import { CodeBlock, IconToggle } from '@platform/ui/components/patterns'
import { openCard, useCards } from '../components/sharecards/open'
import { api, ApiError, useResource, type Project } from '../lib/api'
import { flag } from '../lib/geo'
import { setParams, useLocation, navigate } from '../lib/router'
import { useSetup } from '../lib/setup'
import { BarChart } from '../components/BarChart'
import { Card } from '../components/Card'
import { Loading } from '../components/Loading'
import { DayBars, DayLine, MetricCard, changeOf } from '../components/MetricCards'
import { List, ListRow, Section } from '../components/Profile'
import { Empty, Foot, Head, Pill, ShareRow } from '../components/ShareTable'
import { rowIcon } from '../components/SourceIcon'
import { Line } from '../components/Stats'

/* ─────────────────────────────────────────────────────────
 * APP (mobile PRD M1): one page for an app's usage, screens,
 * people (as daily counts, never a person), crashes, contact
 * taps and setup. Until the first event arrives, setup leads.
 * ───────────────────────────────────────────────────────── */

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const EASE = [0.32, 0.72, 0, 1] as const
const RANGES = [
  { id: '7', label: 'Last 7 days' },
  { id: '30', label: 'Last 30 days' },
  { id: '90', label: 'Last 90 days' },
]
const TABS = [
  { id: 'overview', label: 'Overview' },
  { id: 'users', label: 'Users' },
  { id: 'screens', label: 'Screens' },
  { id: 'crashes', label: 'Crashes' },
  { id: 'contacts', label: 'Contacts' },
  { id: 'setup', label: 'Setup' },
]

type Row = { key: string; n: number; users?: number }
type Version = { version: string; users: number; crash_free: number | null; first_seen: string }
type PerDay = { date: string; active: number; installs: number; sessions: number; crash_free: number | null; freezes: number; crashes: number; session_ms: number }
type Overview = {
  per_day?: PerDay[]
  prev?: { user_days?: number; installs?: number; sessions?: number; crash_free?: number; crashes?: number; session_ms?: number; anrs?: number }
  days: number
  active_today: number
  user_days: number
  installs: number
  sessions: number
  session_ms: number
  crashes: number
  anrs: number
  crash_free?: number
  daily: Row[]
  screens: Row[]
  events: Row[]
  versions: Version[]
  models: Row[]
  os: Row[]
  ram: Row[]
  countries: Row[]
  network: Row[]
  contacts: Row[]
  contact_screens: Row[]
  retention: { day: string; installs: number; d1?: number; d7?: number; d30?: number }[]
}
type AppSetup = {
  apps: { id: number; platform: string; bundle_id: string; status: string; last_seen: string }[]
  upload_token_hint: string
  symbols: number
  checks: Record<string, boolean>
}

const pct = (v: number | null | undefined, digits = 0) => (v == null ? '–' : `${(v * 100).toFixed(digits)}%`)
const n = (v: number) => Math.round(v).toLocaleString()
const CHANNEL: Record<string, string> = { whatsapp: 'WhatsApp', phone: 'Phone call', sms: 'SMS', email: 'Email', telegram: 'Telegram', messenger: 'Messenger', link: 'Link' }

export function MobileAppPage({ project }: { project: Project }) {
  const { search } = useLocation()
  const qs = new URLSearchParams(search)
  const tab = TABS.find((t) => t.id === qs.get('tab'))?.id ?? 'overview'
  const range = RANGES.find((r) => r.id === qs.get('range'))?.id ?? '30'
  const platform = qs.get('platform') ?? ''
  const version = qs.get('version') ?? ''
  const debug = qs.get('debug') === '1'
  const params = new URLSearchParams({ days: range, ...(platform ? { platform } : {}), ...(version ? { version } : {}), ...(debug ? { debug: '1' } : {}) })
  const setup = useResource<AppSetup>(`/api/projects/${project.id}/app/setup`)
  const o = useResource<Overview>(`/api/projects/${project.id}/app/overview?${params}`)
  const started = setup.data?.checks.first_event
  const cards = useCards(project)

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-end justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">App</h1>
          <p className="mt-0.5 text-md text-fg-3">Who uses your app, where it breaks, and who taps to contact you.</p>
        </div>
        {started && (
          <span className="flex items-center gap-2">
          {cards && (
            <Button variant="ghost" leading={<Share />} onClick={() => openCard({ type: 'single', metric: 'installs', period: '28d' })}>
              Share
            </Button>
          )}
          <IconToggle
            value={debug ? 'debug' : 'real'}
            onChange={(v) => setParams({ debug: v === 'debug' ? '1' : null })}
            items={[
              { id: 'real', label: 'Release builds' },
              { id: 'debug', label: 'Debug builds' },
            ]}
          />
          </span>
        )}
      </header>
      {!setup.data ? (
        <Loading label="Loading" />
      ) : !started ? (
        <div className={COLUMN}>
          <SetupTab project={project} setup={setup.data} reload={setup.reload} first />
        </div>
      ) : (
        <>
          <div className={`${COLUMN} flex flex-wrap items-center gap-3 pt-5`}>
            <TextTabs items={TABS} value={tab} onChange={(t) => setParams({ tab: t === 'overview' ? null : t })} />
            <span className="flex-1" />
            <PillSelect label="Range" value={range} options={RANGES} onChange={(v) => setParams({ range: v === '30' ? null : v })} />
            <PillSelect
              label="Platform"
              value={platform || 'all'}
              options={[
                { id: 'all', label: 'Android and iOS' },
                { id: 'android', label: 'Android' },
                { id: 'ios', label: 'iOS' },
              ]}
              onChange={(v) => setParams({ platform: v === 'all' ? null : v })}
            />
            {o.data && o.data.versions.length > 1 && (
              <PillSelect
                label="Version"
                value={version || 'all'}
                options={[{ id: 'all', label: 'Every version' }, ...o.data.versions.map((v) => ({ id: v.version, label: v.version || 'Unknown' }))]}
                onChange={(v) => setParams({ version: v === 'all' ? null : v })}
              />
            )}
          </div>
          <div className={COLUMN}>
            {tab === 'setup' ? (
              <SetupTab project={project} setup={setup.data} reload={setup.reload} />
            ) : !o.data ? (
              <Loading label="Loading" />
            ) : (
              <>
                {tab === 'overview' && <OverviewTab o={o.data} project={project} />}
                {tab === 'users' && <UsersTab o={o.data} />}
                {tab === 'screens' && <ScreensTab o={o.data} />}
                {tab === 'crashes' && <CrashesTab o={o.data} project={project} />}
                {tab === 'contacts' && <ContactsTab o={o.data} />}
              </>
            )}
          </div>
        </>
      )}
    </div>
  )
}

/** one card's ranked rows: an icon, the name, the count, its share of the whole */
function RankCard({
  title,
  col,
  rows,
  label,
  icon,
  empty,
  unit,
  sub,
  action,
  foot,
}: {
  title: string
  col?: string
  rows: Row[]
  label?: (k: string) => string
  icon?: (k: string) => ReactNode
  empty: string
  unit: string
  sub?: (r: Row) => ReactNode
  action?: ReactNode
  foot?: ReactNode
}) {
  const total = rows.reduce((a, r) => a + r.n, 0) || 1
  const top = Math.max(1, ...rows.map((r) => r.n))
  return (
    <Card label={title} title={<CardTitle title={title} count={rows.length} />} action={action}>
      <Head>
        <span className="min-w-0 flex-1">{col ?? title}</span>
        <span className="w-[72px] text-right">{unit}</span>
        <span className="w-[58px] text-right">Share</span>
      </Head>
      {rows.length === 0 ? (
        <Empty>{empty}</Empty>
      ) : (
        <ul>
          {rows.map((r) => (
            <ShareRow
              key={r.key}
              icon={icon?.(r.key)}
              name={(label ? label(r.key) : r.key) || 'Unknown'}
              sub={sub?.(r)}
              share={r.n / top}
              cells={
                <>
                  <span className="tabular w-[72px] shrink-0 text-right text-md text-fg-1">{n(r.n)}</span>
                  <Pill v={r.n / total} />
                </>
              }
            />
          ))}
        </ul>
      )}
      {foot}
    </Card>
  )
}

function CardTitle({ title, count }: { title: string; count?: number }) {
  return (
    <span className="text-md text-fg-2">
      {title}
      {count ? <span className="tabular ml-1.5 text-fg-4">{count.toLocaleString()}</span> : null}
    </span>
  )
}

/** every day of the range, so a quiet day is a gap and not a missing bar */
function everyDay(o: Overview) {
  const by = new Map((o.per_day ?? []).map((d) => [d.date, d]))
  const out: PerDay[] = []
  const today = new Date()
  for (let i = o.days - 1; i >= 0; i--) {
    const d = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - i)).toISOString().slice(0, 10)
    out.push(by.get(d) ?? { date: d, active: 0, installs: 0, sessions: 0, crash_free: null, freezes: 0, crashes: 0, session_ms: 0 })
  }
  return out
}

const minutes = (ms: number) => (ms >= 60000 ? `${(ms / 60000).toFixed(ms >= 600000 ? 0 : 1)} min` : `${Math.round(ms / 1000)} s`)
const pctShort = (v: number) => `${(v * 100).toFixed(1)}%`

/** the range in six small cards, each with a chart of the days and its change against the period before */
function Metrics({ o, only }: { o: Overview; only?: string[] }) {
  const days = everyDay(o)
  const series = (f: (d: PerDay) => number) => days.map((d) => ({ date: d.date, value: f(d) }))
  const p = o.prev ?? {}
  const vs = (before: number | undefined, f: (v: number) => string) => (before ? `${f(before)} the period before` : undefined)
  // crash-free only on days with people; a day with nobody is not 100%
  const cf = days.filter((d) => d.crash_free != null).map((d) => ({ date: d.date, value: d.crash_free! }))
  const cards: [string, ReactNode][] = [
    ['active', <MetricCard key="a" icon={<UsersRound />} label="Active today" value={n(o.active_today)} chart={<DayBars label="Active users" days={series((d) => d.active)} />} />],
    ['installs', <MetricCard key="i" icon={<Download />} label="Installs" value={n(o.installs)} change={changeOf(o.installs, p.installs)} vs={vs(p.installs, n)} chart={<DayBars label="Installs" days={series((d) => d.installs)} />} />],
    [
      'crash_free',
      <MetricCard
        key="c"
        icon={<ShieldCheck />}
        label="Crash-free users"
        value={pct(o.crash_free, 1)}
        change={o.crash_free != null && p.crash_free != null && Math.abs(o.crash_free - p.crash_free) >= 0.005 ? (o.crash_free - p.crash_free) * 100 : null}
        vs={p.crash_free != null ? `${pctShort(p.crash_free)} the period before (change in points)` : undefined}
        chart={cf.length > 1 ? <DayLine label="Crash-free users" days={cf} format={pctShort} /> : <Quiet>A line shows after two days of use.</Quiet>}
      />,
    ],
    ['sessions', <MetricCard key="s" icon={<Activity />} label="Sessions" value={n(o.sessions)} change={changeOf(o.sessions, p.sessions)} vs={vs(p.sessions, n)} chart={<DayBars label="Sessions" days={series((d) => d.sessions)} />} />],
    [
      'length',
      <MetricCard
        key="l"
        icon={<Timer />}
        label="Session length"
        value={o.session_ms ? minutes(o.session_ms) : '–'}
        unit="median"
        change={changeOf(o.session_ms, p.session_ms)}
        vs={vs(p.session_ms, minutes)}
        chart={days.some((d) => d.session_ms) ? <DayLine label="Median session length" days={series((d) => d.session_ms)} format={minutes} /> : <Quiet>Shows once sessions end with a length.</Quiet>}
      />,
    ],
    ['crashes', <MetricCard key="k" icon={<Bug />} label="Crashes" value={n(o.crashes)} better="down" change={changeOf(o.crashes, p.crashes)} vs={vs(p.crashes, n)} chart={<DayBars label="Crashes" days={series((d) => d.crashes)} />} />],
    [
      'freezes',
      <MetricCard
        key="f"
        icon={<Snowflake />}
        label="Freezes"
        value={n(o.anrs)}
        unit="not responding"
        better="down"
        change={changeOf(o.anrs, p.anrs)}
        vs={vs(p.anrs, n)}
        chart={<DayBars label="Freezes" days={series((d) => d.freezes)} />}
      />,
    ],
  ]
  const shown = cards.filter(([k]) => (only ? only.includes(k) : k !== 'crashes'))
  return (
    <div className={`grid grid-cols-1 gap-3 sm:grid-cols-2 ${shown.length % 3 === 0 ? 'lg:grid-cols-3' : 'lg:grid-cols-4'}`}>
      {shown.map(([k, c], i) => (
        <motion.div key={k} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: i * 0.04 }}>
          {c}
        </motion.div>
      ))}
    </div>
  )
}

function Quiet({ children }: { children: ReactNode }) {
  return <p className="flex h-full items-center justify-center rounded-[6px] bg-[var(--neutral-2)] px-3 text-center text-xs text-fg-4">{children}</p>
}

/** crash-free in meaning colour: fine from 99%, watch from 97%, act below */
function CrashFree({ v }: { v: number | null }) {
  if (v == null) return <span className="w-[84px] shrink-0 text-right text-sm text-fg-4">–</span>
  const tone = v >= 0.99 ? 'bg-positive-soft text-positive-text' : v >= 0.97 ? 'bg-forecast-soft text-forecast-text' : 'bg-danger-soft text-danger-text'
  return (
    <span className="flex w-[84px] shrink-0 justify-end">
      <span className={`tabular rounded-full px-2 py-0.5 text-xs font-medium ${tone}`}>{(v * 100).toFixed(v === 1 ? 0 : 1)}%</span>
    </span>
  )
}

const shortDay = (d: string) => new Date(d + 'T12:00:00Z').toLocaleDateString(undefined, { day: 'numeric', month: 'short' })

function VersionsCard({ o, project, title = 'Versions in use' }: { o: Overview; project: Project; title?: string }) {
  const top = Math.max(1, ...o.versions.map((v) => v.users))
  const latest = o.versions[0]?.version
  return (
    <Card label={title} title={<CardTitle title={title} count={o.versions.length} />}>
      <Head>
        <span className="min-w-0 flex-1">Version</span>
        <span className="w-[80px] text-right">User days</span>
        <span className="w-[84px] text-right">Crash-free</span>
      </Head>
      {o.versions.length === 0 ? (
        <Empty>No versions yet.</Empty>
      ) : (
        <ul>
          {o.versions.map((v) => (
            <ShareRow
              key={v.version}
              icon={<Tag strokeWidth={1.75} />}
              name={
                <span className="flex items-center gap-2">
                  <span className="truncate font-mono text-sm text-fg-1">{v.version || 'Unknown'}</span>
                  {v.version === latest && <span className="rounded-full bg-[var(--accent-soft,var(--neutral-3))] px-1.5 py-px text-[11px] text-[var(--accent-text,var(--fg-2))]">Latest</span>}
                </span>
              }
              sub={`First seen ${shortDay(v.first_seen)}`}
              share={v.users / top}
              cells={
                <>
                  <span className="tabular w-[80px] shrink-0 text-right text-md text-fg-1">{n(v.users)}</span>
                  <CrashFree v={v.crash_free} />
                </>
              }
            />
          ))}
        </ul>
      )}
      {o.crashes > 0 ? (
        <Foot
          action={
            <Button size="sm" variant="secondary" onClick={() => navigate(`/p/${project.id}/errors`)}>
              Open in Errors
            </Button>
          }
        >
          <span className="tabular text-fg-1">{o.crashes === 1 ? 'One crash' : `${n(o.crashes)} crashes`}</span> in this range, with traces and the steps before each.
        </Foot>
      ) : (
        <Foot>Under 99% crash-free is worth a look; under 97% needs fixing first.</Foot>
      )}
    </Card>
  )
}

function OverviewTab({ o, project }: { o: Overview; project: Project }) {
  const days = o.daily.map((d) => d.key)
  return (
    <div className="flex flex-col gap-3 pt-5">
      <Metrics o={o} />
      <Card
        label="Active users per day"
        title={<CardTitle title="Active users and installs" />}
        action={
          <span className="flex items-center gap-3 text-sm text-fg-3">
            <Legend color="var(--accent)">Active users</Legend>
            <Legend color={INSTALLS}>Installs</Legend>
          </span>
        }
      >
        <div className="p-3">
          {days.length > 1 ? (
            <BarChart
              lines={[
                { name: 'Active users', color: 'var(--accent)', rows: o.daily.map((d) => ({ t: d.key + 'T00:00:00Z', value: d.n })) },
                { name: 'Installs', color: INSTALLS, rows: o.daily.map((d) => ({ t: d.key + 'T00:00:00Z', value: d.users ?? 0 })) },
              ]}
              times={days.map((d) => d + 'T00:00:00Z')}
              interval="day"
              tz="UTC"
              stacked={false}
              height={220}
              compact
            />
          ) : (
            <Empty>The chart fills in after a second day of use.</Empty>
          )}
        </div>
      </Card>
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <RankCard title="Top screens" col="Screen" rows={o.screens.slice(0, 8)} icon={() => <AppWindow strokeWidth={1.75} />} unit="Views" empty="No screens yet. Screens are recorded as people move around the app." />
        <VersionsCard o={o} project={project} />
      </div>
    </div>
  )
}

const INSTALLS = 'oklch(0.7 0.14 158)'

function Legend({ color, children }: { color: string; children: ReactNode }) {
  return (
    <span className="flex items-center gap-1.5">
      <span aria-hidden className="size-2 rounded-[2px]" style={{ background: color }} />
      {children}
    </span>
  )
}

const osIcon = (k: string) => rowIcon('os', /^ios/i.test(k) ? 'iOS' : /^android/i.test(k) ? 'Android' : k) ?? <Cpu strokeWidth={1.75} />
const osName = (k: string) => k.replace(/^android/i, 'Android').replace(/^ios/i, 'iOS')
const NET: Record<string, [string, ReactNode]> = { wifi: ['Wi-Fi', <Wifi strokeWidth={1.75} />], cellular: ['Mobile data', <Signal strokeWidth={1.75} />], offline: ['Offline', <WifiOff strokeWidth={1.75} />] }
const regionName = (k: string) => (k ? (new Intl.DisplayNames(['en'], { type: 'region' }).of(k) ?? k) : 'Unknown')

function UsersTab({ o }: { o: Overview }) {
  return (
    <div className="flex flex-col gap-3 pt-5">
      <Card label="Retention by install day" title={<CardTitle title="Retention by install day" count={o.retention.length} />}>
        {o.retention.length === 0 ? (
          <Empty>Retention shows once people have installed and come back.</Empty>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[480px] text-md">
              <thead>
                <tr className="h-[32px] border-b border-[var(--neutral-5)] text-left text-xs text-fg-4">
                  {['Installed', 'Installs', 'Day 1', 'Day 7', 'Day 30'].map((h, i) => (
                    <th key={h} className={`px-3.5 font-normal ${i > 0 ? 'text-right' : ''}`}>
                      {h}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {o.retention.map((r) => (
                  <tr key={r.day} className="h-[40px] border-b border-[var(--neutral-5)] last:border-0">
                    <td className="px-3.5 text-fg-2">{shortDay(r.day)}</td>
                    <td className="tabular px-3.5 text-right text-fg-1">{n(r.installs)}</td>
                    {[r.d1, r.d7, r.d30].map((v, i) => (
                      <td key={i} className="tabular px-3.5 text-right">
                        {v == null ? (
                          <span className="text-fg-4">–</span>
                        ) : (
                          <span className="inline-block min-w-[48px] rounded-[5px] px-1.5 py-0.5 text-center text-sm text-fg-1" style={{ background: `oklch(from var(--accent) l c h / ${0.06 + v * 0.34})` }}>
                            {pct(v)}
                          </span>
                        )}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Foot>Counted without a lasting ID: each phone sends the day it installed, and a new random ID every day.</Foot>
      </Card>
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <RankCard title="Phones" col="Model" rows={o.models} icon={() => <Smartphone strokeWidth={1.75} />} unit="User days" empty="No phones yet." />
        <RankCard title="System versions" col="System" rows={o.os} label={osName} icon={osIcon} unit="User days" empty="Nothing yet." />
        <RankCard title="Countries" col="Country" rows={o.countries} label={regionName} icon={(k) => <span className="text-sm leading-none">{k ? flag(k) : '🌐'}</span>} unit="User days" empty="Nothing yet." />
        <RankCard title="Phone memory" col="Memory" rows={o.ram} icon={() => <MemoryStick strokeWidth={1.75} />} unit="User days" empty="Nothing yet." />
        <RankCard title="Connection" col="Network" rows={o.network} label={(k) => NET[k]?.[0] ?? k} icon={(k) => NET[k]?.[1] ?? <Wifi strokeWidth={1.75} />} unit="Events" empty="Nothing yet." />
      </div>
    </div>
  )
}

function ScreensTab({ o }: { o: Overview }) {
  return (
    <div className="grid grid-cols-1 gap-3 pt-5 lg:grid-cols-2">
      <RankCard title="Screens" col="Screen" rows={o.screens} label={(k) => k || 'Unnamed screen'} icon={() => <AppWindow strokeWidth={1.75} />} unit="Views" sub={(r) => `${n(r.users ?? 0)} user days`} empty="No screens yet." />
      <RankCard title="Your events" col="Event" rows={o.events} icon={() => <Zap strokeWidth={1.75} />} unit="Times" sub={(r) => `${n(r.users ?? 0)} user days`} empty="Events you send with Clearlook.track show here." />
    </div>
  )
}

function CrashesTab({ o, project }: { o: Overview; project: Project }) {
  return (
    <div className="flex flex-col gap-3 pt-5">
      <Metrics o={o} only={['crash_free', 'crashes', 'freezes']} />
      <VersionsCard o={o} project={project} title="Crash-free users by version" />
      <p className="px-1 text-sm text-fg-4">Google Play flags apps over 1.09% of users crashing.</p>
    </div>
  )
}

const channelIcon = (k: string) => {
  const c = k.split(' · ')[0]
  const brand = { whatsapp: 'WhatsApp', telegram: 'Telegram', messenger: 'Messenger' }[c]
  if (brand) return rowIcon('source', brand)
  return { phone: <Phone strokeWidth={1.75} />, sms: <MessageSquare strokeWidth={1.75} />, email: <Mail strokeWidth={1.75} /> }[c] ?? <Link2 strokeWidth={1.75} />
}

function ContactsTab({ o }: { o: Overview }) {
  return (
    <div className="grid grid-cols-1 gap-3 pt-5 lg:grid-cols-2">
      <RankCard
        title="Taps to contact you"
        col="Channel"
        rows={o.contacts}
        label={(k) => CHANNEL[k] ?? k}
        icon={channelIcon}
        unit="Taps"
        empty="When someone taps to call, WhatsApp, text or email you from the app, it shows here. The number or address is never kept."
      />
      <RankCard
        title="From which screen"
        col="Screen"
        rows={o.contact_screens}
        label={(k) => k.split(' · ')[1] || 'Unknown screen'}
        sub={(r) => CHANNEL[r.key.split(' · ')[0]] ?? r.key.split(' · ')[0]}
        icon={channelIcon}
        unit="Taps"
        empty="Nothing yet."
      />
    </div>
  )
}

/* ── setup: install, the app list, the upload token, the checklist, live events ── */

type Live = { events: { event: string; screen: string; version: string; os: string; debug: boolean; at: string }[] }

const CHECKS: [string, string][] = [
  ['first_event', 'The first event arrived'],
  ['screens', 'Screens are recorded'],
  ['crash_test', 'A test crash arrived (Clearlook.testCrash() in a debug build)'],
  ['symbols', 'Mapping file uploaded, so crashes read as your code'],
  ['release_build', 'A release build is sending'],
]

type Platform = 'flutter' | 'android' | 'ios' | 'rn'
const PLATFORMS: { id: Platform; label: string }[] = [
  { id: 'flutter', label: 'Flutter' },
  { id: 'android', label: 'Android' },
  { id: 'ios', label: 'iOS' },
  { id: 'rn', label: 'React Native' },
]
function SetupTab({ project, setup, reload, first = false }: { project: Project; setup: AppSetup; reload: () => void; first?: boolean }) {
  const s = useSetup(project.id)
  const key = s?.key ?? 'pk_live_...'
  const [platform, setPlatform] = useState<Platform>('flutter')
  const [bundle, setBundle] = useState('')
  const [token, setToken] = useState('')
  const [err, setErr] = useState('')
  const live = useResource<Live>(`/api/projects/${project.id}/app/live`)
  useEffect(() => {
    if (setup.checks.release_build && !first) return
    const t = setInterval(() => (live.reload(), first && reload()), 3000)
    return () => clearInterval(t)
  }, [first, setup.checks.release_build, live, reload])
  const editor = project.role !== 'viewer'
  const add = async () => {
    setErr('')
    try {
      await api(`/api/projects/${project.id}/app/apps`, { platform: 'android', bundle_id: bundle.trim() })
      setBundle('')
      reload()
    } catch (e) {
      setErr((e as ApiError).message)
    }
  }
  const remove = async (id: number) => {
    await fetch(`/api/projects/${project.id}/app/apps/${id}`, { method: 'DELETE', credentials: 'include' })
    reload()
  }
  const newToken = async () => {
    try {
      const r = await api<{ token: string }>(`/api/projects/${project.id}/app/upload-token`, {})
      setToken(r.token)
      reload()
    } catch (e) {
      setErr((e as ApiError).message)
    }
  }
  const flutter = `flutter pub add clearlook

// main.dart
void main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Clearlook.init('${key}');
  runApp(MaterialApp(navigatorObservers: [ClearlookObserver()], home: Home()));
}

Clearlook.track('order_placed', {'value': 5000, 'currency': 'NGN'});`
  const android = `// build.gradle.kts (app)
dependencies { implementation("dev.clearlook:android:0.0.1") }

// App.kt
class App : Application() {
  override fun onCreate() {
    super.onCreate()
    Clearlook.init(this, "${key}")
  }
}

Clearlook.track("order_placed", mapOf("value" to 5000, "currency" to "NGN"))`
  const ios = `// Xcode: File › Add Package Dependencies
// https://github.com/clearlookhq/clearlook-ios

import Clearlook

@main
struct ShopApp: App {
  init() { Clearlook.start(key: "${key}") }

  var body: some Scene {
    WindowGroup { ContentView().clearlookScreen("Home") }
  }
}

Clearlook.track("order_placed", ["value": 5000, "currency": "NGN"])`
  const rn = `npx expo install @clearlookhq/react-native
// app.json: "plugins": [["@clearlookhq/react-native", { "key": "${key}" }]]
// Without Expo: npm install @clearlookhq/react-native, then cd ios && pod install

import { Clearlook, useClearlookNavigation } from '@clearlookhq/react-native'

Clearlook.init('${key}')

export default function App() {
  const nav = useNavigationContainerRef()
  useClearlookNavigation(nav)
  return <NavigationContainer ref={nav}>...</NavigationContainer>
}

Clearlook.track('order_placed', { value: 5000, currency: 'NGN' })`
  const code = { flutter, android, ios, rn }[platform]
  const prompt = `Add Clearlook to this ${PLATFORMS.find((p) => p.id === platform)!.label} app.
Use project key ${key}.
Install the SDK for this framework and initialise it at startup.
Add screen tracking for our router.
Add the symbol upload step for release builds
(CLEARLOOK_UPLOAD_TOKEN from the environment, never in the app).
Track these events: signup, purchase.
Then run the app and confirm the first event appears on the App page in Clearlook.`
  return (
    <>
      {first && <p className="mt-6 text-md text-fg-2">Add the package, start it with your project key, and open the app. This page fills in when the first event arrives.</p>}
      <Section title="Install">
        <div className="flex flex-col gap-3">
          <div className="w-fit">
            <IconToggle value={platform} onChange={(v) => setPlatform(v as Platform)} items={PLATFORMS} />
          </div>
          <CodeBlock code={code} />
        </div>
      </Section>
      <Section title="Or ask your coding agent">
        <CodeBlock code={prompt} />
      </Section>
      <Section title="Checklist">
        <List>
          {CHECKS.map(([k, label]) => (
            <ListRow key={k}>
              <span className={`size-2 shrink-0 rounded-full ${setup.checks[k] ? 'bg-[var(--positive)]' : 'bg-[var(--neutral-5)]'}`} aria-hidden />
              <span className={`min-w-0 flex-1 ${setup.checks[k] ? 'text-fg-1' : 'text-fg-3'}`}>{label}</span>
              <span className="text-sm text-fg-4">{setup.checks[k] ? 'Done' : 'Waiting'}</span>
            </ListRow>
          ))}
        </List>
      </Section>
      <Section title="Live events" count={live.data?.events.length ?? 0}>
        {!live.data || live.data.events.length === 0 ? (
          <p className="text-md text-fg-3">Waiting for the first event. Open the app on a phone or emulator.</p>
        ) : (
          <List>
            {live.data.events.map((e, i) => (
              <Line key={i} label={e.event + (e.screen ? ` · ${e.screen}` : '')} value={new Date(e.at).toLocaleTimeString('en-GB')} note={`${e.version} · ${e.os}${e.debug ? ' · debug' : ''}`} />
            ))}
          </List>
        )}
      </Section>
      <Section title="Apps that may use this key" count={setup.apps.length}>
        <div className="flex flex-col gap-3">
          <p className="text-md text-fg-3">The key ships inside the app, so it only works from these. The first app to send is added on its own; confirm it, or remove one you don't know.</p>
          {setup.apps.length > 0 && (
            <List>
              {setup.apps.map((a) => (
                <ListRow key={a.id}>
                  <span className="min-w-0 flex-1 truncate font-mono text-sm text-fg-1">{a.bundle_id}</span>
                  <span className="text-sm text-fg-4">{a.platform === 'android' ? 'Android' : 'iOS'}</span>
                  {a.status === 'pending' && <span className="rounded-2xs bg-forecast-soft px-1.5 py-px text-xs font-medium text-forecast-text">Added on its own</span>}
                  {editor && a.status === 'pending' && (
                    <Button size="sm" onClick={() => api(`/api/projects/${project.id}/app/apps`, { platform: a.platform, bundle_id: a.bundle_id }).then(reload)}>
                      Confirm
                    </Button>
                  )}
                  {editor && (
                    <Button size="sm" variant="ghost" onClick={() => remove(a.id)}>
                      Remove
                    </Button>
                  )}
                </ListRow>
              ))}
            </List>
          )}
          {editor && (
            <div className="flex flex-wrap items-center gap-2">
              <Input value={bundle} onChange={(e) => setBundle(e.target.value)} placeholder="com.example.shop" aria-label="Android package name" className="w-[260px]" />
              <Button onClick={add} disabled={!bundle.trim()}>
                Add Android app
              </Button>
            </div>
          )}
          {err && <p className="text-sm text-danger-text">{err}</p>}
        </div>
      </Section>
      <Section title="Readable crashes">
        <div className="flex flex-col gap-3">
          <p className="text-md text-fg-3">Release builds rename your code. Send each build's mapping file with the upload token, from your build step, never from the app.</p>
          {token ? (
            <>
              <CodeBlock code={token} />
              <p className="text-sm text-forecast-text">Copy it now: it is shown once. Save it as CLEARLOOK_UPLOAD_TOKEN in your build settings.</p>
            </>
          ) : (
            <p className="text-sm text-fg-4">{setup.upload_token_hint ? `A token ending ${setup.upload_token_hint} is set. ${setup.symbols} mapping files stored.` : 'No upload token yet.'}</p>
          )}
          {editor && (
            <div>
              <Button onClick={newToken}>{setup.upload_token_hint ? 'Replace the token' : 'Make an upload token'}</Button>
            </div>
          )}
          <CodeBlock
            code={`curl -H "Authorization: Bearer $CLEARLOOK_UPLOAD_TOKEN" \\
  -F kind=proguard -F app=com.example.shop -F version=2.3.0 -F build=230 \\
  -F file=@app/build/outputs/mapping/release/mapping.txt \\
  ${location.origin}/api/mobile/v1/symbols`}
          />
        </div>
      </Section>
    </>
  )
}
