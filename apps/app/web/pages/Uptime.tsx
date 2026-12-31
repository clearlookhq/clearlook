import { AnimatePresence, motion } from 'motion/react'
import { SendToAgent } from '../components/SendToAgent'
import { Loading } from '../components/Loading'
import { useEffect, useMemo, useState } from 'react'
import { Activity, Clock, Gauge, Pause, Play, RefreshCw, ShieldCheck, Trash2 } from 'lucide-react'
import { Button, Spinner } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, CopyButton } from '@platform/ui/components/product'
import { api, del, patch, useResource, type ApiError, type Project } from '../lib/api'
import { checkEvery, useLimits } from '../lib/limits'
import { navigate, setParams, useLocation } from '../lib/router'
import { IconToggle } from '@platform/ui/components/patterns'
import { StatusPageEditor, StatusPagesList } from './StatusPages'
import { EmptyState } from '../components/EmptyState'
import { Chip, Chips, Crumbs, Fact, List, Mark, READING, Section, Title } from '../components/Profile'
import { TimeChart } from '../components/TimeChart'
import { ago as since, span } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * UPTIME (PRD 26.6)
 *   home     one field, "What should we watch?", then one row per
 *            monitor: status dot, how long it has been that way, the
 *            last answer time, 90 day blocks and the 90 day uptime
 *   detail   a sentence first ("Up. Checked 20 seconds ago"), the
 *            uptime band (24 h, 7 d, 30 d, 90 d), response times,
 *            certificate and domain dates, outages in plain words
 *   motion   rows rise in on a 40 ms stagger, 0.4 s iOS curve; the
 *            first-check answer fades in under the field
 * Words, never codes: "Your site did not answer within 10 seconds".
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL = 'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

type Day = { day: string; status: 'none' | 'up' | 'partial' | 'down'; uptime: number; down_s: number; checks: number }
type Row = {
  id: string
  name: string
  type: string
  target: string
  interval_s: number
  tags: string[]
  paused: boolean
  status: Status
  since: string
  last_check_at: string | null
  last_ms: number | null
  last_error: string | null
  cert_expires_at: string | null
  domain_expires_at: string | null
  uptime_90d: number | null
  days: Day[]
}
type Status = 'pending' | 'up' | 'degraded' | 'suspect' | 'down' | 'paused' | 'maintenance'

const TONE: Record<Status, { dot: string; word: string }> = {
  up: { dot: 'var(--positive)', word: 'Up' },
  degraded: { dot: 'var(--warning)', word: 'Slow' },
  suspect: { dot: 'var(--warning)', word: 'Checking' },
  down: { dot: 'var(--danger)', word: 'Down' },
  pending: { dot: 'var(--neutral-8)', word: 'Waiting for the first check' },
  paused: { dot: 'var(--neutral-8)', word: 'Paused' },
  maintenance: { dot: 'var(--neutral-8)', word: 'In maintenance' },
}

const KIND: Record<string, string> = { http: 'Website', api: 'API', tcp: 'Port', ping: 'Ping', ssl: 'Certificate', domain: 'Domain', heartbeat: 'Scheduled job' }

/* ── time in words ── */

const ago = (iso: string | null) => since(iso, 'not yet')
const ms = (n: number | null) => (n == null ? '' : n < 1000 ? `${n} ms` : `${(n / 1000).toFixed(1)} s`)
const pct = (v: number | null) => (v == null ? '' : v >= 99.995 ? '100%' : `${v.toFixed(v >= 99 ? 2 : 1)}%`)
const date = (iso: string | null, tz: string) => (iso ? new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: tz }).format(new Date(iso)) : '')

/** checked, but nothing to watch yet: a domain whose registry doesn't publish its renewal date */
const needsInput = (r: Pick<Row, 'status' | 'last_check_at'>) => r.status === 'pending' && !!r.last_check_at

function stateLine(r: Pick<Row, 'status' | 'since' | 'last_check_at' | 'type'>) {
  const t = TONE[r.status] ?? TONE.pending
  if (needsInput(r)) return r.type === 'domain' ? 'Needs its renewal date' : 'Checked, nothing to watch yet'
  if (r.status === 'pending' || r.status === 'paused') return t.word
  return `${t.word} for ${span(Date.now() - Date.parse(r.since))}`
}

export function UptimePage({ project }: { project: Project }) {
  const { path, search } = useLocation()
  const parts = path.split('/')
  if (parts[4] === 'pages' && parts[5]) return <StatusPageEditor project={project} id={decodeURIComponent(parts[5])} />
  if (parts[4]) return <MonitorView project={project} id={decodeURIComponent(parts[4])} />
  return <UptimeHome project={project} tab={new URLSearchParams(search).get('tab') === 'pages' ? 'pages' : 'checks'} />
}

/* ── home ─────────────────────────────────────────────── */

function UptimeHome({ project, tab }: { project: Project; tab: 'checks' | 'pages' }) {
  const every = checkEvery(useLimits())
  const list = useResource<{ monitors: Row[] }>(`/api/projects/${project.id}/monitors`)
  // refresh every 20 seconds so dots and times stay true
  useEffect(() => {
    const t = setInterval(list.reload, 20_000)
    return () => clearInterval(t)
  }, [list.reload])
  const rows = list.data?.monitors ?? []
  const down = rows.filter((r) => r.status === 'down').length
  const needs = rows.filter(needsInput).length
  const waiting = rows.filter((r) => r.status === 'pending').length - needs
  const watched = rows.length - waiting - needs
  const canEdit = project.role !== 'viewer'

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Uptime</h1>
          {tab === 'checks' && rows.length > 0 && (
            <p className="mt-0.5 text-md text-fg-3">
              {down
                ? `${down} of ${rows.length} ${rows.length === 1 ? 'check is' : 'checks are'} down.`
                : watched
                  ? watched === rows.length
                    ? watched === 1
                      ? 'The check is fine.'
                      : watched === 2
                        ? 'Both checks are fine.'
                        : `All ${watched} checks are fine.`
                    : `${watched} of ${rows.length} checks are fine.`
                  : ''}
              {needs > 0 && ` ${needs} ${needs === 1 ? 'needs' : 'need'} a renewal date.`}
              {waiting > 0 && ` ${waiting} waiting for a first check.`}
            </p>
          )}
        </div>
        <IconToggle
          value={tab}
          onChange={(v) => setParams({ tab: v === 'checks' ? null : v })}
          items={[
            { id: 'checks', label: 'Checks', count: list.data ? rows.length : undefined },
            { id: 'pages', label: 'Status pages' },
          ]}
        />
      </header>

      {tab === 'pages' && <StatusPagesList project={project} />}
      {tab === 'checks' && canEdit && (
        <div className={`${COLUMN} pt-6`}>
          <Watch project={project} onAdded={list.reload} />
        </div>
      )}

      {tab === 'checks' && (
        <div className={`${COLUMN} pt-6`}>
          {list.error && !list.data && (
            <EmptyState art="error500" title="Uptime could not load" body={list.error.message}>
              <Button onClick={list.reload}>Try again</Button>
            </EmptyState>
          )}
          {list.loading && !list.data && !list.error && <Loading label="Loading monitors" />}
          {list.data && !rows.length && (
            <EmptyState art="radar" title="Nothing watched yet" body={`Type your website above. We check it ${every} and tell you when it goes down.`} footer={project.role !== 'viewer' && <SendToAgent projectId={project.id} feature="uptime" />} />
          )}
          {rows.length > 0 && (
            <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
              {rows.map((r, i) => (
                <motion.li key={r.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: Math.min(i, 12) * 0.04 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
                  <button
                    onClick={() => navigate(`/p/${project.id}/uptime/${r.id}`)}
                    className="grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-2 px-4 py-3.5 text-left transition-colors duration-150 hover-fine:bg-hover md:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_88px]"
                  >
                    <span className="flex min-w-0 items-center gap-3">
                      <Dot status={r.status} />
                      <span className="min-w-0">
                        <span className="block truncate text-md text-fg-1">{r.name}</span>
                        <span className="block truncate text-sm text-fg-3">
                          {stateLine(r)}
                          {r.last_ms != null && r.status !== 'paused' && r.type !== 'heartbeat' && r.type !== 'ssl' && r.type !== 'domain' && ` · ${ms(r.last_ms)}`}
                          {r.type !== 'http' && ` · ${KIND[r.type] ?? r.type}`}
                        </span>
                      </span>
                    </span>
                    <Blocks days={r.days} className="col-span-2 md:col-span-1" />
                    <span className="hidden text-right md:block">
                      <span className="tabular block text-md text-fg-1">{pct(r.uptime_90d) || '·'}</span>
                      <span className="block text-xs text-fg-4">90 days</span>
                    </span>
                  </button>
                </motion.li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}

/** the one field (26.6): it guesses the kind of check from what is typed */
function Watch({ project, onAdded }: { project: Project; onAdded: () => void }) {
  const every = checkEvery(useLimits())
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [answer, setAnswer] = useState<{ ok: boolean; text: string; hint?: string; id: string; server?: boolean } | null>(null)
  const go = async () => {
    if (!value.trim()) return
    setBusy(true)
    setErr(null)
    setAnswer(null)
    try {
      const r = await api<{ id: string; first?: { ok: boolean; summary: string }; hint?: string }>(`/api/projects/${project.id}/monitors`, { input: value })
      const v = value.trim()
      const server = /^ping\s/i.test(v) || /^\d{1,3}(\.\d{1,3}){3}$/.test(v) || /^\[?[0-9a-f]*:[0-9a-f:]+\]?$/i.test(v)
      setAnswer({ ok: !!r.first?.ok, text: r.first ? (r.first.ok ? r.first.summary.replace(/^Up\./, server ? 'It is up.' : 'Your website is up.') : r.first.summary) : 'Saved.', hint: r.hint, id: r.id, server })
      setValue('')
      onAdded()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          go()
        }}
        className="flex flex-wrap items-center gap-2"
      >
        <Input
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder="What should we watch? Try yourshop.com or a server's IP"
          aria-label="What should we watch?"
          className="min-w-0 flex-1 sm:max-w-[440px]"
          autoComplete="off"
          spellCheck={false}
        />
        <Button variant="primary" type="submit" disabled={busy || !value.trim()}>
          {busy ? <Spinner size={14} /> : null}
          {busy ? 'Checking…' : 'Watch it'}
        </Button>
      </form>
      <AnimatePresence initial={false}>
        {answer && (
          <motion.p
            key={answer.id}
            initial={{ opacity: 0, y: -4, filter: 'blur(3px)' }}
            animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
            exit={{ opacity: 0 }}
            transition={{ duration: 0.3, ease: EASE }}
            className="mt-3 flex flex-wrap items-center gap-x-2 text-md"
          >
            <Dot status={answer.ok ? 'up' : 'down'} />
            <span className="text-fg-1">{answer.text}</span>
            <span className="text-fg-3">{answer.server ? `We ping it ${every}.` : `We check ${every}, and its certificate and domain once a day.`}</span>
            {answer.hint && <span className="basis-full pl-5 text-warning-text">{answer.hint}</span>}
          </motion.p>
        )}
      </AnimatePresence>
      {err && (
        <p className="mt-2 text-md text-danger-text" role="alert">
          {err.message}
        </p>
      )}
    </div>
  )
}

function Dot({ status }: { status: Status }) {
  const c = (TONE[status] ?? TONE.pending).dot
  return (
    <span aria-label={(TONE[status] ?? TONE.pending).word} role="img" className="relative flex size-2.5 shrink-0">
      {(status === 'down' || status === 'up') && <span className="absolute inset-0 animate-[ping_2.4s_cubic-bezier(0,0,0.2,1)_infinite] rounded-full opacity-40 motion-reduce:hidden" style={{ background: c }} />}
      <span className="relative size-2.5 rounded-full" style={{ background: c }} />
    </span>
  )
}

/** 90 day blocks: one per day, newest on the right; hover says the day and its uptime */
function Blocks({ days, className = '', tall = false }: { days: Day[]; className?: string; tall?: boolean }) {
  const [on, setOn] = useState<number | null>(null)
  const color = (d: Day) => ({ none: 'var(--neutral-4)', up: 'var(--positive)', partial: 'var(--warning)', down: 'var(--danger)' })[d.status]
  const d = on == null ? null : days[on]
  return (
    <span className={`relative block ${className}`} onPointerLeave={() => setOn(null)}>
      <span className={`flex items-stretch gap-[2px] ${tall ? 'h-9' : 'h-6'}`} role="img" aria-label={`${days.filter((x) => x.status === 'down' || x.status === 'partial').length} days with downtime in 90 days`}>
        {days.map((x, i) => (
          <span key={x.day} onPointerEnter={() => setOn(i)} className="min-w-0 flex-1 rounded-[2px] transition-opacity duration-150" style={{ background: color(x), opacity: on != null && on !== i ? 0.45 : x.status === 'up' ? 0.85 : 1 }} />
        ))}
      </span>
      {d && (
        <span
          className="pointer-events-none absolute bottom-full z-10 mb-2 -translate-x-1/2 rounded-[8px] bg-panel px-2.5 py-1.5 text-sm whitespace-nowrap shadow-[0_0_0_1px_var(--neutral-6),0_8px_24px_-6px_oklch(from_var(--shadow-ink)_l_c_h/0.18)]"
          style={{ left: `${((on! + 0.5) / days.length) * 100}%` }}
        >
          <span className="text-fg-3">{new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' }).format(new Date(d.day))}</span>{' '}
          <span className="text-fg-1">{d.status === 'none' ? 'No checks' : d.down_s ? `Down ${span(d.down_s * 1000)}` : 'No downtime'}</span>
        </span>
      )}
    </span>
  )
}

/* ── one monitor ──────────────────────────────────────── */

type Detail = {
  monitor: { id: string; name: string; type: string; target: string; interval_s: number; timeout_ms: number; paused: boolean; created_at: string; config: Record<string, unknown> }
  state: { status: Status; since?: string; last_check_at?: string | null; last_ms?: number | null; last_error?: string | null; cert_expires_at?: string | null; domain_expires_at?: string | null; next_due_at?: string | null }
  uptime: Record<'24h' | '7d' | '30d' | '90d', number | null>
  outages: { id: string; started_at: string; ended_at: string | null; cause: string; summary: string; evidence: Record<string, unknown> }[]
  days: Day[]
}

function MonitorView({ project, id }: { project: Project; id: string }) {
  const r = useResource<Detail>(`/api/projects/${project.id}/monitors/${id}`)
  const [hours, setHours] = useState(24)
  const pts = useResource<{ points: { t: string; ms: number; ok: boolean }[] }>(`/api/projects/${project.id}/monitors/${id}/response-times?hours=${hours}`)
  const [busy, setBusy] = useState<string | null>(null)
  const [pingUrl, setPingUrl] = useState<string | null>(null)
  useEffect(() => {
    const t = setInterval(() => (r.reload(), pts.reload()), 20_000)
    return () => clearInterval(t)
  }, [r.reload, pts.reload])
  const d = r.data
  const tz = project.timezone
  const canEdit = project.role !== 'viewer'
  const run = async (what: string, fn: () => Promise<unknown>) => {
    setBusy(what)
    try {
      await fn()
      r.reload()
      pts.reload()
    } finally {
      setBusy(null)
    }
  }
  const range = useMemo(() => ({ from: new Date(Date.now() - hours * 3600_000).toISOString(), to: new Date().toISOString(), timezone: tz }), [hours, tz, pts.data])
  const series = useMemo(() => [{ id: 'ms', label: 'Answer time', tone: 'accent' as const, points: (pts.data?.points ?? []).filter((p) => p.ok).map((p) => ({ t: p.t, value: Number(p.ms) })) }], [pts.data])

  if (r.error)
    return (
      <div className={`${COLUMN} pt-10`}>
        <EmptyState art={r.error.code === 'not_found' ? 'notfound' : 'error500'} title={r.error.code === 'not_found' ? 'No such check' : 'This check could not load'} body={r.error.message}>
          <Button onClick={() => navigate(`/p/${project.id}/uptime`)}>Back to Uptime</Button>
        </EmptyState>
      </div>
    )
  if (!d) return <Loading label="Loading this monitor" />

  const m = d.monitor
  const s = d.state
  const sentence =
    s.status === 'pending'
      ? s.last_check_at
        ? `Checked ${ago(s.last_check_at)}. ${m.type === 'domain' ? 'Add its renewal date below to watch it.' : (s.last_error ?? 'Not watched yet.')}`
        : 'Waiting for the first check.'
      : s.status === 'paused'
        ? 'Paused. No checks are running.'
        : `${stateLine({ status: s.status, since: s.since ?? m.created_at, last_check_at: s.last_check_at ?? null, type: m.type })}. Checked ${ago(s.last_check_at ?? null)} from 1 place.`
  const heartbeat = m.type === 'heartbeat'

  const every =
    m.interval_s >= 86400
      ? 'Once a day'
      : m.interval_s >= 3600
        ? `Every ${Math.round(m.interval_s / 3600)} hours`
        : m.interval_s >= 60
          ? m.interval_s === 60
            ? 'Every minute'
            : `Every ${Math.round(m.interval_s / 60)} minutes`
          : `Every ${m.interval_s} seconds`
  const tone = (TONE[s.status] ?? TONE.pending).dot

  return (
    <div className="pb-24">
      <Crumbs project={project} trail={[{ label: 'Uptime', to: `/p/${project.id}/uptime` }]} here={m.name} avatar={<Dot status={s.status} />} loading={r.loading}>
        {canEdit && (
          <span className="flex items-center gap-1.5">
            {!heartbeat && !m.paused && (
              <Button size="sm" leading={busy === 'check' ? <Spinner size={12} /> : <RefreshCw />} disabled={!!busy} onClick={() => run('check', () => api(`/api/projects/${project.id}/monitors/${id}/check-now`, {}))}>
                Check now
              </Button>
            )}
            <ActionMenu
              label="More for this check"
              actions={[
                m.paused
                  ? { id: 'resume', label: 'Resume', icon: <Play />, run: () => run('pause', () => api(`/api/projects/${project.id}/monitors/${id}/resume`, {})) }
                  : { id: 'pause', label: 'Pause', icon: <Pause />, run: () => run('pause', () => api(`/api/projects/${project.id}/monitors/${id}/pause`, {})) },
                ...(heartbeat ? [{ id: 'rotate', label: 'New ping address', icon: <RefreshCw />, run: async () => setPingUrl((await api<{ ping_url: string }>(`/api/projects/${project.id}/monitors/${id}/rotate-url`, {})).ping_url) }] : []),
                { id: 'delete', label: 'Delete', icon: <Trash2 />, danger: true, run: async () => (await del(`/api/projects/${project.id}/monitors/${id}`), navigate(`/p/${project.id}/uptime`)) },
              ]}
            />
          </span>
        )}
      </Crumbs>

      <div className={`${READING} pt-12`}>
        <Title mark={<Mark icon={<Activity />} tone={tone} />} title={m.name}>
          <span>{sentence}</span>
          {!heartbeat && (
            <>
              <span className="text-fg-4" aria-hidden>
                ·
              </span>
              <span className="font-mono text-base text-fg-4">{m.target}</span>
            </>
          )}
        </Title>
        <Chips>
          <Chip icon={<span className="size-2 rounded-full" style={{ background: tone }} />}>{(TONE[s.status] ?? TONE.pending).word}</Chip>
          <Chip icon={<Activity />}>{KIND[m.type] ?? m.type}</Chip>
          {!heartbeat && <Chip icon={<Clock />}>{every}</Chip>}
          {s.last_ms != null && !heartbeat && m.type !== 'ssl' && m.type !== 'domain' && <Chip icon={<Gauge />}>{ms(s.last_ms)}</Chip>}
          {s.cert_expires_at && <Chip icon={<ShieldCheck />}>Certificate to {date(s.cert_expires_at, tz)}</Chip>}
        </Chips>

        {s.last_error && (s.status === 'down' || s.status === 'degraded' || s.status === 'suspect') && <p className="mt-5 rounded-[10px] bg-danger-soft px-3.5 py-2.5 text-md text-danger-text">{s.last_error}</p>}

        <Section title="Uptime">
          <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
            <div className="grid grid-cols-2 gap-[3px] md:grid-cols-4">
              {(['24h', '7d', '30d', '90d'] as const).map((k) => (
                <div key={k} className={`rounded-[9px] ${PANEL} px-3.5 py-3`}>
                  <div className="text-sm text-fg-3">{{ '24h': 'Last 24 hours', '7d': 'Last 7 days', '30d': 'Last 30 days', '90d': 'Last 90 days' }[k]}</div>
                  <div className="tabular mt-1 text-2xl leading-8 tracking-[-0.01em] text-fg-1">{pct(d.uptime[k]) || '·'}</div>
                </div>
              ))}
            </div>
            <div className={`mt-[3px] rounded-[9px] ${PANEL} px-3.5 pt-3 pb-3.5`}>
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2 text-sm text-fg-3">
                <span>Every day, 90 days</span>
                <span className="flex items-center gap-3">
                  {(['up', 'partial', 'down'] as const).map((k) => (
                    <span key={k} className="flex items-center gap-1.5">
                      <span className="size-2.5 rounded-[3px]" style={{ background: { up: 'var(--positive)', partial: 'var(--warning)', down: 'var(--danger)' }[k] }} />
                      {{ up: 'No downtime', partial: 'Some', down: 'Mostly down' }[k]}
                    </span>
                  ))}
                </span>
              </div>
              <Blocks days={d.days} tall />
            </div>
          </div>
        </Section>

        {!heartbeat && m.type !== 'ssl' && m.type !== 'domain' && (
          <Section
            title="How fast it answers"
            action={
              <IconToggle
                value={String(hours)}
                onChange={(v) => setHours(Number(v))}
                items={[
                  { id: '1', label: '1 hour', icon: <Clock /> },
                  { id: '24', label: '24 hours', icon: <Clock /> },
                  { id: '168', label: '7 days', icon: <Clock /> },
                ]}
              />
            }
          >
            <div className={`rounded-[12px] ${PANEL} px-3.5 pt-3 pb-2`}>
              {series[0].points.length > 1 ? (
                <TimeChart series={series} range={range} interval={hours <= 24 ? 'minute' : 'hour'} tz={tz} format={(n) => ms(Math.round(n))} height={220} fit />
              ) : (
                <EmptyState size="inline" art="linechart" title="Not enough checks yet" body="The chart fills in as checks run." />
              )}
            </div>
          </Section>
        )}

        {m.type === 'domain' && !s.domain_expires_at && canEdit && (
          <Section title="Renewal date">
            <TypedDate
              onSave={async (iso) => {
                await patch(`/api/projects/${project.id}/monitors/${id}`, { config: { ...m.config, expires_on: iso } })
                await api(`/api/projects/${project.id}/monitors/${id}/check-now`, {})
                r.reload()
              }}
            />
          </Section>
        )}

        {(s.cert_expires_at || s.domain_expires_at) && (
          <Section title="Renewals">
            <dl className="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3">
              {s.cert_expires_at && <Fact label="Security certificate" value={`${date(s.cert_expires_at, tz)}, in ${span(Date.parse(s.cert_expires_at) - Date.now())}`} />}
              {s.domain_expires_at && <Fact label="Domain registration" value={`${date(s.domain_expires_at, tz)}, in ${span(Date.parse(s.domain_expires_at) - Date.now())}`} />}
            </dl>
          </Section>
        )}

        {heartbeat && (
          <Section title="Ping address">
            <Heartbeat
              url={pingUrl}
              config={m.config}
              onRotate={async () => setPingUrl((await api<{ ping_url: string }>(`/api/projects/${project.id}/monitors/${id}/rotate-url`, {})).ping_url)}
              canEdit={canEdit}
              nextDue={s.next_due_at ?? null}
              tz={tz}
            />
          </Section>
        )}

        <Section title="Outages" count={d.outages.length}>
          {d.outages.length ? (
            <List>
              {d.outages.map((o) => {
                const end = o.ended_at ? Date.parse(o.ended_at) : Date.now()
                return (
                  <li key={o.id} className="flex items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-b-0">
                    <span className="size-2 shrink-0 rounded-full" style={{ background: o.ended_at ? 'var(--neutral-8)' : 'var(--danger)' }} />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-md text-fg-1">{o.summary}</span>
                      <span className="block text-sm text-fg-3">
                        {new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', timeZone: tz }).format(new Date(o.started_at))}
                        {o.ended_at ? `, down for ${span(end - Date.parse(o.started_at))}` : ', still down'}
                      </span>
                    </span>
                    <span className="tabular shrink-0 text-sm text-fg-4">{o.ended_at ? 'Resolved' : 'Open'}</span>
                  </li>
                )
              })}
            </List>
          ) : (
            <EmptyState size="inline" art="streak" title="No outages" body="When it goes down, you will see when, for how long and why here." />
          )}
        </Section>
      </div>
    </div>
  )
}

function Heartbeat({ url, config, onRotate, canEdit, nextDue, tz }: { url: string | null; config: Record<string, unknown>; onRotate: () => void; canEdit: boolean; nextDue: string | null; tz: string }) {
  const period = Number(config.period_s ?? 3600)
  const shown = url ?? 'https://…/hb/<your address>'
  const snippets = [
    { id: 'curl', label: 'curl', code: `curl -fsS -m 10 --retry 3 ${shown}` },
    { id: 'cron', label: 'cron', code: `0 3 * * * /usr/local/bin/backup.sh && curl -fsS -m 10 ${shown}` },
    { id: 'fail', label: 'Report a failure', code: `curl -fsS -m 10 --data-binary @error.log ${shown}/fail` },
  ]
  return (
    <div className="flex flex-col gap-3">
      <p className="text-md text-fg-3">
        Your job calls this address when it finishes. We expect it every {period >= 3600 ? `${Math.round(period / 3600)} hour${period >= 7200 ? 's' : ''}` : `${Math.round(period / 60) || 1} minutes`}
        {nextDue ? `, next by ${new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', day: 'numeric', month: 'short', timeZone: tz }).format(new Date(nextDue))}` : ''}.
      </p>
      {!url && (
        <p className="text-md text-fg-3">
          The address is shown once, when it is made.{' '}
          {canEdit && (
            <button onClick={onRotate} className="text-accent-text underline-offset-2 hover-fine:underline">
              Make a new one
            </button>
          )}{' '}
          if you lost it; the old one stops working.
        </p>
      )}
      {snippets.map((s) => (
        <div key={s.id} className="rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          <div className="flex items-center justify-between px-3 pt-2 text-sm text-fg-3">
            {s.label}
            <CopyButton square size="sm" variant="ghost" text={s.code} label={`Copy ${s.label}`} />
          </div>
          <pre className="overflow-x-auto px-3 pt-1 pb-3 font-mono text-sm text-fg-1">{s.code}</pre>
        </div>
      ))}
    </div>
  )
}

/** the registry would not say: the person types the date, DD/MM/YYYY as in our calendar */
function TypedDate({ onSave }: { onSave: (iso: string) => Promise<void> }) {
  const [v, setV] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const m = /^(\d{1,2})\/(\d{1,2})\/(\d{4})$/.exec(v.trim())
  const iso = m ? `${m[3]}-${m[2].padStart(2, '0')}-${m[1].padStart(2, '0')}` : ''
  const valid = !!m && !Number.isNaN(Date.parse(iso)) && Date.parse(iso) > Date.now()
  return (
    <div>
      <p className="mb-3 text-md text-fg-3">We can't read this domain's expiry date automatically. Find it in your registrar's account and type it here; we will remind you 60, 30, 14 and 7 days before.</p>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={async (e) => {
          e.preventDefault()
          if (!valid) return setErr('Type a future date as DD/MM/YYYY.')
          setBusy(true)
          setErr('')
          try {
            await onSave(iso)
          } catch (x) {
            setErr((x as ApiError).message)
          } finally {
            setBusy(false)
          }
        }}
      >
        <Input value={v} onChange={(e) => setV(e.target.value)} placeholder="DD/MM/YYYY" inputMode="numeric" aria-label="Renewal date" className="tabular w-40" />
        <Button variant="primary" type="submit" disabled={busy || !v.trim()}>
          Save date
        </Button>
      </form>
      {err && (
        <p className="mt-2 text-md text-danger-text" role="alert">
          {err}
        </p>
      )}
    </div>
  )
}
