import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { SendToAgent } from '../components/SendToAgent'
import { AnimatePresence, motion } from 'motion/react'
import { ArrowUp, Download, FastForward, FolderPlus, Link2, Share2, Maximize, Minimize, MousePointerClick, Pause, Play, RotateCcw, RotateCw, Settings2, SmilePlus, Trash2, TriangleAlert, X, Zap } from 'lucide-react'
import { Replayer } from '@rrweb/replay'
import '@rrweb/replay/dist/style.css'
import { Avatar, Button } from '@platform/ui/components/primitives'
import { Checkbox, Input, Switch } from '@platform/ui/components/controls'
import { ActionMenu, CopyButton, PillSelect, useCopy } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, patch, put, useResource, type ApiError, type Me, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { countryName, flag } from '../lib/geo'
import { Crumbs } from '../components/Profile'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { Mark } from '../Mark'
import { ago } from '../lib/time'

// what turns recording on: the visitor said yes (identified mode)
const CONSENT_LINE = "clearlook.setConsent('granted')"

/* ─────────────────────────────────────────────────────────
 * SESSION REPLAY (PRD 11)
 *
 *   list     who, where they landed, how long, what happened;
 *            filters for errors, frustration, a page, a person;
 *            answered from metadata, never by opening recordings
 *   player   the recording in a sandboxed frame without scripts,
 *            in a browser window on a dark stage (the address bar
 *            follows the page); controls over a shade at the bottom
 *            that rest while playing; the track is cut into one
 *            segment per page, with dots for events, errors and
 *            frustration; play, 10 s jumps, 0.5x to 8x, skip
 *            inactivity, full screen, a link at this moment;
 *            Space, arrows and S on the keyboard; ?t= opens at a time
 *   side     Events · Console · Network · About
 * ───────────────────────────────────────────────────────── */

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const EASE = [0.32, 0.72, 0, 1] as const

type Recording = {
  session_id: string
  start: string
  end: string
  duration_ms: number
  active_ms: number
  clicks: number
  keypresses: number
  console_errors: number
  rage_clicks: number
  dead_clicks: number
  first_url: string
  pages: number
  has_full_snapshot: boolean
  stop_reason: string
  user_id: string
  country: string
  browser: string
  os: string
  device: string
  events: number
}
type Rules = { enabled: boolean; sample_rate: number; min_duration_ms: number; retention_days: number; url_block_list: string[]; url_triggers: string[] }

export function ReplaysPage({ project }: { project: Project }) {
  const { path } = useLocation()
  const sid = path.split('/')[4]
  return sid ? <Player project={project} sid={decodeURIComponent(sid)} /> : <ReplayList project={project} />
}

/* ── time words ─────────────────────────────────────────── */

function clock(ms: number) {
  const s = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const r = String(s % 60).padStart(2, '0')
  return h ? `${h}:${String(m).padStart(2, '0')}:${r}` : `${m}:${r}`
}
function long(ms: number) {
  const s = Math.round(ms / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  return m < 60 ? `${m}m ${String(s % 60).padStart(2, '0')}s` : `${Math.floor(m / 60)}h ${m % 60}m`
}
const pathOf = (u: string) => {
  try {
    const x = new URL(u)
    return x.pathname + (x.search ? x.search : '')
  } catch {
    return u
  }
}

/* ── a person's recordings (SR-38), for their profile ───── */

export function PersonRecordings({ project, person }: { project: Project; person: string }) {
  const r = useResource<{ recordings: Recording[]; more: boolean; enabled: boolean }>(`/api/projects/${project.id}/replays?person=${encodeURIComponent(person)}&limit=5&from=${new Date(Date.now() - 90 * 86_400_000).toISOString().replace(/\.\d+Z$/, 'Z')}`)
  const list = r.data?.recordings ?? []
  if (r.error) return <ErrorNote error={r.error} onRetry={r.reload} />
  if (!r.data) return <Loading size="inline" label="Loading recordings" />
  if (!list.length)
    return <EmptyState size="inline" art="radar" title="No recordings of them" body={r.data.enabled === false ? 'Session replay is off for this project.' : 'Their visits show here once replay records them.'} />
  return (
    <div className={`overflow-hidden rounded-[12px] ${PANEL}`}>
      <div className="divide-y divide-[var(--neutral-5)]">
        {list.map((x) => (
          <Row key={x.session_id} project={project} x={x} />
        ))}
      </div>
      {r.data.more && (
        <button onClick={() => navigate(`/p/${project.id}/replays?user=${encodeURIComponent(person)}&days=90`)} className="w-full border-t border-[var(--neutral-5)] px-4 py-2.5 text-left text-sm text-fg-3 transition-colors hover-fine:bg-hover hover-fine:text-fg-1">
          See all their recordings
        </button>
      )}
    </div>
  )
}

/* ── list ───────────────────────────────────────────────── */

const RANGES = [
  { id: '1', label: 'Last 24 hours' },
  { id: '7', label: 'Last 7 days' },
  { id: '30', label: 'Last 30 days' },
  { id: '90', label: 'Last 90 days' },
]
const SORTS = [
  { id: 'start', label: 'Newest first' },
  { id: 'duration', label: 'Longest first' },
  { id: 'active', label: 'Most active first' },
  { id: 'errors', label: 'Most errors first' },
  { id: 'frustration', label: 'Most frustrated first' },
]

function ReplayList({ project }: { project: Project }) {
  // ?user= and ?days= open the list already filtered (a person's page links here)
  const init = new URLSearchParams(location.search)
  const [days, setDays] = useState(['1', '7', '30', '90'].includes(init.get('days') ?? '') ? init.get('days')! : '7')
  const [sort, setSort] = useState('start')
  const [show, setShow] = useState<'all' | 'errors' | 'frustrated'>(() => (['errors', 'frustrated'].includes(init.get('show') ?? '') ? (init.get('show') as 'errors' | 'frustrated') : 'all'))
  const [url, setUrl] = useState('')
  const [user, setUser] = useState(init.get('user') ?? '')
  const [deb, setDeb] = useState({ url: '', user: init.get('user') ?? '' })
  const [limit, setLimit] = useState(50)
  const [settings, setSettings] = useState(false)
  const [collection, setCollection] = useState(init.get('collection') ?? '')
  const [dropping, setDropping] = useState(false)
  const cols = useResource<{ collections: Collection[] }>(`/api/projects/${project.id}/replay-collections`)
  const current = cols.data?.collections.find((c) => c.id === collection)
  useEffect(() => {
    const t = setTimeout(() => setDeb({ url, user }), 250)
    return () => clearTimeout(t)
  }, [url, user])
  const from = useMemo(() => new Date(Date.now() - Number(days) * 86_400_000).toISOString().replace(/\.\d+Z$/, 'Z'), [days])
  const qs = new URLSearchParams({ from, sort, limit: String(limit) })
  if (show === 'errors') qs.set('errors', '1')
  if (show === 'frustrated') qs.set('frustrated', '1')
  if (deb.url) qs.set('url', deb.url)
  if (deb.user) qs.set('user', deb.user)
  if (collection) qs.set('collection', collection)
  const r = useResource<{ recordings: Recording[]; more: boolean; enabled: boolean }>(`/api/projects/${project.id}/replays?${qs}`)
  const list = r.data?.recordings ?? []
  const admin = project.role === 'admin'
  const filtered = show !== 'all' || !!deb.url || !!deb.user || !!collection

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Replays</h1>
          {r.data?.enabled && <p className="mt-0.5 text-md text-fg-3">Watch what visitors did. Text, inputs and images stay hidden.</p>}
        </div>
        <span className="flex items-center gap-2">
          {admin && r.data?.enabled && (
            <Button size="sm" leading={<Settings2 />} onClick={() => setSettings(true)}>
              Settings
            </Button>
          )}
          {r.data?.enabled && (
            <IconToggle
              value={show}
              onChange={(v) => setShow(v as typeof show)}
              items={[
                { id: 'all', label: 'All' },
                { id: 'errors', label: 'With errors' },
                { id: 'frustrated', label: 'Frustrated' },
              ]}
            />
          )}
        </span>
      </header>
      <ReplaySettings project={project} open={settings} onClose={() => setSettings(false)} onSaved={r.reload} />
      <Dialog
        open={dropping}
        title={`Delete ${current?.name ?? 'this collection'}?`}
        tone="danger"
        help="The recordings stay. Only the collection goes."
        onClose={() => setDropping(false)}
        footer={
          <>
            <Button onClick={() => setDropping(false)}>Cancel</Button>
            <Button
              variant="danger"
              onClick={async () => {
                await del(`/api/projects/${project.id}/replay-collections/${collection}`)
                setDropping(false)
                setCollection('')
                setParams({ collection: null })
                cols.reload()
              }}
            >
              Delete
            </Button>
          </>
        }
      >
        <p className="text-md text-fg-2">Anyone who used it to find recordings will not see it again.</p>
      </Dialog>

      {r.data && !r.data.enabled ? (
        <div className={`${COLUMN} pt-4`}>
          <TurnOn project={project} admin={admin} onDone={r.reload} />
        </div>
      ) : (
        <>
          <div className={`${COLUMN} flex flex-wrap items-center gap-2 pt-6`}>
            <PillSelect label="Range" value={days} onChange={(v) => (setDays(v), setLimit(50))} options={RANGES} />
            <PillSelect label="Sort" value={sort} onChange={setSort} options={SORTS} />
            {!!cols.data?.collections.length && (
              <PillSelect
                label="Collection"
                value={collection}
                onChange={(v) => (setCollection(v), setParams({ collection: v || null }))}
                options={[{ id: '', label: 'Every recording' }, ...cols.data.collections.map((c) => ({ id: c.id, label: c.name, hint: String(c.count) }))]}
              />
            )}
            {current && project.role !== 'viewer' && <ActionMenu label="More for this collection" actions={[{ id: 'drop', label: 'Delete this collection', icon: <Trash2 />, danger: true, run: () => setDropping(true) }]} />}
            <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="Visited a page, like /pricing" aria-label="Visited a page" className="w-full sm:w-60" />
            <Input value={user} onChange={(e) => setUser(e.target.value)} placeholder="Person id or email" aria-label="Find a person" className="w-full sm:w-52" />
          </div>
          <div className={`${COLUMN} pt-4`}>
            {r.error && !r.data && <ErrorNote error={r.error} onRetry={r.reload} />}
            {r.loading && !r.data && !r.error && <Loading label="Loading recordings" />}
            {r.data && !list.length && (
              <EmptyState
                art={filtered ? 'search' : 'activity'}
                title={filtered ? 'No recordings match' : 'No recordings yet'}
                body={filtered ? 'Try a wider range or fewer filters.' : 'Clearlook records only visitors who agreed to tracking, and your site hasn\'t asked yet. Add this line where your consent banner says yes:'}
                footer={!filtered && project.role !== 'viewer' && <SendToAgent projectId={project.id} feature="replays" />}
              >
                {!filtered && (
                  <div className="flex items-center gap-1.5 rounded-[10px] bg-raised py-1 pr-1 pl-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
                    <code className="font-mono text-[12px] text-fg-2">{CONSENT_LINE}</code>
                    <CopyButton text={CONSENT_LINE} label="Copy" size="sm" />
                  </div>
                )}
              </EmptyState>
            )}
            {list.length > 0 && (
              <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
                {list.map((x, k) => (
                  <motion.li key={x.session_id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: Math.min(k, 12) * 0.035 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
                    <Row project={project} x={x} />
                  </motion.li>
                ))}
              </ul>
            )}
            {r.data?.more && (
              <div className="mt-4 flex justify-center">
                <Button size="sm" onClick={() => setLimit((n) => n + 50)}>
                  Show 50 more
                </Button>
              </div>
            )}
          </div>
        </>
      )}
    </div>
  )
}

function who(x: Pick<Recording, 'user_id'>) {
  return x.user_id || 'Anonymous visitor'
}

function Row({ project, x }: { project: Project; x: Recording }) {
  return (
    <button
      onClick={() => navigate(`/p/${project.id}/replays/${x.session_id}`)}
      className="group grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 px-4 py-3 text-left transition-colors duration-150 hover-fine:bg-hover md:grid-cols-[minmax(0,1fr)_88px_120px_110px]"
    >
      <span className="flex min-w-0 items-center gap-3">
        <span className="relative shrink-0">
          <Avatar name={who(x)} size="lg" />
          <span className="absolute -right-1 -bottom-1 flex size-5 items-center justify-center rounded-full bg-[var(--accent)] text-white opacity-0 shadow-sm transition-opacity duration-150 group-hover:opacity-100" aria-hidden>
            <Play className="size-2.5 fill-current" />
          </span>
        </span>
        <span className="min-w-0">
          <span className="flex items-center gap-1.5 text-md text-fg-1">
            <span className="truncate">{who(x)}</span>
            {x.country && (
              <span className="shrink-0 text-sm text-fg-3" title={countryName(x.country)}>
                {flag(x.country)}
              </span>
            )}
          </span>
          <span className="block truncate font-mono text-[12px] text-fg-3">{x.first_url ? pathOf(x.first_url) : 'No page recorded yet'}</span>
        </span>
      </span>
      <span className="hidden text-right md:block">
        <span className="tabular block text-md text-fg-1">{long(x.duration_ms)}</span>
        <span className="block text-xs text-fg-4">{long(x.active_ms)} active</span>
      </span>
      <span className="hidden items-center justify-end gap-1.5 md:flex">
        <Signal icon={<MousePointerClick />} n={x.clicks} label="clicks" />
        {x.console_errors > 0 && <Signal icon={<TriangleAlert />} n={x.console_errors} label="errors" tone="danger" />}
        {x.rage_clicks + x.dead_clicks > 0 && <Signal icon={<Zap />} n={x.rage_clicks + x.dead_clicks} label="frustrated clicks" tone="warning" />}
      </span>
      <span className="text-right text-sm text-fg-3">
        <span className="block">{ago(x.start)}</span>
        <span className="block text-xs text-fg-4">
          {x.pages} {x.pages === 1 ? 'page' : 'pages'}
        </span>
      </span>
    </button>
  )
}

function Signal({ icon, n, label, tone }: { icon: ReactNode; n: number; label: string; tone?: 'danger' | 'warning' }) {
  const cls = tone === 'danger' ? 'bg-danger-soft text-danger-text' : tone === 'warning' ? 'bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] text-[var(--warning-text,var(--fg-2))]' : 'bg-[var(--neutral-3)] text-fg-2'
  return (
    <span title={`${n} ${label}`} className={`tabular inline-flex h-6 items-center gap-1 rounded-full px-2 text-sm ${cls} [&_svg]:size-3.5`}>
      {icon}
      {n}
    </span>
  )
}

/* ── turning it on, and its settings ───────────────────── */

function TurnOn({ project, admin, onDone }: { project: Project; admin: boolean; onDone: () => void }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  return (
    <EmptyState art="radar" title="Session replay is off" body="Turn it on to watch what visitors did on your site. Every word, input and image is hidden before it leaves their browser.">
      {admin ? (
        <Button
          variant="primary"
          leading={<Play />}
          disabled={busy}
          onClick={async () => {
            setBusy(true)
            try {
              await patch(`/api/projects/${project.id}/replay-settings`, { enabled: true })
              onDone()
            } catch (e) {
              setErr(e as ApiError)
            } finally {
              setBusy(false)
            }
          }}
        >
          Turn on replay
        </Button>
      ) : (
        <span className="text-sm text-fg-3">Ask an admin to turn it on.</span>
      )}
      <FormError error={err} />
    </EmptyState>
  )
}

const RATES = [1, 0.5, 0.25, 0.1, 0.01].map((v) => ({ id: String(v), label: `${v * 100}% of sessions` }))
const MINS = [0, 2000, 5000, 10000, 15000].map((v) => ({ id: String(v), label: v ? `${v / 1000} seconds or longer` : 'Every length' }))
const KEEP = [7, 30, 90, 180, 365].map((v) => ({ id: String(v), label: `${v} days` }))

function ReplaySettings({ project, open, onClose, onSaved }: { project: Project; open: boolean; onClose: () => void; onSaved: () => void }) {
  const r = useResource<Rules>(open ? `/api/projects/${project.id}/replay-settings` : null)
  const [d, setD] = useState<Rules | null>(null)
  const [blocked, setBlocked] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (r.data) {
      setD(r.data)
      setBlocked(r.data.url_block_list.join('\n'))
    }
  }, [r.data])
  const save = async () => {
    if (!d) return
    setBusy(true)
    setErr(null)
    try {
      await patch(`/api/projects/${project.id}/replay-settings`, { ...d, url_block_list: blocked.split('\n').map((s) => s.trim()).filter(Boolean) })
      onSaved()
      onClose()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const ownDnt = typeof navigator !== 'undefined' && ['1', 'yes'].includes(String((navigator as { doNotTrack?: string }).doNotTrack ?? (window as { doNotTrack?: string }).doNotTrack ?? ''))
  return (
    <Dialog
      open={open}
      width={520}
      title="Replay settings"
      help="Changes reach browsers within a minute."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={!d || busy} onClick={save}>
            {busy ? 'Saving' : 'Save'}
          </Button>
        </>
      }
    >
      {!d ? (
        <Loading size="inline" label="Loading settings" />
      ) : (
        <div className="flex flex-col gap-4">
          <label className="flex items-center justify-between gap-4 text-md text-fg-1">
            Record sessions
            <Switch checked={d.enabled} onChange={(e) => setD({ ...d, enabled: e.target.checked })} />
          </label>
          <Field label="Record" description="Picked at random per session, the same way in the browser and on the server.">
            <PillSelect variant="field" label="Record" value={String(d.sample_rate)} onChange={(v) => setD({ ...d, sample_rate: Number(v) })} options={RATES.some((x) => x.id === String(d.sample_rate)) ? RATES : [...RATES, { id: String(d.sample_rate), label: `${Math.round(d.sample_rate * 100)}% of sessions` }]} />
          </Field>
          <Field label="Keep recordings" description="Shorter visits are dropped in the browser and never sent.">
            <PillSelect variant="field" label="Shortest recording" value={String(d.min_duration_ms)} onChange={(v) => setD({ ...d, min_duration_ms: Number(v) })} options={MINS} />
          </Field>
          <Field label="Delete recordings after" description="Free at any length, from 1 day to 10 years.">
            <PillSelect variant="field" label="Delete after" value={String(d.retention_days)} onChange={(v) => setD({ ...d, retention_days: Number(v) })} options={KEEP.some((x) => x.id === String(d.retention_days)) ? KEEP : [...KEEP, { id: String(d.retention_days), label: `${d.retention_days} days` }]} />
          </Field>
          <Field label="Never record these pages" description="One address per line. * matches anything, like https://shop.test/account/*">
            <textarea
              value={blocked}
              onChange={(e) => setBlocked(e.target.value)}
              rows={3}
              spellCheck={false}
              className="w-full rounded-[8px] bg-transparent px-3 py-2 font-mono text-sm text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] outline-none hover-fine:not-focus:shadow-[inset_0_0_0_1px_var(--neutral-8)] focus:shadow-[inset_0_0_0_1px_var(--accent)]"
              placeholder="https://shop.test/account/*"
            />
          </Field>
          <div className="flex flex-col gap-1.5 border-t border-[var(--neutral-5)] pt-3 text-sm text-pretty text-fg-3">
            <p>Text and inputs are hidden by default. Show a part with data-replay-unmask; leave one out entirely with data-replay-block.</p>
            <p>Browsers that send Do Not Track are never recorded.{ownDnt ? ' Yours does, so your own visits won’t appear here.' : ''}</p>
            <p>Mention session recording in your privacy policy.</p>
          </div>
          <FormError error={err} />
        </div>
      )}
    </Dialog>
  )
}

/* ── the player ─────────────────────────────────────────── */

type Ev = { type: number; timestamp: number; data: any }
type Detail = {
  recording: Recording
  chunks: { file: string; window_id: string; seq: number; first: string; last: string }[]
  events: { event: string; timestamp: string; pathname: string; properties: string }[]
  health: string[]
}
type Marker = { at: number; kind: 'page' | 'event' | 'error' | 'rage' | 'dead' | 'gap' | 'comment'; label: string }

const SPEEDS = [0.5, 1, 2, 4, 8]
const MARK_TONE: Record<Marker['kind'], string> = {
  page: 'var(--neutral-8)',
  event: 'var(--accent)',
  error: 'var(--danger)',
  rage: 'oklch(0.72 0.16 50)',
  dead: 'oklch(0.8 0.14 85)',
  gap: 'var(--neutral-6)',
  comment: 'oklch(0.64 0.17 295)',
}

// the recording and every chunk of it, a few at a time; a share link reads through its own path
function useRecording(detailPath: string, chunkBase: string) {
  const r = useResource<Detail>(detailPath)
  const [events, setEvents] = useState<Ev[] | null>(null)
  const [loadErr, setLoadErr] = useState<ApiError | null>(null)
  useEffect(() => {
    if (!r.data) return
    let alive = true
    const files = r.data.chunks.map((c) => c.file)
    ;(async () => {
      try {
        const out: Ev[][] = new Array(files.length)
        let i = 0
        await Promise.all(
          Array.from({ length: Math.min(4, files.length) }, async () => {
            while (i < files.length) {
              const k = i++
              out[k] = await api<Ev[]>(`${chunkBase}/${files[k]}`)
            }
          }),
        )
        if (alive) setEvents(out.flat().sort((a, b) => a.timestamp - b.timestamp))
      } catch (e) {
        if (alive) setLoadErr(e as ApiError)
      }
    })()
    return () => {
      alive = false
    }
  }, [r.data, chunkBase])
  return { r, events, loadErr }
}

function Player({ project, sid }: { project: Project; sid: string }) {
  const base = `/api/projects/${project.id}/replays/${sid}`
  const { r, events, loadErr } = useRecording(base, `${base}/chunks`)
  const [removing, setRemoving] = useState(false)
  const [sharing, setSharing] = useState(false)
  const [collecting, setCollecting] = useState(false)
  const at = useRef(0) // the player's time, for links made from the header
  const x = r.data?.recording
  const editor = project.role !== 'viewer'
  return (
    <div className="pb-16">
      <Crumbs project={project} trail={[{ label: 'Replays', to: `/p/${project.id}/replays` }]} here={x ? who(x) : 'Recording'}>
        {x && (
          <span className="flex items-center gap-1.5">
            <Button size="sm" leading={<Share2 />} onClick={() => setSharing(true)}>
              Share
            </Button>
            <ActionMenu
              label="More for this recording"
              actions={[
                ...(editor ? [{ id: 'collect', label: 'Add to a collection', icon: <FolderPlus />, run: () => setCollecting(true) }] : []),
                { id: 'export', label: 'Download as JSON', icon: <Download />, run: () => void window.open(`${base}/export`) },
                ...(project.role === 'admin' ? [{ id: 'delete', label: 'Delete this recording', icon: <Trash2 />, danger: true, run: () => setRemoving(true) }] : []),
              ]}
            />
          </span>
        )}
      </Crumbs>
      <div className={`${COLUMN} pt-6`}>
        {r.error && <ErrorNote error={r.error} />}
        {loadErr && <ErrorNote error={loadErr} />}
        {!r.error && !loadErr && (!r.data || !events) && <Loading label="Loading the recording" />}
        {r.data && events && !events.some((e) => e.type === 2) && (
          <EmptyState art="broken" title="This recording cannot play" body="Its first full picture of the page never arrived, so there is nothing to start from." />
        )}
        {r.data && events && events.some((e) => e.type === 2) && <Stage project={project} detail={r.data} events={events} onTime={(t) => (at.current = t)} />}
      </div>
      <ShareDialog open={sharing} project={project} sid={sid} time={() => at.current} onClose={() => setSharing(false)} />
      <CollectDialog open={collecting} project={project} sid={sid} onClose={() => setCollecting(false)} />
      <Dialog
        open={removing}
        title="Delete this recording?"
        tone="danger"
        help="It cannot be brought back."
        onClose={() => setRemoving(false)}
        footer={
          <>
            <Button onClick={() => setRemoving(false)}>Cancel</Button>
            <Button
              variant="danger"
              onClick={async () => {
                await del(`/api/projects/${project.id}/replays/${sid}`)
                navigate(`/p/${project.id}/replays`)
              }}
            >
              Delete
            </Button>
          </>
        }
      >
        <p className="text-md text-fg-2">The recording, its comments and its share links are removed now.</p>
      </Dialog>
    </div>
  )
}

/* ── a shared recording: /r/{token}, no sign-in (SR-30) ─── */

export function SharedReplay({ token }: { token: string }) {
  const base = `/api/r/${encodeURIComponent(token)}`
  const { r, events, loadErr } = useRecording(base, `${base}/chunks`)
  return (
    <div className="min-h-dvh bg-panel pb-16">
      <header className="flex h-14 items-center gap-2.5 border-b border-[var(--neutral-5)] px-4 sm:px-6">
        <Mark />
        <span className="text-md font-medium text-fg-1">Shared recording</span>
        <span className="text-sm text-fg-4 max-sm:hidden">· Text, inputs and images are hidden</span>
      </header>
      <div className="mx-auto w-full max-w-[1120px] px-4 pt-6 sm:px-8">
        {r.error?.status === 404 && <EmptyState art="notfound" title="This recording is not shared" body="The link ran out or was turned off. Ask whoever sent it for a new one." />}
        {r.error && r.error.status !== 404 && <ErrorNote error={r.error} onRetry={r.reload} />}
        {loadErr && <ErrorNote error={loadErr} />}
        {!r.error && !loadErr && (!r.data || !events) && <Loading label="Loading the recording" />}
        {r.data && events && events.some((e) => e.type === 2) && <Stage project={null} detail={r.data} events={events} shared={token} />}
      </div>
    </div>
  )
}

type Comment = { id: string; parent_id?: string; at_ms: number; body: string; author: string; mine: boolean; created_at: string; reactions: { emoji: string; n: number; mine: boolean }[] }

function Stage({ project, detail, events, shared, onTime }: { project: Project | null; detail: Detail; events: Ev[]; shared?: string; onTime?: (ms: number) => void }) {
  const sid = detail.recording.session_id
  const cm = useResource<{ comments: Comment[] }>(project ? `/api/projects/${project.id}/replays/${sid}/comments` : null)
  const comments = cm.data?.comments ?? []
  const host = useRef<HTMLDivElement>(null)
  const frame = useRef<HTMLDivElement>(null)
  const shell = useRef<HTMLDivElement>(null)
  const rep = useRef<Replayer | null>(null)
  const [size, setSize] = useState({ w: 1280, h: 800 })
  const [scale, setScale] = useState(1)
  const [time, setTime] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [speed, setSpeed] = useState(1)
  const [skip, setSkip] = useState(true)
  const [skipping, setSkipping] = useState(false)
  const [tab, setTab] = useState<'events' | 'comments' | 'console' | 'network' | 'about'>('events')
  const start = events[0].timestamp
  const total = events[events.length - 1].timestamp - start

  // the player: a sandboxed frame without allow-scripts (SR-28)
  useEffect(() => {
    if (!host.current) return
    host.current.innerHTML = ''
    const meta = events.find((e) => e.type === 4)
    if (meta?.data?.width) setSize({ w: meta.data.width, h: meta.data.height })
    const p = new Replayer(events as never, {
      root: host.current,
      skipInactive: true,
      inactivePeriodThreshold: 10_000,
      showWarning: false,
      UNSAFE_replayCanvas: false,
      mouseTail: { strokeStyle: 'oklch(0.63 0.17 255 / 0.7)', lineWidth: 2, duration: 700 },
      insertStyleRules: ['html, body { cursor: default; }'],
    })
    rep.current = p
    p.on('resize', (d: unknown) => {
      const { width, height } = d as { width: number; height: number }
      if (width && height) setSize({ w: width, h: height })
    })
    p.on('finish', () => setPlaying(false))
    p.on('skip-start', () => setSkipping(true))
    p.on('skip-end', () => setSkipping(false))
    const t = Number(new URLSearchParams(location.search).get('t'))
    const at = Number.isFinite(t) && t > 0 ? Math.min(total, t * 1000) : 0
    p.play(at)
    setPlaying(true)
    return () => {
      p.destroy()
      rep.current = null
    }
  }, [events, total])

  // fit the recorded viewport into the stage
  useEffect(() => {
    const el = frame.current
    if (!el) return
    // room for the window's bar above and the controls below
    const fit = () => setScale(Math.min(1, (el.clientWidth - 48) / size.w, (el.clientHeight - 24 - 36 - 88) / size.h))
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(el)
    return () => ro.disconnect()
  }, [size])

  // the clock, while playing
  useEffect(() => {
    let raf = 0
    const tick = () => {
      if (rep.current) {
        const t = rep.current.getCurrentTime()
        setTime(t)
        onTime?.(t)
      }
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [])

  const seek = (ms: number) => {
    const p = rep.current
    if (!p) return
    const at = Math.max(0, Math.min(total, ms))
    if (playing) p.play(at)
    else p.pause(at)
    setTime(at)
  }
  const toggle = () => {
    const p = rep.current
    if (!p) return
    if (playing) {
      p.pause()
      setPlaying(false)
    } else {
      p.play(time >= total - 50 ? 0 : time)
      setPlaying(true)
    }
  }
  useEffect(() => {
    rep.current?.setConfig({ speed, skipInactive: skip })
  }, [speed, skip])

  // keyboard: Space plays, arrows jump 10 s, S skips inactivity
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (t.closest('input, textarea, select, [contenteditable]')) return
      if (e.key === ' ') (e.preventDefault(), toggle())
      else if (e.key === 'ArrowRight') seek(time + 10_000)
      else if (e.key === 'ArrowLeft') seek(time - 10_000)
      else if (e.key.toLowerCase() === 's' && !e.metaKey && !e.ctrlKey) setSkip((v) => !v)
    }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  })

  const markers = useMemo<Marker[]>(() => {
    const m: Marker[] = []
    for (const e of events) {
      const at = e.timestamp - start
      if (e.type === 4 && e.data?.href) m.push({ at, kind: 'page', label: pathOf(e.data.href) })
      else if (e.type === 5 && e.data?.tag === 'frustration') m.push({ at, kind: e.data.payload?.kind === 'rage' ? 'rage' : 'dead', label: e.data.payload?.kind === 'rage' ? 'Rage click' : e.data.payload?.kind === 'slow' ? 'Slow click' : 'Dead click' })
      else if (e.type === 5 && e.data?.tag === 'gap') m.push({ at, kind: 'gap', label: 'Not recorded: the page changed too fast' })
      else if (e.type === 6 && e.data?.plugin === 'console' && e.data.payload?.level === 'error') m.push({ at, kind: 'error', label: String(e.data.payload.args?.[0] ?? 'Error').slice(0, 80) })
    }
    // opened from an error: its moment, marked (SR-38)
    const mark = Number(new URLSearchParams(location.search).get('mark'))
    if (Number.isFinite(mark) && mark > 0 && mark <= total + 30_000) m.push({ at: Math.min(total, mark), kind: 'error', label: 'This error' })
    for (const c of comments) m.push({ at: Math.min(total, c.at_ms), kind: 'comment', label: `${c.author}: ${c.body.slice(0, 60)}` })
    for (const e of detail.events) {
      const at = Date.parse(e.timestamp) - start
      if (at >= 0 && at <= total && !e.event.startsWith('$') && !['rage_click', 'dead_click', 'slow_click'].includes(e.event)) m.push({ at, kind: 'event', label: e.event })
    }
    return m
  }, [events, detail.events, start, total, comments])

  // activity in 96 slices: clicks, input, scrolls and moves
  const activity = useMemo(() => {
    const n = 96
    const bins = new Array(n).fill(0)
    for (const e of events) if (e.type === 3 && [1, 2, 3, 5, 6].includes(e.data?.source)) bins[Math.min(n - 1, Math.floor(((e.timestamp - start) / Math.max(1, total)) * n))]++
    const top = Math.max(1, ...bins)
    return bins.map((b) => b / top)
  }, [events, start, total])

  const x0 = detail.recording
  // the page the person was on at this moment, for the address bar
  const here = useMemo(() => {
    let p = ''
    for (const m of markers) if (m.kind === 'page' && m.at <= time + 1) p = m.label
    return p || pathOf(x0.first_url ?? '') || '/'
  }, [markers, time, x0.first_url])

  // the controls rest after a moment of stillness while playing
  const [awake, setAwake] = useState(true)
  const idle = useRef(0)
  const wake = () => {
    setAwake(true)
    clearTimeout(idle.current)
    idle.current = window.setTimeout(() => setAwake(false), 2500)
  }
  useEffect(() => () => clearTimeout(idle.current), [])
  const shown = awake || !playing

  // full screen fills the screen; the stage refits
  const [full, setFull] = useState(false)
  useEffect(() => {
    const on = () => setFull(document.fullscreenElement === shell.current)
    document.addEventListener('fullscreenchange', on)
    return () => document.removeEventListener('fullscreenchange', on)
  }, [])

  return (
    <div className={`grid gap-4 ${project ? 'lg:grid-cols-[minmax(0,1fr)_320px]' : ''}`}>
      <section ref={shell} className={`flex min-w-0 flex-col overflow-hidden rounded-[16px] ${PANEL}`} aria-label="Recording">
        {/* the stage: the page in a browser window, on a dark ground */}
        <div
          ref={frame}
          onPointerMove={wake}
          onPointerLeave={() => playing && setAwake(false)}
          className={`relative overflow-hidden bg-[oklch(0.2_0.008_260)] [background-image:radial-gradient(oklch(1_0_0/0.06)_1px,transparent_1px)] [background-size:18px_18px] ${full ? '' : 'h-[min(64vh,640px)]'} ${shown ? '' : 'cursor-none'}`}
          style={full ? { height: 'calc(100vh - 45px)' } : undefined}
        >
          <div className="absolute inset-x-6 top-6 bottom-[88px] flex items-center justify-center">
            <div className="overflow-hidden rounded-[10px] bg-white shadow-[0_0_0_1px_oklch(1_0_0/0.08),0_24px_60px_-20px_oklch(0_0_0/0.7)]" style={{ width: size.w * scale }}>
              <div className="relative flex h-9 items-center bg-[oklch(0.96_0.003_260)] px-3 shadow-[inset_0_-1px_0_oklch(0.88_0.004_260)]">
                <span className="flex gap-1.5" aria-hidden>
                  {[0, 1, 2].map((i) => (
                    <span key={i} className="size-2.5 rounded-full bg-[oklch(0.82_0.004_260)]" />
                  ))}
                </span>
                <span className="absolute left-1/2 flex h-6 max-w-[60%] -translate-x-1/2 items-center gap-1.5 rounded-[6px] bg-[oklch(0.91_0.004_260)] px-2.5 text-[12px] text-[oklch(0.42_0.01_260)]">
                  <Link2 className="size-3 shrink-0" />
                  <span className="truncate font-mono">{here}</span>
                </span>
              </div>
              <div className="relative overflow-hidden" style={{ width: size.w * scale, height: size.h * scale }}>
                <div ref={host} className="replay-host absolute top-0 left-0 origin-top-left" style={{ width: size.w, height: size.h, transform: `scale(${scale})` }} />
              </div>
            </div>
          </div>

          {skipping && (
            <span className="absolute top-3 left-1/2 z-10 flex -translate-x-1/2 items-center gap-1.5 rounded-full bg-[oklch(0_0_0/0.6)] px-3 py-1 text-sm text-white shadow-md backdrop-blur-md">
              <FastForward className="size-3.5" /> Skipping a quiet stretch
            </span>
          )}
          {!playing && time === 0 && (
            <button onClick={toggle} aria-label="Play" className="press absolute top-1/2 left-1/2 z-10 flex size-16 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full bg-[oklch(0_0_0/0.45)] text-white shadow-lg ring-1 ring-white/20 backdrop-blur-md">
              <Play className="ml-1 size-7 fill-current" />
            </button>
          )}

          {/* the controls, on a shade over the bottom of the stage */}
          <div
            className="absolute inset-x-0 bottom-0 z-10 bg-[linear-gradient(to_top,oklch(0_0_0/0.78),oklch(0_0_0/0.45)_55%,transparent)] px-5 pt-14 pb-3 transition-opacity duration-300 ease-out"
            style={{ opacity: shown ? 1 : 0 }}
          >
            <Timeline total={total} time={time} activity={activity} markers={markers} onSeek={seek} />
            <div className="mt-2 flex items-center gap-1 text-white">
              <CtlButton label={playing ? 'Pause (Space)' : 'Play (Space)'} onClick={toggle}>
                {playing ? <Pause className="size-5 fill-current" /> : <Play className="ml-0.5 size-5 fill-current" />}
              </CtlButton>
              <CtlButton label="Back 10 seconds" onClick={() => seek(time - 10_000)}>
                <Jump dir={-1} />
              </CtlButton>
              <CtlButton label="Forward 10 seconds" onClick={() => seek(time + 10_000)}>
                <Jump dir={1} />
              </CtlButton>
              <span className="tabular ml-2 text-sm text-white">
                {clock(time)} <span className="text-white/55">/ {clock(total)}</span>
              </span>
              <span className="flex-1" />
              <button
                onClick={() => setSkip((v) => !v)}
                aria-pressed={skip}
                title="Skip quiet parts (S)"
                className={`press flex h-8 items-center gap-1.5 rounded-full px-3 text-sm transition-colors ${skip ? 'bg-white/18 text-white' : 'text-white/65 hover-fine:text-white'}`}
              >
                <FastForward className="size-3.5" />
                <span className="max-sm:hidden">Skip quiet</span>
              </button>
              <button
                onClick={() => setSpeed(SPEEDS[(SPEEDS.indexOf(speed) + 1) % SPEEDS.length])}
                title="Speed"
                aria-label={`Speed ${speed}x`}
                className="press tabular flex h-8 min-w-11 items-center justify-center rounded-full px-2 text-sm text-white hover-fine:bg-white/12"
              >
                {speed}x
              </button>
              <CtlButton label={full ? 'Leave full screen' : 'Full screen'} onClick={() => (full ? document.exitFullscreen() : shell.current?.requestFullscreen?.())}>
                {full ? <Minimize className="size-[18px]" /> : <Maximize className="size-[18px]" />}
              </CtlButton>
            </div>
          </div>
        </div>

        {/* what the marks mean, and a link to this moment */}
        <div className="flex h-[45px] shrink-0 items-center gap-4 border-t border-[var(--neutral-5)] px-4 text-xs text-fg-3">
          {(['page', 'event', 'comment', 'error', 'rage', 'dead'] as const).map((k) =>
            markers.some((m) => m.kind === k) ? (
              <span key={k} className="flex items-center gap-1.5">
                <span className="size-2 rounded-full" style={{ backgroundColor: MARK_TONE[k] }} />
                {{ page: 'Pages', event: 'Events', comment: 'Comments', error: 'Errors', rage: 'Rage clicks', dead: 'Dead clicks' }[k]}
              </span>
            ) : null,
          )}
          <span className="flex-1" />
          <CopyButton text={shared ? `${location.origin}/r/${shared}?t=${Math.floor(time / 1000)}` : `${location.origin}/p/${project!.id}/replays/${sid}?t=${Math.floor(time / 1000)}`} label={`Link at ${clock(time)}`} />
        </div>
      </section>

      {/* the side panel */}
      {project && (
        <aside className={`flex min-h-0 flex-col overflow-hidden rounded-[16px] ${PANEL} lg:h-[calc(min(64vh,640px)+45px)]`}>
          <div className="border-b border-[var(--neutral-5)] p-2 [&>div]:flex [&>div]:w-full [&_button]:flex-1 [&_button]:justify-center [&_button]:px-1 [&_button]:text-sm">
            <IconToggle<typeof tab>
              value={tab}
              onChange={setTab}
              items={[
                { id: 'events', label: 'Events' },
                { id: 'comments', label: 'Comments' },
                { id: 'console', label: 'Console' },
                { id: 'network', label: 'Network' },
                { id: 'about', label: 'About' },
              ]}
            />
          </div>
          <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
            {tab === 'events' && <EventsTab detail={detail} start={start} time={time} onSeek={seek} />}
            {tab === 'comments' && <CommentsTab project={project} sid={sid} time={time} list={comments} onSeek={seek} onChange={cm.reload} />}
            {tab === 'console' && <ConsoleTab events={events} start={start} time={time} onSeek={seek} />}
            {tab === 'network' && <NetworkTab events={events} start={start} onSeek={seek} />}
            {tab === 'about' && <About project={project} x={x0} health={detail.health} />}
          </div>
        </aside>
      )}
    </div>
  )
}

/* ── comments, pinned to a moment ─────────────────────────
 *
 *   header    Comments and a count; By time or Newest
 *   thread    a face in the person's own colour, name, the moment
 *             (violet, jumps there), when; the words; reactions and
 *             Reply; replies hang off a line from the first face
 *   now       the thread at the playhead lights up as it plays past
 *   composer  your face, a field that grows, a round send button;
 *             replying shows who to, with a way out; Cmd+Enter sends
 * ───────────────────────────────────────────────────────── */

const REACTIONS = ['👍', '👀', '🔥', '✅', '😂', '❤️']
const VIOLET = 'oklch(0.64 0.17 295)'

function hueOf(name: string) {
  let h = 0
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) % 360
  return h
}

function Face({ name, size = 32 }: { name: string; size?: number }) {
  const h = hueOf(name)
  const initials = name.split(/[\s@._-]+/).filter(Boolean).slice(0, 2).map((p) => p[0]!.toUpperCase()).join('')
  return (
    <span
      aria-hidden
      className="flex shrink-0 items-center justify-center rounded-full font-medium"
      style={{ width: size, height: size, fontSize: size * 0.36, backgroundColor: `oklch(0.93 0.05 ${h})`, color: `oklch(0.48 0.13 ${h})`, boxShadow: `inset 0 0 0 1px oklch(0.85 0.06 ${h})` }}
    >
      {initials || '?'}
    </span>
  )
}

function MomentChip({ ms, onSeek }: { ms: number; onSeek: (ms: number) => void }) {
  return (
    <button
      onClick={() => onSeek(ms)}
      title="Go to this moment"
      className="tabular inline-flex h-5 items-center gap-1 rounded-full px-1.5 font-mono text-[11px] transition-shadow duration-[var(--dur-1)] hover-fine:shadow-[inset_0_0_0_1px_color-mix(in_oklab,currentColor_40%,transparent)]"
      style={{ color: `oklch(from ${VIOLET} calc(l - 0.12) c h)`, backgroundColor: `color-mix(in oklab, ${VIOLET} 13%, transparent)` }}
    >
      <Play className="size-2 fill-current" />
      {clock(ms)}
    </button>
  )
}

function CommentsTab({ project, sid, time, list, onSeek, onChange }: { project: Project; sid: string; time: number; list: Comment[]; onSeek: (ms: number) => void; onChange: () => void }) {
  const me = useResource<Me>('/api/auth/me')
  const myName = me.data?.user.name || me.data?.user.email || 'You'
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [order, setOrder] = useState<'time' | 'new'>('time')
  const [replyTo, setReplyTo] = useState<Comment | null>(null)
  const field = useRef<HTMLTextAreaElement>(null)
  const base = `/api/projects/${project.id}/replays/${sid}/comments`

  const tops = list.filter((c) => !c.parent_id)
  const replies = (id: string) => list.filter((c) => c.parent_id === id)
  const threads = order === 'time' ? tops : [...tops].sort((a, b) => b.created_at.localeCompare(a.created_at))
  // the thread at the playhead: the last one at or before it, while it is within 2 s
  const now = tops.reduce<string | null>((k, c) => (c.at_ms <= time + 50 && time - c.at_ms < 2000 ? c.id : k), null)

  // the field grows with what is typed, up to six lines
  useEffect(() => {
    const el = field.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${Math.min(el.scrollHeight, 132)}px`
  }, [text])

  const post = async () => {
    if (!text.trim() || busy) return
    setBusy(true)
    setErr(null)
    try {
      await api(base, { at_ms: Math.round(time), body: text, parent_id: replyTo?.id })
      setText('')
      setReplyTo(null)
      onChange()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const react = async (c: Comment, emoji: string) => {
    const mine = c.reactions.some((r) => r.emoji === emoji && r.mine)
    const url = `${base}/${c.id}/reactions/${encodeURIComponent(emoji)}`
    await (mine ? del(url) : put(url, {}))
    onChange()
  }
  const remove = async (c: Comment) => {
    await del(`${base}/${c.id}`)
    onChange()
  }
  const reply = (c: Comment) => {
    setReplyTo(c)
    requestAnimationFrame(() => field.current?.focus())
  }

  return (
    <>
      <div className="flex items-center justify-between gap-2 px-4 pt-3.5 pb-2">
        <p className="flex items-center gap-1.5 text-md font-medium text-fg-1">
          Comments
          {tops.length > 0 && <span className="tabular flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-[var(--neutral-4)] px-1.5 text-[11px] font-medium text-fg-2">{list.length}</span>}
        </p>
        {tops.length > 1 && (
          <div className="flex rounded-[8px] bg-[var(--neutral-3)] p-0.5" role="radiogroup" aria-label="Order">
            {(
              [
                ['time', 'By time'],
                ['new', 'Newest'],
              ] as const
            ).map(([id, label]) => (
              <button key={id} role="radio" aria-checked={order === id} onClick={() => setOrder(id)} className={`h-6 rounded-[6px] px-2 text-xs transition-colors ${order === id ? 'bg-raised text-fg-1 shadow-[0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.12)]' : 'text-fg-3 hover-fine:text-fg-1'}`}>
                {label}
              </button>
            ))}
          </div>
        )}
      </div>

      <div className="flex min-h-0 flex-1 flex-col">
        {threads.length ? (
          <ul className="px-2 pb-2">
            {threads.map((c, i) => {
              const rs = replies(c.id)
              return (
                <li key={c.id} className={i > 0 ? 'border-t border-[var(--neutral-4)]' : ''}>
                  <div className={`rounded-[12px] px-2 py-3 transition-colors duration-300 ${now === c.id ? 'bg-[color-mix(in_oklab,oklch(0.64_0.17_295)_7%,transparent)]' : ''}`}>
                    <Note c={c} project={project} sid={sid} thread={rs.length > 0} onSeek={onSeek} onReact={(e) => react(c, e)} onReply={() => reply(c)} onRemove={() => remove(c)} />
                    {rs.map((x, k) => (
                      <Note key={x.id} c={x} project={project} sid={sid} reply thread={k < rs.length - 1} onSeek={onSeek} onReact={(e) => react(x, e)} onReply={() => reply(c)} onRemove={() => remove(x)} />
                    ))}
                  </div>
                </li>
              )
            })}
          </ul>
        ) : (
          <EmptyState size="inline" art="envelope" title="No comments yet" body="Pause where something happens and leave a note for your team." />
        )}
      </div>

      {/* the composer */}
      <div className="sticky bottom-0 bg-[linear-gradient(to_top,var(--panel)_70%,transparent)] px-2.5 pt-3 pb-2.5">
        <div className="overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_8px_20px_-10px_oklch(from_var(--shadow-ink)_l_c_h/0.18)] transition-shadow focus-within:shadow-[0_0_0_1px_var(--accent),0_0_0_4px_color-mix(in_oklab,var(--accent)_16%,transparent),0_8px_20px_-10px_oklch(from_var(--shadow-ink)_l_c_h/0.18)]">
          {replyTo && (
            <div className="flex items-center gap-2 border-b border-[var(--neutral-4)] bg-[var(--neutral-2)] py-1.5 pr-1.5 pl-3 text-xs text-fg-3">
              <span className="min-w-0 flex-1 truncate">
                Replying to <span className="font-medium text-fg-1">{replyTo.author}</span>
              </span>
              <button onClick={() => setReplyTo(null)} aria-label="Stop replying" className="press flex size-6 items-center justify-center rounded-full text-fg-4 hover-fine:bg-[var(--neutral-4)] hover-fine:text-fg-1">
                <X className="size-3.5" />
              </button>
            </div>
          )}
          <div className="flex items-end gap-2.5 py-2.5 pr-2.5 pl-3">
            <span className="pb-0.5">
              <Face name={myName} size={28} />
            </span>
            <textarea
              ref={field}
              value={text}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                e.stopPropagation() // Space and arrows type here, they do not drive the player
                if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) post()
                if (e.key === 'Escape') setReplyTo(null)
              }}
              rows={1}
              maxLength={2000}
              placeholder={replyTo ? 'Write a reply' : 'Add a comment'}
              aria-label={replyTo ? 'Write a reply' : 'Write a comment'}
              className="min-h-7 flex-1 resize-none bg-transparent py-1 text-md leading-5 text-fg-1 outline-none placeholder:text-fg-4"
            />
            <button
              onClick={post}
              disabled={!text.trim() || busy}
              aria-label={replyTo ? 'Send reply' : `Comment at ${clock(time)}`}
              title="Send (⌘ Enter)"
              className="btn-solid press flex size-8 shrink-0 items-center justify-center rounded-full"
            >
              <ArrowUp className="size-4" strokeWidth={2.25} />
            </button>
          </div>
          {!replyTo && (
            <div className="flex items-center gap-1.5 px-3 pb-2.5 text-xs text-fg-4">
              Pinned at <MomentChip ms={time} onSeek={onSeek} />
              <span className="flex-1" />
              <kbd className="font-sans">⌘ Enter</kbd>
            </div>
          )}
        </div>
        {err && <FormError error={err} />}
      </div>
    </>
  )
}

function Note({ c, project, sid, reply, thread, onSeek, onReact, onReply, onRemove }: { c: Comment; project: Project; sid: string; reply?: boolean; thread: boolean; onSeek: (ms: number) => void; onReact: (emoji: string) => void; onReply: () => void; onRemove: () => void }) {
  const [picking, setPicking] = useState(false)
  const { copy } = useCopy()
  const size = reply ? 24 : 32
  const canDelete = c.mine || project.role === 'admin'
  return (
    <div className={`group/note relative flex gap-2.5 ${reply ? 'mt-3 pl-[42px]' : ''}`}>
      {/* the thread line, from this face down to the next */}
      {thread && <span aria-hidden className="absolute top-[38px] bottom-[-14px] w-px bg-[var(--neutral-5)]" style={{ left: reply ? 42 + 11.5 : 15.5 }} />}
      <Face name={c.author} size={size} />
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5">
          <span className="truncate text-sm font-medium text-fg-1">{c.author}</span>
          {!reply && <MomentChip ms={c.at_ms} onSeek={onSeek} />}
          <span className="shrink-0 text-xs text-fg-4">{ago(c.created_at)}</span>
          <span className="flex-1" />
          <span className="opacity-0 transition-opacity group-hover/note:opacity-100 focus-within:opacity-100 [&_button]:size-6">
            <ActionMenu
              label="More for this comment"
              actions={[
                { id: 'link', label: 'Copy link to this moment', icon: <Link2 />, run: () => void copy(`${location.origin}/p/${project.id}/replays/${sid}?t=${(c.at_ms / 1000).toFixed(1)}`) },
                ...(canDelete ? [{ id: 'delete', label: reply ? 'Delete reply' : 'Delete comment', icon: <Trash2 />, danger: true, run: onRemove }] : []),
              ]}
            />
          </span>
        </div>
        <p className="mt-0.5 text-md leading-[1.45] whitespace-pre-wrap text-fg-2 [overflow-wrap:anywhere]">{c.body}</p>
        <div className="relative mt-2 flex flex-wrap items-center gap-1.5">
          <button onClick={() => setPicking((v) => !v)} aria-label="React" aria-expanded={picking} className="press flex size-6 items-center justify-center rounded-full text-fg-4 transition-colors hover-fine:bg-[var(--neutral-3)] hover-fine:text-fg-2">
            <SmilePlus className="size-4" strokeWidth={1.75} />
          </button>
          {c.reactions.map((r) => (
            <button
              key={r.emoji}
              onClick={() => onReact(r.emoji)}
              aria-pressed={r.mine}
              className={`press tabular flex h-6 items-center gap-1 rounded-full px-2 text-xs transition-colors ${r.mine ? 'bg-accent-soft text-accent-text shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--accent)_35%,transparent)]' : 'bg-[var(--neutral-3)] text-fg-2 hover-fine:bg-[var(--neutral-4)]'}`}
            >
              <span className="text-[13px] leading-none">{r.emoji}</span>
              {r.n}
            </button>
          ))}
          <span aria-hidden className="mx-0.5 h-3 w-px bg-[var(--neutral-5)]" />
          <button onClick={onReply} className="text-xs font-medium text-fg-3 transition-colors hover-fine:text-fg-1">
            Reply
          </button>
          <AnimatePresence>
            {picking && (
              <motion.div
                initial={{ opacity: 0, y: 4, scale: 0.96 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: 2, scale: 0.98 }}
                transition={{ duration: 0.16, ease: EASE }}
                className="absolute bottom-full left-0 z-20 mb-1.5 flex origin-bottom-left gap-0.5 rounded-full bg-raised p-1 shadow-[0_0_0_1px_var(--neutral-5),0_8px_24px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.3)]"
                onMouseLeave={() => setPicking(false)}
              >
                {REACTIONS.map((e) => (
                  <button key={e} onClick={() => (onReact(e), setPicking(false))} aria-label={`React ${e}`} className="press flex size-8 items-center justify-center rounded-full text-[17px] transition-transform hover-fine:scale-110 hover-fine:bg-[var(--neutral-3)]">
                    {e}
                  </button>
                ))}
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      </div>
    </div>
  )
}

/* ── sharing: the team link, and public links that run out ── */

const EXPIRY = [
  { id: '1', label: 'For a day' },
  { id: '7', label: 'For a week' },
  { id: '30', label: 'For a month' },
  { id: '0', label: 'Until turned off' },
]

function ShareDialog({ open, project, sid, time, onClose }: { open: boolean; project: Project; sid: string; time: () => number; onClose: () => void }) {
  const r = useResource<{ links: { id: string; token: string; expires_at: string; created_at: string; created_by: string }[] }>(open ? `/api/projects/${project.id}/replays/${sid}/shares` : null)
  const [days, setDays] = useState('7')
  const [fromHere, setFromHere] = useState(true)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const editor = project.role !== 'viewer'
  const t = Math.floor(time() / 1000)
  const at = fromHere && t > 0 ? `?t=${t}` : ''
  const links = r.data?.links ?? []
  return (
    <Dialog open={open} title="Share this recording" help="Text, inputs and images stay hidden wherever it is watched." onClose={onClose} width={520} footer={<Button onClick={onClose}>Done</Button>}>
      <div className="flex flex-col gap-5">
        <label className="flex items-center gap-2.5 text-md text-fg-2">
          <Switch size="sm" checked={fromHere} onChange={(e) => setFromHere(e.target.checked)} />
          Start at {clock(time())}
        </label>
        <div>
          <p className="text-md font-medium text-fg-1">Your team</p>
          <p className="mt-0.5 text-sm text-fg-3">Anyone on this project, signed in.</p>
          <div className="mt-2 flex items-center gap-2 rounded-[10px] bg-[var(--neutral-2)] py-1.5 pr-1.5 pl-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-fg-2">{`${location.origin}/p/${project.id}/replays/${sid}${at}`}</span>
            <CopyButton text={`${location.origin}/p/${project.id}/replays/${sid}${at}`} label="Copy" />
          </div>
        </div>
        <div>
          <p className="text-md font-medium text-fg-1">Anyone with the link</p>
          <p className="mt-0.5 text-sm text-fg-3">No sign-in. It does not show who the visitor was.</p>
          {editor && (
            <div className="mt-2 flex items-center gap-2">
              <PillSelect label="Lasts" value={days} onChange={setDays} options={EXPIRY} />
              <Button
                size="sm"
                variant="primary"
                leading={<Link2 />}
                disabled={busy}
                onClick={async () => {
                  setBusy(true)
                  setErr(null)
                  try {
                    await api(`/api/projects/${project.id}/replays/${sid}/shares`, { days: Number(days) })
                    r.reload()
                  } catch (e) {
                    setErr(e as ApiError)
                  } finally {
                    setBusy(false)
                  }
                }}
              >
                Make a link
              </Button>
            </div>
          )}
          {err && <FormError error={err} />}
          {links.length > 0 && (
            <ul className="mt-3 overflow-hidden rounded-[10px] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
              {links.map((l) => (
                <li key={l.id} className="flex items-center gap-2 border-b border-[var(--neutral-5)] py-2 pr-1.5 pl-3 last:border-b-0">
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-mono text-[12px] text-fg-1">{`${location.origin}/r/${l.token}`}</span>
                    <span className="block text-xs text-fg-4">
                      {l.expires_at ? `Runs out ${new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }).format(new Date(l.expires_at))}` : 'Until turned off'}
                      {l.created_by && ` · made by ${l.created_by}`}
                    </span>
                  </span>
                  <CopyButton text={`${location.origin}/r/${l.token}${at}`} label="Copy" />
                  {editor && (
                    <Button size="sm" variant="ghost" onClick={async () => (await del(`/api/projects/${project.id}/replays/${sid}/shares/${l.id}`), r.reload())}>
                      Turn off
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Dialog>
  )
}

/* ── collections ─────────────────────────────────────────── */

type Collection = { id: string; name: string; count: number }

function CollectDialog({ open, project, sid, onClose }: { open: boolean; project: Project; sid: string; onClose: () => void }) {
  const r = useResource<{ collections: Collection[]; holding: string[] }>(open ? `/api/projects/${project.id}/replay-collections?session=${sid}` : null)
  const [name, setName] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const holding = new Set(r.data?.holding ?? [])
  const base = `/api/projects/${project.id}/replay-collections`
  const make = async () => {
    if (!name.trim()) return
    setErr(null)
    try {
      const c = await api<{ id: string }>(base, { name })
      await put(`${base}/${c.id}/items/${sid}`, {})
      setName('')
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Dialog open={open} title="Add to a collection" help="Keep recordings that belong together in one place." onClose={onClose} footer={<Button onClick={onClose}>Done</Button>}>
      <div className="flex flex-col gap-3">
        {!!r.data?.collections.length && (
          <ul className="overflow-hidden rounded-[10px] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            {r.data.collections.map((c) => (
              <li key={c.id} className="border-b border-[var(--neutral-5)] px-3 py-2.5 last:border-b-0">
                <Checkbox
                  checked={holding.has(c.id)}
                  onChange={async (e) => {
                    if (e.target.checked) await put(`${base}/${c.id}/items/${sid}`, {})
                    else await del(`${base}/${c.id}/items/${sid}`)
                    r.reload()
                  }}
                  label={c.name}
                  hint={`${c.count} ${c.count === 1 ? 'recording' : 'recordings'}`}
                />
              </li>
            ))}
          </ul>
        )}
        <div className="flex items-center gap-2">
          <Input value={name} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && make()} placeholder="New collection, like Checkout bugs" aria-label="New collection" className="flex-1" />
          <Button size="sm" leading={<FolderPlus />} disabled={!name.trim()} onClick={make}>
            Add
          </Button>
        </div>
        {err && <FormError error={err} />}
      </div>
    </Dialog>
  )
}

function CtlButton({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button onClick={onClick} aria-label={label} title={label} className="press flex size-9 items-center justify-center rounded-full text-white transition-colors hover-fine:bg-white/12">
      {children}
    </button>
  )
}

// a round arrow with a small 10 inside, like a video player's skip
function Jump({ dir }: { dir: -1 | 1 }) {
  const Icon = dir < 0 ? RotateCcw : RotateCw
  return (
    <span className="relative flex size-[22px] items-center justify-center">
      <Icon className="absolute inset-0 size-[22px]" strokeWidth={1.75} />
      <span className="tabular relative text-[8px] leading-none font-semibold">10</span>
    </span>
  )
}

function Timeline({ total, time, activity, markers, onSeek }: { total: number; time: number; activity: number[]; markers: Marker[]; onSeek: (ms: number) => void }) {
  const bar = useRef<HTMLDivElement>(null)
  const [hover, setHover] = useState<number | null>(null)
  const at = (clientX: number) => {
    const b = bar.current!.getBoundingClientRect()
    return Math.max(0, Math.min(1, (clientX - b.left) / b.width)) * total
  }
  const T = Math.max(1, total)
  const pct = (ms: number) => `${(100 * ms) / T}%`
  const near = hover === null ? null : markers.reduce<Marker | null>((best, m) => (m.kind !== 'page' && Math.abs(m.at - hover) < total * 0.012 && (!best || Math.abs(m.at - hover) < Math.abs(best.at - hover)) ? m : best), null)
  // one segment per page, like chapters
  const cuts = [0, ...markers.filter((m) => m.kind === 'page' && m.at > T * 0.01 && m.at < T * 0.99).map((m) => m.at), T]
  const pages = markers.filter((m) => m.kind === 'page')
  const pageAt = (ms: number) => pages.reduce((p, m) => (m.at <= ms + 1 ? m.label : p), pages[0]?.label ?? '')
  const segs = cuts.slice(1).map((end, i) => ({ start: cuts[i], end })).filter((s) => s.end - s.start > 0)
  return (
    <div
      ref={bar}
      className="group relative h-9 cursor-pointer touch-none"
      role="slider"
      aria-label="Position in the recording"
      aria-valuemin={0}
      aria-valuemax={Math.round(total / 1000)}
      aria-valuenow={Math.round(time / 1000)}
      aria-valuetext={clock(time)}
      tabIndex={0}
      onKeyDown={(e) => {
        if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') e.stopPropagation()
        if (e.key === 'ArrowRight') onSeek(time + 5_000)
        if (e.key === 'ArrowLeft') onSeek(time - 5_000)
      }}
      onPointerDown={(e) => {
        ;(e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId)
        onSeek(at(e.clientX))
      }}
      onPointerMove={(e) => {
        setHover(at(e.clientX))
        if (e.buttons === 1) onSeek(at(e.clientX))
      }}
      onPointerLeave={() => setHover(null)}
    >
      {/* activity, faint behind the track */}
      <div className="absolute inset-x-0 top-0 flex h-4 items-end gap-px opacity-60 transition-opacity duration-200 group-hover:opacity-100" aria-hidden>
        {activity.map((a, i) => (
          <span key={i} className="flex-1 rounded-t-[1px]" style={{ height: a ? `${Math.max(12, a * 100)}%` : 0, backgroundColor: (i + 0.5) / activity.length <= time / T ? 'oklch(1 0 0 / 0.55)' : 'oklch(1 0 0 / 0.2)' }} />
        ))}
      </div>
      {/* the track, in page segments */}
      <div className="absolute inset-x-0 top-[22px] flex h-1 gap-[3px] transition-[height,top] duration-150 group-hover:top-[21px] group-hover:h-1.5" aria-hidden>
        {segs.map((s, i) => {
          const f = Math.max(0, Math.min(1, (time - s.start) / (s.end - s.start)))
          const hov = hover !== null && hover >= s.start && hover < s.end
          return (
            <span key={i} className={`relative h-full overflow-hidden rounded-full transition-colors ${hov ? 'bg-white/45' : 'bg-white/28'}`} style={{ flexGrow: s.end - s.start, flexBasis: 0 }}>
              <span className="absolute inset-y-0 left-0 rounded-full bg-white" style={{ width: `${f * 100}%` }} />
            </span>
          )
        })}
      </div>
      {/* marks: events, errors and frustration, as dots above the track */}
      {markers
        .filter((m) => m.kind !== 'page')
        .map((m, i) => (
          <span key={i} aria-hidden className="absolute top-[13px] size-[7px] -translate-x-1/2 rounded-full ring-[1.5px] ring-[oklch(0.2_0.008_260)]" style={{ left: pct(m.at), backgroundColor: MARK_TONE[m.kind] }} />
        ))}
      {/* the playhead */}
      <span aria-hidden className="absolute top-[18px] size-3 -translate-x-1/2 scale-0 rounded-full bg-white shadow-[0_1px_4px_oklch(0_0_0/0.5)] transition-transform duration-150 group-hover:scale-100" style={{ left: pct(time) }} />
      {hover !== null && (
        <span className="pointer-events-none absolute bottom-full z-10 mb-1 flex -translate-x-1/2 flex-col items-center rounded-[8px] bg-[oklch(0.16_0.008_260/0.92)] px-2.5 py-1.5 text-xs whitespace-nowrap text-white shadow-lg ring-1 ring-white/10 backdrop-blur-md" style={{ left: pct(hover) }}>
          <span className="tabular font-medium">{clock(hover)}</span>
          {near ? <span className="text-white/70">{near.label}</span> : pageAt(hover) && <span className="max-w-[220px] truncate font-mono text-[11px] text-white/60">{pageAt(hover)}</span>}
        </span>
      )}
    </div>
  )
}

function TimeButton({ ms, onSeek, active, children }: { ms: number; onSeek: (ms: number) => void; active?: boolean; children: ReactNode }) {
  return (
    <button onClick={() => onSeek(ms)} className={`flex w-full items-start gap-3 px-3.5 py-2 text-left text-sm transition-colors hover-fine:bg-hover ${active ? 'bg-accent-soft' : ''}`}>
      <span className="tabular w-10 shrink-0 pt-px font-mono text-[11px] text-fg-4">{clock(ms)}</span>
      <span className="min-w-0 flex-1">{children}</span>
    </button>
  )
}

function EventsTab({ detail, start, time, onSeek }: { detail: Detail; start: number; time: number; onSeek: (ms: number) => void }) {
  // what a person did: page views and your own events; the SDK's bookkeeping ($identify, consent, health) stays out
  const list = detail.events.filter((e) => e.event === '$pageview' || e.event === '$pageleave' || (!e.event.startsWith('$') && e.event !== 'replay_health'))
  if (!list.length) return <EmptyState size="inline" art="activity" title="No events in this visit" body="Page views and your own events show here." />
  const cur = list.reduce((k, e, i) => (Date.parse(e.timestamp) - start <= time ? i : k), -1)
  return (
    <ul className="py-1">
      {list.map((e, i) => (
        <li key={i}>
          <TimeButton ms={Date.parse(e.timestamp) - start} onSeek={onSeek} active={i === cur}>
            <span className="block truncate text-fg-1">{{ $pageview: 'Viewed a page', $pageleave: 'Left the page', rage_click: 'Rage click', dead_click: 'Dead click', slow_click: 'Slow click' }[e.event] ?? e.event}</span>
            {e.pathname && <span className="block truncate font-mono text-[11px] text-fg-3">{e.pathname}</span>}
          </TimeButton>
        </li>
      ))}
    </ul>
  )
}

function ConsoleTab({ events, start, time, onSeek }: { events: Ev[]; start: number; time: number; onSeek: (ms: number) => void }) {
  const [level, setLevel] = useState('all')
  const logs = events.filter((e) => e.type === 6 && e.data?.plugin === 'console' && (level === 'all' || e.data.payload?.level === level))
  return (
    <div>
      <div className="flex gap-1 px-2 pt-2">
        {['all', 'error', 'warn'].map((l) => (
          <button key={l} onClick={() => setLevel(l)} aria-pressed={level === l} className={`h-7 rounded-full px-2.5 text-xs capitalize ${level === l ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}>
            {l === 'warn' ? 'Warnings' : l === 'error' ? 'Errors' : 'All'}
          </button>
        ))}
      </div>
      {!logs.length ? (
        <EmptyState size="inline" art="streak" title="Nothing in the console" body="Warnings and errors from the page show here." />
      ) : (
        <ul className="py-1">
          {logs.map((e, i) => (
            <li key={i}>
              <TimeButton ms={e.timestamp - start} onSeek={onSeek} active={Math.abs(e.timestamp - start - time) < 1000}>
                <span className={`block font-mono text-[12px] break-words ${e.data.payload.level === 'error' ? 'text-danger-text' : 'text-[var(--warning-text,var(--fg-2))]'}`}>{(e.data.payload.args ?? []).join(' ').slice(0, 400)}</span>
              </TimeButton>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function NetworkTab({ events, start, onSeek }: { events: Ev[]; start: number; onSeek: (ms: number) => void }) {
  const reqs = events.filter((e) => e.type === 6 && e.data?.plugin === 'network').map((e) => e.data.payload as { url: string; type: string; start: number; duration: number; size?: number; status?: number })
  if (!reqs.length) return <EmptyState size="inline" art="radar" title="No requests recorded" body="Timings for files and calls the page made show here." />
  const top = Math.max(1, ...reqs.map((r) => r.duration))
  return (
    <ul className="py-1">
      {reqs.map((r, i) => (
        <li key={i}>
          <TimeButton ms={r.start - start} onSeek={onSeek}>
            <span className="flex items-center gap-2">
              <span className={`tabular w-8 shrink-0 text-[11px] ${r.status && r.status >= 400 ? 'text-danger-text' : 'text-fg-4'}`}>{r.status ?? r.type}</span>
              <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-fg-2" title={r.url}>
                {pathOf(r.url)}
              </span>
              <span className="tabular shrink-0 text-[11px] text-fg-3">{Math.round(r.duration)} ms</span>
            </span>
            <span className="mt-1 block h-1 overflow-hidden rounded-full bg-[var(--neutral-3)]">
              <span className="block h-full rounded-full bg-[color-mix(in_oklab,var(--accent)_60%,transparent)]" style={{ width: `${Math.max(2, (100 * r.duration) / top)}%` }} />
            </span>
          </TimeButton>
        </li>
      ))}
    </ul>
  )
}

const HEALTH: Record<string, string> = {
  started: 'Recording started normally.',
  duration_below_min: 'A visit ended before the shortest length kept.',
  stopped_mutation_limit: 'Recording stopped: the page changed too much, too fast.',
  budget_exceeded: 'Recording stopped at its size limit.',
  max_duration: 'Recording stopped at one hour.',
  idle_expired: 'Recording ended after 15 quiet minutes.',
  buffer_full: 'Recording stopped: the browser could not send fast enough.',
  chunk_send_failed: 'Some parts could not be sent, maybe a blocker or a lost connection.',
  worker_failed: 'Compression ran in the page because the site blocks background workers.',
  mutation_warning: 'The page changed a lot at once; recording kept up.',
  script_load_failed: 'The recorder could not load on some pages.',
}

function About({ project, x, health }: { project: Project; x: Recording; health: string[] }) {
  const rows: [string, ReactNode][] = [
    ['Person', x.user_id ? <button onClick={() => navigate(`/p/${project.id}/people/person/${encodeURIComponent(x.user_id)}`)} className="text-accent-text hover-fine:underline">{x.user_id}</button> : 'Anonymous visitor'],
    ['Country', x.country ? `${flag(x.country)} ${countryName(x.country)}` : 'Unknown'],
    ['Browser', [x.browser, x.os].filter(Boolean).join(' on ') || 'Unknown'],
    ['Device', x.device || 'Unknown'],
    ['Started', new Date(x.start).toLocaleString('en-GB', { dateStyle: 'medium', timeStyle: 'short' })],
    ['Length', `${long(x.duration_ms)}, ${long(x.active_ms)} active`],
    ['Landed on', <span className="font-mono text-[12px] break-all">{x.first_url ? pathOf(x.first_url) : 'Unknown'}</span>],
    ['Pages', x.pages.toLocaleString()],
    ['Clicks', x.clicks.toLocaleString()],
  ]
  const notes = health.filter((h) => h !== 'started' && HEALTH[h])
  return (
    <div className="p-3.5">
      <dl className="flex flex-col">
        {rows.map(([k, v]) => (
          <div key={k} className="flex items-baseline justify-between gap-4 border-b border-[var(--neutral-4)] py-2 text-sm last:border-0">
            <dt className="shrink-0 text-fg-3">{k}</dt>
            <dd className="min-w-0 text-right text-fg-1">{v}</dd>
          </div>
        ))}
      </dl>
      {notes.length > 0 && (
        <div className="mt-3 rounded-[10px] bg-[var(--neutral-2)] p-3">
          <p className="text-sm font-medium text-fg-1">Why parts may be missing</p>
          <ul className="mt-1 flex flex-col gap-1">
            {notes.map((h) => (
              <li key={h} className="text-sm text-fg-3">
                {HEALTH[h]}
              </li>
            ))}
          </ul>
        </div>
      )}
      <p className="mt-3 flex items-center gap-1.5 text-xs text-fg-4">
        <Link2 className="size-3" /> Add ?t=seconds to a link to open it at that moment.
      </p>
    </div>
  )
}
