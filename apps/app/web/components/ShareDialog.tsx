import { useState } from 'react'
import { Code2, Lock, Trash2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { CopyButton, PillSelect } from '@platform/ui/components/product'
import { api, del, useResource, type ApiError } from '../lib/api'
import { Dialog, Field } from './Dialog'
import { EmptyState } from './EmptyState'

/* ─────────────────────────────────────────────────────────
 * SHARE THE WEB PAGE (PRD 9.12, WA-28)
 *   links    read-only, public or with a password; copy the link
 *            or the embed code; turn one off and it stops at once
 *   new      a name and an optional password, nothing else
 * ───────────────────────────────────────────────────────── */

type Share = { id: string; url: string; name: string; has_password: boolean; timezone: string; embed: string; created_at: string }

const ZONES = ['UTC', 'Africa/Lagos', 'Africa/Nairobi', 'Africa/Johannesburg', 'Europe/London', 'Europe/Berlin', 'Europe/Paris', 'America/New_York', 'America/Chicago', 'America/Los_Angeles', 'America/Sao_Paulo', 'Asia/Dubai', 'Asia/Kolkata', 'Asia/Singapore', 'Asia/Tokyo', 'Australia/Sydney']

/** the whole page in a frame; for public links also README badges and a live pill (DD-8) */
function snippets(x: Share): { label: string; code: string; preview?: string }[] {
  const out: { label: string; code: string; preview?: string }[] = [{ label: 'Embed the page', code: x.embed }]
  if (x.has_password) return out
  const u = new URL(x.url)
  const tok = u.pathname.split('/').pop() ?? ''
  const base = u.origin
  out.push(
    { label: 'Live visitors widget', code: `<iframe src="${base}/widget/${tok}" title="Live visitors" width="200" height="32" style="border:0;color-scheme:normal" loading="lazy"></iframe>` },
    { label: 'README badge, live', code: `[![Live visitors](${base}/badge/${tok}.svg)](${x.url})`, preview: `${base}/badge/${tok}.svg` },
    { label: 'README badge, 30 days', code: `[![Visitors](${base}/badge/${tok}.svg?show=visitors)](${x.url})`, preview: `${base}/badge/${tok}.svg?show=visitors` },
  )
  return out
}

export function ShareDialog({ open, projectId, onClose, title = 'Share this page' }: { open: boolean; projectId: number; onClose: () => void; title?: string }) {
  const r = useResource<{ shares: Share[] }>(open ? `/api/projects/${projectId}/shares` : null)
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [tz, setTz] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [embedFor, setEmbedFor] = useState<string | null>(null)
  const list = r.data?.shares ?? []
  const make = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${projectId}/shares`, { name, password, timezone: tz })
      setName('')
      setPassword('')
      setTz('')
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const off = async (id: string) => {
    await del(`/api/projects/${projectId}/shares/${id}`)
    r.reload()
  }
  return (
    <Dialog open={open} width={560} title={title} help="Read-only. Shows totals, never a person." onClose={onClose} footer={<Button onClick={onClose}>Done</Button>}>
      <div className="flex flex-col gap-5">
        {r.data && !list.length && <EmptyState size="inline" art="invite" title="No links yet" body="Make one below for a client, your team or a public page." />}
        {list.length > 0 && (
          <ul className="flex flex-col overflow-hidden rounded-[10px] shadow-[inset_0_0_0_1px_var(--neutral-6)]">
            {list.map((x) => (
              <li key={x.id} className="border-b border-[var(--neutral-5)] last:border-b-0">
                <div className="flex items-center gap-3 px-3.5 py-2.5">
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-1.5 text-md text-fg-1">
                      {x.name}
                      {x.has_password && <Lock className="size-3.5 text-fg-3" aria-label="Has a password" />}
                      {x.timezone && <span className="text-sm text-fg-4">{x.timezone}</span>}
                    </span>
                    <span className="block truncate font-mono text-sm text-fg-3">{x.url.replace(/^https?:\/\//, '')}</span>
                  </span>
                  <CopyButton text={x.url} label="Copy link" />
                  <button onClick={() => setEmbedFor(embedFor === x.id ? null : x.id)} aria-label="Embed code" aria-expanded={embedFor === x.id} title="Embed code" className="press flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-[var(--neutral-3)] hover-fine:text-fg-1">
                    <Code2 className="size-4" />
                  </button>
                  <button onClick={() => off(x.id)} aria-label={`Turn off ${x.name}`} title="Turn off" className="press flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-danger-soft hover-fine:text-danger-text">
                    <Trash2 className="size-4" />
                  </button>
                </div>
                {embedFor === x.id && (
                  <div className="flex flex-col gap-2.5 border-t border-[var(--neutral-5)] bg-[var(--neutral-2)] px-3.5 py-2.5">
                    {snippets(x).map((sn) => (
                      <div key={sn.label} className="flex flex-col gap-1">
                        <span className="flex items-center gap-2 text-sm text-fg-3">
                          {sn.label}
                          {sn.preview && <img src={sn.preview} alt="" className="h-5" />}
                        </span>
                        <div className="flex items-start gap-2">
                          <code className="min-w-0 flex-1 font-mono text-sm break-all text-fg-2">{sn.code}</code>
                          <CopyButton text={sn.code} label="Copy" />
                        </div>
                      </div>
                    ))}
                    {x.has_password && <p className="text-sm text-fg-4">Badges and the live widget only work on links without a password.</p>}
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
        {/* no browser autofill here: its empty suggestion box covered the timezone label */}
        <form autoComplete="off" className="flex flex-col gap-3" onSubmit={(e) => (e.preventDefault(), make())}>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Field label="Name" description="Only you see it.">
              <Input name="share-link-label" value={name} onChange={(e) => setName(e.target.value)} placeholder="For Acme's team" autoComplete="off" data-1p-ignore data-lpignore="true" data-form-type="other" />
            </Field>
            <Field label="Password" description="Optional. 8 characters or more.">
              <Input type="password" name="share-link-password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" data-1p-ignore data-lpignore="true" data-form-type="other" aria-invalid={err?.field === 'password'} />
            </Field>
          </div>
          <Field label="Times shown in" description="Optional. For a client in another timezone.">
            <PillSelect
              variant="field"
              label="Times shown in"
              value={tz}
              onChange={setTz}
              options={[{ id: '', label: 'The project’s own timezone' }, ...ZONES.map((z) => ({ id: z, label: z }))]}
            />
          </Field>
          {err && (
            <p className="text-md text-danger-text" role="alert">
              {err.message}
            </p>
          )}
          <div>
            <Button type="submit" variant="primary" disabled={busy}>
              {busy ? 'Making the link' : 'Make a link'}
            </Button>
          </div>
        </form>
      </div>
    </Dialog>
  )
}
