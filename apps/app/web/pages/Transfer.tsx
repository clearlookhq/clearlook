import { useState } from 'react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { PillSelect } from '@platform/ui/components/product'
import { api, del, useResource, type ApiError, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { Mono, Panel, Setting } from '../components/SettingsKit'
import { AuthShell } from './Auth'

/* ─────────────────────────────────────────────────────────
 * MOVE A SITE (Databuddy PRD DD-9)
 *   settings  an owner or admin of the site's organisation types the
 *             site's name, then moves it to an organisation they run,
 *             or makes a link (7 days, once) for someone else's
 *   /transfer an owner or admin of the receiving organisation opens
 *             the link, sees what moves, picks the organisation
 * ───────────────────────────────────────────────────────── */

type Summary = { lose_access: number; alert_channels: number; shared_links: number; monitors: number; payment_connections: number; vercel_links: number }

function What({ s, from }: { s: Summary; from: string }) {
  const n = (k: number, one: string, many: string) => `${k} ${k === 1 ? one : many}`
  const keeps = [
    s.alert_channels && n(s.alert_channels, 'alert channel', 'alert channels'),
    s.monitors && n(s.monitors, 'uptime check', 'uptime checks'),
    s.payment_connections && n(s.payment_connections, 'payment connection', 'payment connections'),
    s.shared_links && n(s.shared_links, 'shared link', 'shared links'),
  ].filter(Boolean)
  return (
    <ul className="flex flex-col gap-1.5 text-md text-pretty text-fg-2">
      <li>All its visits, events, recordings, charts and settings move. Its write key keeps working, so the site needs no change.</li>
      {keeps.length > 0 && <li>{keeps.join(', ')} move too; check where alerts are sent afterwards.</li>}
      {s.lose_access > 0 && <li>{n(s.lose_access, `person from ${from} loses`, `people from ${from} lose`)} access, unless they're in the new organisation.</li>}
      {s.vercel_links > 0 && <li>The Vercel connection is removed: it belongs to {from}'s Vercel account. Reconnect it from the new organisation.</li>}
    </ul>
  )
}

export function MoveSite({ project }: { project: Project }) {
  const r = useResource<{ can_move: boolean; organisation: string; your_organisations: { id: number; name: string }[]; summary: Summary; pending?: { expires_at: string } }>(
    project.role === 'admin' ? `/api/projects/${project.id}/transfer` : null,
  )
  const [confirm, setConfirm] = useState('')
  const [to, setTo] = useState<string>('link')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [link, setLink] = useState<string | null>(null)
  const d = r.data
  if (!d?.can_move) return null
  const go = async () => {
    setBusy(true)
    setErr(null)
    try {
      const out = await api<{ url?: string; moved?: boolean }>(`/api/projects/${project.id}/transfer`, { confirm, to: to === 'link' ? 0 : Number(to) })
      if (out.moved) location.reload()
      else if (out.url) {
        setLink(out.url)
        setConfirm('')
        r.reload()
      }
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  const options = [{ id: 'link', label: 'Someone else’s organisation (make a link)' }, ...d.your_organisations.map((o) => ({ id: String(o.id), label: o.name }))]
  return (
    <Panel title="Move this site" help={`Give ${project.name} to another organisation, with all its data. For handing a site to a client, or moving between accounts.`}>
      <div className="px-5 py-4">
        <What s={d.summary} from={d.organisation} />
      </div>
      <Setting title="Move to">
        <PillSelect label="Move to" value={to} options={options} onChange={setTo} align="end" />
      </Setting>
      {link ? (
        <Setting title="Send this link" help="To an owner or admin of the organisation taking the site. It works once, for 7 days." stack>
          <div className="flex flex-wrap items-center gap-2">
            <Mono value={link} className="min-w-0 flex-1" />
            <Button size="sm" variant="secondary" onClick={() => del(`/api/projects/${project.id}/transfer`).then(() => (setLink(null), r.reload()))}>
              Turn off
            </Button>
          </div>
        </Setting>
      ) : (
        <Setting title="Confirm" help={`Type ${project.name} to confirm.${d.pending ? ' This makes a new link and turns off the open one.' : ''}`} stack>
          <form className="flex flex-wrap items-center gap-2" onSubmit={(e) => (e.preventDefault(), go())}>
            <Input value={confirm} onChange={(e) => setConfirm(e.target.value)} placeholder={project.name} aria-label="Site name" className="min-w-0 flex-1" autoComplete="off" spellCheck={false} />
            <Button type="submit" variant={to === 'link' ? 'secondary' : 'danger'} disabled={busy || confirm.trim().toLowerCase() !== project.name.trim().toLowerCase()}>
              {to === 'link' ? 'Make a link' : 'Move it now'}
            </Button>
          </form>
          <FormError error={err} />
        </Setting>
      )}
      {d.pending && !link && (
        <Setting title="A link is open" help={`It runs out ${new Date(d.pending.expires_at).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })}.`}>
          <Button size="sm" variant="secondary" onClick={() => del(`/api/projects/${project.id}/transfer`).then(r.reload)}>
            Turn it off
          </Button>
        </Setting>
      )}
    </Panel>
  )
}

/** /transfer/{token}: the receiving side */
export function TransferPage({ token }: { token: string }) {
  const r = useResource<{ site: string; from: string; your_organisations: { id: number; name: string }[]; summary: Summary }>(`/api/transfers/${encodeURIComponent(token)}`)
  const [to, setTo] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  if (r.loading && !r.data) return <Loading size="screen" label="Opening the link" />
  if (r.error || !r.data)
    return (
      <AuthShell k="transfer-gone" art="notfound" title="This link doesn't work" help={r.error?.message ?? 'Ask for a new one.'}>
        <Button variant="secondary" size="lg" onClick={() => navigate('/')}>
          Go to Clearlook
        </Button>
      </AuthShell>
    )
  const d = r.data
  const pick = to || String(d.your_organisations[0]?.id ?? '')
  const accept = async () => {
    setBusy(true)
    setErr(null)
    try {
      const out = await api<{ project_id: number }>(`/api/transfers/${encodeURIComponent(token)}/accept`, { to: Number(pick) })
      location.href = `/p/${out.project_id}/web`
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  return (
    <AuthShell k="transfer" art="org" title={`Take ${d.site}`} help={`${d.from} is giving this site to you, with all its data.`}>
      <div className="flex flex-col gap-4">
        <What s={d.summary} from={d.from} />
        {d.your_organisations.length ? (
          <>
            <PillSelect label="Into" value={pick} options={d.your_organisations.map((o) => ({ id: String(o.id), label: o.name }))} onChange={setTo} />
            <Button size="lg" onClick={accept} disabled={busy || !pick}>
              {busy ? 'Moving' : `Move ${d.site} here`}
            </Button>
          </>
        ) : (
          <p className="text-md text-fg-2">Only an owner or admin of an organisation can take a site. Ask yours, or open this link with that account.</p>
        )}
        <FormError error={err} />
        <Button variant="ghost" onClick={() => navigate('/')}>
          Not now
        </Button>
      </div>
    </AuthShell>
  )
}
