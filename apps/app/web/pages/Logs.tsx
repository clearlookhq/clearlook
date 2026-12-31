import { useEffect, useState } from 'react'
import { Input, Switch } from '@platform/ui/components/controls'
import { TextTabs } from '@platform/ui/components/product'
import { useResource, type Project } from '../lib/api'
import { setParams, useLocation } from '../lib/router'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { CopyField } from '../components/CopyField'

/* ─────────────────────────────────────────────────────────
 * LOGS (go-to-market PRD 7.2): server log lines from a Vercel
 * log drain or an OpenTelemetry SDK, newest first. Filters
 * live in the address (?q, ?level, ?min_status, ?path, ?trace_id)
 * so an investigation's evidence link opens the right lines.
 * A line opens to its request, trace and details.
 * ───────────────────────────────────────────────────────── */

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'

type Line = {
  ts: string
  level: string
  source?: string
  message: string
  method?: string
  path?: string
  status?: number
  request_id?: string
  trace_id?: string
  deployment_id?: string
  service?: string
  attrs?: Record<string, string>
}

const DOT: Record<string, string> = { error: 'var(--danger)', fatal: 'var(--danger)', warning: 'var(--warning)', info: 'var(--neutral-8)', debug: 'var(--neutral-6)' }

export function LogsPage({ project }: { project: Project }) {
  const { search } = useLocation()
  const p = new URLSearchParams(search)
  const [text, setText] = useState(p.get('q') ?? '')
  // the search box writes to the address after a short pause
  useEffect(() => {
    const t = setTimeout(() => setParams({ q: text || null }), 300)
    return () => clearTimeout(t)
  }, [text])
  const level = p.get('level') ?? ''
  const fiveXX = p.get('min_status') === '500'
  const q = new URLSearchParams()
  for (const k of ['q', 'level', 'min_status', 'path', 'trace_id', 'request_id']) if (p.get(k)) q.set(k, p.get(k)!)
  q.set('limit', '200')
  const r = useResource<{ logs: Line[]; keep_days: number }>(`/api/projects/${project.id}/logs?${q}`)
  const [open, setOpen] = useState<number | null>(null)
  const filtered = ['q', 'level', 'min_status', 'path', 'trace_id', 'request_id'].some((k) => p.get(k))

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Logs</h1>
          <p className="mt-0.5 text-md text-fg-3">Server log lines from the last day, newest first. Kept {r.data?.keep_days ?? 14} days.</p>
        </div>
      </header>
      <div className={`${COLUMN} mt-5 flex flex-wrap items-center gap-3`}>
        <div className="w-full max-w-[320px]">
          <Input value={text} onChange={(e) => setText(e.target.value)} placeholder="Search messages" aria-label="Search messages" />
        </div>
        <TextTabs
          value={level || 'all'}
          onChange={(v) => setParams({ level: v === 'all' ? null : v })}
          items={[
            { id: 'all', label: 'All' },
            { id: 'error', label: 'Errors' },
            { id: 'warning', label: 'Warnings' },
          ]}
        />
        <label className="flex items-center gap-2 text-base text-fg-2">
          <Switch size="sm" checked={fiveXX} onChange={(e) => setParams({ min_status: e.target.checked ? '500' : null })} aria-label="Only server errors" />
          <span className="select-none">Only server errors (5xx)</span>
        </label>
        {(p.get('path') || p.get('trace_id') || p.get('request_id')) && (
          <button onClick={() => setParams({ path: null, trace_id: null, request_id: null })} className="rounded-full px-2.5 py-1 text-sm text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-5)] hover-fine:bg-hover">
            {p.get('path') ? `Path ${p.get('path')}` : p.get('trace_id') ? 'One trace' : 'One request'} ×
          </button>
        )}
      </div>

      <div className={`${COLUMN} mt-4`}>
        {r.error && <ErrorNote error={r.error} onRetry={r.reload} />}
        {!r.data && !r.error && <Loading label="Loading logs" />}
        {r.data && !r.data.logs.length && (filtered ? <EmptyState art="search" title="No lines match" body="Try fewer filters." /> : <NoLogs />)}
        {r.data && r.data.logs.length > 0 && (
          <ul className="overflow-hidden rounded-[12px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            {r.data.logs.map((l, i) => (
              <li key={i} className="border-b border-[var(--neutral-4)] last:border-b-0">
                <button onClick={() => setOpen(open === i ? null : i)} aria-expanded={open === i} className="flex w-full items-center gap-3 px-3.5 py-2 text-left font-mono text-[12px] hover-fine:bg-hover">
                  <span className="size-2 shrink-0 rounded-full" style={{ background: DOT[l.level] ?? DOT.info }} aria-label={l.level} />
                  <span className="tabular shrink-0 text-fg-4">{new Date(l.ts).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit' })}</span>
                  {l.status != null && <span className={`tabular shrink-0 ${l.status >= 500 ? 'text-[var(--danger)]' : l.status >= 400 ? 'text-[var(--warning)]' : 'text-fg-3'}`}>{l.status}</span>}
                  {l.path && <span className="max-w-[260px] shrink-0 truncate text-fg-2">{l.method ? `${l.method} ` : ''}{l.path}</span>}
                  <span className="min-w-0 flex-1 truncate text-fg-1">{l.message}</span>
                </button>
                {open === i && (
                  <div className="flex flex-col gap-2 bg-[var(--neutral-2)] px-3.5 py-3 text-sm">
                    {l.message && <pre className="font-mono text-[12px] whitespace-pre-wrap text-fg-1">{l.message}</pre>}
                    <dl className="grid grid-cols-[140px_1fr] gap-x-3 gap-y-1 text-fg-3">
                      {[
                        ['When', new Date(l.ts).toLocaleString()],
                        ['Source', l.source],
                        ['Service', l.service],
                        ['Deployment', l.deployment_id],
                        ['Request', l.request_id],
                        ...Object.entries(l.attrs ?? {}),
                      ]
                        .filter(([, v]) => v)
                        .map(([k, v]) => (
                          <div key={k} className="contents">
                            <dt>{k}</dt>
                            <dd className="truncate font-mono text-[12px] text-fg-2">{v}</dd>
                          </div>
                        ))}
                    </dl>
                    <div className="flex gap-3">
                      {l.trace_id && <button className="text-fg-2 underline-offset-2 hover-fine:underline" onClick={() => setParams({ trace_id: l.trace_id!, q: null, level: null, min_status: null, path: null })}>Every line in this trace</button>}
                      {l.request_id && <button className="text-fg-2 underline-offset-2 hover-fine:underline" onClick={() => setParams({ request_id: l.request_id!, q: null, level: null, min_status: null, path: null })}>Every line in this request</button>}
                    </div>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

/** no lines at all: the two ways to send them, each with what to paste */
function NoLogs() {
  const host = location.origin.replace(':5180', ':8100')
  return (
    <div className="mx-auto max-w-[600px] pb-6">
      <EmptyState art="activity" title="No server logs yet" body="Send them from a Vercel drain or any OpenTelemetry SDK. Each line links to its errors by trace." />
      <div className="-mt-4 flex flex-col gap-4">
        <CopyField label="Vercel drain" text={`${host}/v1/logs`} hint="Turn on logs in the Clearlook integration, or add a drain to this address yourself. Vercel bills drains to your team." />
        <CopyField label="OpenTelemetry endpoint" text={host} hint="Point the OTLP/HTTP exporter here. It adds /v1/logs and /v1/traces." />
        <CopyField label="Header for both" text="Authorization: Bearer <your write key>" hint="The write key is in Settings › Connect your site." />
        <p className="text-sm text-pretty text-fg-4">IP addresses are never kept. Lines count toward your team's monthly event limit.</p>
      </div>
    </div>
  )
}
