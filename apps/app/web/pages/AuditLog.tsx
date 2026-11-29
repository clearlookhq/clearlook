import { useEffect, useState } from 'react'
import { Button } from '@platform/ui/components/primitives'
import { api, type ApiError } from '../lib/api'
import { FormError } from '../components/ErrorNote'
import { Panel } from '../components/SettingsKit'

/* ─────────────────────────────────────────────────────────
 * AUDIT LOG (Databuddy parity): what happened in this
 * organisation, newest first, 100 at a time. Owners and admins.
 * The log can't be edited or deleted, from here or anywhere.
 * ───────────────────────────────────────────────────────── */

type Entry = { id: number; at: string; action: string; email?: string; name?: string; detail: Record<string, unknown> }

/** "revenue_connected" as "Revenue connected" */
const words = (a: string) => {
  const s = a.replace(/_/g, ' ').replace(/\bmfa\b/i, 'two-step').replace(/\bsso\b/i, 'SSO').replace(/\bapi\b/i, 'API').replace(/\bgithub\b/i, 'GitHub').replace(/\bmcp\b/i, 'MCP')
  return s.charAt(0).toUpperCase() + s.slice(1)
}
const HIDE = new Set(['project_id', 'organisation_id', 'from_org', 'to_org', 'by', 'key_id', 'user'])

export function AuditLogSettings({ orgId, tz }: { orgId: number; tz: string }) {
  const [list, setList] = useState<Entry[]>([])
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(true)
  const [err, setErr] = useState<ApiError | null>(null)
  const load = async (before?: number) => {
    setBusy(true)
    try {
      const r = await api<{ entries: Entry[]; more: boolean }>(`/api/orgs/${orgId}/audit${before ? `?before=${before}` : ''}`)
      setList((l) => (before ? [...l, ...r.entries] : r.entries))
      setMore(r.more)
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  useEffect(() => {
    load()
  }, [orgId])
  const when = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz })
  return (
    <Panel title="Activity" help="Sign-ins, keys, connections, members and settings, for everything in this organisation. Kept on the server and copied off it every hour; nobody can edit it.">
      {!busy && !list.length && !err && <p className="px-5 py-4 text-md text-fg-3">Nothing recorded yet.</p>}
      {list.map((e) => {
        const extra = Object.entries(e.detail ?? {}).filter(([k, v]) => !HIDE.has(k) && v !== '' && v != null)
        return (
          <div key={e.id} className="grid gap-1 px-5 py-3 sm:grid-cols-[130px_minmax(0,1fr)] sm:gap-4">
            <span className="tabular text-sm text-fg-4">{when.format(new Date(e.at))}</span>
            <span className="min-w-0">
              <span className="text-md text-fg-1">{words(e.action)}</span>
              {(e.name || e.email) && <span className="text-md text-fg-3"> by {e.name || e.email}</span>}
              {extra.length > 0 && (
                <span className="mt-0.5 block truncate text-sm text-fg-4">
                  {extra.map(([k, v]) => `${k.replace(/_/g, ' ')}: ${typeof v === 'object' ? JSON.stringify(v) : String(v)}`).join(' · ')}
                </span>
              )}
            </span>
          </div>
        )
      })}
      {(more || err) && (
        <div className="flex items-center gap-3 px-5 py-3">
          {more && (
            <Button size="sm" variant="secondary" disabled={busy} onClick={() => load(list.at(-1)?.id)}>
              {busy ? 'Loading' : 'Show older'}
            </Button>
          )}
          <FormError error={err} />
        </div>
      )}
    </Panel>
  )
}
