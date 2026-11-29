import { useEffect, useRef, useState } from 'react'
import { Button } from '@platform/ui/components/primitives'
import { Checkbox } from '@platform/ui/components/controls'
import { api, type ApiError } from '../lib/api'
import { AuthShell } from './Auth'
import { FormError } from '../components/ErrorNote'

/* Adding Clearlook from Vercel (go-to-market PRD 8.1). Vercel sends people here with a one-time
 * code; after sign-in, the code becomes a connection, they link each Vercel project to a Clearlook
 * project (guessed by name), and Clearlook writes the public key and DSN into those projects. Then
 * back to Vercel, which closes the install.
 * logsOnly: "Clearlook Logs", the drains-only integration for Vercel Pro (/integrations/vercel-logs).
 * The same steps, but linking turns on the log and trace drains and writes no environment variables. */

type Got = { configuration_id: string; vercel_projects: { id: string; name: string }[]; projects: { id: number; name: string }[] }

const norm = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, '')

export function VercelInstallPage({ search, logsOnly = false }: { search: string; logsOnly?: boolean }) {
  const q = new URLSearchParams(search)
  const base = logsOnly ? '/api/integrations/vercel-logs' : '/api/integrations/vercel'
  const [got, setGot] = useState<Got | null>(null)
  const [pick, setPick] = useState<Record<string, string>>({})
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<string[] | null>(null)
  // optional drains (off by default: Vercel bills them to the user's team)
  const [logs, setLogs] = useState(logsOnly)
  const [traces, setTraces] = useState(logsOnly)
  const [drains, setDrains] = useState<{ project: string; kind: string; said: string }[]>([])
  const once = useRef(false)
  const next = q.get('next') ?? ''
  const back = () => {
    // only ever back to Vercel
    try {
      const u = new URL(next)
      if (u.protocol === 'https:' && (u.hostname === 'vercel.com' || u.hostname.endsWith('.vercel.com'))) return location.assign(u.href)
    } catch {}
    location.assign('/')
  }
  useEffect(() => {
    if (once.current) return
    once.current = true
    api<Got>(`${base}/install`, { code: q.get('code'), configurationId: q.get('configurationId'), teamId: q.get('teamId') })
      .then((g) => {
        setGot(g)
        const guess: Record<string, string> = {}
        for (const v of g.vercel_projects) {
          const m = g.projects.find((p) => norm(p.name).includes(norm(v.name)) || norm(v.name).includes(norm(p.name)))
          if (m) guess[v.id] = String(m.id)
        }
        setPick(guess)
      })
      .catch((e) => setErr(e as ApiError))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  const save = async () => {
    if (!got) return
    setBusy(true)
    setErr(null)
    try {
      const links = got.vercel_projects.filter((v) => pick[v.id]).map((v) => ({ vercel_project_id: v.id, vercel_project: v.name, project_id: Number(pick[v.id]) }))
      const out = await api<{ linked: { vercel_project: string; env: string[] | null; drains?: Record<string, string> }[] }>(`${base}/links`, { configuration_id: got.configuration_id, links, logs, traces })
      setDrains(out.linked.flatMap((l) => Object.entries(l.drains ?? {}).map(([kind, said]) => ({ project: l.vercel_project, kind, said }))))
      setDone(out.linked.map((l) => l.vercel_project))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  if (done)
    return (
      <AuthShell
        k="vercel-done"
        art="key"
        title={logsOnly ? 'Vercel logs are connected' : 'Vercel is connected'}
        help={
          logsOnly
            ? `Server logs${traces ? ' and traces' : ''} from ${done.join(', ')} now go to Clearlook, kept 14 days and linked to errors.`
            : `Every deploy of ${done.join(', ')} now shows in Clearlook as a release. The public key and DSN are in those projects' environment variables; redeploy once to use them.`
        }
      >
        {drains.length > 0 && (
          <ul className="mb-3 flex flex-col gap-1.5 text-md">
            {drains.map((d) => (
              <li key={d.project + d.kind} className="text-pretty text-fg-2">
                <span className="text-fg-1">{d.project}, {d.kind}:</span> {d.said === 'on' ? 'on, sending to Clearlook.' : d.said}
              </li>
            ))}
          </ul>
        )}
        {drains.some((d) => d.said !== 'on') && (
          <p className="mb-3 text-sm text-pretty text-fg-3">
            To add one by hand: in Vercel, Team Settings › Drains › Add, send to {location.origin}/v1/{drains.find((d) => d.said !== 'on')!.kind} with the header Authorization: Bearer and your write key.
          </p>
        )}
        <Button variant="primary" size="lg" className="w-full" onClick={back}>
          Back to Vercel
        </Button>
      </AuthShell>
    )
  return (
    <AuthShell
      k="vercel"
      art="key"
      title={logsOnly ? 'Connect Vercel logs' : 'Connect Vercel'}
      help={
        logsOnly
          ? "Pick the Clearlook project for each Vercel project. Its server logs and traces go to Clearlook through Vercel's drains."
          : "Pick the Clearlook project for each Vercel project. Its deploys become releases, and its public key and DSN go into the project's environment variables."
      }
    >
      {!got && !err && <p className="text-md text-fg-3">Connecting to Vercel…</p>}
      {got && !got.projects.length && <p className="text-md text-pretty text-fg-2">Add your site in Clearlook first, then come back to this page from Vercel.</p>}
      {got && got.projects.length > 0 && (
        <div className="flex flex-col gap-3">
          {got.vercel_projects.map((v) => (
            <label key={v.id} className="flex items-center justify-between gap-3 text-md">
              <span className="min-w-0 truncate text-fg-1">{v.name}</span>
              <select
                value={pick[v.id] ?? ''}
                onChange={(e) => setPick({ ...pick, [v.id]: e.target.value })}
                aria-label={`Clearlook project for ${v.name}`}
                className="h-9 max-w-[55%] rounded-[8px] bg-raised px-2 text-[16px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] sm:text-md"
              >
                <option value="">Don't link</option>
                {got.projects.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </label>
          ))}
          {logsOnly ? (
            <div className="mt-2 flex flex-col gap-2 border-t border-[var(--neutral-4)] pt-3">
              <Checkbox checked={logs} onChange={(e) => setLogs(e.target.checked)} label={<span className="text-md text-fg-1">Send server logs to Clearlook</span>} />
              <Checkbox checked={traces} onChange={(e) => setTraces(e.target.checked)} label={<span className="text-md text-fg-1">Send traces to Clearlook</span>} />
              <p className="text-sm text-pretty text-fg-3">Vercel bills drains to your team. Logs are kept 14 days and linked to errors.</p>
            </div>
          ) : (
            <p className="mt-2 border-t border-[var(--neutral-4)] pt-3 text-sm text-pretty text-fg-3">
              Server logs and traces: on Vercel Pro, add{' '}
              <a href="https://vercel.com/integrations/clearlook-logs" className="text-fg-1 underline underline-offset-2">
                Clearlook Logs
              </a>{' '}
              too.
            </p>
          )}
          <Button variant="primary" size="lg" className="mt-2 w-full" disabled={busy || !Object.values(pick).some(Boolean) || (logsOnly && !logs && !traces)} onClick={save}>
            {busy ? 'Linking' : 'Link and finish'}
          </Button>
        </div>
      )}
      <FormError error={err} />
    </AuthShell>
  )
}
