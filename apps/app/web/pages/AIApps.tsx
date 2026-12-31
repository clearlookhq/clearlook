import { useEffect, useMemo, useState } from 'react'
import { AlertTriangle, BadgeCheck, Check, Plug, Unplug } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { CopyMark, useCopy } from '@platform/ui/components/product'
import { Checkbox, Input } from '@platform/ui/components/controls'
import { api, del, useResource, type ApiError } from '../lib/api'
import { AuthShell } from './Auth'
import { Field } from '../components/Dialog'
import { FormError } from '../components/ErrorNote'
import { EmptyState } from '../components/EmptyState'
import { Loading } from '../components/Loading'
import { Block } from '../components/Block'

/* ─────────────────────────────────────────────────────────
 * AI APPS (PRD 41): Claude, ChatGPT, Cursor and the rest read
 * your analytics over MCP, with what you allow and no more
 *
 *   /oauth/approve   an app asks; pick projects and what it may
 *                    read; Approve sends you back to the app
 *   /device          the same, for a code a terminal shows
 *   Settings › AI    connect an app (a button or a command per
 *                    app) and the apps connected, to disconnect
 * ───────────────────────────────────────────────────────── */

type Scope = { name: string; label: string; says: string; on: boolean }
type Proj = { id: number; name: string; team: string }
type Ask = { client: { name: string; host?: string; verified: boolean; redirect_host?: string; warning?: string }; scopes: Scope[]; projects: Proj[]; resource: string }

/* ── the form both approval screens share ─────────────── */

function Choose({ ask, busy, err, onAnswer }: { ask: Ask; busy: boolean; err: ApiError | null; onAnswer: (approve: boolean, projects: number[], scopes: string[]) => void }) {
  // nothing is picked for you unless there is only one: the person chooses what an AI app may read
  const [picked, setPicked] = useState<number[]>(() => (ask.projects.length === 1 ? [ask.projects[0].id] : []))
  const [scopes, setScopes] = useState<string[]>(() => ask.scopes.filter((s) => s.on).map((s) => s.name))
  const toggle = (name: string, on: boolean) =>
    setScopes((cur) => {
      let next = on ? [...cur, name] : cur.filter((x) => x !== name)
      // SQL reads raw rows: ticking it ticks raw rows; unticking raw rows unticks SQL
      if (name === 'query:sql' && on && !next.includes('users:read')) next = [...next, 'users:read']
      if (name === 'users:read' && !on) next = next.filter((x) => x !== 'query:sql')
      return next
    })
  const teams = useMemo(() => new Set(ask.projects.map((p) => p.team)).size > 1, [ask.projects])
  return (
    <form onSubmit={(e) => (e.preventDefault(), onAnswer(true, picked, scopes))} className="flex flex-col gap-6">
      <div className="flex items-start gap-2.5 rounded-[10px] bg-[var(--neutral-2)] px-3 py-2.5 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
        {ask.client.verified ? <BadgeCheck className="mt-0.5 size-4 shrink-0 text-fg-3" /> : <AlertTriangle className="mt-0.5 size-4 shrink-0 text-fg-3" />}
        <p className="text-sm text-pretty text-fg-2">
          {ask.client.verified && ask.client.host ? (
            <>
              Identified by <span className="font-medium text-fg-1">{ask.client.host}</span>.
            </>
          ) : (
            ask.client.warning
          )}{' '}
          It can read, never change anything.
        </p>
      </div>

      <fieldset className="flex flex-col gap-2.5">
        <legend className="mb-2.5 text-md font-medium text-fg-1">Projects it can read</legend>
        {ask.projects.length === 0 && <p className="text-sm text-fg-3">You have no projects to share.</p>}
        {ask.projects.map((p, i) => (
          <Checkbox
            key={p.id}
            label={p.name}
            hint={[teams ? p.team : '', picked[0] === p.id && picked.length > 1 ? 'Default' : ''].filter(Boolean).join(' · ') || undefined}
            checked={picked.includes(p.id)}
            onChange={(e) => setPicked((cur) => (e.target.checked ? [...cur, p.id] : cur.filter((x) => x !== p.id)))}
            autoFocus={i === 0}
          />
        ))}
      </fieldset>

      <fieldset className="flex flex-col gap-2.5">
        <legend className="mb-2.5 text-md font-medium text-fg-1">What it can read</legend>
        {ask.scopes.map((s) => (
          <Checkbox key={s.name} label={s.label} hint={s.says} checked={scopes.includes(s.name)} onChange={(e) => toggle(s.name, e.target.checked)} />
        ))}
      </fieldset>

      <FormError error={err} />
      <div className="flex gap-2">
        <Button type="button" size="lg" variant="ghost" className="flex-1" disabled={busy} onClick={() => onAnswer(false, [], [])}>
          Cancel
        </Button>
        <Button type="submit" size="lg" variant="primary" className="flex-1" disabled={busy || picked.length === 0}>
          {busy ? 'Approving' : 'Approve'}
        </Button>
      </div>
    </form>
  )
}

/* ── /oauth/approve ───────────────────────────────────── */

export function ConsentPage({ search }: { search: string }) {
  const q = new URLSearchParams(search)
  const r = useResource<Ask>(q.get('error') ? null : `/api/oauth/consent?${q.toString()}`)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  if (q.get('error'))
    return (
      <AuthShell k="err" title="This app cannot connect" help={q.get('error_description') ?? 'The request was not valid.'}>
        <p className="text-sm text-fg-3">Go back to the app and try again. If it keeps happening, the app may not support this server yet.</p>
      </AuthShell>
    )
  if (r.error)
    return (
      <AuthShell k="err" title="This app cannot connect" help={r.error.message}>
        <p className="text-sm text-fg-3">Go back to the app and start again.</p>
      </AuthShell>
    )
  if (!r.data) return <Loading size="screen" label="Checking the app" />
  const answer = async (approve: boolean, projects: number[], scopes: string[]) => {
    setBusy(true)
    setErr(null)
    try {
      const res = await api<{ redirect: string }>(`/api/oauth/consent?${q.toString()}`, { approve, projects, default: projects[0], scopes })
      window.location.href = res.redirect
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  return (
    <AuthShell k="ask" title={`${r.data.client.name} wants to read your analytics`} help="Pick what it can see. You can disconnect it any time in Settings.">
      <Choose ask={r.data} busy={busy} err={err} onAnswer={answer} />
    </AuthShell>
  )
}

/* ── /device ──────────────────────────────────────────── */

export function DevicePage({ search }: { search: string }) {
  const [code, setCode] = useState(() => new URLSearchParams(search).get('code') ?? '')
  const [ask, setAsk] = useState<Ask | null>(null)
  const [done, setDone] = useState<'yes' | 'no' | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const look = async (c = code) => {
    setBusy(true)
    setErr(null)
    try {
      setAsk(await api<Ask>(`/api/oauth/device?code=${encodeURIComponent(c)}`))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  useEffect(() => {
    if (code.replace(/\W/g, '').length === 8) look(code)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  if (done)
    return (
      <AuthShell k="done" title={done === 'yes' ? 'Connected' : 'Cancelled'} help={done === 'yes' ? 'Go back to your terminal; it carries on by itself.' : 'Nothing was shared. You can close this tab.'}>
        <span />
      </AuthShell>
    )
  if (!ask)
    return (
      <AuthShell k="code" title="Connect a device" help="Type the code your terminal or app shows.">
        <form onSubmit={(e) => (e.preventDefault(), look())} className="flex flex-col gap-5">
          <Field label="Code">
            <Input inputSize="lg" value={code} onChange={(e) => setCode(e.target.value.toUpperCase())} placeholder="BCDF-GHJK" autoComplete="off" autoFocus className="font-mono tracking-[0.12em]" />
          </Field>
          <FormError error={err} />
          <Button type="submit" size="lg" variant="primary" className="w-full" disabled={busy || code.replace(/\W/g, '').length !== 8}>
            Continue
          </Button>
        </form>
      </AuthShell>
    )
  const answer = async (approve: boolean, projects: number[], scopes: string[]) => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/oauth/device`, { code, approve, projects, default: projects[0], scopes })
      setDone(approve ? 'yes' : 'no')
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <AuthShell k="ask" title={`${ask.client.name} wants to read your analytics`} help="Pick what it can see. You can disconnect it any time in Settings.">
      <Choose ask={ask} busy={busy} err={err} onAnswer={answer} />
    </AuthShell>
  )
}

/* ── Settings › AI: connect an app ────────────────────── */

function Command({ text, label }: { text: string; label: string }) {
  const { done, copy } = useCopy()
  return (
    <div className="relative">
      <pre className="overflow-x-auto rounded-[8px] bg-[var(--neutral-2)] py-2.5 pr-11 pl-3 font-mono text-[12.5px] leading-5 whitespace-pre text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)] [scrollbar-width:thin]">{text}</pre>
      <button
        type="button"
        aria-label={done ? 'Copied' : `Copy ${label}`}
        onClick={() => void copy(text)}
        className="hit press absolute top-1.5 right-1.5 flex size-7 items-center justify-center rounded-[6px] text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1"
      >
        <CopyMark done={done} className="size-3.5" />
      </button>
    </div>
  )
}

const b64 = (s: string) => btoa(unescape(encodeURIComponent(s)))

type Client = { id: string; name: string; steps: (mcp: string, name: string) => { text?: string; command?: string; link?: { href: string; label: string } }[] }

const CLIENTS: Client[] = [
  { id: 'claude-code', name: 'Claude Code', steps: (mcp, n) => [{ command: `claude mcp add --transport http ${n} ${mcp}` }, { text: 'Then run /mcp and sign in.' }] },
  { id: 'claude', name: 'Claude', steps: (mcp) => [{ text: 'Customize › Connectors › Add custom connector:' }, { command: mcp }] },
  { id: 'chatgpt', name: 'ChatGPT', steps: (mcp) => [{ text: 'Apps › Add custom MCP server, with OAuth:' }, { command: mcp }] },
  {
    id: 'cursor',
    name: 'Cursor',
    steps: (mcp, n) => [
      { link: { href: `cursor://anysphere.cursor-deeplink/mcp/install?name=${encodeURIComponent(n)}&config=${encodeURIComponent(b64(JSON.stringify({ url: mcp })))}`, label: 'Add to Cursor' } },
      { text: 'Or add it to .cursor/mcp.json:' },
      { command: JSON.stringify({ mcpServers: { [n]: { url: mcp } } }, null, 2) },
    ],
  },
  {
    id: 'vscode',
    name: 'VS Code',
    steps: (mcp, n) => [
      { link: { href: `vscode:mcp/install?${encodeURIComponent(JSON.stringify({ name: n, type: 'http', url: mcp }))}`, label: 'Add to VS Code' } },
      { text: 'Or from a terminal:' },
      { command: `code --add-mcp '${JSON.stringify({ name: n, type: 'http', url: mcp })}'` },
    ],
  },
  { id: 'codex', name: 'Codex', steps: (mcp, n) => [{ command: `codex mcp add ${n} --url ${mcp}\ncodex mcp login ${n}` }] },
  { id: 'gemini', name: 'Gemini CLI', steps: (mcp, n) => [{ command: `gemini mcp add --transport http ${n} ${mcp}` }, { text: `Then run /mcp auth ${n}.` }] },
  {
    id: 'other',
    name: 'Other apps',
    steps: (mcp, n) => [
      { text: 'Windsurf (mcp_config.json):' },
      { command: JSON.stringify({ mcpServers: { [n]: { serverUrl: mcp } } }, null, 2) },
      { text: 'Zed (settings.json):' },
      { command: JSON.stringify({ context_servers: { [n]: { url: mcp } } }, null, 2) },
      { text: 'Local only apps:' },
      { command: `npx -y mcp-remote ${mcp}` },
      { text: 'Scripts can send an API key as Authorization: Bearer pat_…' },
    ],
  },
]

function ConnectAI() {
  const mcp = `${location.origin}/mcp`
  const name = 'platform'
  const [pick, setPick] = useState('claude-code')
  const c = CLIENTS.find((x) => x.id === pick) ?? CLIENTS[0]
  return (
    <Block title="Connect an AI app" help="Only the projects you pick. Read only unless you allow changes, and every change asks you first.">
      <div>
      <div role="tablist" aria-label="AI app" className="-mx-2 -mt-1 flex gap-0.5 overflow-x-auto [scrollbar-width:none]">
        {CLIENTS.map((x) => (
          <button
            key={x.id}
            role="tab"
            type="button"
            aria-selected={pick === x.id}
            onClick={() => setPick(x.id)}
            className={`press h-8 shrink-0 rounded-[8px] px-2.5 text-md whitespace-nowrap transition-colors duration-150 ${pick === x.id ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}
          >
            {x.name}
          </button>
        ))}
      </div>
      <div role="tabpanel" className="mt-3 flex flex-col gap-2.5">
        {c.steps(mcp, name).map((st, i) =>
          st.command ? (
            <Command key={i} text={st.command} label={`the ${c.name} setup`} />
          ) : st.link ? (
            <div key={i}>
              <Button leading={<Plug />} onClick={() => (window.location.href = st.link!.href)}>
                {st.link.label}
              </Button>
            </div>
          ) : (
            <p key={i} className="text-sm text-pretty text-fg-3">
              {st.text}
            </p>
          ),
        )}
        {/* the first question proves it's connected: it can only answer by calling list_projects */}
        <p className="mt-1 text-sm text-pretty text-fg-3">Then check it works. Ask:</p>
        <Command text="List my sites in Clearlook" label="the first question" />
      </div>
      </div>
    </Block>
  )
}

/* ── Settings › AI: what is connected ─────────────────── */

type Caps = { skills: boolean; tasks: boolean; confirmations: boolean; files: boolean }
type Conn = { id: number; name: string; host: string; scopes: string[]; projects: string[]; created_at: string; last_used_at: string; expires_at: string; calls: number; caps?: Caps | null }

/* what the app declared it can do (AI agents PRD 7.3): facts from its own requests, never guesses */
function Supports({ caps }: { caps?: Caps | null }) {
  if (!caps) return <div className="text-sm text-fg-4">What it supports shows after its next request.</div>
  const items: [string, boolean | 'soon'][] = [['Skills', caps.skills], ['Tasks', caps.tasks], ['Confirmations', caps.confirmations], ['File uploads', caps.files || 'soon']]
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-fg-3">
      <span>Supports:</span>
      {items.map(([label, on]) => (
        <span key={label} className="inline-flex items-center gap-1">
          {on === true ? <Check className="size-3.5 text-positive" aria-hidden /> : <span aria-hidden className="text-fg-4">·</span>}
          <span className={on === true ? 'text-fg-1' : 'text-fg-4'}>{label}{on === 'soon' ? ', coming soon' : on ? '' : ', not yet'}</span>
        </span>
      ))}
    </div>
  )
}

const LABELS: Record<string, string> = { 'mcp:read': '', 'analytics:read': 'Analytics', 'errors:read': 'Errors', 'uptime:read': 'Uptime', 'links:read': 'Links', 'replays:read': 'Replays', 'changes:write': 'Changes', 'users:read': 'Raw rows', 'query:sql': 'SQL' }

function ago(iso: string) {
  if (!iso) return 'never'
  const s = (Date.now() - Date.parse(iso)) / 1000
  if (s < 90) return 'just now'
  if (s < 3600) return `${Math.round(s / 60)} minutes ago`
  if (s < 86400) return `${Math.round(s / 3600)} hours ago`
  return `${Math.round(s / 86400)} days ago`
}

function Connected() {
  const r = useResource<{ connections: Conn[] }>('/api/ai/connections')
  const [busy, setBusy] = useState<number | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const list = r.data?.connections ?? []
  const off = async (c: Conn) => {
    setBusy(c.id)
    setErr(null)
    try {
      await del(`/api/ai/connections/${c.id}`)
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(null)
    }
  }
  return (
    <Block title="Connected AI apps" help="Disconnecting stops them at once.">
      {r.loading && !r.data && <Loading size="inline" label="Loading connected apps" />}
      {r.data && !list.length && <EmptyState size="inline" art="key" title="No AI apps yet" body="Apps you connect show here, with what they can read." />}
      {list.length > 0 && (
        <ul className="divide-y divide-[var(--neutral-4)]">
          {list.map((c) => (
            <li key={c.id} className="flex flex-wrap items-center gap-3 px-5 py-4">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5 text-md text-fg-1">
                  <span className="truncate">{c.name}</span>
                  {c.host && <span className="truncate text-sm text-fg-4">{c.host}</span>}
                </div>
                <div className="text-sm text-pretty text-fg-3">
                  {c.projects.join(', ') || 'No projects'} · {c.scopes.map((s) => LABELS[s] ?? s).filter(Boolean).join(', ')} · used {ago(c.last_used_at)}, {c.calls.toLocaleString()} {c.calls === 1 ? 'call' : 'calls'}
                </div>
                <div className="mt-1"><Supports caps={c.caps} /></div>
              </div>
              <Button size="sm" variant="ghost" leading={<Unplug />} disabled={busy === c.id} onClick={() => off(c)}>
                Disconnect
              </Button>
            </li>
          ))}
        </ul>
      )}
      <FormError error={err} />
    </Block>
  )
}

/* ── what AI apps changed in this project (AI agents PRD 4.3): Undo for 7 days on creations ── */

type Act = { id: string; tool: string; client: string; who: string; values: Record<string, string>; ref: string; created_at: string; undo_until?: string; undone_at?: string; can_undo: boolean }

const TOOL: Record<string, string> = {
  create_goal: 'Added a goal',
  create_monitor: 'Added a monitor',
  create_short_link: 'Made a short link',
  create_alert: 'Turned on an alert',
  delete_alert: 'Turned off an alert',
  delete_goal: 'Deleted a goal',
  pause_monitor: 'Paused a monitor',
  create_share_card: 'Made a share card',
  annotate: 'Added a chart note',
}

function said(a: Act) {
  const v = a.values ?? {}
  return v.name || v.text || v.url || v.destination || v.kind || a.ref || ''
}

function AIChanges({ projectId, canEdit }: { projectId: number; canEdit: boolean }) {
  const r = useResource<{ actions: Act[] }>(`/api/projects/${projectId}/ai-actions`)
  const [busy, setBusy] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const list = r.data?.actions ?? []
  const undo = async (a: Act) => {
    setBusy(a.id)
    setErr(null)
    try {
      await api(`/api/projects/${projectId}/ai-actions/${a.id}/undo`, {})
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(null)
    }
  }
  return (
    <Block title="Changes AI apps made" help="Only after someone said yes. Things an AI app created can be undone for 7 days.">
      {r.loading && !r.data && <Loading size="inline" label="Loading changes" />}
      {r.data && !list.length && <EmptyState size="inline" art="activity" title="No changes yet" body="When an AI app adds a goal, an alert or a note here, it shows in this list." />}
      {list.length > 0 && (
        <ul className="divide-y divide-[var(--neutral-4)]">
          {list.map((a) => (
            <li key={a.id} className="flex flex-wrap items-center gap-3 px-5 py-3.5">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5 text-md text-fg-1">
                  <span>{TOOL[a.tool] ?? a.tool}</span>
                  {said(a) && <span className="truncate text-fg-3">{said(a)}</span>}
                </div>
                <div className="text-sm text-fg-3">
                  {a.client}{a.who ? `, confirmed by ${a.who}` : ''} · {ago(a.created_at)}
                </div>
              </div>
              {a.undone_at ? (
                <span className="text-sm text-fg-4">Undone</span>
              ) : (
                canEdit && a.can_undo && (
                  <Button size="sm" disabled={busy === a.id} onClick={() => undo(a)}>
                    {busy === a.id ? 'Undoing' : 'Undo'}
                  </Button>
                )
              )}
            </li>
          ))}
        </ul>
      )}
      <FormError error={err} />
    </Block>
  )
}

export function AIConnections({ projectId, canEdit = false }: { projectId?: number; canEdit?: boolean } = {}) {
  return (
    <>
      <ConnectAI />
      <Connected />
      {projectId !== undefined && <AIChanges projectId={projectId} canEdit={canEdit} />}
    </>
  )
}
