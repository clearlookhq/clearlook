import { useEffect, useState } from 'react'
import { Loading } from '../components/Loading'
import { Lock } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { api, ShareContext, type ApiError, type Project } from '../lib/api'
import { Mark } from '../Mark'
import { AuthShell } from './Auth'
import { Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { WebPage } from './Web'

/* ─────────────────────────────────────────────────────────
 * A SHARED WEB PAGE (/share/{token}, PRD 9.12)
 *   the same Web page, read-only, its questions going through the
 *   link; a password first when the link has one; ?embed=1 drops
 *   the header for an iframe
 * ───────────────────────────────────────────────────────── */

type Info = { needs_password: boolean; project?: { id: number; name: string; timezone: string } }

export function Shared({ token }: { token: string }) {
  const [info, setInfo] = useState<Info | null>(null)
  const [missing, setMissing] = useState(false)
  const [password, setPassword] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const embed = new URLSearchParams(location.search).get('embed') === '1'
  const load = () =>
    api<Info>(`/api/share/${encodeURIComponent(token)}`)
      .then(setInfo)
      .catch(() => setMissing(true))
  useEffect(() => {
    load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token])

  if (missing)
    return (
      <div className="flex min-h-dvh items-center justify-center bg-raised">
        <EmptyState art="notfound" title="This link is turned off" body="Ask whoever shared it for a new one." />
      </div>
    )
  if (!info)
    return (
      <Loading size="screen" label="Opening the shared page" />
    )
  if (info.needs_password || !info.project)
    return (
      <AuthShell k="share" title="Shared analytics" help="This page needs a password.">
        <form
          className="flex flex-col gap-5"
          onSubmit={async (e) => {
            e.preventDefault()
            setBusy(true)
            setErr(null)
            try {
              await api(`/api/share/${encodeURIComponent(token)}/unlock`, { password })
              await load()
            } catch (x) {
              setErr(x as ApiError)
            } finally {
              setBusy(false)
            }
          }}
        >
          <Field label="Password">
            <Input inputSize="lg" type="password" leading={<Lock />} value={password} onChange={(e) => setPassword(e.target.value)} autoFocus autoComplete="current-password" aria-invalid={!!err} />
          </Field>
          {err && (
            <p className="text-md text-danger-text" role="alert">
              {err.message}
            </p>
          )}
          <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!password || busy}>
            {busy ? 'Opening' : 'Open'}
          </Button>
        </form>
      </AuthShell>
    )
  const project: Project = { id: info.project.id, name: info.project.name, timezone: info.project.timezone, trackingMode: 'consent_free', org: '', orgId: 0, keyPrefix: null, role: 'viewer' }
  return (
    <ShareContext.Provider value={token}>
      <div className="min-h-dvh bg-panel">
        {!embed && (
          <header className="mx-auto flex max-w-[1120px] items-center gap-3 px-4 pt-6 sm:px-8">
            <Mark size={26} />
            <span className="text-md text-fg-1">{project.name}</span>
            <span className="text-sm text-fg-4">Shared, read-only</span>
          </header>
        )}
        <WebPage project={project} />
      </div>
    </ShareContext.Provider>
  )
}
