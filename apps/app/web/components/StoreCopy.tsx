import { useEffect, useState, type ReactNode } from 'react'
import { ArrowUpRight, ChevronDown, Cloud, Database, HardDrive, Pause, Play, RefreshCw, Server } from 'lucide-react'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Segmented } from '@platform/ui/components/navigation'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, CopyButton } from '@platform/ui/components/product'
import { api, del, put, useResource, type ApiError, type Project } from '../lib/api'
import { Dialog, Field } from './Dialog'
import { ChoiceCard, Connection, Panel, Pill, Setting, Mono } from './SettingsKit'
import { FormError } from './ErrorNote'

/* ─────────────────────────────────────────────────────────
 * STORE A COPY IN YOUR OWN SPACE (PRD 39.5)
 *   size          events in the last 30 days and the copy's size a
 *                 month, or one question when there is no data yet
 *   recommend     Drive under 1M events a month, a bucket at 10M
 *   choices       Google Drive, Amazon S3, Cloudflare R2, Backblaze B2,
 *                 your own server (later); each with time and cost
 *   connected     one row each: status dot, last copy, size held,
 *                 a menu (Test, Pause or Resume, Disconnect), history
 * Used in Settings › Copy and as the optional last onboarding step.
 * ───────────────────────────────────────────────────────── */

type Dest = {
  id: number
  kind: 's3_key' | 's3_role' | 'gdrive'
  provider: string
  name: string
  where: string
  status: 'ok' | 'behind' | 'paused'
  message?: string
  last_error?: string
  last_success_at?: string
  copied_up_to?: string
  bytes_held: number
  secret_last4?: string
}
type Held = { hot_days: number; offloaded_windows: number; offloaded_rows: number; too_late_30d?: number; only_in_copy_from?: string; only_in_copy_until?: string }
type Erased = { id: number; what: string; status: 'pending' | 'done' | 'failed'; files_total: number; files_done: number; rows_removed: number; error: string; created_at: string }
type Answer = { erased?: Erased[]; destinations: Dest[]; events_30d: number; est_bytes_month: number; recommend: 'gdrive' | 'bucket'; can: { gdrive: boolean; aws: boolean; gdrive_setup?: boolean }; held?: Held }
type Run = { id: string; data_kind: string; window_start: string; status: string; files: number; rows: number; bytes: number; message?: string; error?: string }
type Choice = 'gdrive' | 'gsetup' | 'aws' | 'r2' | 'b2' | 's3'

const VISITS = [
  { id: 'small', label: 'Under 10,000', events: 30_000 },
  { id: 'mid', label: 'Up to 100,000', events: 300_000 },
  { id: 'big', label: 'Up to 1 million', events: 3_000_000 },
  { id: 'huge', label: 'More', events: 30_000_000 },
] as const

export const sizeOf = (b: number) =>
  b < 1e6 ? `${Math.max(1, Math.round(b / 1e3))} KB` : b < 1e9 ? `${(b / 1e6).toFixed(b < 1e7 ? 1 : 0)} MB` : `${(b / 1e9).toFixed(1)} GB`
const when = (iso?: string) => (iso ? new Date(iso).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }) : 'Not yet')

export function StoreCopy({ project, onboarding = false, onConnected }: { project: Project; onboarding?: boolean; onConnected?: () => void }) {
  const r = useResource<Answer>(`/api/projects/${project.id}/destinations`)
  const [guess, setGuess] = useState<number | null>(null)
  const [open, setOpen] = useState<Choice | null>(null)
  const admin = project.role === 'admin'
  const d = r.data
  // while a first copy runs, look again every 10 seconds
  useEffect(() => {
    if (!d?.destinations.some((x) => !x.last_success_at && x.status !== 'paused')) return
    const t = setInterval(() => r.reload(), 10_000)
    return () => clearInterval(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [d])
  if (!d) return <FormError error={r.error} />

  const events = d.events_30d || guess || 0
  const perMonth = d.events_30d ? d.est_bytes_month : events * 70
  // Drive under 10M events a month, a bucket above (PRD 39.3); only what this server can offer
  const rec: Choice = events < 10_000_000 && d.can.gdrive ? 'gdrive' : events >= 10_000_000 && d.can.aws ? 'aws' : 'r2'
  const done = () => (setOpen(null), r.reload(), onConnected?.())

  const choices: { id: Choice | 'server'; title: string; detail: string; icon: ReactNode; off?: string }[] = [
    { id: 'r2', title: 'Cloudflare R2', detail: 'One click. 10 GB free.', icon: <Database className="text-fg-2" /> },
    d.can.gdrive || !d.can.gdrive_setup
      ? { id: 'gdrive', title: 'Google Drive', detail: 'Under a minute. Uses your free 15 GB of Google storage.', icon: <HardDrive className="text-fg-2" />, off: d.can.gdrive ? undefined : 'Not set up here' }
      : { id: 'gsetup', title: 'Google Drive', detail: 'Set it up once for this server, about 10 minutes. Then one click for every team.', icon: <HardDrive className="text-fg-2" /> },
    { id: 'aws', title: 'Amazon S3', detail: 'About 5 minutes with an AWS account. About $0.023 per GB a month.', icon: <Cloud className="text-fg-2" />, off: d.can.aws ? undefined : 'Not set up here' },
    { id: 'b2', title: 'Backblaze B2', detail: 'About 5 minutes. 10 GB free.', icon: <Database className="text-fg-2" /> },
    { id: 'server', title: 'Your own server', detail: 'One command on a server you rent.', icon: <Server className="text-fg-2" />, off: 'Coming later' },
  ]
  // a place already connected is listed above with its own Disconnect; it isn't offered again
  const have = new Set(d.destinations.map((x) => (x.provider === 's3' ? 'aws' : x.provider)))
  const ordered = choices.filter((c) => !c.off && !have.has(c.id === 'gsetup' ? 'gdrive' : c.id)).sort((a, b) => (a.id === rec ? -1 : b.id === rec ? 1 : 0))
  const cards = (
    <div className={onboarding ? 'grid gap-2' : 'grid gap-2 sm:grid-cols-2'}>
      {ordered.map((c) => (
        <ChoiceCard key={c.id} icon={c.icon} title={c.title} detail={c.detail} disabled={!!c.off}
          aside={c.off ?? (c.id === rec && !d.destinations.length ? 'Recommended' : undefined)} onClick={() => !c.off && setOpen(c.id as Choice)} />
      ))}
    </div>
  )
  const size = d.events_30d > 0 ? (
    <p className="text-sm text-pretty text-fg-3">
      About <span className="text-fg-1 tabular-nums">{sizeOf(perMonth)}</span> a month, from {d.events_30d.toLocaleString()} {d.events_30d === 1 ? "event" : "events"}.
    </p>
  ) : (
    <Segmented items={VISITS.map((v) => ({ id: v.id, label: v.label }))} value={VISITS.find((v) => v.events === guess)?.id ?? ''} onChange={(id) => setGuess(VISITS.find((v) => v.id === id)!.events)} className="w-full [&>button]:flex-1 [&>button]:justify-center" />
  )
  const dialogs = (
    <>
      <CloudflareDialog open={open === 'r2'} project={project} onClose={() => setOpen(null)} onDone={done} onManual={() => setOpen('s3r2' as Choice)} />
      <DriveDialog open={open === 'gdrive'} project={project} onClose={() => setOpen(null)} onDone={done} />
      <GoogleSetupDialog open={open === 'gsetup'} onClose={() => setOpen(null)} onDone={() => (r.reload(), setOpen('gdrive'))} />
      <AWSDialog open={open === 'aws'} project={project} onClose={() => setOpen(null)} onDone={done} />
      <BucketDialog provider={open === 'b2' || open === 's3' ? open : (open as string) === 's3r2' ? 'r2' : null} project={project} onClose={() => setOpen(null)} onDone={done} />
    </>
  )

  if (onboarding)
    return (
      <div className="flex flex-col gap-4">
        {d.destinations.length > 0 && (
          <Panel className="mt-0">
            {d.destinations.map((x) => <Connected key={x.id} project={project} d={x} admin={admin} onChange={r.reload} />)}
          </Panel>
        )}
        {admin && (
          <>
            {size}
            {cards}
          </>
        )}
        {dialogs}
      </div>
    )

  return (
    <div>
      {d.destinations.length > 0 && (
        <Panel title="Where your copy goes" help="New data lands every 6 hours as Parquet.">
          {d.destinations.map((x) => <Connected key={x.id} project={project} d={x} admin={admin} onChange={r.reload} />)}
          {d.held && (
            <Setting title="Kept here" help={`The last ${d.held.hot_days} days. Older days are read from your copy.`}>
              <span className="text-md text-fg-1 tabular-nums">
                {d.held.offloaded_rows > 0 ? `${d.held.offloaded_rows.toLocaleString()} older events in your copy only` : `Everything is still here`}
              </span>
              {!!d.held.too_late_30d && (
                <span className="mt-0.5 block text-sm text-fg-3 tabular-nums">{d.held.too_late_30d.toLocaleString()} events arrived over 7 days late and were left out</span>
              )}
            </Setting>
          )}
        </Panel>
      )}
      {!!d.erased?.length && (
        <Panel title="Removed from your copy" help="Deletions here reach your files too.">
          {d.erased.map((x) => (
            <Setting key={x.id} title={x.what} help={new Date(x.created_at).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })}>
              {x.status === 'done' ? (
                <Pill tone="ok">{x.rows_removed.toLocaleString()} rows removed</Pill>
              ) : x.error ? (
                <span className="text-sm text-pretty text-danger-text">{x.error}</span>
              ) : (
                <Pill>{x.files_total ? `Checking files, ${x.files_done} of ${x.files_total}` : 'Starting'}</Pill>
              )}
            </Setting>
          ))}
        </Panel>
      )}
      {admin ? (
        ordered.length > 0 && <Panel title={d.destinations.length ? 'Add another place' : 'Pick a place'} help={rec === 'gdrive' ? 'Google Drive is the easiest for a site your size.' : events >= 10_000_000 ? 'A storage bucket reads back faster at your size.' : 'Cloudflare R2 is free for a site your size and takes one click.'}>
          <div className="flex flex-col gap-3 p-4">
            {cards}
            <div className="px-1">{size}</div>
          </div>
        </Panel>
      ) : (
        !d.destinations.length && <p className="text-md text-fg-3">Only a project admin can connect a place for your copy.</p>
      )}
      {dialogs}
    </div>
  )
}

const LOGO: Record<string, ReactNode> = { r2: <Database className="text-[#f38020]" />, b2: <Database className="text-[#e21e29]" />, s3: <Database className="text-fg-2" />, aws: <Cloud className="text-[#ff9900]" />, gdrive: <HardDrive className="text-[#1a73e8]" /> }

function Connected({ project, d, admin, onChange }: { project: Project; d: Dest; admin: boolean; onChange: () => void }) {
  const [history, setHistory] = useState(false)
  const [note, setNote] = useState<string | null>(null)
  const [sure, setSure] = useState(false)
  const [busy, setBusy] = useState(false)
  const base = `/api/projects/${project.id}/destinations/${d.id}`
  const disconnect = async () => {
    setBusy(true)
    try {
      const out = await del<{ next_step: string }>(base)
      setNote(out.next_step)
      onChange()
    } finally {
      setBusy(false)
      setSure(false)
    }
  }
  const first = !d.last_success_at && d.status !== 'paused'
  const status =
    d.status === 'paused' ? <Pill tone="bad">Paused</Pill> : d.status === 'behind' ? <Pill tone="warn">Behind</Pill> : first ? <Pill>First copy running</Pill> : <Pill tone="ok">Copying every 6 h</Pill>
  return (
    <Connection
      logo={LOGO[d.provider] ?? <Database />}
      name={d.name}
      status={status}
      meta={
        <>
          <span className="font-mono text-[12px]">{d.where}</span>
          {!first && d.status !== 'paused' && <> · last copy {when(d.last_success_at)} · {sizeOf(d.bytes_held)} held</>}
        </>
      }
      menu={
        admin && (
          <div className="flex shrink-0 items-center gap-1.5">
          {sure ? (
            <>
              <Button size="sm" variant="danger" onClick={disconnect} disabled={busy}>{busy ? 'Disconnecting' : 'Disconnect'}</Button>
              <Button size="sm" onClick={() => setSure(false)}>Cancel</Button>
            </>
          ) : (
            <Button size="sm" onClick={() => setSure(true)}>Disconnect</Button>
          )}
          <ActionMenu
            label={`${d.name} actions`}
            actions={[
              { id: 'test', label: 'Test', icon: <RefreshCw />, run: async () => {
                  const t = await api<{ ok: boolean; message: string }>(`${base}/test`, {})
                  setNote(t.message)
                  onChange()
                } },
              d.status === 'paused'
                ? { id: 'resume', label: 'Resume', icon: <Play />, run: async () => (await api(`${base}/resume`, {}), onChange()) }
                : { id: 'pause', label: 'Pause', icon: <Pause />, run: async () => (await api(`${base}/pause`, {}), onChange()) },
            ]}
          />
          </div>
        )
      }
    >
      {(d.status === 'paused' || d.status === 'behind') && d.message && <p className="mb-2 text-sm text-pretty text-fg-1">{d.message}</p>}
      {note && <p className="mb-2 text-sm text-fg-2" role="status">{note}</p>}
      <button type="button" onClick={() => setHistory(!history)} aria-expanded={history} className="flex items-center gap-1 text-sm text-fg-3 hover-fine:text-fg-1">
        <ChevronDown className={`size-3.5 transition-transform duration-200 ${history ? '' : '-rotate-90'}`} /> Copies
      </button>
      {history && <Runs project={project} dest={d.id} />}
    </Connection>
  )
}

const STATUS: Record<string, string> = { pending: 'Waiting', uploading: 'Copying', committed: 'Done', failed: 'Failed', paused: 'Paused' }

function Runs({ project, dest }: { project: Project; dest: number }) {
  const r = useResource<{ runs: Run[] }>(`/api/projects/${project.id}/exports/runs?destination_id=${dest}&limit=12`)
  if (!r.data) return null
  if (!r.data.runs.length) return <p className="mt-2 text-sm text-fg-3">No copies yet.</p>
  return (
    <div className="mt-2 overflow-x-auto">
      <table className="w-full min-w-[460px] text-sm">
        <thead className="text-left text-fg-4">
          <tr>
            <th className="py-1 font-normal">Window</th>
            <th className="py-1 font-normal">Data</th>
            <th className="py-1 text-right font-normal">Rows</th>
            <th className="py-1 text-right font-normal">Size</th>
            <th className="py-1 pl-3 font-normal">Status</th>
          </tr>
        </thead>
        <tbody className="text-fg-2 tabular-nums">
          {r.data.runs.map((x) => (
            <tr key={x.id} className="border-t border-[var(--neutral-5)]">
              <td className="py-1.5">{when(x.window_start)}</td>
              <td className="py-1.5">{x.data_kind === 'events' ? 'Events' : 'Errors'}</td>
              <td className="py-1.5 text-right">{x.rows.toLocaleString()}</td>
              <td className="py-1.5 text-right">{x.bytes ? sizeOf(x.bytes) : ''}</td>
              <td className="py-1.5 pl-3">
                {STATUS[x.status] ?? x.status}
                {x.status === 'failed' && (
                  <>
                    {' '}
                    <button className="text-fg-1 underline underline-offset-2" onClick={async () => (await api(`/api/projects/${project.id}/exports/runs/${x.id}/retry`, {}), r.reload())}>
                      Retry now
                    </button>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/* ── Google Drive: one popup ── */

/* ── Google Drive on a server with no Google client yet (PRD 39.4) ──
 * Only the person who runs the server sees this. Five steps in Google Cloud, each with a link
 * straight to the page and the exact values to copy, then two boxes. Drive is offered to every
 * team from then on, and this dialog hands straight over to "Connect Google Drive". */

type GoogleSetup = { ready: boolean; redirect_uri: string; origin: string; scope: string }

const GC = 'https://console.cloud.google.com'

function GoogleSetupDialog({ open, onClose, onDone }: { open: boolean; onClose: () => void; onDone: () => void }) {
  const info = useResource<GoogleSetup>(open ? '/api/instance/google' : null)
  const [id, setId] = useState('')
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const g = info.data
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await put('/api/instance/google', { client_id: id, client_secret: secret })
      setId('')
      setSecret('')
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const go = (href: string, label: string) => (
    <a href={href} target="_blank" rel="noopener" className="inline-flex items-center gap-0.5 font-medium text-fg-1 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:decoration-fg-1">
      {label}
      <ArrowUpRight className="size-3.5" />
    </a>
  )
  const steps: { title: ReactNode; body?: ReactNode }[] = g
    ? [
        { title: <>Make a project in {go(`${GC}/projectcreate`, 'Google Cloud')}</>, body: 'Name it after your server, for example Clearlook.' },
        { title: <>Turn on the {go(`${GC}/apis/library/drive.googleapis.com`, 'Google Drive API')}</> },
        {
          title: <>Set up {go(`${GC}/auth/overview`, 'Google Auth Platform')}</>,
          body: (
            <>
              Audience External, then under Data access add this scope only. Add yourself under Test users.
              <Mono value={g.scope} className="mt-2 w-full justify-between" />
            </>
          ),
        },
        {
          title: <>Create a {go(`${GC}/auth/clients/create`, 'Web application client')}</>,
          body: (
            <>
              Paste these into its two lists.
              <span className="mt-2 grid gap-1.5 sm:grid-cols-[132px_minmax(0,1fr)] sm:items-center">
                <span className="text-fg-3">JavaScript origin</span>
                <Mono value={g.origin} className="w-full justify-between" />
                <span className="text-fg-3">Redirect URI</span>
                <Mono value={g.redirect_uri} className="w-full justify-between" />
              </span>
            </>
          ),
        },
        { title: 'Paste the client ID and secret it shows' },
      ]
    : []
  return (
    <Dialog open={open} title="Set up Google Drive for this server" onClose={onClose} width={560}
      help="Once, by you. Every team here can then connect their Drive in one click."
      footer={<><Button variant="ghost" onClick={onClose}>Cancel</Button><Button variant="primary" onClick={save} disabled={busy || !id.trim() || !secret.trim()}>{busy ? 'Saving' : 'Save and connect'}</Button></>}>
      <div className="flex flex-col gap-5">
        <ol className="flex flex-col gap-3.5">
          {steps.map((st, i) => (
            <li key={i} className="flex gap-3">
              <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-sm font-medium text-fg-2 tabular-nums">{i + 1}</span>
              <div className="min-w-0 flex-1 text-md text-pretty text-fg-1">
                {st.title}
                {st.body && <div className="mt-0.5 text-sm text-fg-3">{st.body}</div>}
              </div>
            </li>
          ))}
        </ol>
        <div className="flex flex-col gap-3 pl-8">
          <Input value={id} onChange={(e) => setId(e.target.value)} placeholder="Client ID" aria-label="Client ID" spellCheck={false} autoCapitalize="none" autoComplete="off" />
          <Input type="password" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="Client secret" aria-label="Client secret" autoComplete="new-password" />
          <p className="text-sm text-pretty text-fg-3">Kept encrypted on this server. Until Google verifies the app, only your test users can connect.</p>
        </div>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

function DriveDialog({ open, project, onClose, onDone }: { open: boolean; project: Project; onClose: () => void; onDone: () => void }) {
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    if (!open) return
    const on = (e: MessageEvent) => {
      if (e.origin !== location.origin) return
      const m = e.data as { type?: string; ok?: boolean; message?: string; class?: string }
      if (m?.type !== 'clearlook:gdrive') return
      setBusy(false)
      if (m.ok) onDone()
      else if (m.class !== 'cancelled') setMsg(m.message ?? 'Google Drive was not connected.')
    }
    addEventListener('message', on)
    return () => removeEventListener('message', on)
  }, [open, onDone])
  const go = async () => {
    setBusy(true)
    setErr(null)
    setMsg(null)
    const w = window.open('about:blank', 'clearlook-gdrive', 'width=520,height=640')
    try {
      const s = await api<{ url: string }>(`/api/projects/${project.id}/destinations/google/start`, {})
      if (w) w.location.href = s.url
      else location.assign(s.url)
    } catch (e) {
      w?.close()
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  return (
    <Dialog open={open} title="Connect Google Drive" onClose={onClose}
      help="Clearlook sees only the folder it makes."
      footer={<><Button variant="ghost" onClick={onClose}>Cancel</Button><Button variant="primary" onClick={go} disabled={busy}>{busy ? 'Waiting for Google' : 'Connect Google Drive'}</Button></>}>
      {msg && <p className="text-md text-pretty text-fg-1" role="status">{msg}</p>}
      <FormError error={err} />
    </Dialog>
  )
}

/* ── a bucket with a key limited to it (R2, B2, any S3-compatible) ── */

const BUCKET: Record<'r2' | 'b2' | 's3', { title: string; endpoint: string; steps: ReactNode[] }> = {
  r2: {
    title: 'Connect Cloudflare R2',
    endpoint: 'https://<account id>.r2.cloudflarestorage.com',
    steps: [
      <>In Cloudflare, open <b>R2</b> and create a private bucket.</>,
      <>Under <b>Manage API tokens</b>, create a token with <b>Object Read & Write</b>, limited to that bucket.</>,
      <>Paste the key ID, the secret and the S3 endpoint it shows.</>,
    ],
  },
  b2: {
    title: 'Connect Backblaze B2',
    endpoint: 'https://s3.<region>.backblazeb2.com',
    steps: [
      <>In Backblaze, create a private bucket.</>,
      <>Under <b>Application Keys</b>, add a key that can only reach that bucket, with read and write.</>,
      <>Paste the key ID, the key and the bucket's S3 endpoint.</>,
    ],
  },
  s3: {
    title: 'Connect a bucket',
    endpoint: 'https://s3.example.com',
    steps: [<>Make a private bucket and a key limited to it, with read and write.</>, <>Paste the endpoint, bucket name, key ID and secret.</>],
  },
}

function BucketDialog({ provider, project, onClose, onDone }: { provider: 'r2' | 'b2' | 's3' | null; project: Project; onClose: () => void; onDone: () => void }) {
  const [f, setF] = useState({ endpoint: '', bucket: '', access_key_id: '', secret_access_key: '', region: '' })
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    if (provider) (setF({ endpoint: '', bucket: '', access_key_id: '', secret_access_key: '', region: '' }), setErr(null))
  }, [provider])
  const p = BUCKET[provider ?? 'r2']
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/destinations/bucket`, { ...f, provider })
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open={!!provider} title={p.title} onClose={onClose} width={520}
      footer={<><Button variant="ghost" onClick={onClose}>Cancel</Button><Button variant="primary" onClick={save} disabled={busy || !f.endpoint || !f.bucket || !f.access_key_id || !f.secret_access_key}>{busy ? 'Writing a test file' : 'Test and connect'}</Button></>}>
      <div className="flex flex-col gap-4">
        <ol className="flex list-decimal flex-col gap-1 pl-5 text-md text-pretty text-fg-2 [&_b]:font-medium [&_b]:text-fg-1">
          {p.steps.map((s, i) => <li key={i}>{s}</li>)}
        </ol>
        <Field label="S3 endpoint"><Input value={f.endpoint} onChange={set('endpoint')} placeholder={p.endpoint} spellCheck={false} autoCapitalize="none" /></Field>
        <Field label="Bucket name"><Input value={f.bucket} onChange={set('bucket')} spellCheck={false} autoCapitalize="none" /></Field>
        <Field label="Key ID"><Input value={f.access_key_id} onChange={set('access_key_id')} spellCheck={false} autoCapitalize="none" autoComplete="off" /></Field>
        <Field label="Secret" hint="Kept encrypted. We only ever show its last 4 characters."><Input type="password" value={f.secret_access_key} onChange={set('secret_access_key')} autoComplete="new-password" /></Field>
        {provider === 's3' && <Field label="Region" hint="Leave blank if your provider does not use one."><Input value={f.region} onChange={set('region')} placeholder="us-east-1" /></Field>}
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

/* ── AWS: a stack in your account, a role we can only write through ── */

type AWSSetup = { ready: boolean; external_id?: string; account_id?: string; prefix?: string; launch_url?: string; template_download?: string }

function AWSDialog({ open, project, onClose, onDone }: { open: boolean; project: Project; onClose: () => void; onDone: () => void }) {
  const [s, setS] = useState<AWSSetup | null>(null)
  const [f, setF] = useState({ write_role_arn: '', read_role_arn: '', bucket: '', region: 'us-east-1' })
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    if (!open) return
    setErr(null)
    api<AWSSetup>(`/api/projects/${project.id}/destinations/aws/setup`).then(setS).catch(setErr)
  }, [open, project.id])
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/destinations/aws`, f)
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open={open} title="Connect Amazon S3" onClose={onClose} width={560}
      footer={<><Button variant="ghost" onClick={onClose}>Cancel</Button><Button variant="primary" onClick={save} disabled={busy || !f.write_role_arn || !f.bucket}>{busy ? 'Writing a test file' : 'Test and connect'}</Button></>}>
      {s?.ready === false && <p className="text-md text-fg-2">This server is not set up for AWS yet. Use a bucket key instead.</p>}
      {s?.ready && (
        <div className="flex flex-col gap-4">
          <ol className="flex list-decimal flex-col gap-1.5 pl-5 text-md text-pretty text-fg-2 [&_b]:font-medium [&_b]:text-fg-1">
            <li>
              {s.launch_url ? (
                <>Open AWS. The page is filled in: tick <b>I acknowledge that this template may create IAM resources</b> and click <b>Create stack</b>.</>
              ) : (
                <>Download the template, then in CloudFormation choose <b>Create stack</b>, upload it, and enter the External ID and account below.</>
              )}
            </li>
            <li>When it is done, open <b>Outputs</b> and paste the values here.</li>
          </ol>
          <div className="flex flex-wrap gap-2">
            {s.launch_url ? (
              <a href={s.launch_url} target="_blank" rel="noopener noreferrer" className={buttonClass({ variant: 'primary' })}>Open AWS</a>
            ) : (
              <a href={s.template_download} className={buttonClass({ variant: 'primary' })}>Download the template</a>
            )}
          </div>
          <div className="flex flex-col gap-1.5 text-sm text-fg-3">
            <div className="flex items-center gap-2">External ID <code className="font-mono text-fg-1">{s.external_id}</code> <CopyButton text={s.external_id ?? ''} label="Copy" /></div>
            {!s.launch_url && <div className="flex items-center gap-2">Account <code className="font-mono text-fg-1">{s.account_id}</code> Prefix <code className="font-mono text-fg-1">{s.prefix}</code></div>}
          </div>
          <Field label="WriteRoleArn"><Input value={f.write_role_arn} onChange={set('write_role_arn')} placeholder="arn:aws:iam::123456789012:role/..." spellCheck={false} /></Field>
          <Field label="ReadRoleArn" hint="Optional. Lets your dashboard read old numbers back."><Input value={f.read_role_arn} onChange={set('read_role_arn')} spellCheck={false} /></Field>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="BucketName"><Input value={f.bucket} onChange={set('bucket')} spellCheck={false} /></Field>
            <Field label="Region"><Input value={f.region} onChange={set('region')} spellCheck={false} /></Field>
          </div>
        </div>
      )}
      <FormError error={err} />
    </Dialog>
  )
}

/* ── Cloudflare R2: open Cloudflare, paste one token; we make the bucket and a key to it ── */

type CFSetup = { template_url: string; oauth: boolean }
type CFAccount = { id: string; name: string }

function CloudflareDialog({ open, project, onClose, onDone, onManual }: { open: boolean; project: Project; onClose: () => void; onDone: () => void; onManual: () => void }) {
  const [setup, setSetup] = useState<CFSetup | null>(null)
  const [token, setToken] = useState('')
  const [accounts, setAccounts] = useState<CFAccount[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [opened, setOpened] = useState(false)
  useEffect(() => {
    if (!open) return
    setToken('')
    setAccounts(null)
    setErr(null)
    setOpened(false)
    api<CFSetup>(`/api/projects/${project.id}/destinations/cloudflare`).then(setSetup).catch(setErr)
  }, [open, project.id])
  useEffect(() => {
    if (!open) return
    const on = (e: MessageEvent) => {
      if (e.origin !== location.origin) return
      const m = e.data as { type?: string; ok?: boolean }
      if (m?.type === 'clearlook:cloudflare') (setBusy(false), m.ok && onDone())
    }
    addEventListener('message', on)
    return () => removeEventListener('message', on)
  }, [open, onDone])
  const connect = async (account = '') => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/destinations/cloudflare/token`, { token: token.trim(), account_id: account })
      onDone()
    } catch (e) {
      const x = e as ApiError
      const list = x.data?.accounts as CFAccount[] | undefined
      if (x.code === 'pick_account' && list) setAccounts(list)
      else setErr(x)
    } finally {
      setBusy(false)
    }
  }
  const popup = async () => {
    setBusy(true)
    const w = window.open('about:blank', 'clearlook-cloudflare', 'width=520,height=700')
    try {
      const s = await api<{ url: string }>(`/api/projects/${project.id}/destinations/cloudflare/start`, {})
      if (w) w.location.href = s.url
    } catch (e) {
      w?.close()
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  return (
    <Dialog open={open} title="Connect Cloudflare R2" onClose={onClose} width={520}
      help="A private bucket, and a key for that bucket only."
      footer={
        <>
          <button type="button" onClick={onManual} className="mr-auto text-sm text-fg-3 underline-offset-2 hover-fine:text-fg-1 hover-fine:underline">Enter keys yourself</button>
          <Button variant="ghost" onClick={onClose}>Cancel</Button>
          {!accounts && !setup?.oauth && (
            <Button variant="primary" onClick={() => connect()} disabled={busy || token.trim().length < 20}>
              {busy ? 'Setting up your bucket' : 'Connect'}
            </Button>
          )}
        </>
      }>
      {accounts ? (
        <div className="flex flex-col gap-2">
          <p className="text-md text-fg-2">Which Cloudflare account should hold the copy?</p>
          {accounts.map((a) => <ChoiceCard key={a.id} title={a.name} detail={a.id} onClick={() => connect(a.id)} disabled={busy} />)}
        </div>
      ) : setup?.oauth ? (
        <div className="flex flex-col gap-3">
          <Button variant="primary" size="lg" onClick={popup} disabled={busy}>{busy ? 'Waiting for Cloudflare' : 'Connect with Cloudflare'}</Button>
        </div>
      ) : (
        <ol className="flex flex-col gap-4">
          <li className="flex gap-3">
            <Step n={1} done={opened} />
            <div className="min-w-0 flex-1">
              <p className="text-md text-fg-1">Make a token in Cloudflare</p>
              <p className="mt-0.5 text-sm text-pretty text-fg-3">It opens with everything filled in. Click <b className="font-medium text-fg-2">Continue to summary</b>, then <b className="font-medium text-fg-2">Create Token</b>. We delete this token once your bucket is ready.</p>
              {setup && (
                <a href={setup.template_url} target="_blank" rel="noopener noreferrer" onClick={() => setOpened(true)} className={buttonClass({ variant: opened ? 'secondary' : 'primary', className: 'mt-2.5' })}>
                  Open Cloudflare
                </a>
              )}
            </div>
          </li>
          <li className="flex gap-3">
            <Step n={2} done={token.trim().length >= 20} />
            <div className="min-w-0 flex-1">
              <p className="text-md text-fg-1">Paste the token</p>
              <Input className="mt-2" value={token} onChange={(e) => setToken(e.target.value)} placeholder="The token Cloudflare shows once" spellCheck={false} autoComplete="off" type="password" aria-label="Cloudflare token" />
            </div>
          </li>
        </ol>
      )}
      <FormError error={err} />
    </Dialog>
  )
}

function Step({ n, done }: { n: number; done: boolean }) {
  return (
    <span className={`mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full text-[11px] font-medium tabular-nums ${done ? 'bg-positive text-white' : 'bg-[var(--neutral-3)] text-fg-2'}`}>
      {done ? '✓' : n}
    </span>
  )
}
