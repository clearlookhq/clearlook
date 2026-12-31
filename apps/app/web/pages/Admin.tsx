import { useCallback, useEffect, useState } from 'react'
import { ArrowLeft, Fingerprint, ShieldCheck } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { TextTabs } from '@platform/ui/components/product'
import { api, type ApiError } from '../lib/api'
import { signIn as passkeySignIn, passkeysPossible } from '../lib/passkey'
import { navigate, setParams, useLocation } from '../lib/router'
import { useStaff } from '../lib/staff'
import { ChecksTab } from './AdminChecks'
import { AuthShell } from './Auth'
import { Callout } from '../components/Dialog'
import { BarChart } from '../components/BarChart'
import { LineChart } from '../components/LineChart'
import { Card } from '../components/Card'
import { FormCard, List, ListRow, Row, Section, Title } from '../components/Profile'
import { Line, Strip, type Tone } from '../components/Stats'
import { Input } from '@platform/ui/components/controls'
import { PillSelect } from '@platform/ui/components/product'
import { cn } from '@platform/ui/components/cn'

/* ─────────────────────────────────────────────────────────
 * /admin (admin spec AD-1 to AD-3): the install owner's pages
 *   gate       the server 404s /admin for anyone not on its list;
 *              an admin without a passkey sign-in from the last 12
 *              hours confirms with it first (our sign-in card)
 *   Today      the morning tiles: last 24 hours against the 24
 *              before, the server now, alerts and the last backup;
 *              a tile turns amber or red by the spec's thresholds
 *   Growth     90 days: sign-ups by how people signed in, sites
 *              added, installs, active sites, events, active accounts
 *   Checks     how the free website check is used (AdminChecks.tsx)
 *   Activation a 30-day cohort: activation rate (first event within
 *              24 hours), time to first event, the funnel, and the
 *              accounts stuck before their first event, to nudge
 *   Access     every admin sign-in, page and action
 * ───────────────────────────────────────────────────────── */

type Me = { email: string; fresh_until: string; nets: boolean }
type Pair = { now: number; prev: number }
type Today = {
  signups: Pair
  installed: Pair
  sites_added: Pair
  signins_failed: Pair
  events: Pair
  active_sites: Pair
  health: Record<string, number>
  open_alerts: number
  backup?: { at?: string; ok?: boolean; error?: string; bytes?: number }
}
type Daily = { metrics: Record<string, { date: string; dimension: string; value: number }[]> }
type Person = { email: string; signed_up: string; site?: string; site_added?: string; setup_path?: string }
type Activation = {
  days: number
  funnel: { signed_up: number; site_added: number; installed: number; went_deeper: number }
  rate: number | null
  within_24h: number
  timed: number
  minutes_median: number | null
  minutes_p90: number | null
  stuck: Person[]
}
type Entry = { at: string; action: string; email: string; detail: string }

const TABS = [
  { id: 'today', label: 'Today' },
  { id: 'review', label: 'Weekly review' },
  { id: 'growth', label: 'Growth' },
  { id: 'checks', label: 'Website checks' },
  { id: 'activation', label: 'Activation' },
  { id: 'retention', label: 'Retention' },
  { id: 'usage', label: 'Usage' },
  { id: 'server', label: 'Server' },
  { id: 'money', label: 'Money' },
  { id: 'trust', label: 'Trust' },
  { id: 'installs', label: 'Self-host' },
  { id: 'access', label: 'Access log' },
] as const
type Tab = (typeof TABS)[number]['id']

const WHAT: Record<string, string> = {
  admin_session_started: 'Signed in to admin',
  admin_viewed: 'Opened an admin page',
  admin_audit_viewed: 'Read the access log',
  admin_cost_changed: 'Changed a monthly cost',
  admin_alert_sent: 'An alert was sent',
  admin_decision_logged: 'Logged a decision',
}

const mb = (b?: number) => (b == null ? '–' : b >= 1024 ** 3 ? `${(b / 1024 ** 3).toFixed(1)} GB` : `${Math.round(b / 1024 ** 2)} MB`)
const ago = (iso?: string) => {
  if (!iso) return ''
  const h = (Date.now() - Date.parse(iso)) / 36e5
  return h < 1 ? `${Math.max(1, Math.round(h * 60))} min ago` : h < 48 ? `${Math.round(h)} h ago` : `${Math.round(h / 24)} days ago`
}
const mins = (m: number | null) => (m == null ? '' : m < 60 ? `${Math.round(m)} min` : m < 48 * 60 ? `${(m / 60).toFixed(1)} h` : `${Math.round(m / 1440)} days`)

export function AdminPage() {
  const [me, setMe] = useState<Me | null>(null)
  const [state, setState] = useState<'loading' | 'confirm' | 'open'>('loading')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const q = new URLSearchParams(useLocation().search)
  const tab = (TABS.some((t) => t.id === q.get('tab')) ? q.get('tab') : 'today') as Tab

  const load = useCallback(async () => {
    try {
      setMe(await api<Me>('/api/staff/me'))
      setState('open')
    } catch (e) {
      setState('confirm')
      if ((e as ApiError).code !== 'passkey_required') setErr((e as ApiError).message || '')
    }
  }, [])
  useEffect(() => {
    load()
  }, [load])

  const confirm = async () => {
    setBusy(true)
    setErr('')
    try {
      if (await passkeySignIn()) await load()
    } catch (e) {
      setErr((e as ApiError).message || 'That passkey did not work. Try again.')
    } finally {
      setBusy(false)
    }
  }

  if (state === 'loading') return <div className="min-h-dvh bg-raised" />
  if (state === 'confirm')
    return (
      <AuthShell k="admin" art="lock" title="Confirm it’s you" help="Admin needs a passkey sign-in from the last 12 hours.">
        <div className="flex flex-col gap-3">
          {err && <Callout tone="danger">{err}</Callout>}
          {!passkeysPossible() && <Callout tone="danger">This browser can’t use passkeys. Open admin in one that can.</Callout>}
          <Button variant="primary" size="lg" leading={<Fingerprint />} onClick={confirm} disabled={busy || !passkeysPossible()} className="w-full">
            {busy ? 'Waiting for your passkey' : 'Use your passkey'}
          </Button>
          <p className="text-sm text-pretty text-fg-3">No passkey yet? Add one in Settings, under Account, then come back.</p>
        </div>
      </AuthShell>
    )

  const until = me ? new Date(me.fresh_until) : null
  return (
    <div className="min-h-dvh bg-raised text-fg-1">
      {/* the bar across the top, as every inner page: back, where you are, the passkey's time */}
      <div className="flex h-12 items-center gap-1 border-b border-[var(--neutral-5)] pr-3 pl-2.5 text-base sm:pr-5 sm:pl-4.5">
        <button onClick={() => navigate('/')} className="press flex h-8 items-center gap-1.5 rounded-[6px] px-1.5 text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
          <ArrowLeft className="size-4" />
          Clearlook
        </button>
        <span className="text-fg-4">/</span>
        <span className="px-1.5 text-fg-1">Admin</span>
        <span className="flex-1" />
        {until && (
          <span className="flex items-center gap-1.5 text-sm text-fg-3" title={me?.email}>
            <ShieldCheck className="size-3.5 text-positive-text" />
            Passkey until {until.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}
          </span>
        )}
      </div>
      <main className="mx-auto w-full max-w-[1120px] px-4 pt-10 pb-24 sm:px-8">
        <Title title="Admin">Numbers only the server knows, for {me?.email}</Title>
        <div className="-mx-4 mt-6 overflow-x-auto px-4 whitespace-nowrap [scrollbar-width:none] sm:mx-0 sm:px-0">
          <TextTabs value={tab} onChange={(v) => setParams({ tab: v === 'today' ? null : v, days: null })} items={TABS.map((t) => ({ id: t.id, label: t.label }))} />
        </div>
        {tab === 'today' && <TodayTab />}
        {tab === 'growth' && <GrowthTab />}
        {tab === 'checks' && <ChecksTab />}
        {tab === 'activation' && <ActivationTab />}
        {tab === 'usage' && <UsageTab />}
        {tab === 'server' && <ServerTab />}
        {tab === 'money' && <MoneyTab />}
        {tab === 'trust' && <TrustTab />}
        {tab === 'installs' && <InstallsTab />}
        {tab === 'retention' && <RetentionTab />}
        {tab === 'review' && <ReviewTab />}
        {tab === 'access' && <AccessTab />}
      </main>
    </div>
  )
}

const change = (p: Pair) => (p.prev ? ((p.now - p.prev) / p.prev) * 100 : null)


function Loading() {
  return <div className="mt-8 h-[120px] animate-pulse rounded-[10px] bg-[var(--neutral-3)]" />
}

/* ── Today ───────────────────────────────────────────── */

type OpenAlert = { key: string; level: 'red' | 'amber'; title: string; number: string; action: string; since: string }

function TodayTab() {
  const { data: t, error } = useStaff<Today>('/api/staff/today')
  const { data: al } = useStaff<{ alerts: OpenAlert[] }>('/api/staff/alerts')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!t) return <Loading />
  const h = t.health
  const limit = h.go_memory_limit && h.go_memory_limit < 2 ** 62 ? h.go_memory_limit : 0
  const memShare = limit ? h.go_memory_bytes / limit : 0
  const backupAge = t.backup?.at ? (Date.now() - Date.parse(t.backup.at)) / 36e5 : Infinity
  const disk = h.disk_free_pct
  const queue = h.ingest_queue ?? 0
  return (
    <>
      <Strip
        items={[
          { label: 'Sign-ups', value: t.signups.now.toLocaleString(), change: change(t.signups), note: '24 h' },
          { label: 'Sites added', value: t.sites_added.now.toLocaleString(), change: change(t.sites_added), note: '24 h' },
          { label: 'Installed', value: t.installed.now.toLocaleString(), change: change(t.installed), note: '24 h' },
          { label: 'Active sites', value: t.active_sites.now.toLocaleString(), change: change(t.active_sites), note: 'today' },
          { label: 'Events', value: t.events.now.toLocaleString(), change: change(t.events), note: 'today' },
          { label: 'Paying customers', value: '0', note: 'payments not connected' },
        ]}
      />
      <Section title="Alerts" count={al?.alerts.length ?? 0}>
        {!al || al.alerts.length === 0 ? (
          <p className="text-md text-fg-3">Nothing needs you. Red alerts email you at once; amber ones come in one email at 08:00 Lagos time.</p>
        ) : (
          <List>
            {al.alerts.map((x) => (
              <Line key={x.key} label={x.title} value={x.number || ago(x.since)} note={x.action} tone={x.level === 'red' ? 'red' : 'amber'} />
            ))}
          </List>
        )}
      </Section>
      <Section title="Server">
        <List>
          <Line label="Server memory" value={mb(h.go_memory_bytes)} note={limit ? `${Math.round(memShare * 100)}% of the ${mb(limit)} limit` : 'no memory limit set'} tone={memShare > 0.85 ? 'red' : memShare > 0.7 ? 'amber' : 'ok'} />
          <Line label="Memory available" value={mb(h.mem_available_bytes)} note={h.mem_total_bytes ? `of ${mb(h.mem_total_bytes)}` : 'not reported on this system'} tone={h.mem_available_bytes == null ? 'ok' : h.mem_available_bytes < 100 * 2 ** 20 ? 'red' : h.mem_available_bytes < 200 * 2 ** 20 ? 'amber' : 'ok'} />
          <Line label="Swap in use" value={mb(h.swap_used_bytes)} note={h.swap_used_bytes == null ? 'not reported on this system' : undefined} tone={h.swap_used_bytes > 2 ** 30 ? 'red' : h.swap_used_bytes > 256 * 2 ** 20 ? 'amber' : 'ok'} />
          <Line label="Disk free" value={disk == null ? '–' : `${Math.round(disk)}%`} note={disk == null ? undefined : mb(h.disk_free_bytes)} tone={disk == null ? 'ok' : disk < 10 ? 'red' : disk < 25 ? 'amber' : 'ok'} />
          <Line label="Events waiting to be stored" value={queue.toLocaleString()} tone={queue > 1e5 ? 'red' : queue > 1e4 ? 'amber' : 'ok'} />
          <Line label="Goroutines" value={(h.goroutines ?? 0).toLocaleString()} />
        </List>
      </Section>
      <Section title="Safety">
        <List>
          <Line label="Last backup" value={t.backup?.at ? ago(t.backup.at) : 'Never'} note={t.backup?.error ? t.backup.error : t.backup?.bytes ? mb(t.backup.bytes) : undefined} tone={t.backup?.error || backupAge > 26 ? 'red' : 'ok'} />
          <Line label="Open alerts" value={t.open_alerts.toLocaleString()} note="important, not yet fixed" tone={t.open_alerts > 0 ? 'amber' : 'ok'} />
          <Line label="Failed sign-ins, 24 h" value={t.signins_failed.now.toLocaleString()} note={`${t.signins_failed.prev.toLocaleString()} the 24 h before`} />
        </List>
      </Section>
    </>
  )
}

/* ── Growth ──────────────────────────────────────────── */

const COLORS = ['var(--accent)', 'oklch(0.63 0.17 292)', 'oklch(0.7 0.14 158)', 'oklch(0.76 0.14 70)', 'oklch(0.66 0.17 12)']

function GrowthTab() {
  const { data, error } = useStaff<Daily>('/api/staff/daily?days=90&metrics=signups,sites_added,active_sites,active_accounts,events,installed')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!data) return <Loading />
  const days: string[] = []
  for (let i = 89; i >= 0; i--) days.push(new Date(Date.now() - i * 864e5).toISOString().slice(0, 10))
  const chart = (metric: string, title: string, split = false) => {
    const rows = data.metrics[metric] ?? []
    const dims = split ? [...new Set(rows.filter((r) => r.value > 0).map((r) => r.dimension || 'unknown'))] : ['']
    const lines = (dims.length ? dims : ['']).map((d, i) => ({
      name: split ? d : title,
      color: COLORS[i % COLORS.length],
      rows: days.map((day) => ({ t: day + 'T00:00:00Z', value: rows.filter((r) => r.date === day && (split ? (r.dimension || 'unknown') === d : true)).reduce((a, r) => a + r.value, 0) })),
    }))
    const total = rows.reduce((a, r) => a + r.value, 0)
    return (
      <Card key={metric} label={title} title={title} action={<span className="tabular text-sm text-fg-3">{total.toLocaleString()} in 90 days</span>}>
        <div className="p-3">
          <BarChart lines={lines} times={days.map((d) => d + 'T00:00:00Z')} interval="day" tz="UTC" height={180} compact />
        </div>
      </Card>
    )
  }
  return (
    <div className="mt-8 grid gap-4 lg:grid-cols-2">
      {chart('signups', 'Sign-ups, by sign-in', true)}
      {chart('sites_added', 'Sites added, by setup', true)}
      {chart('installed', 'Sites installed')}
      {chart('active_sites', 'Active sites')}
      {chart('events', 'Events')}
      {chart('active_accounts', 'Active accounts')}
    </div>
  )
}

/* ── Activation ──────────────────────────────────────── */

function ActivationTab() {
  const { data: a, error } = useStaff<Activation>('/api/staff/activation?days=30')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!a) return <Loading />
  const steps: [string, number][] = [
    ['Signed up', a.funnel.signed_up],
    ['Added a site', a.funnel.site_added],
    ['Installed', a.funnel.installed],
    ['Went deeper', a.funnel.went_deeper],
  ]
  const top = Math.max(1, a.funnel.signed_up)
  return (
    <>
      <Strip
        items={[
          { label: 'Activation rate', value: a.rate == null ? '–' : `${Math.round(a.rate * 100)}%`, note: 'target 40%' },
          { label: 'First event within 24 h', value: `${a.within_24h} of ${a.funnel.signed_up}` },
          { label: 'Time to first event', value: a.minutes_median == null ? '–' : mins(a.minutes_median), note: a.minutes_p90 == null ? 'median' : `90% within ${mins(a.minutes_p90)}` },
          { label: 'Stuck', value: a.stuck.length.toLocaleString(), note: 'no event after a day' },
        ]}
      />
      <Section title="Funnel, last 30 days">
        <List>
          {steps.map(([label, n], i) => (
            <ListRow key={label}>
              <span className="w-[120px] shrink-0 text-fg-2">{label}</span>
              <span className="h-[18px] flex-1 overflow-hidden rounded-[5px] bg-[var(--neutral-3)]">
                <span className="block h-full rounded-[5px] bg-accent" style={{ width: `${(100 * n) / top}%`, opacity: 1 - i * 0.18 }} />
              </span>
              <span className="tabular w-[84px] shrink-0 text-right text-fg-1">
                {n.toLocaleString()}
                {i > 0 && steps[i - 1][1] > 0 && <span className="ml-1.5 text-sm text-fg-4">{Math.round((100 * n) / steps[i - 1][1])}%</span>}
              </span>
            </ListRow>
          ))}
        </List>
      </Section>
      <Section title="Stuck accounts" count={a.stuck.length}>
        {a.stuck.length === 0 ? (
          <p className="text-md text-fg-3">Nobody is stuck.</p>
        ) : (
          <List>
            {a.stuck.map((p) => (
              <ListRow key={p.email} onClick={() => (location.href = `mailto:${p.email}`)}>
                <span className="min-w-0 flex-1 truncate text-fg-1">{p.email}</span>
                <span className="hidden max-w-[200px] truncate text-fg-3 sm:inline">{p.site}</span>
                <span className="hidden text-sm text-fg-4 md:inline">{p.setup_path === 'cloudflare' ? 'Cloudflare' : 'Script'}</span>
                <span className="tabular shrink-0 text-sm text-fg-4">{ago(p.signed_up)}</span>
              </ListRow>
            ))}
          </List>
        )}
      </Section>
    </>
  )
}

/* ── Usage and limits (AD-5) ─────────────────────────── */

type SiteUse = { id: number; name: string; team: string; events_30d: number; today: number; normal: number; spike: boolean; caps: { feature: string; used: number; cap: number; state: string }[]; max_pct: number; over_months: number }
type Usage = {
  top: SiteUse[]
  near_cap: SiteUse[]
  spikes: SiteUse[]
  over_cap_repeat: SiteUse[]
  rejected: Record<string, [number, number]>
  ai_calls: Record<string, number>
  api_requests_30d: number
  bad_keys: [string, number][]
}

// what each rejection reason means, in plain words
const REASON: Record<string, string> = {
  invalid_key: 'Unknown or revoked key',
  origin_not_allowed: 'Sent from a site the key does not allow',
  quota_exceeded: 'Site over its monthly cap',
  rate_limited: 'Ingest queue full',
  invalid_body: 'Unreadable batch',
  payload_too_large: 'Batch too big',
  unavailable: 'Server could not store it',
  shielded: 'Left out by the site’s own shields',
  bot: 'Bots (stored, never counted)',
  timestamp_out_of_range: 'Impossible time',
  ip_not_allowed: 'Sent from an address the key does not allow',
  event_too_large: 'Event too big',
  invalid_property_type: 'Property of the wrong type',
  invalid_uuid: 'Bad event ID',
  missing_event_name: 'No event name',
  missing_id_fields: 'No visitor or user ID',
  reserved_name_misuse: 'A reserved name used wrongly',
}

type CardsUse = { cards_30d: number; sites_30d: number; active_sites_30d: number; opens: number; signups_30d: number; by_card: { code: string; type: string; site: string; views: number; signups: number }[] }

/** share cards: are they made, opened, and do they bring people in */
function CardsReport() {
  const { data: c } = useStaff<CardsUse>('/api/staff/cards')
  if (!c) return null
  const share = c.active_sites_30d ? Math.round((c.sites_30d / c.active_sites_30d) * 100) : 0
  return (
    <Section title="Share cards">
      <List>
        <Line label="Cards made" value={c.cards_30d.toLocaleString()} note="30 days" />
        <Line label="Active sites that made one" value={`${share}%`} note={`${c.sites_30d} of ${c.active_sites_30d}, goal 15%`} tone={share >= 15 ? 'ok' : undefined} />
        <Line label="Times a card's page was opened" value={c.opens.toLocaleString()} />
        <Line label="Sign-ups from cards" value={c.signups_30d.toLocaleString()} note="30 days" />
        {c.by_card.map((x) => (
          <Line key={x.code} label={`${x.code} · ${x.site || 'Site hidden'}`} value={`${x.signups.toLocaleString()} ${x.signups === 1 ? 'sign-up' : 'sign-ups'}`} note={`${x.views.toLocaleString()} opens`} />
        ))}
      </List>
    </Section>
  )
}

function UsageTab() {
  const { data: u, error } = useStaff<Usage>('/api/staff/usage')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!u) return <Loading />
  const rejected = Object.entries(u.rejected).sort((a, b) => b[1][0] - a[1][0])
  const turnedAway = rejected.filter(([k]) => k !== 'bot' && k !== 'shielded').reduce((a, [, v]) => a + v[1], 0)
  const ai = Object.entries(u.ai_calls).sort((a, b) => b[1] - a[1])
  const capOf = (x: SiteUse) => {
    const worst = [...x.caps].sort((a, b) => b.used / Math.max(1, b.cap) - a.used / Math.max(1, a.cap))[0]
    return worst ? `${worst.used.toLocaleString()} of ${worst.cap.toLocaleString()} ${worst.feature}` : ''
  }
  return (
    <>
      <Strip
        items={[
          { label: 'Events, 30 days', value: u.top.reduce((a, x) => a + x.events_30d, 0).toLocaleString(), note: 'all sites' },
          { label: 'Near a cap', value: u.near_cap.length.toLocaleString(), note: '70% or more' },
          { label: 'Traffic spikes', value: u.spikes.length.toLocaleString(), note: '10× normal' },
          { label: 'Turned away', value: turnedAway.toLocaleString(), note: 'last 2 days' },
          { label: 'API requests', value: u.api_requests_30d.toLocaleString(), note: '30 days' },
          { label: 'AI app calls', value: ai.reduce((a, [, n]) => a + n, 0).toLocaleString(), note: '30 days' },
        ]}
      />
      <Section title="Top sites" count={u.top.length}>
        {u.top.length === 0 ? (
          <p className="text-md text-fg-3">No sites yet.</p>
        ) : (
          <List>
            {u.top.map((x) => (
              <Line key={x.id} label={`${x.name} · ${x.team}`} value={`${x.events_30d.toLocaleString()} events`} note={capOf(x)} tone={x.max_pct >= 100 ? 'red' : x.max_pct >= 70 ? 'amber' : 'ok'} />
            ))}
          </List>
        )}
      </Section>
      <Section title="Near or over a cap" count={u.near_cap.length}>
        {u.near_cap.length === 0 ? (
          <p className="text-md text-fg-3">Every site is under 70% of its caps.</p>
        ) : (
          <List>
            {u.near_cap.map((x) => (
              <Line key={x.id} label={`${x.name} · ${x.team}`} value={`${Math.round(x.max_pct)}%`} note={capOf(x)} tone={x.max_pct >= 100 ? 'red' : 'amber'} />
            ))}
          </List>
        )}
      </Section>
      <Section title="Signs of abuse" count={u.spikes.length + u.over_cap_repeat.length + u.bad_keys.length}>
        <List>
          {u.spikes.map((x) => (
            <Line key={'s' + x.id} label={`${x.name} at ${Math.round(x.today / Math.max(1, x.normal))}× its normal traffic`} value={`${x.today.toLocaleString()} today`} note={`normal ${Math.round(x.normal).toLocaleString()} a day`} tone="amber" />
          ))}
          {u.over_cap_repeat.map((x) => (
            <Line key={'o' + x.id} label={`${x.name} over its cap ${x.over_months} of the last 3 months`} value="Upgrade or cap hard" tone="amber" />
          ))}
          {u.bad_keys.map(([ip, n]) => (
            <Line key={'k' + ip} label={`${ip} keeps sending unknown keys`} value={`${n.toLocaleString()} times`} note="since the server started" tone={n > 1000 ? 'red' : 'amber'} />
          ))}
          {u.spikes.length + u.over_cap_repeat.length + u.bad_keys.length === 0 && <Line label="Nothing unusual" value="" />}
        </List>
      </Section>
      <Section title="Turned away, by reason" count={rejected.length}>
        {rejected.length === 0 ? (
          <p className="text-md text-fg-3">Nothing turned away in the last 30 days.</p>
        ) : (
          <List>
            {rejected.map(([k, [month, recent]]) => (
              <Line key={k} label={REASON[k] ?? k} value={month.toLocaleString()} note={`${recent.toLocaleString()} in the last 2 days`} />
            ))}
          </List>
        )}
      </Section>
      <CardsReport />
      <Section title="AI app calls, by tool" count={ai.length} closed={ai.length === 0}>
        {ai.length === 0 ? (
          <p className="text-md text-fg-3">No AI app calls in the last 30 days.</p>
        ) : (
          <List>
            {ai.map(([tool, n]) => (
              <Line key={tool} label={tool} value={n.toLocaleString()} />
            ))}
          </List>
        )}
      </Section>
    </>
  )
}

/* ── Server (AD-4): the last 7 days, and when to move to a bigger machine ── */

type Minute = { metrics: Record<string, [string, number][]> }
const HEALTH = [
  'process_memory_bytes', 'go_memory_bytes', 'go_memory_limit', 'mem_total_bytes', 'mem_available_bytes', 'swap_used_bytes', 'cpu_pct', 'cpu_steal_pct', 'gc_cpu_pct',
  'ingest_delay_p95_s', 'batches_waiting', 'disk_free_pct', 'disk_free_bytes', 'uptime_seconds', 'cert_days_left', 'p95_ms_capture', 'p95_ms_api', 'errors5xx_pct_capture', 'errors5xx_pct_api',
]

/** a minute series as hourly averages (or maxima), for a 7-day line */
function hourly(rows: [string, number][] = [], how: 'avg' | 'max' = 'avg') {
  const by = new Map<string, number[]>()
  for (const [t, v] of rows) {
    const h = t.slice(0, 13)
    by.set(h, [...(by.get(h) ?? []), v])
  }
  const keys = [...by.keys()].sort()
  return { labels: keys.map((k) => k + ':00:00Z'), values: keys.map((k) => { const vs = by.get(k)!; return how === 'max' ? Math.max(...vs) : vs.reduce((a, b) => a + b, 0) / vs.length }) }
}

function ServerTab() {
  const m = useStaff<Minute>(`/api/staff/minute?hours=168&metrics=${HEALTH.join(',')}`)
  const d = useStaff<Daily>('/api/staff/daily?days=30&metrics=data_bytes')
  const error = m.error || d.error
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!m.data || !d.data) return <Loading />
  const s = m.data.metrics
  const last = (k: string) => s[k]?.[s[k].length - 1]?.[1]
  const total = last('mem_total_bytes')
  const limit = last('go_memory_limit')
  // restarts: each time the process uptime goes down, in the last 24 hours
  const up = (s.uptime_seconds ?? []).filter(([t]) => Date.now() - Date.parse(t) < 864e5)
  const restarts = up.reduce((n, [, v], i) => (i > 0 && v < up[i - 1][1] ? n + 1 : n), 0)
  // the spec's upgrade rule: any of these on 3 days in a row
  const dayHeld = (k: string, over: (v: number) => boolean) => {
    const days = new Map<string, boolean>()
    for (const [t, v] of s[k] ?? []) {
      const day = t.slice(0, 10)
      days.set(day, (days.get(day) ?? false) || over(v))
    }
    return [...days.entries()].sort().slice(-3).filter(([, x]) => x).length
  }
  const rules: [string, number][] = [
    ['Server memory over 70% of its limit', limit && limit < 2 ** 62 ? dayHeld('go_memory_bytes', (v) => v > 0.7 * limit) : 0],
    ['Swap over 256 MB', dayHeld('swap_used_bytes', (v) => v > 256 * 2 ** 20)],
    ['Ingest delay (p95) over 30 s', dayHeld('ingest_delay_p95_s', (v) => v > 30)],
    ['Garbage collection over 10% of CPU', dayHeld('gc_cpu_pct', (v) => v > 10)],
  ]
  // days until the disk fills, at the growth rate of the data folder over the last 14 days
  const sizes = (d.data.metrics.data_bytes ?? []).filter((r) => r.value > 0)
  const span = sizes.slice(-14)
  const perDay = span.length > 1 ? (span[span.length - 1].value - span[0].value) / (span.length - 1) : 0
  const free = last('disk_free_bytes')
  const daysLeft = perDay > 0 && free ? Math.floor(free / perDay) : null
  const chart = (title: string, series: { labels: string[]; values: number[] }, format: (n: number) => string, note?: string) => (
    <Card key={title} label={title} title={title} action={note ? <span className="tabular text-sm text-fg-3">{note}</span> : undefined}>
      <div className="p-3">{series.values.length > 1 ? <LineChart labels={series.labels} series={series.values} format={format} height={160} name={title} /> : <p className="px-1 py-8 text-md text-fg-3">Measuring. The first hours appear soon.</p>}</div>
    </Card>
  )
  const pct = (n: number) => `${n.toFixed(1)}%`
  const secs = (n: number) => (n < 1 ? `${Math.round(n * 1000)} ms` : `${n.toFixed(1)} s`)
  const delay = last('ingest_delay_p95_s')
  const disk = last('disk_free_pct')
  const cert = last('cert_days_left')
  return (
    <>
      <Strip
        items={[
          { label: 'Process memory', value: mb(last('process_memory_bytes')), note: total ? `of ${mb(total)}` : undefined },
          { label: 'CPU', value: last('cpu_pct') == null ? '–' : pct(last('cpu_pct')!), note: last('cpu_steal_pct') ? `steal ${pct(last('cpu_steal_pct')!)}` : 'last minute' },
          { label: 'Ingest delay', value: delay == null ? '–' : secs(delay), note: 'p95' },
          { label: 'Disk free', value: disk == null ? '–' : `${Math.round(disk)}%`, note: daysLeft == null ? undefined : `about ${daysLeft} days left` },
          { label: 'Restarts', value: restarts.toLocaleString(), note: '24 h' },
          { label: 'Certificate', value: cert == null ? '–' : `${Math.floor(cert)} days`, note: 'until it expires' },
        ]}
      />
      <Section title="When to move to a bigger server">
        <p className="mb-3 text-md text-pretty text-fg-3">Move to 2 GB (e2-small) when any of these holds on 3 days in a row, or when the disk is on course to fill within 60 days. Resizing keeps the disk and address and takes about 5 minutes: do it at night, Lagos time, and post it on the status page.</p>
        <List>
          {rules.map(([label, n]) => (
            <Line key={label} label={label} value={`${n} of the last 3 days`} tone={n >= 3 ? 'red' : n > 0 ? 'amber' : 'ok'} />
          ))}
          <Line label="Disk full at today's growth" value={daysLeft == null ? 'Not enough history yet' : `in about ${daysLeft} days`} note={perDay > 0 ? `${mb(perDay)} a day` : undefined} tone={daysLeft == null ? 'ok' : daysLeft < 21 ? 'red' : daysLeft < 60 ? 'amber' : 'ok'} />
        </List>
      </Section>
      <div className="mt-10 grid gap-4 lg:grid-cols-2">
        {chart('Process memory', hourly(s.process_memory_bytes, 'max'), (n) => mb(n), 'hourly peak')}
        {chart('Server memory (Go)', hourly(s.go_memory_bytes, 'max'), (n) => mb(n), limit && limit < 2 ** 62 ? `limit ${mb(limit)}` : undefined)}
        {chart('CPU', hourly(s.cpu_pct), pct)}
        {chart('Ingest delay (p95)', hourly(s.ingest_delay_p95_s, 'max'), secs, 'hourly worst')}
        {chart('Swap in use', hourly(s.swap_used_bytes, 'max'), (n) => mb(n))}
        {chart('Disk free', hourly(s.disk_free_pct), (n) => `${Math.round(n)}%`)}
        {chart('Collector response (p95)', hourly(s.p95_ms_capture, 'max'), (n) => `${Math.round(n)} ms`)}
        {chart('Dashboard API response (p95)', hourly(s.p95_ms_api, 'max'), (n) => `${Math.round(n)} ms`)}
      </div>
    </>
  )
}

/* ── Money (AD-6): costs by month, and what they come to per event and per site ── */

type MoneyMonth = { month: string; lines: Record<string, number>; notes: Record<string, string>; total: number; cash: number; events: number; active_sites: number; cost_per_million_events: number | null; cost_per_active_site: number | null }
type Money = { months: MoneyMonth[]; lines: string[]; counted?: { months?: { month: string; events: number; replays: number; r2_class_a: number; r2_class_b: number; emails: number; r2_estimate_usd: number }[] } }

const LINE: Record<string, [string, string]> = {
  server: ['Server', 'Google Cloud: the machine, its disk, address and outbound data'],
  storage: ['Storage', 'Cloudflare R2: backups and replays'],
  email: ['Email', 'Resend and Brevo'],
  domain: ['Domain and tools', 'Cloudflare Registrar and any paid tools'],
  payment_fees: ['Payment fees', 'Polar or Paystack, once payments are on'],
  credits: ['Credits used', 'Cloud credits that paid part of the bill'],
}
const monthName = (m: string) => new Date(m + '-01T12:00:00Z').toLocaleDateString('en-GB', { month: 'long', year: 'numeric' })
const usd = (n: number | null | undefined) => (n == null ? '–' : `$${n.toLocaleString('en-US', { minimumFractionDigits: n < 100 ? 2 : 0, maximumFractionDigits: 2 })}`)

function CostRow({ month, line, value, note, onSaved }: { month: string; line: string; value?: number; note?: string; onSaved: () => void }) {
  const [v, setV] = useState(value == null ? '' : String(value))
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const changed = v !== (value == null ? '' : String(value))
  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      await api('/api/staff/costs', { month, line, amount_usd: Number(v) || 0, note: note ?? '' })
      onSaved()
    } catch (e) {
      setErr((e as ApiError).message || 'Could not save.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Row title={LINE[line]?.[0] ?? line} help={err || LINE[line]?.[1]}>
      <span className="flex items-center gap-2">
        <Input value={v} onChange={(e) => setV(e.target.value.replace(/[^0-9.]/g, ''))} inputMode="decimal" placeholder="0.00" leading={<span className="text-fg-4">$</span>} className="w-[140px]" aria-label={`${LINE[line]?.[0]} in ${month}, in US dollars`} />
        {changed && (
          <Button size="sm" variant="primary" onClick={save} disabled={busy}>
            Save
          </Button>
        )}
      </span>
    </Row>
  )
}

function MoneyTab() {
  const [n, setN] = useState(0)
  const { data: m, error } = useStaff<Money>(`/api/staff/money?n=${n}`)
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!m) return <Loading />
  const now = m.months[0]
  const counted = m.counted?.months?.[0]
  return (
    <>
      <Strip
        items={[
          { label: 'Costs this month', value: usd(now.total), note: monthName(now.month) },
          { label: 'Paid after credits', value: usd(now.cash) },
          { label: 'Per million events', value: usd(now.cost_per_million_events), note: `${now.events.toLocaleString()} events` },
          { label: 'Per active site', value: usd(now.cost_per_active_site), note: `${now.active_sites} sites` },
          { label: 'Revenue', value: '–', note: 'payments not connected' },
        ]}
      />
      <Section title={`Costs, ${monthName(now.month)}`}>
        <FormCard>
          {m.lines.map((l) => (
            <CostRow key={l + now.month + (now.lines[l] ?? '')} month={now.month} line={l} value={now.lines[l]} note={now.notes[l]} onSaved={() => setN((x) => x + 1)} />
          ))}
        </FormCard>
      </Section>
      <Section title="Last 6 months">
        <List>
          {m.months.map((x) => (
            <Line key={x.month} label={monthName(x.month)} value={usd(x.total)} note={`${usd(x.cash)} paid · ${x.cost_per_million_events == null ? 'no events' : usd(x.cost_per_million_events) + ' per million events'}`} />
          ))}
        </List>
      </Section>
      {counted && (
        <Section title="What the server counted this month">
          <List>
            <Line label="Events stored" value={counted.events.toLocaleString()} />
            <Line label="Replays started" value={counted.replays.toLocaleString()} />
            <Line label="R2 writes and reads" value={`${counted.r2_class_a.toLocaleString()} · ${counted.r2_class_b.toLocaleString()}`} note="Class A · Class B" />
            <Line label="R2 bill, estimated" value={usd(counted.r2_estimate_usd)} note="after the free allowance" />
            <Line label="Emails sent" value={counted.emails.toLocaleString()} />
          </List>
        </Section>
      )}
    </>
  )
}

/* ── Trust (AD-7): backups, the audit copy, email, sign-in security, data requests ── */

type Backup = { at?: string; bytes?: number; name?: string; ok?: boolean; error?: string; seconds?: number; events?: number }
type Trust = {
  backup: { daily?: Backup; hourly?: Backup; restore_test?: Backup; hourly_failures?: unknown }
  audit_shipped: string
  cert_days: number
  mail: Record<string, number>
  mail_kinds: Record<string, number>
  signins: { failed_24h: number; top_addresses: { key: string; n: number }[]; accounts: number; strong: number; keys_new_30d: number; keys_idle_90d: number }
  requests: { kind: string; status: string; received: string; due?: string; done?: string }[]
}

function TrustTab() {
  const { data: t, error } = useStaff<Trust>('/api/staff/trust')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!t) return <Loading />
  const hrs = (iso?: string) => (iso ? (Date.now() - Date.parse(iso)) / 36e5 : Infinity)
  const b = t.backup
  const sent = (t.mail.sent_main ?? 0) + (t.mail.sent_fallback ?? 0)
  const failed = (t.mail.failed_main ?? 0) + (t.mail.failed_fallback ?? 0) + (t.mail.undelivered ?? 0)
  const strongPct = t.signins.accounts ? Math.round((100 * t.signins.strong) / t.signins.accounts) : 0
  const open = t.requests.filter((r) => !r.done && r.status !== 'done' && r.status !== 'verified')
  return (
    <>
      <Strip
        items={[
          { label: 'Last backup', value: b.hourly?.at ? ago(b.hourly.at) : 'Never', note: 'hourly' },
          { label: 'Restore test', value: b.restore_test?.ok ? 'Passed' : b.restore_test ? 'Failed' : 'Never', note: b.restore_test?.at ? ago(b.restore_test.at) : undefined },
          { label: 'Audit copy', value: t.audit_shipped ? ago(t.audit_shipped) : 'Never', note: 'off the server' },
          { label: 'Certificate', value: t.cert_days ? `${Math.floor(t.cert_days)} days` : '–' },
          { label: 'Emails failed', value: failed.toLocaleString(), note: `of ${sent.toLocaleString()} sent, 30 days` },
          { label: 'Strong sign-in', value: `${strongPct}%`, note: 'passkey or authenticator' },
        ]}
      />
      <Section title="Backups">
        <List>
          <Line label="Daily backup" value={b.daily?.at ? ago(b.daily.at) : 'Never'} note={b.daily?.bytes ? mb(b.daily.bytes) : undefined} tone={hrs(b.daily?.at) > 26 ? 'red' : 'ok'} />
          <Line label="Hourly backup" value={b.hourly?.at ? ago(b.hourly.at) : 'Never'} note={b.hourly?.bytes ? mb(b.hourly.bytes) : undefined} tone={hrs(b.hourly?.at) > 3 ? 'red' : 'ok'} />
          <Line label="Restore test" value={b.restore_test ? (b.restore_test.ok ? 'Passed' : 'Failed') : 'Never'} note={b.restore_test?.at ? `${ago(b.restore_test.at)}${b.restore_test.seconds ? `, ${b.restore_test.seconds} s` : ''}` : undefined} tone={!b.restore_test || !b.restore_test.ok ? 'red' : hrs(b.restore_test.at) > 8 * 24 ? 'amber' : 'ok'} />
          <Line label="Audit log copied off the server" value={t.audit_shipped ? ago(t.audit_shipped) : 'Never'} note="every hour, encrypted, kept 365 days" tone={hrs(t.audit_shipped) > 3 ? 'amber' : 'ok'} />
          <Line label="Certificate" value={t.cert_days ? `${Math.floor(t.cert_days)} days left` : '–'} tone={!t.cert_days ? 'ok' : t.cert_days < 7 ? 'red' : t.cert_days < 21 ? 'amber' : 'ok'} />
        </List>
      </Section>
      <Section title="Email, last 30 days">
        <List>
          <Line label="Sent by the main provider" value={(t.mail.sent_main ?? 0).toLocaleString()} note="Resend" />
          <Line label="Sent by the fallback" value={(t.mail.sent_fallback ?? 0).toLocaleString()} note="Brevo, when Resend is full or down" tone={(t.mail.sent_fallback ?? 0) > 0 ? 'amber' : 'ok'} />
          <Line label="A provider failed" value={((t.mail.failed_main ?? 0) + (t.mail.failed_fallback ?? 0)).toLocaleString()} note="then the next one tried" tone={(t.mail.failed_main ?? 0) + (t.mail.failed_fallback ?? 0) > 0 ? 'amber' : 'ok'} />
          <Line label="Not delivered at all" value={(t.mail.undelivered ?? 0).toLocaleString()} tone={(t.mail.undelivered ?? 0) > 0 ? 'red' : 'ok'} />
          {Object.entries(t.mail_kinds)
            .sort((a, z) => z[1] - a[1])
            .map(([k, n]) => (
              <Line key={k} label={`Sent: ${k.replace(/_/g, ' ')}`} value={n.toLocaleString()} />
            ))}
        </List>
      </Section>
      <Section title="Sign-in security">
        <List>
          <Line label="Failed sign-ins, 24 h" value={t.signins.failed_24h.toLocaleString()} tone={t.signins.failed_24h > 50 ? 'amber' : 'ok'} />
          {t.signins.top_addresses.map((a) => (
            <Line key={a.key} label={`Failed from ${a.key || 'an unknown address'}`} value={a.n.toLocaleString()} note="24 h" tone={a.n > 20 ? 'amber' : 'ok'} />
          ))}
          <Line label="Accounts with a passkey or authenticator" value={`${t.signins.strong} of ${t.signins.accounts}`} />
          <Line label="API keys made, 30 days" value={t.signins.keys_new_30d.toLocaleString()} />
          <Line label="API keys unused for 90 days" value={t.signins.keys_idle_90d.toLocaleString()} note="worth revoking" tone={t.signins.keys_idle_90d > 0 ? 'amber' : 'ok'} />
        </List>
      </Section>
      <Section title="Data requests" count={open.length}>
        {t.requests.length === 0 ? (
          <p className="text-md text-fg-3">No deletion or export requests yet. Deletions are due 30 days after they arrive.</p>
        ) : (
          <List>
            {t.requests.map((r, i) => (
              <Line key={i} label={`${r.kind[0].toUpperCase()}${r.kind.slice(1)}, ${r.status}`} value={r.done ? `done ${ago(r.done)}` : r.due ? `due ${new Date(r.due).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })}` : 'running'} note={`received ${ago(r.received)}`} tone={!r.done && r.due && Date.parse(r.due) - Date.now() < 5 * 864e5 ? 'red' : 'ok'} />
            ))}
          </List>
        )}
      </Section>
    </>
  )
}

/* ── Self-host installs (AD-9): from the anonymous daily heartbeats ── */

type KV = { key: string; n: number }
type Installs = { active: number; active_prev: number; quiet_after_week: number; new_per_week: KV[]; versions: KV[]; hosts: KV[]; setup: KV[]; sizes: KV[]; features: KV[] }

const HOST: Record<string, string> = { railway: 'Railway', render: 'Render', fly: 'Fly', 'cloud-run': 'Google Cloud Run', cloudflare: 'Cloudflare', kubernetes: 'Kubernetes', docker: 'Docker', vps: 'A server (systemd)', other: 'Somewhere else' }
const SETUP: Record<string, string> = { ok: 'Set up and receiving events', no_owner: 'Stuck before the first account', no_https: 'Stuck without HTTPS', no_site: 'Stuck before the first site', no_events: 'Stuck waiting for the first event', no_email: 'Working, but email is not set up' }
const FEATURE: Record<string, string> = { errors: 'Errors', uptime: 'Uptime', replays: 'Replays', status_pages: 'Status pages', flags: 'Feature flags', experiments: 'Experiments', links: 'Short links', backups: 'Backups' }

function InstallsTab() {
  const { data: d, error } = useStaff<Installs>('/api/staff/installs')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!d) return <Loading />
  const ok = d.setup.find((x) => x.key === 'ok')?.n ?? 0
  const weeks: string[] = []
  for (let i = 11; i >= 0; i--) {
    const t = new Date(Date.now() - i * 7 * 864e5)
    t.setUTCDate(t.getUTCDate() - ((t.getUTCDay() + 6) % 7))
    weeks.push(t.toISOString().slice(0, 10))
  }
  const newTotal = d.new_per_week.reduce((a, x) => a + x.n, 0)
  const rows = (list: KV[], label: (k: string) => string, tone?: (k: string) => Tone) =>
    list.length === 0 ? (
      <p className="text-md text-fg-3">No heartbeats yet.</p>
    ) : (
      <List>
        {list.map((x) => (
          <Line key={x.key} label={label(x.key)} value={x.n.toLocaleString()} note={d.active ? `${Math.round((100 * x.n) / d.active)}%` : undefined} tone={tone?.(x.key)} />
        ))}
      </List>
    )
  return (
    <>
      <Strip
        items={[
          { label: 'Active installs', value: d.active.toLocaleString(), note: 'a heartbeat in 7 days', change: d.active_prev ? (100 * (d.active - d.active_prev)) / d.active_prev : undefined },
          { label: 'New, 12 weeks', value: newTotal.toLocaleString() },
          { label: 'Fully set up', value: d.active ? `${Math.round((100 * ok) / d.active)}%` : '–', note: 'receiving events' },
          { label: 'Went quiet', value: d.quiet_after_week.toLocaleString(), note: 'after their first week', better: 'down' },
          { label: 'Versions in use', value: d.versions.length.toLocaleString() },
        ]}
      />
      <Section title="New installs per week">
        <Card label="New installs per week" title="New installs per week" action={<span className="tabular text-sm text-fg-3">{newTotal.toLocaleString()} in 12 weeks</span>}>
          <div className="p-3">
            <BarChart lines={[{ name: 'New installs', color: 'var(--accent)', rows: weeks.map((w) => ({ t: w + 'T00:00:00Z', value: d.new_per_week.find((x) => x.key === w)?.n ?? 0 })) }]} times={weeks.map((w) => w + 'T00:00:00Z')} interval="week" tz="UTC" height={180} compact />
          </div>
        </Card>
      </Section>
      <Section title="Setup" count={d.setup.length}>{rows(d.setup, (k) => SETUP[k] ?? k, (k) => (k === 'ok' || k === 'no_email' ? 'ok' : 'amber'))}</Section>
      <Section title="Versions in use" count={d.versions.length}>{rows(d.versions, (k) => k || 'unknown')}</Section>
      <Section title="Where they run" count={d.hosts.length}>{rows(d.hosts, (k) => HOST[k] ?? k)}</Section>
      <Section title="Features in use" count={d.features.length}>{rows(d.features, (k) => FEATURE[k] ?? k)}</Section>
      <Section title="Events per day" count={d.sizes.length}>{rows(d.sizes, (k) => (k === '0' ? 'None' : k))}</Section>
      <p className="mt-6 text-sm text-fg-4">Self-hosted copies send one anonymous heartbeat a day unless their owner turns it off. No domains, addresses, emails or event data. The hosted service never sends one.</p>
    </>
  )
}

/* ── Retention (AD-10): cohorts, sites that stay, features in use, sites gone silent ── */

type Cohort = { week: string; signed_up: number; activated: number; weeks: (number | null)[] }
type Retention = {
  cohorts: Cohort[]
  sites: { eligible_30: number; still_30: number; eligible_90: number; still_90: number }
  active_teams: number
  adoption: { key: string; teams: number }[]
  silent: { name: string; team: string; last: string }[]
}
const ADOPT: Record<string, string> = { analytics: 'Analytics', errors: 'Errors', uptime: 'Uptime', replays: 'Replays', links: 'Short links', revenue: 'Revenue', flags: 'Feature flags', status_pages: 'Status pages' }
const weekName = (w: string) => new Date(w + 'T12:00:00Z').toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })
const share = (v: number | null | undefined) => (v == null ? '–' : `${Math.round(v * 100)}%`)

function CohortTable({ rows }: { rows: Cohort[] }) {
  return (
    <div className="overflow-x-auto rounded-[10px] bg-raised shadow-control">
      <table className="w-full min-w-[520px] text-md">
        <thead>
          <tr className="text-left text-sm text-fg-3">
            {['Signed up the week of', 'Signed up', 'Activated', 'Week 1', 'Week 4', 'Week 12'].map((h, i) => (
              <th key={h} className={cn('px-3 py-2.5 font-normal', i > 0 && 'text-right')}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {[...rows].reverse().map((c) => (
            <tr key={c.week} className="border-t border-[var(--neutral-4)]">
              <td className="px-3 py-2 text-fg-2">{weekName(c.week)}</td>
              <td className="tabular px-3 py-2 text-right text-fg-1">{c.signed_up}</td>
              <td className="tabular px-3 py-2 text-right text-fg-1">{c.activated}</td>
              {c.weeks.map((v, i) => (
                <td key={i} className="tabular px-3 py-2 text-right">
                  {v == null ? (
                    <span className="text-fg-4">–</span>
                  ) : (
                    <span className="rounded-2xs px-1.5 py-px text-fg-1" style={{ background: `oklch(from var(--accent) l c h / ${0.06 + v * 0.3})` }}>
                      {share(v)}
                    </span>
                  )}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function RetentionTab() {
  const { data: r, error } = useStaff<Retention>('/api/staff/retention')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!r) return <Loading />
  const lived = (k: number) => r.cohorts.filter((c) => c.weeks[k] != null)
  const avg = (k: number) => {
    const xs = lived(k)
    const act = xs.reduce((a, c) => a + c.activated, 0)
    return act ? xs.reduce((a, c) => a + (c.weeks[k] ?? 0) * c.activated, 0) / act : null
  }
  return (
    <>
      <Strip
        items={[
          { label: 'Still active, week 1', value: share(avg(0)), note: 'of activated accounts' },
          { label: 'Week 4', value: share(avg(1)) },
          { label: 'Week 12', value: share(avg(2)) },
          { label: 'Sites sending at 30 days', value: r.sites.eligible_30 ? share(r.sites.still_30 / r.sites.eligible_30) : '–', note: `${r.sites.eligible_30} old enough` },
          { label: 'At 90 days', value: r.sites.eligible_90 ? share(r.sites.still_90 / r.sites.eligible_90) : '–', note: `${r.sites.eligible_90} old enough` },
          { label: 'Went silent', value: r.silent.length.toLocaleString(), note: 'this week', better: 'down' },
        ]}
      />
      <Section title="Cohorts by sign-up week">
        <CohortTable rows={r.cohorts} />
        <p className="mt-3 text-sm text-fg-4">Of the accounts that got their first event, the share whose sites still sent events 1, 4 and 12 weeks after sign-up. A dash means the week hasn't come yet.</p>
      </Section>
      <Section title="Features in use" count={r.active_teams}>
        {r.active_teams === 0 ? (
          <p className="text-md text-fg-3">No team sent events in the last 30 days.</p>
        ) : (
          <List>
            {r.adoption.map((a) => (
              <Line key={a.key} label={ADOPT[a.key] ?? a.key} value={share(a.teams / r.active_teams)} note={`${a.teams} of ${r.active_teams} active teams`} />
            ))}
          </List>
        )}
      </Section>
      <Section title="Went silent" count={r.silent.length}>
        {r.silent.length === 0 ? (
          <p className="text-md text-fg-3">Every site that sent events last week is still sending.</p>
        ) : (
          <List>
            {r.silent.map((x, i) => (
              <Line key={i} label={`${x.name} · ${x.team}`} value={`last ${weekName(x.last)}`} note="a lost install or a broken script" tone="amber" />
            ))}
          </List>
        )}
      </Section>
    </>
  )
}

/* ── Weekly review (AD-10): Monday, 30 minutes, one decision ── */

type Review = {
  week: string
  numbers: Record<string, { now: number; prev: number }>
  cohort: Cohort | null
  top_sites: { name: string; events: number }[]
  cost_per_million: number | null
  alerts: { level: string; title: string; at: string; open: boolean }[]
  decisions: { date: string; metric: string; decision: string }[]
  metrics: string[]
  unused: string[]
  decided_this_week: boolean
}
const METRIC: Record<string, string> = { growth: 'Growth', activation: 'Activation', retention: 'Retention', top_sites: 'Top sites', cost: 'Cost per million events', alerts: 'Alerts', server: 'Server', self_host: 'Self-host installs', other: 'Something else' }

function ReviewTab() {
  const [n, setN] = useState(0)
  const { data: v, error } = useStaff<Review>(`/api/staff/review?n=${n}`)
  const [metric, setMetric] = useState('growth')
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!v) return <Loading />
  const ch = (k: string) => {
    const p = v.numbers[k]
    return p && p.prev ? (100 * (p.now - p.prev)) / p.prev : undefined
  }
  const num = (k: string) => (v.numbers[k]?.now ?? 0).toLocaleString()
  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      await api('/api/staff/decisions', { metric, decision: text })
      setText('')
      setN((x) => x + 1)
    } catch (e) {
      setErr((e as ApiError).message || 'Could not save.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <p className="mt-6 text-md text-fg-3">The week of {weekName(v.week)}, against the week before.</p>
      <Strip
        items={[
          { label: 'Sign-ups', value: num('signups'), change: ch('signups') },
          { label: 'Sites added', value: num('sites_added'), change: ch('sites_added') },
          { label: 'Installed', value: num('installed'), change: ch('installed') },
          { label: 'Events', value: num('events'), change: ch('events') },
          { label: 'Activated', value: v.cohort ? share(v.cohort.signed_up ? v.cohort.activated / v.cohort.signed_up : null) : '–', note: v.cohort ? `cohort of ${weekName(v.cohort.week)}` : 'no cohort yet' },
          { label: 'Per million events', value: v.cost_per_million == null ? '–' : `$${v.cost_per_million.toFixed(2)}`, note: 'this month' },
        ]}
      />
      <Section title="Retention, newest cohort">
        {v.cohort ? <CohortTable rows={[v.cohort]} /> : <p className="text-md text-fg-3">No cohort has lived its first week yet.</p>}
      </Section>
      <Section title="Top sites this week" count={v.top_sites.length}>
        {v.top_sites.length === 0 ? (
          <p className="text-md text-fg-3">No site sent events this week.</p>
        ) : (
          <List>
            {v.top_sites.map((t) => (
              <Line key={t.name} label={t.name} value={`${t.events.toLocaleString()} events`} />
            ))}
          </List>
        )}
      </Section>
      <Section title="Alerts that fired" count={v.alerts.length}>
        {v.alerts.length === 0 ? (
          <p className="text-md text-fg-3">No alerts this week.</p>
        ) : (
          <List>
            {v.alerts.map((a, i) => (
              <Line key={i} label={a.title} value={a.open ? 'still open' : 'cleared'} note={ago(a.at)} tone={a.level === 'red' ? 'red' : 'amber'} />
            ))}
          </List>
        )}
      </Section>
      <Section title="Decision" count={v.decided_this_week ? 1 : 0}>
        <div className="flex flex-col gap-3">
          <p className="text-md text-fg-3">{v.decided_this_week ? 'This week has its decision. Add another if the numbers called for it.' : 'One decision for this week, and the number it rests on.'}</p>
          <PillSelect label="Rests on" value={metric} onChange={setMetric} options={v.metrics.map((m) => ({ id: m, label: METRIC[m] ?? m }))} />
          <textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            rows={3}
            maxLength={1000}
            aria-label="The decision"
            placeholder="Write to the 4 stuck accounts, and make the Cloudflare guide the first choice."
            className="w-full resize-y rounded-[8px] bg-raised px-3 py-2.5 text-md text-fg-1 shadow-control hover-fine:not-focus:shadow-[var(--shadow-control-hover)] transition-[box-shadow] duration-[var(--dur-1)] outline-none placeholder:text-fg-4"
          />
          {err && <p className="text-sm text-danger-text">{err}</p>}
          <div>
            <Button variant="primary" onClick={save} disabled={busy || !text.trim()}>
              Log the decision
            </Button>
          </div>
        </div>
      </Section>
      {v.unused.length > 0 && (
        <Section title="Numbers no decision used this month" count={v.unused.length}>
          <List>
            {v.unused.map((m) => (
              <Line key={m} label={METRIC[m] ?? m} value="worth dropping" tone="amber" />
            ))}
          </List>
        </Section>
      )}
      <Section title="Decision log" count={v.decisions.length}>
        {v.decisions.length === 0 ? (
          <p className="text-md text-fg-3">No decisions yet.</p>
        ) : (
          <List>
            {v.decisions.map((d, i) => (
              <Line key={i} label={d.decision} value={new Date(d.date + 'T12:00:00Z').toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })} note={METRIC[d.metric] ?? d.metric} />
            ))}
          </List>
        )}
      </Section>
    </>
  )
}

/* ── Access log ──────────────────────────────────────── */

function AccessTab() {
  const { data, error } = useStaff<{ entries: Entry[] }>('/api/staff/audit')
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!data) return <Loading />
  return (
    <Section title="Access log" count={data.entries.length}>
      <List>
        {data.entries.map((e, i) => {
          let d: { ip?: string; page?: string } = {}
          try {
            d = JSON.parse(e.detail)
          } catch {
            /* older entries */
          }
          return (
            <ListRow key={i}>
              <span className="tabular w-[110px] shrink-0 text-sm text-fg-3">{new Date(e.at).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}</span>
              <span className="min-w-0 flex-1 truncate text-fg-1">
                {WHAT[e.action] ?? e.action}
                {d.page && <span className="ml-2 font-mono text-[12px] text-fg-4">{d.page.replace('/api/staff/', '')}</span>}
              </span>
              <span className="tabular hidden shrink-0 text-sm text-fg-4 sm:inline">{d.ip}</span>
            </ListRow>
          )
        })}
      </List>
    </Section>
  )
}
