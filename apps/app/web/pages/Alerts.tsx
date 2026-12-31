import { AnimatePresence, motion } from 'motion/react'
import { Loading } from '../components/Loading'
import { useEffect, useState, type ReactNode } from 'react'
import { ArrowUpRight, BellRing, Check, Plus, Send, Trash2 } from 'lucide-react'
import { Button, Spinner } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { ActionMenu, PillSelect, TextTabs } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, patch, useResource, type ApiError, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { Callout, Dialog, Field, RadioCard } from '../components/Dialog'
import { CHANNEL_LOGOS } from '../components/ChannelLogos'
import { PhonePair } from '../components/PhonePair'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'
import { ago } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * ALERTS (PRD 28.6)
 *   inbox     open alerts first: a severity dot, what happened in one
 *             sentence, how long ago, how many times; Acknowledge and
 *             Resolve on the row. Opening one shows "Why did I get
 *             this?": every step and every delivery with the reply
 *   channels  "Where we tell you": Slack, Discord, Teams, Google Chat,
 *             Telegram, ntfy, email and webhooks; each with its state,
 *             last delivery and a Send test that shows the reply
 *   tabs      Alerts, Rules (Tell me when) and Places (Where we tell
 *             you), one at a time, kept in ?tab like Uptime's; back
 *             from Add to Slack lands on Places
 *   motion    rows rise in on a 40 ms stagger; an opened row unfolds
 *             with its height on the iOS curve
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

type Alert = { id: string; source: string; source_ref: string | null; severity: 'critical' | 'warning' | 'info'; status: 'triggered' | 'acknowledged' | 'resolved'; title: string; summary: string; count: number; first_at: string; last_at: string; ack_at: string | null; resolved_at: string | null; links: { source?: string } }
type Channel = { id: string; kind: string; kind_label: string; name: string; config: Record<string, unknown>; min_severity: 'critical' | 'warning' | 'info'; status: 'ok' | 'failing' | 'disabled'; failing_since: string | null; last_error: string | null; last_sent_at: string | null }

const SEV = {
  critical: { label: 'Wake someone up', color: 'var(--danger)' },
  warning: { label: 'Tell us soon', color: 'var(--warning)' },
  info: { label: 'Just keep a record', color: 'var(--accent)' },
}


type Tab = 'inbox' | 'rules' | 'places'

export function AlertsPage({ project }: { project: Project }) {
  const { search } = useLocation()
  const q = new URLSearchParams(search)
  const tab: Tab = q.get('slack') ? 'places' : q.get('tab') === 'rules' ? 'rules' : q.get('tab') === 'places' ? 'places' : 'inbox'
  const [view, setView] = useState<'open' | 'all'>('open')
  const list = useResource<{ alerts: Alert[] }>(`/api/projects/${project.id}/alerts${view === 'all' ? '?status=all' : ''}`)
  useEffect(() => {
    const t = setInterval(list.reload, 15_000)
    return () => clearInterval(t)
  }, [list.reload])
  const rows = list.data?.alerts ?? []
  const open = rows.filter((a) => a.status !== 'resolved').length
  const can = project.role === 'admin' || project.role === 'editor'
  const sub = {
    inbox: list.data ? (open ? `${open} open.` : 'Nothing needs you right now.') : ' ',
    rules: can ? 'What is worth a message. Switch off anything you do not need.' : 'What is worth a message here. Editors can change these.',
    places: 'Every alert goes to each place at or above its level.',
  }[tab]
  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Alerts</h1>
          <p className="mt-0.5 text-md text-fg-3">{sub}</p>
        </div>
        <IconToggle
          value={tab}
          onChange={(v) => setParams({ tab: v === 'inbox' ? null : v, slack: null })}
          items={[
            { id: 'inbox', label: 'Alerts', count: list.data && open ? open : undefined },
            { id: 'rules', label: 'Rules' },
            { id: 'places', label: 'Places' },
          ]}
        />
      </header>

      {tab === 'inbox' && (
        <div className={`${COLUMN} pt-6`}>
          <div className="mb-4">
            <TextTabs value={view} onChange={(v) => setView(v as 'open' | 'all')} items={[{ id: 'open', label: 'Open' }, { id: 'all', label: 'All' }]} />
          </div>
          {list.error && !list.data && (
            <EmptyState art="error500" title="Alerts could not load" body={list.error.message}>
              <Button onClick={list.reload}>Try again</Button>
            </EmptyState>
          )}
          {list.loading && !list.data && !list.error && <Loading label="Loading alerts" />}
          {list.data && !rows.length && <EmptyState art="streak" title="All quiet" body="When something breaks, it shows here and reaches every place under Places." />}
          {rows.length > 0 && (
            <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
              {rows.map((a, i) => (
                <AlertRow key={a.id} a={a} i={i} project={project} onChanged={list.reload} />
              ))}
            </ul>
          )}
        </div>
      )}
      {tab === 'rules' && <TellMeWhen project={project} />}
      {tab === 'places' && <Channels project={project} />}
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * TELL ME WHEN: the project's alert rules
 *   three groups (your site, errors, traffic), one row each:
 *   what it watches, a choice where it has one, a switch, and
 *   what its last check saw ("Checked 3 minutes ago. 120
 *   visitors, usually about 140."), so a quiet rule explains
 *   itself. Editors change them; everyone can read them.
 * ───────────────────────────────────────────────────────── */

type RuleParam = { key: string; label: string; default: number; choices: number[]; unit: '%' | 'x' }
type RuleCheck = { at: string; value: number | null; usual: number | null; threshold: number | null; outcome: 'ok' | 'firing' | 'resolved' | 'learning' | 'failed'; note: string }
type Rule = { id: string; title: string; detail: string; group: 'site' | 'errors' | 'traffic'; enabled: boolean; params: RuleParam[] | null; values: Record<string, number>; last: RuleCheck | null }

const GROUPS: { id: Rule['group']; label: string }[] = [
  { id: 'site', label: 'Your site' },
  { id: 'errors', label: 'Errors' },
  { id: 'traffic', label: 'Traffic' },
]
const choice = (p: RuleParam, v: number) => (p.unit === '%' ? `${v}%` : `${v} times`)
const num = (n: number) => (n >= 10 ? Math.round(n).toLocaleString() : String(Math.round(n * 10) / 10))

function TellMeWhen({ project }: { project: Project }) {
  const r = useResource<{ rules: Rule[] }>(`/api/projects/${project.id}/alert-rules`)
  const [busy, setBusy] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)
  const can = project.role === 'admin' || project.role === 'editor'
  const save = async (rule: Rule, change: { enabled?: boolean; values?: Record<string, number> }) => {
    setBusy(rule.id)
    setErr(null)
    try {
      await patch(`/api/projects/${project.id}/alert-rules/${rule.id}`, change)
      r.reload()
    } catch (e) {
      setErr(`${rule.title}: ${(e as ApiError).message}`)
    } finally {
      setBusy(null)
    }
  }
  const rules = r.data?.rules ?? []
  return (
    <section className={`${COLUMN} pt-6`}>
      {err && (
        <p role="alert" className="mb-3 text-sm text-danger-text">
          {err}
        </p>
      )}
      {r.loading && !r.data && <Loading label="Loading rules" size="inline" />}
      {rules.length > 0 && (
        <div className="flex flex-col gap-5">
          {GROUPS.map((g) => (
            <div key={g.id}>
              <div className="mb-2 text-sm text-fg-4">{g.label}</div>
              <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
                {rules
                  .filter((x) => x.group === g.id)
                  .map((rule, i) => {
                    const p = rule.params?.[0]
                    const detail = p ? rule.detail.replace('{n}', choice(p, rule.values[p.key])) : rule.detail
                    return (
                      <li key={rule.id} className={`flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3.5 ${i ? 'border-t border-[var(--neutral-4)]' : ''}`}>
                        <div className="min-w-[220px] flex-1">
                          <div className={`text-md ${rule.enabled ? 'text-fg-1' : 'text-fg-3'}`}>{rule.title}</div>
                          <div className="text-sm text-pretty text-fg-3">{detail}</div>
                          {rule.enabled && rule.last && <LastCheck c={rule.last} rule={rule} />}
                        </div>
                        {p && (
                          <PillSelect
                            label={p.label}
                            align="end"
                            value={String(rule.values[p.key])}
                            onChange={(v) => can && save(rule, { values: { [p.key]: Number(v) } })}
                            options={p.choices.map((c) => ({ id: String(c), label: choice(p, c) }))}
                          />
                        )}
                        <Switch checked={rule.enabled} disabled={!can || busy === rule.id} aria-label={rule.title} onChange={(e) => save(rule, { enabled: e.target.checked })} />
                      </li>
                    )
                  })}
              </ul>
            </div>
          ))}
        </div>
      )}
    </section>
  )
}

function LastCheck({ c, rule }: { c: RuleCheck; rule: Rule }) {
  const what = rule.id === 'error_spike' ? 'errors' : rule.id === 'traffic_drop' ? 'visitors' : rule.id === 'tracking_stopped' ? 'events' : 'completions'
  const said =
    c.outcome === 'learning' || c.outcome === 'failed'
      ? c.note
      : c.value != null && c.usual != null
        ? `${num(c.value)} ${what}, usually about ${num(c.usual)}.`
        : ''
  if (!said) return null
  return (
    <div className="mt-1 flex items-center gap-1.5 text-sm text-fg-4">
      <span className="size-1.5 shrink-0 rounded-full" style={{ background: c.outcome === 'firing' ? 'var(--danger)' : c.outcome === 'failed' ? 'var(--warning, oklch(0.72 0.16 50))' : c.outcome === 'learning' ? 'var(--neutral-6)' : 'var(--positive)' }} />
      <span className="text-pretty">
        {c.outcome === 'firing' ? 'Firing. ' : ''}Checked {ago(c.at)}. {said}
      </span>
    </div>
  )
}


function AlertRow({ a, i, project, onChanged }: { a: Alert; i: number; project: Project; onChanged: () => void }) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [err, setErr] = useState<string | null>(null)
  const canEdit = project.role !== 'viewer'
  const act = async (what: 'ack' | 'resolve') => {
    setBusy(what)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/alerts/${a.id}/${what}`, {})
      onChanged()
    } catch (e) {
      setErr((e as ApiError).message)
    } finally {
      setBusy(null)
    }
  }
  const done = a.status === 'resolved'
  return (
    <motion.li initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: Math.min(i, 12) * 0.04 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3.5 transition-colors duration-[var(--dur-1)] has-[>button:first-child:hover]:bg-hover">
        <button onClick={() => setOpen(!open)} aria-expanded={open} className="flex min-w-0 flex-1 items-center gap-3 text-left max-sm:basis-full">
          <span className="size-2.5 shrink-0 rounded-full" style={{ background: done ? 'var(--neutral-8)' : SEV[a.severity].color }} aria-label={SEV[a.severity].label} role="img" />
          <span className="min-w-0">
            <span className={`block truncate text-md ${done ? 'text-fg-3' : 'text-fg-1'}`}>{a.title}</span>
            <span className="block truncate text-sm text-fg-3">
              {a.summary}
              <span className="text-fg-4">
                {' · '}
                {done ? `fixed ${ago(a.resolved_at)}` : a.status === 'acknowledged' ? `someone has it, ${ago(a.ack_at)}` : `started ${ago(a.first_at)}`}
                {a.count > 1 && ` · ${a.count} times`}
              </span>
            </span>
          </span>
        </button>
        {canEdit && !done && (
          <span className="flex items-center gap-2 max-sm:pl-[22px]">
            {a.status === 'triggered' && (
              <Button size="sm" variant="primary" leading={busy === 'ack' ? <Spinner size={12} /> : <Check />} disabled={!!busy} onClick={() => act('ack')}>
                Acknowledge
              </Button>
            )}
            <Button size="sm" disabled={!!busy} onClick={() => act('resolve')}>
              Resolve
            </Button>
          </span>
        )}
      </div>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.35, ease: EASE }} className="overflow-hidden">
            <Why project={project} a={a} />
          </motion.div>
        )}
      </AnimatePresence>
    {err && (
        <p role="alert" className="px-4 pb-3 text-sm text-danger-text">
          {err}
        </p>
      )}
    </motion.li>
  )
}

/** "Why did I get this?": every step and delivery, with the provider's reply */
function Why({ project, a }: { project: Project; a: Alert }) {
  const d = useResource<{ events: { at: string; kind: string; via: string | null; detail: Record<string, string> | null }[]; deliveries: { created_at: string; sent_at: string | null; event: string; status: string; attempts: number; last_error: string | null; channel: string | null }[] }>(
    `/api/projects/${project.id}/alerts/${a.id}`,
  )
  const words: Record<string, string> = { fired: 'Started', refired: 'Happened again', reopened: 'Came back', acked: 'Acknowledged', resolved: 'Fixed', flapping: 'Kept going up and down', notified: 'Told' }
  const time = (iso: string) => new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit', timeZone: project.timezone }).format(new Date(iso))
  type Row = { at: string; label: ReactNode; note?: ReactNode; tone: 'good' | 'bad' | 'warn' | 'plain' }
  const rows: Row[] = [
    ...(d.data?.events ?? [])
      .filter((e) => e.kind !== 'notified')
      .map((e): Row => ({ at: e.at, tone: e.kind === 'resolved' ? 'good' : 'plain', label: <>{words[e.kind] ?? e.kind}{e.kind === 'acked' && e.via === 'link' && <span className="text-fg-3"> from a message</span>}</> })),
    ...(d.data?.deliveries ?? []).map((x): Row => ({
      at: x.sent_at ?? x.created_at,
      tone: x.status === 'failed' ? 'bad' : x.status === 'queued' ? 'warn' : 'plain',
      label: (
        <>
          {x.status === 'failed' ? 'Could not tell ' : 'Told '}
          {x.channel ?? 'a removed channel'}
          {x.event === 'alert.resolved' ? ' it was fixed' : x.event === 'alert.reminder' ? ', a reminder' : ''}
          {x.status === 'queued' && <span className="text-fg-3">{x.attempts ? `, retrying (${x.attempts} tries)` : ', sending'}</span>}
          {x.status === 'suppressed' && <span className="text-fg-3">, not needed any more</span>}
        </>
      ),
      note: x.last_error ?? undefined,
    })),
  ].sort((p, q) => p.at.localeCompare(q.at))
  const nobody = d.data && !d.data.deliveries.length

  /*  one activity log, no card (a log never gets a card). Its rail hangs from the alert's
   *  severity dot (a 10px column at 16px), the words sit on the title's text edge (38px), and the
   *  times line up with the right edge of Acknowledge and Resolve. Events and messages in time order */
  return (
    <div className="mx-4 mb-4">
      {!d.data ? (
        <div className="flex flex-col gap-3 py-1">
          {[0, 1].map((i) => (
            <div key={i} className="h-4 w-1/2 animate-pulse rounded-full bg-[var(--neutral-3)]" />
          ))}
        </div>
      ) : (
        <ol className="relative">
          {rows.map((r, i) => (
            <LogRow key={i} tone={r.tone} label={r.label} note={r.note} at={time(r.at)} last={i === rows.length - 1 && !nobody} />
          ))}
          {nobody && <LogRow tone="warn" label="Nobody was told" note="There are no places to tell yet. Add one below." last />}
        </ol>
      )}
      {a.links.source && (
        <button onClick={() => navigate(a.links.source!)} className="press mt-1.5 ml-[16px] inline-flex h-7 items-center gap-1 rounded-[6px] px-1.5 text-sm text-accent-text transition-colors duration-150 hover-fine:bg-accent-soft">
          Open what it is about <ArrowUpRight className="size-3.5" />
        </button>
      )}
    </div>
  )
}

/** one line of the log: a dot on the rail, the words, the time on the right */
function LogRow({ tone, label, note, at, last }: { tone: 'good' | 'bad' | 'warn' | 'plain'; label: ReactNode; note?: ReactNode; at?: string; last?: boolean }) {
  const dot = { good: 'var(--positive)', bad: 'var(--danger)', warn: 'var(--warning)', plain: 'var(--neutral-8)' }[tone]
  return (
    <li className="relative grid grid-cols-[10px_1fr_auto] items-start gap-x-3 py-1.5">
      {/* the rail runs from this dot to the next one (dot centres sit 16px into each row) */}
      {!last && <span aria-hidden className="absolute top-4 -bottom-4 left-[4.5px] w-px bg-[var(--neutral-5)]" />}
      {/* on the first line's centre (20px line), whatever follows below */}
      <span className="mx-auto mt-[6.5px] size-[7px] rounded-full shadow-[0_0_0_3px_var(--panel)]" style={{ background: dot }} />
      <span className={`min-w-0 text-md leading-5 ${tone === 'bad' ? 'text-danger-text' : 'text-fg-1'}`}>
        {label}
        {note && <span className="mt-0.5 block text-sm text-fg-3">{note}</span>}
      </span>
      {at && <span className="tabular text-sm leading-5 whitespace-nowrap text-fg-4">{at}</span>}
    </li>
  )
}

/* ── where we tell you ───────────────────────────────── */

const KINDS: { id: string; title: string; detail: string }[] = [
  { id: 'slack_webhook', title: 'Slack', detail: 'A channel, through an incoming webhook' },
  { id: 'email', title: 'Email', detail: 'One or more addresses' },
  { id: 'push', title: 'Phone', detail: 'Push alerts to your phone' },
  { id: 'discord', title: 'Discord', detail: 'A channel webhook' },
  { id: 'teams', title: 'Microsoft Teams', detail: 'A Workflows webhook' },
  { id: 'google_chat', title: 'Google Chat', detail: 'A space webhook' },
  { id: 'telegram_bot', title: 'Telegram', detail: 'Your bot and a chat' },
  { id: 'ntfy', title: 'ntfy', detail: 'Push to your phone through a topic' },
  { id: 'pagerduty', title: 'PagerDuty', detail: 'Opens and resolves incidents' },
  { id: 'webhook', title: 'Webhook', detail: 'Signed JSON to your own endpoint' },
]

function Channels({ project }: { project: Project }) {
  const r = useResource<{ channels: Channel[]; email_ready: boolean; slack_app?: boolean }>(`/api/projects/${project.id}/channels`)
  // back from Add to Slack: say how it went, once
  const [slackSaid] = useState(() => new URLSearchParams(location.search).get('slack'))
  const [adding, setAdding] = useState(false)
  const [tests, setTests] = useState<Record<string, { ok: boolean; message: string } | 'busy'>>({})
  const admin = project.role === 'admin'
  const list = r.data?.channels ?? []
  const test = async (c: Channel) => {
    setTests((t) => ({ ...t, [c.id]: 'busy' }))
    try {
      const x = await api<{ ok: boolean; message: string }>(`/api/projects/${project.id}/channels/${c.id}/test`, {})
      setTests((t) => ({ ...t, [c.id]: x }))
    } catch (e) {
      setTests((t) => ({ ...t, [c.id]: { ok: false, message: (e as ApiError).message } }))
    }
    r.reload()
  }
  return (
    <section className={`${COLUMN} pt-6`}>
      {admin && list.length > 0 && (
        <div className="mb-4 flex justify-end">
          <Button leading={<Plus />} onClick={() => setAdding(true)}>
            Add a place
          </Button>
        </div>
      )}
      {slackSaid && (
        <p className={`mb-4 rounded-[10px] px-3.5 py-2.5 text-md ${slackSaid === 'added' ? 'bg-positive-soft text-positive-text' : 'bg-[var(--neutral-2)] text-fg-2'}`}>
          {{ added: 'Slack is added. Alerts now reach that channel.', cancelled: 'Nothing was added to Slack.', expired: 'That took too long. Try Add to Slack again.' }[slackSaid] ?? 'Slack did not connect. Try again, or paste a webhook instead.'}
        </p>
      )}
      {r.data && !list.length && (
        <EmptyState art="envelope" title="Nowhere yet" body="Add Slack, email or your phone so a down site reaches you.">
          {admin && (
            <Button leading={<Plus />} onClick={() => setAdding(true)}>
              Add a place
            </Button>
          )}
        </EmptyState>
      )}
      {list.length > 0 && (
        <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
          {list.map((c) => {
            const t = tests[c.id]
            return (
              <li key={c.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-[var(--neutral-5)] px-4 py-3.5 last:border-b-0">
                <span className="relative flex size-8 shrink-0 items-center justify-center rounded-[8px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
                  {CHANNEL_LOGOS[c.kind]}
                  <span className="absolute -right-0.5 -bottom-0.5 size-2.5 rounded-full shadow-[0_0_0_2px_var(--panel)]" style={{ background: c.status === 'ok' ? 'var(--positive)' : c.status === 'failing' ? 'var(--danger)' : 'var(--neutral-8)' }} />
                </span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-md text-fg-1">
                    {c.name}
                    {c.name !== c.kind_label && <span className="text-fg-4"> · {c.kind_label}</span>}
                  </span>
                  <span className={`block truncate text-sm ${c.status === 'failing' ? 'text-danger-text' : 'text-fg-3'}`}>
                    {c.status === 'disabled' ? 'Turned off' : c.status === 'failing' ? c.last_error : `${SEV[c.min_severity].label}${c.min_severity !== 'critical' ? ' and up' : ' only'}${c.last_sent_at ? `, last sent ${ago(c.last_sent_at)}` : ''}`}
                  </span>
                  {t && t !== 'busy' && <span className={`mt-0.5 block text-sm ${t.ok ? 'text-positive-text' : 'text-danger-text'}`}>{t.message}</span>}
                </span>
                <Button size="sm" leading={t === 'busy' ? <Spinner size={12} /> : <Send />} disabled={t === 'busy'} onClick={() => test(c)}>
                  Send test
                </Button>
                {admin && (
                  <ActionMenu
                    label={`More for ${c.name}`}
                    actions={[
                      { id: 'toggle', label: c.status === 'disabled' ? 'Turn on' : 'Turn off', icon: <BellRing />, run: async () => (await patch(`/api/projects/${project.id}/channels/${c.id}`, { disabled: c.status !== 'disabled' }), r.reload()) },
                      { id: 'remove', label: 'Remove', icon: <Trash2 />, danger: true, run: async () => (await del(`/api/projects/${project.id}/channels/${c.id}`), r.reload()) },
                    ]}
                  />
                )}
              </li>
            )
          })}
        </ul>
      )}
      <AddChannel open={adding} project={project} emailReady={!!r.data?.email_ready} slackApp={!!r.data?.slack_app} onClose={() => setAdding(false)} onAdded={r.reload} />
    </section>
  )
}

function AddChannel({ open, project, emailReady, slackApp, onClose, onAdded }: { open: boolean; project: Project; emailReady: boolean; slackApp: boolean; onClose: () => void; onAdded: () => void }) {
  const [kind, setKind] = useState<string | null>(null)
  const [f, setF] = useState({ name: '', url: '', token: '', chat_id: '', to: '', min_severity: 'warning' })
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [secret, setSecret] = useState<string | null>(null)
  const [phoneReady, setPhoneReady] = useState(false)
  const reset = () => (setKind(null), setF({ name: '', url: '', token: '', chat_id: '', to: '', min_severity: 'warning' }), setErr(null), setSecret(null))
  const close = () => (reset(), onClose())
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      const r = await api<{ id: string; signing_secret?: string }>(`/api/projects/${project.id}/channels`, { kind, ...f })
      onAdded()
      if (r.signing_secret) setSecret(r.signing_secret)
      else close()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }))
  const where: Record<string, ReactNode> = {
    slack_webhook: 'In Slack: Apps, Incoming Webhooks, Add to Slack, pick the channel, copy the Webhook URL.',
    discord: 'In Discord: channel settings, Integrations, Webhooks, New Webhook, Copy Webhook URL.',
    teams: 'In Teams: the channel menu, Workflows, "Post to a channel when a webhook request is received", copy the URL.',
    google_chat: 'In Google Chat: the space menu, Apps and integrations, Webhooks, Add, copy the URL.',
    ntfy: 'Use a long random topic: anyone who knows a public topic name can read it.',
    webhook: 'We sign every request (Standard Webhooks). The secret is shown once, after you save.',
  }
  const field = (k: keyof typeof f, label: string, placeholder: string, description?: ReactNode) => (
    <Field label={label} description={description}>
      <Input value={f[k]} onChange={set(k)} placeholder={placeholder} spellCheck={false} autoComplete="off" />
    </Field>
  )
  return (
    <Dialog
      open={open}
      width={520}
      title={secret ? 'Copy your signing secret' : kind === 'push' ? 'Connect your phone' : kind ? `Add ${KINDS.find((k) => k.id === kind)?.title}` : 'Where should we tell you?'}
      help={secret ? 'Shown only this once. Use it to check that requests come from us.' : kind ? undefined : 'Pick one. You can add more later.'}
      onClose={close}
      footer={
        secret ? (
          <Button variant="primary" onClick={close}>
            Done
          </Button>
        ) : (
          <>
            {kind ? <Button onClick={() => setKind(null)}>Back</Button> : <Button onClick={close}>Cancel</Button>}
            {kind && (
              <Button variant="primary" disabled={busy || (kind === 'push' && !phoneReady)} onClick={save}>
                {busy ? 'Saving…' : 'Save'}
              </Button>
            )}
          </>
        )
      }
    >
      {secret ? (
        <div className="rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 font-mono text-sm break-all text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{secret}</div>
      ) : !kind ? (
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          {KINDS.map((k) => (
            <RadioCard
              key={k.id}
              on={false}
              icon={CHANNEL_LOGOS[k.id]}
              title={k.title}
              detail={k.id === 'slack_webhook' && slackApp ? 'Pick a channel in Slack. Nothing to copy.' : k.detail}
              // with this server's Slack app, Slack's own page picks the channel (Add to Slack)
              onClick={() => (k.id === 'slack_webhook' && slackApp ? void (window.location.href = `/api/projects/${project.id}/slack/install`) : setKind(k.id))}
            />
          ))}
        </div>
      ) : (
        <div className="flex flex-col gap-4">
          {kind === 'email' && !emailReady && <Callout>Email is not set up on this server yet. Start it with --smtp-url, or pick another place.</Callout>}
          {['slack_webhook', 'discord', 'teams', 'google_chat', 'webhook'].includes(kind) && field('url', 'Webhook address', 'https://…', where[kind])}
          {kind === 'ntfy' && field('url', 'Topic address', 'https://ntfy.sh/your-long-random-topic', where.ntfy)}
          {kind === 'ntfy' && field('token', 'Access token', 'Only for a protected server')}
          {kind === 'pagerduty' && field('token', 'Integration key', '32 characters', 'In PagerDuty: the service, Integrations, Add an integration, Events API v2, copy the Integration Key.')}
          {kind === 'telegram_bot' && field('token', 'Bot token', '123456:ABC-DEF…', 'Make a bot with @BotFather and paste its token.')}
          {kind === 'telegram_bot' && field('chat_id', 'Chat ID', '-1001234567890', 'Add the bot to the chat, then use the chat’s ID.')}
          {kind === 'email' && field('to', 'Send to', 'you@example.com, team@example.com')}
          {kind === 'push' && <PhonePair onReady={setPhoneReady} />}
          {kind !== 'push' && field('name', 'Name', KINDS.find((k) => k.id === kind)?.title ?? '')}
          <Field label="Which alerts">
            <PillSelect
              variant="field"
              label="Which alerts"
              value={f.min_severity}
              onChange={(v) => setF((x) => ({ ...x, min_severity: v }))}
              options={[
                { id: 'critical', label: 'Only when someone must wake up' },
                { id: 'warning', label: 'Urgent and soon (recommended)' },
                { id: 'info', label: 'Everything' },
              ]}
            />
          </Field>
          <FormError error={err} />
        </div>
      )}
    </Dialog>
  )
}
