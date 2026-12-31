import { useState } from 'react'
import { Button } from '@platform/ui/components/primitives'
import { Switch } from '@platform/ui/components/controls'
import { Block } from '../components/Block'
import { CopyButton } from '@platform/ui/components/product'
import { DataTable } from '../components/DataTable'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { api, ApiError, patch, useResource } from '../lib/api'

/* ─────────────────────────────────────────────────────────
 * SERVER (instance admins only)
 *   sign-ups     pause by hand, why they paused on their own,
 *                the waitlist, today's email (PRD 34.4.4)
 *   backups      the last nightly copy; run one now (34.4.5)
 *   abuse        reported links and pages; take down, suspend
 *                the team, dismiss, restore (34.4.7)
 *   link sites   new sites links go to that the check couldn't clear;
 *                allow (their links open) or block (Deep Links DL-41)
 *   disk         how full, what uses it; emails at 80 and 90%,
 *                capture waits at 95% (SH-23)
 *   incident     the switches for a bad day (security PRD 9.2): script
 *                off, intake off, read only, end sessions, end AI apps
 *   costs        per month: events, replay GB, R2 operations, emails, the
 *                R2 estimate; new sites waiting ("Your own Cloudflare" 7.5, 7.7)
 * ───────────────────────────────────────────────────────── */

type Signups = { shared: boolean; paused: boolean; reasons: string[] | null; waiting: number; invited: number; email: { per_day: number; sent: Record<string, number> } }
type BackupRun = { at: string; name?: string; bytes: number; weekly: boolean; error?: string }
type Backups = {
  configured: boolean
  last?: BackupRun
  hourly?: BackupRun
  restore_test?: { at: string; ok: boolean; copy?: string; projects: number; events: number; error?: string }
}
type Target = {
  report: string
  kind: 'link' | 'status_page' | 'other'
  url: string
  destination?: string
  team?: string
  project?: string
  reasons: Record<string, number>
  details: string[]
  reports: number
  last: string
  status: 'live' | 'flagged' | 'taken_down' | 'suspended'
}

const WHY: Record<string, string> = {
  manual: 'you paused them',
  disk: 'the disk has under 2 GB free',
  tenants: 'there are more active teams than the server can hold',
  memory: 'memory use is high',
  email: "today's email for sign-up codes is used up",
}
const when = (iso: string) => new Date(iso).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
const size = (b: number) => (b >= 1 << 30 ? `${(b / (1 << 30)).toFixed(1)} GB` : b >= 1 << 20 ? `${Math.round(b / (1 << 20))} MB` : `${Math.max(1, Math.round(b / 1024))} KB`)

export function ServerSettings() {
  return (
    <div>
      <IncidentBlock />
      <ScriptVersionsBlock />
      <DiskBlock />
      <CostsBlock />
      <SignupsBlock />
      <BackupsBlock />
      <AbuseBlock />
      <ScreeningBlock />
      <TelemetryBlock />
    </div>
  )
}

type OldSite = { project_id: number; name: string; versions: string[]; last_seen: string; owners: string[] }

/* sites still running an older tracking script, with whom to tell (security PRD 3.1) */
function ScriptVersionsBlock() {
  const r = useResource<{ latest: string; sites: OldSite[] }>('/api/instance/script-versions')
  const d = r.data
  const emails = [...new Set((d?.sites ?? []).flatMap((s) => s.owners))]
  return (
    <Block title="Script versions" help={d ? `The newest is ${d.latest}. Older versions keep working for at least 12 months after a newer one ships.` : undefined}>
      {r.error && <ErrorNote error={r.error} />}
      {d && !d.sites.length && <p className="text-md text-fg-3">Every site that sent data in the last 14 days runs the newest script.</p>}
      {d && d.sites.length > 0 && (
        <div className="flex flex-col gap-3">
          <DataTable
            caption="Sites on an older script"
            rows={d.sites}
            rowKey={(s) => String(s.project_id)}
            columns={[
              { key: 'n', label: 'Site', width: '1.2fr', cell: (s) => <span className="text-fg-1">{s.name}</span> },
              { key: 'v', label: 'Version', cell: (s) => <span className="font-mono text-fg-2">{s.versions.join(', ')}</span> },
              { key: 'o', label: 'Owners', width: '1.6fr', cell: (s) => <span className="text-fg-3">{s.owners.join(', ')}</span> },
            ]}
          />
          <CopyButton text={emails.join(', ')} label={`Copy ${emails.length} owner email${emails.length === 1 ? '' : 's'}`} />
        </div>
      )}
    </Block>
  )
}

type Switches = { script_off: boolean; intake_off: boolean; read_only: boolean }

function IncidentBlock() {
  const r = useResource<Switches>('/api/instance/incident')
  const [err, setErr] = useState<ApiError | null>(null)
  const [done, setDone] = useState('')
  const [sure, setSure] = useState<'sessions' | 'ai' | null>(null)
  const set = async (name: keyof Switches, on: boolean) => {
    setErr(null)
    try {
      await api('/api/instance/incident', { switch: name, on })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const end = async (what: 'sessions' | 'ai') => {
    setErr(null)
    try {
      const out = await api<{ ended?: number; tokens?: number }>(`/api/instance/incident/${what}`, {})
      setDone(what === 'sessions' ? `Ended ${out.ended ?? 0} sessions. Everyone else signs in again.` : `Dropped ${out.tokens ?? 0} AI app tokens.`)
      setSure(null)
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const d = r.data
  return (
    <Block title="Incident switches" help="For a bad day. Each works at once, and from the server's shell too: platform incident.">
      {r.error && <ErrorNote error={r.error} />}
      {d && (
        <div className="flex flex-col gap-4">
          <Switch checked={d.script_off} onChange={(e) => set('script_off', e.target.checked)} label="Turn the tracking script off" hint="Sites keep loading; the script does nothing. Reaches every visitor within an hour." />
          <Switch checked={d.intake_off} onChange={(e) => set('intake_off', e.target.checked)} label="Stop collecting" hint="Page views, replays, heatmaps and errors are refused. Nothing new is stored." />
          <Switch checked={d.read_only} onChange={(e) => set('read_only', e.target.checked)} label="Read only" hint="Nothing can be changed. Reading and signing in still work." />
          <div className="flex flex-wrap items-center gap-2 pt-1">
            {sure ? (
              <>
                <span className="text-md text-fg-1">{sure === 'sessions' ? 'Sign everyone else out?' : 'Cut every AI app off?'}</span>
                <Button variant="danger" onClick={() => end(sure)}>
                  {sure === 'sessions' ? 'Sign everyone out' : 'Cut them off'}
                </Button>
                <Button onClick={() => setSure(null)}>Cancel</Button>
              </>
            ) : (
              <>
                <Button onClick={() => (setDone(''), setSure('sessions'))}>Sign everyone else out</Button>
                <Button onClick={() => (setDone(''), setSure('ai'))}>Cut off every AI app</Button>
              </>
            )}
          </div>
          {done && <p className="text-md text-fg-2">{done}</p>}
        </div>
      )}
      <FormError error={err} />
    </Block>
  )
}

function SignupsBlock() {
  const r = useResource<Signups>('/api/instance/signups')
  const [err, setErr] = useState<ApiError | null>(null)
  const d = r.data
  const set = async (paused: boolean) => {
    setErr(null)
    try {
      await patch('/api/instance/signups', { paused })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const auto = (d?.reasons ?? []).filter((x) => x !== 'manual')
  const sent = d ? Object.values(d.email.sent).reduce((a, b) => a + b, 0) : 0
  return (
    <Block title="Sign-ups" help="Who can make a new account on this server.">
      {r.error && <ErrorNote error={r.error} />}
      <FormError error={err} />
      {d && !d.shared && <p className="text-md text-fg-3">This server is self-hosted, so people join by invitation. Start it with --shared-instance to open sign-ups.</p>}
      {d?.shared && (
        <div className="flex flex-col gap-4">
          <Switch checked={d.reasons?.includes('manual') ?? false} onChange={(e) => set(e.target.checked)} label="Pause sign-ups" hint="New people join the waitlist instead." />
          <p className="text-md text-fg-2">
            {d.paused ? `Sign-ups are paused because ${(d.reasons ?? []).map((x) => WHY[x] ?? x).join(' and ')}.` : 'Sign-ups are open.'}
            {auto.length > 0 && ' They reopen on their own.'}
          </p>
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3">
            <Stat label="Waiting" value={d.waiting.toLocaleString()} />
            <Stat label="Invited, not joined yet" value={d.invited.toLocaleString()} />
            <Stat label="Emails sent today" value={d.email.per_day ? `${sent.toLocaleString()} of ${d.email.per_day.toLocaleString()}` : sent.toLocaleString()} />
          </dl>
        </div>
      )}
    </Block>
  )
}

type Telemetry = { on: boolean; off_because: string; last: string; sample?: Record<string, unknown> }

/* the anonymous daily heartbeat (admin spec AD-9): on by default, what it sends shown in full */
function TelemetryBlock() {
  const r = useResource<Telemetry>('/api/instance/telemetry')
  const [err, setErr] = useState<ApiError | null>(null)
  const d = r.data
  if (d && d.off_because === 'hosted') return null
  const set = async (on: boolean) => {
    setErr(null)
    try {
      await patch('/api/instance/telemetry', { on })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const forced = d?.off_because === 'env' || d?.off_because === 'do_not_track'
  return (
    <Block title="Usage counts" help="Once a day this server tells Clearlook it exists: no domains, addresses, emails or event data.">
      {r.error && <ErrorNote error={r.error} />}
      <FormError error={err} />
      {d && (
        <div className="flex flex-col gap-4">
          <Switch
            checked={d.on}
            disabled={forced}
            onChange={(e) => set(e.target.checked)}
            label="Send anonymous usage counts"
            hint={forced ? `Off because ${d.off_because === 'env' ? 'CLEARLOOK_TELEMETRY=off' : 'DO_NOT_TRACK'} is set on the server.` : d.on ? (d.last ? `Last sent ${d.last}.` : 'The first one goes a day after this server first started.') : 'Nothing is sent.'}
          />
          {d.sample && (
            <div className="flex flex-col gap-2">
              <span className="text-sm text-fg-3">Exactly what goes, every field:</span>
              <pre className="overflow-x-auto rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 font-mono text-[12.5px] leading-5 whitespace-pre text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)] [scrollbar-width:thin]">{JSON.stringify(d.sample, null, 2)}</pre>
              <a className="text-sm text-fg-3 underline underline-offset-2 hover:text-fg-1" href="https://docs.clearlook.dev/telemetry" target="_blank" rel="noreferrer">
                What each field means
              </a>
            </div>
          )}
        </div>
      )}
    </Block>
  )
}

function BackupsBlock() {
  const r = useResource<Backups>('/api/instance/backups')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [note, setNote] = useState('')
  const d = r.data
  const run = async (test: boolean) => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/instance/backups${test ? '?test=1' : ''}`, {})
      setNote(test ? 'The restore test is running. It shows here when it finishes.' : 'A backup is running. It shows here when it finishes.')
      setTimeout(() => r.reload(), 8000)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Block
      title="Backups"
      help="Everything nightly at 03:00 UTC, settings every hour, a restore test every Monday. Encrypted."
      action={
        d?.configured && (
          <span className="flex gap-2">
            <Button onClick={() => run(false)} disabled={busy}>
              Back up now
            </Button>
            <Button onClick={() => run(true)} disabled={busy}>
              Test a restore
            </Button>
          </span>
        )
      }
    >
      {r.error && <ErrorNote error={r.error} />}
      <FormError error={err} />
      {d && !d.configured && <p className="text-md text-fg-3">Not set up. See docs/backups.md: make a key with platform backup-key, then start the server with --backup-url, --backup-endpoint and --backup-public-key.</p>}
      {d?.configured && !d.last && <p className="text-md text-fg-3">No backup yet. The first one runs tonight.</p>}
      {d?.last && (
        <p className="text-md text-fg-2">
          {d.last.error ? (
            <span className="text-danger-text">The last backup failed {when(d.last.at)}: {d.last.error}</span>
          ) : (
            <>
              Last full backup {when(d.last.at)}, {size(d.last.bytes)}.
            </>
          )}
        </p>
      )}
      {d?.hourly && (
        <p className="text-md text-fg-2">
          {d.hourly.error ? (
            <span className="text-danger-text">The last settings backup failed {when(d.hourly.at)}: {d.hourly.error}</span>
          ) : (
            <>Settings backed up {when(d.hourly.at)}.</>
          )}
        </p>
      )}
      {d?.configured && (
        <p className="text-md text-fg-2">
          {!d.restore_test ? (
            <span className="text-fg-3">No restore test yet. The first runs on Monday at 04:30 UTC.</span>
          ) : d.restore_test.ok ? (
            <>
              Restore test passed {when(d.restore_test.at)}: {d.restore_test.projects.toLocaleString()} sites and {d.restore_test.events.toLocaleString()} events came back.
            </>
          ) : (
            <span className="text-danger-text">The restore test failed {when(d.restore_test.at)}: {d.restore_test.error}</span>
          )}
        </p>
      )}
      {note && <p className="mt-2 text-md text-fg-3">{note}</p>}
    </Block>
  )
}

function AbuseBlock() {
  const [state, setState] = useState<'open' | 'actioned' | 'dismissed'>('open')
  const r = useResource<{ targets: Target[] }>(`/api/instance/abuse?state=${state}`)
  const [err, setErr] = useState<ApiError | null>(null)
  const act = async (t: Target, action: string) => {
    setErr(null)
    try {
      await api(`/api/instance/abuse/${t.report}`, { action })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const list = r.data?.targets ?? []
  const STATUS: Record<Target['status'], string> = { live: 'Live', flagged: 'Behind a warning', taken_down: 'Taken down', suspended: 'Team suspended' }
  return (
    <Block
      title="Abuse reports"
      help="Reports about links and status pages."
      action={
        <span className="flex rounded-[9px] bg-[var(--neutral-3)] p-0.5">
          {(['open', 'actioned', 'dismissed'] as const).map((s) => (
            <button
              key={s}
              type="button"
              onClick={() => setState(s)}
              aria-pressed={state === s}
              className={`rounded-[7px] px-2.5 py-1 text-sm ${state === s ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(0_0_0/0.06)]' : 'text-fg-3 hover-fine:text-fg-1'}`}
            >
              {{ open: 'Open', actioned: 'Acted on', dismissed: 'Dismissed' }[s]}
            </button>
          ))}
        </span>
      }
    >
      {r.error && <ErrorNote error={r.error} />}
      <FormError error={err} />
      {r.data && !list.length && <EmptyState size="inline" art="report" title={state === 'open' ? 'No open reports' : 'Nothing here'} body={state === 'open' ? 'Reports from the public form show here.' : 'Reports you have handled show here.'} />}
      {list.length > 0 && (
        <DataTable
          caption="Abuse reports"
          rows={list}
          rowKey={(t) => t.report}
          columns={[
            {
              key: 'w',
              label: 'Reported',
              width: '2.2fr',
              cell: (t) => (
                <span className="flex min-w-0 flex-col" title={t.details.length ? t.details.map((d) => `“${d}”`).join('\n') : undefined}>
                  <span className="truncate text-fg-1">{t.url}</span>
                  <span className="truncate text-sm text-fg-3">
                    {t.kind === 'status_page' ? 'Status page' : t.kind === 'link' ? `Link to ${t.destination}` : 'Not found on this server'}
                    {t.team ? ` · ${t.team}` : ''}
                  </span>
                </span>
              ),
            },
            {
              key: 'r',
              label: 'Why',
              width: '1.2fr',
              cell: (t) => (
                <span className="text-fg-2">
                  {Object.entries(t.reasons)
                    .map(([k, n]) => `${k}${n > 1 ? ` ×${n}` : ''}`)
                    .join(', ')}
                  <span className="block text-sm text-fg-3">
                    {t.reports} {t.reports === 1 ? 'report' : 'reports'}, last {when(t.last)}
                  </span>
                </span>
              ),
            },
            { key: 's', label: 'Now', width: '1fr', cell: (t) => <span className="text-fg-2">{STATUS[t.status]}</span> },
            {
              key: 'a',
              label: '',
              width: '300px',
              cell: (t) => (
                <span className="flex flex-nowrap justify-end gap-1.5">
                  {state === 'open' && t.kind !== 'other' && t.status !== 'taken_down' && (
                    <Button size="sm" onClick={() => act(t, 'take_down')}>
                      Take down
                    </Button>
                  )}
                  {state === 'open' && t.team && t.status !== 'suspended' && (
                    <Button size="sm" variant="danger" onClick={() => act(t, 'suspend')}>
                      Suspend team
                    </Button>
                  )}
                  {state === 'open' && (
                    <Button size="sm" onClick={() => act(t, 'dismiss')}>
                      Dismiss
                    </Button>
                  )}
                  {state === 'actioned' && (
                    <Button size="sm" onClick={() => act(t, 'restore')}>
                      Restore
                    </Button>
                  )}
                </span>
              ),
            },
          ]}
        />
      )}
    </Block>
  )
}

type Screen = {
  site: string
  state: 'review' | 'blocked' | 'clean' | 'checking'
  source?: 'reputation' | 'model' | 'signals' | 'person'
  verdict?: 'safe' | 'phishing' | 'unsure'
  reason?: string
  signals: string[]
  sample_url: string
  page_title?: string
  held: number
  teams: string[]
  first_seen: string
  decided_at?: string
}

/* sites new links go to that the check couldn't clear; their links wait here (DL-41) */
const path = (u: string) => {
  try {
    const x = new URL(u)
    return x.pathname + x.search || '/'
  } catch {
    return u
  }
}

function ScreeningBlock() {
  const [state, setState] = useState<'review' | 'blocked' | 'clean'>('review')
  const r = useResource<{ on: boolean; sites: Screen[] }>(`/api/instance/screening?state=${state}`)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState('')
  if (r.data && !r.data.on) return null
  const act = async (x: Screen, action: 'allow' | 'block') => {
    setErr(null)
    setBusy(x.site + action)
    try {
      await api(`/api/instance/screening/${encodeURIComponent(x.site)}`, { action })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy('')
    }
  }
  const list = r.data?.sites ?? []
  const VERDICT: Record<string, string> = { phishing: 'Model: looks like phishing', unsure: 'Model: not sure', safe: 'Model: looks safe' }
  const SOURCE: Record<string, string> = { reputation: 'Google Web Risk', signals: 'Warning signs', model: 'Model', person: 'A person' }
  return (
    <Block
      title="Link sites to check"
      help="New sites that links go to, which the check could not clear. Their links wait until you decide."
      action={
        <span className="flex rounded-[9px] bg-[var(--neutral-3)] p-0.5">
          {(['review', 'blocked', 'clean'] as const).map((s) => (
            <button
              key={s}
              type="button"
              onClick={() => setState(s)}
              aria-pressed={state === s}
              className={`rounded-[7px] px-2.5 py-1 text-sm ${state === s ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(0_0_0/0.06)]' : 'text-fg-3 hover-fine:text-fg-1'}`}
            >
              {{ review: 'To check', blocked: 'Blocked', clean: 'Allowed' }[s]}
            </button>
          ))}
        </span>
      }
    >
      {r.error && <ErrorNote error={r.error} />}
      <FormError error={err} />
      {r.data && !list.length && (
        <EmptyState size="inline" art="report" title={state === 'review' ? 'Nothing to check' : 'Nothing here'} body={state === 'review' ? 'Sites the check is unsure about show here.' : 'Sites show here once decided.'} />
      )}
      {list.length > 0 && (
        <DataTable
          caption="Link sites to check"
          wrap
          rows={list}
          rowKey={(x) => x.site}
          columns={[
            {
              key: 'w',
              label: 'Site',
              width: '2fr',
              cell: (x) => (
                <span className="flex min-w-0 flex-col">
                  <span className="whitespace-normal break-all text-fg-1">{x.site}</span>
                  <a href={x.sample_url} target="_blank" rel="noopener noreferrer nofollow" className="break-all text-sm text-fg-3 hover-fine:text-fg-1" title={x.page_title || undefined}>
                    {path(x.sample_url)}
                  </a>
                </span>
              ),
            },
            {
              key: 'r',
              label: 'Why',
              width: '2fr',
              cell: (x) => (
                <span className="flex min-w-0 flex-col" title={x.signals.length ? x.signals.join('\n') : undefined}>
                  <span className="text-fg-2">{x.reason || 'No reason given.'}</span>
                  <span className="text-sm text-fg-3">
                    {x.verdict ? VERDICT[x.verdict] : x.source ? SOURCE[x.source] : ''}
                    {x.signals.length > 0 ? ` · ${x.signals.length} ${x.signals.length === 1 ? 'sign' : 'signs'}` : ''}
                  </span>
                </span>
              ),
            },
            {
              key: 'l',
              label: 'Links',
              width: '0.9fr',
              cell: (x) => (
                <span className="flex min-w-0 flex-col">
                  <span className="text-fg-2 tabular-nums">{state === 'review' ? `${x.held} waiting` : `Since ${when(x.decided_at || x.first_seen)}`}</span>
                  {x.teams.length > 0 && <span className="whitespace-normal text-sm text-fg-3">{x.teams.join(', ')}</span>}
                </span>
              ),
            },
            {
              key: 'a',
              label: '',
              width: '150px',
              cell: (x) => (
                <span className="flex flex-nowrap justify-end gap-1.5">
                  {x.state !== 'clean' && (
                    <Button size="sm" disabled={!!busy} onClick={() => act(x, 'allow')}>
                      Allow
                    </Button>
                  )}
                  {x.state !== 'blocked' && (
                    <Button size="sm" variant="danger" disabled={!!busy} onClick={() => act(x, 'block')}>
                      Block
                    </Button>
                  )}
                </span>
              ),
            },
          ]}
        />
      )}
    </Block>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-[10px] bg-raised p-3 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      <dt className="text-sm text-fg-3">{label}</dt>
      <dd className="mt-1 text-lg font-medium text-fg-1 tabular-nums">{value}</dd>
    </div>
  )
}

type Limits = {
  disk: { data_dir: string; used_bytes: number; total_bytes: number; used_pct: number; level: string }
  marks: { warn: number; critical: number; block: number }
  stores: { name: string; bytes: number }[]
  tables: { name: string; bytes: number; rows?: number }[]
}

const LEVEL: Record<string, string> = {
  ok: 'Plenty of room.',
  warning: 'Getting full. Make the disk bigger or keep data for less time.',
  critical: 'Nearly full. At {block}% new events wait until there is room.',
  'blocking capture': 'Full: new events are on hold. Sites keep them and send them again once there is room.',
}

function DiskBlock() {
  const r = useResource<Limits>('/api/instance/limits')
  const d = r.data
  const tone = !d ? 'var(--neutral-7)' : d.disk.level === 'ok' ? 'var(--positive)' : d.disk.level === 'warning' ? 'var(--warning)' : 'var(--danger)'
  return (
    <Block title="Disk" help={d ? `${d.disk.data_dir}. We email you at ${d.marks.warn}% and ${d.marks.critical}% full.` : undefined}>
      {r.error && <ErrorNote error={r.error} />}
      {d && (
        <div className="flex flex-col gap-4">
          <div>
            <div className="flex items-baseline justify-between text-md">
              <span className="text-fg-1 tabular-nums">
                {d.disk.used_pct}% used, {size(d.disk.used_bytes)} of {size(d.disk.total_bytes)}
              </span>
            </div>
            <div className="mt-2 h-2 overflow-hidden rounded-full bg-[var(--neutral-4)]" role="meter" aria-valuenow={d.disk.used_pct} aria-valuemin={0} aria-valuemax={100} aria-label="Disk used">
              <div className="h-full rounded-full" style={{ width: `${Math.min(100, d.disk.used_pct)}%`, background: tone }} />
            </div>
            <p className="mt-2 text-sm text-pretty text-fg-3">{(LEVEL[d.disk.level] ?? '').replace('{block}', String(d.marks.block))}</p>
          </div>
          <div className="grid gap-6 sm:grid-cols-2">
            <Biggest title="Folders" rows={d.stores.slice(0, 6).map((x) => [x.name, size(x.bytes)])} />
            <Biggest title="Biggest tables" rows={d.tables.filter((x) => x.bytes || x.rows).sort((a, b) => (b.bytes || 0) - (a.bytes || 0) || (b.rows ?? 0) - (a.rows ?? 0)).slice(0, 6).map((x) => [x.name, x.bytes ? size(x.bytes) : `${(x.rows ?? 0).toLocaleString()} rows`])} />
          </div>
        </div>
      )}
    </Block>
  )
}

function Biggest({ title, rows }: { title: string; rows: [string, string][] }) {
  return (
    <div>
      <h4 className="text-sm text-fg-4">{title}</h4>
      <ul className="mt-1.5 flex flex-col">
        {rows.map(([name, v]) => (
          <li key={name} className="flex items-center justify-between gap-3 border-t border-[var(--neutral-5)] py-1.5 text-md first:border-t-0">
            <span className="truncate text-fg-2">{name}</span>
            <span className="shrink-0 text-fg-1 tabular-nums">{v}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

type CostMonth = { month: string; events: number; errors: number; replays: number; totals: number; r2_class_a: number; r2_class_b: number; r2_bytes_in: number; emails: number; r2_estimate_usd: number }
type Costs = {
  months: CostMonth[]
  replay_bytes: number
  replay_objects: number
  free: { r2_gb_month: number; r2_class_a: number; r2_class_b: number }
  gate?: { closed: boolean; reasons: string[]; waiting: number }
}

const GATE_WHY: Record<string, string> = { disk: 'the disk is over 80% full', ingest: 'the ingest queue has been busy for 15 minutes' }
const monthName = (m: string) => new Date(`${m}-01T00:00:00Z`).toLocaleDateString('en-GB', { month: 'short', year: 'numeric', timeZone: 'UTC' })
const n = (v: number) => v.toLocaleString()

/* what the free server costs to run, and whether new sites are waiting */
function CostsBlock() {
  const r = useResource<Costs>('/api/instance/costs')
  const d = r.data
  const now = d?.months[0]
  return (
    <Block title="Costs" help="What this server stores and sends each month, against Cloudflare R2's free allowance.">
      {r.error && <ErrorNote error={r.error} />}
      {d && now && (
        <div className="flex flex-col gap-4">
          {d.gate && (
            <p className="text-md text-pretty text-fg-2">
              {d.gate.closed ? `New hosted sites wait because ${d.gate.reasons.map((x) => GATE_WHY[x] ?? x).join(' and ')}. ` : 'New sites are let in straight away. '}
              {d.gate.waiting > 0 && `${n(d.gate.waiting)} waiting.`}
            </p>
          )}
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3">
            <Stat label="Replays in R2" value={`${size(d.replay_bytes)} of ${d.free.r2_gb_month} GB free`} />
            <Stat label="R2 writes this month" value={`${n(now.r2_class_a)} of ${n(d.free.r2_class_a)}`} />
            <Stat label="R2 reads this month" value={`${n(now.r2_class_b)} of ${n(d.free.r2_class_b)}`} />
          </dl>
          <DataTable
            caption="Costs by month"
            rows={d.months}
            rowKey={(m) => m.month}
            columns={[
              { key: 'month', label: 'Month', cell: (m) => <span className="text-fg-1">{monthName(m.month)}</span> },
              { key: 'events', label: 'Events', cell: (m) => <span className="tabular-nums">{n(m.events)}</span> },
              { key: 'replays', label: 'Replays', cell: (m) => <span className="tabular-nums">{n(m.replays)}</span> },
              { key: 'r2', label: 'R2 writes / reads', width: '1.4fr', cell: (m) => <span className="tabular-nums">{`${n(m.r2_class_a)} / ${n(m.r2_class_b)}`}</span> },
              { key: 'emails', label: 'Emails', cell: (m) => <span className="tabular-nums">{n(m.emails)}</span> },
              { key: 'bill', label: 'R2 estimate', cell: (m) => <span className="tabular-nums">{`$${m.r2_estimate_usd.toFixed(2)}`}</span> },
            ]}
          />
        </div>
      )}
    </Block>
  )
}
