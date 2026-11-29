import { useState } from 'react'
import { Globe2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Radio } from '@platform/ui/components/controls'
import { api, useResource, type ApiError } from '../lib/api'
import { AuthShell } from './Auth'
import { FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'

/* ─────────────────────────────────────────────────────────
 * /connect/site (PRD 34.3, RP-17): a site plugin (WordPress)
 * opens this in a popup. Pick the project, or make one for the
 * site, then Approve: the plugin gets the key by itself, so
 * nobody copies or pastes anything.
 * ───────────────────────────────────────────────────────── */

type Proj = { id: number; name: string; team: string; site_url: string; match: boolean }
type Ask = { app: string; app_name: string; site: string; host: string; shop: boolean; projects: Proj[]; orgs: { id: number; name: string }[] }

export function SiteConnectPage({ search }: { search: string }) {
  const q = new URLSearchParams(search)
  const r = useResource<Ask>(`/api/site-connect?${q.toString()}`)
  const [pick, setPick] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  if (r.error)
    return (
      <AuthShell k="err" title="This site cannot connect" help={r.error.message}>
        <p className="text-sm text-fg-3">Close this window and click Connect in WordPress again.</p>
      </AuthShell>
    )
  if (!r.data) return <Loading size="screen" label="Checking the site" />
  const a = r.data
  const teams = new Set(a.projects.map((p) => p.team)).size > 1 || a.orgs.length > 1
  const options = [
    ...a.projects.map((p) => ({ id: `p${p.id}`, label: p.name, hint: [p.match ? 'This site' : '', teams ? p.team : ''].filter(Boolean).join(' · ') || undefined })),
    ...a.orgs.map((o) => ({ id: `o${o.id}`, label: `New project for ${a.host}`, hint: teams ? o.name : undefined })),
  ]
  // the site's own project if there is one, else a new project for it
  const fallback = a.projects.find((p) => p.match) ? `p${a.projects.find((p) => p.match)!.id}` : a.orgs.length ? `o${a.orgs[0].id}` : options[0]?.id
  const chosen = pick ?? fallback ?? null
  const answer = async (approve: boolean) => {
    setBusy(true)
    setErr(null)
    try {
      const body = !approve ? { approve } : chosen?.startsWith('p') ? { approve, project_id: Number(chosen.slice(1)) } : { approve, org_id: Number(chosen!.slice(1)) }
      const res = await api<{ redirect: string }>(`/api/site-connect?${q.toString()}`, body)
      window.location.href = res.redirect
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  return (
    <AuthShell k="ask" title={`Connect ${a.host}`} help={`${a.app_name} will add tracking to this site. You can disconnect it from ${a.app_name} any time.`}>
      <form onSubmit={(e) => (e.preventDefault(), answer(true))} className="flex flex-col gap-6">
        <div className="flex items-start gap-2.5 rounded-[10px] bg-[var(--neutral-2)] px-3 py-2.5 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          <Globe2 className="mt-0.5 size-4 shrink-0 text-fg-3" />
          <p className="min-w-0 text-sm text-pretty break-words text-fg-2">
            Only approve if you just clicked Connect on <span className="font-medium text-fg-1">{a.site.replace(/^https?:\/\//, '')}</span>. It can send visits{a.shop ? ' and orders' : ''}, never read your data.
          </p>
        </div>
        {options.length === 0 ? (
          <p className="text-sm text-pretty text-fg-3">You need to be an admin of a project, or of a team, to connect a site. Ask an admin to connect it, or to make you one.</p>
        ) : (
          <fieldset>
            <legend className="mb-2.5 text-md font-medium text-fg-1">Send its visits to</legend>
            {/* a long list scrolls, so Approve stays in view in the popup */}
            <div className="-mx-1 flex max-h-[232px] flex-col gap-2.5 overflow-y-auto px-1 py-0.5 [scrollbar-width:thin]">
              {options.map((o) => (
                <Radio key={o.id} name="target" label={o.label} hint={o.hint} checked={chosen === o.id} onChange={() => setPick(o.id)} />
              ))}
            </div>
          </fieldset>
        )}
        <FormError error={err} />
        <div className="flex gap-2">
          <Button type="button" size="lg" variant="ghost" className="flex-1" disabled={busy} onClick={() => answer(false)}>
            Cancel
          </Button>
          <Button type="submit" size="lg" variant="primary" className="flex-1" disabled={busy || !chosen}>
            {busy ? 'Connecting' : 'Approve'}
          </Button>
        </div>
      </form>
    </AuthShell>
  )
}
