import { useResource } from '../lib/api'

/* the free server's per-site caps ("Your own Cloudflare" PRD 7.2): a quiet line at 80%, then
 * 7 days of totals only, then the feature pauses for this site; nothing on a self-hosted install */

type Feature = { feature: 'events' | 'errors' | 'replays'; used: number; cap: number; state: 'ok' | 'warn' | 'totals' | 'paused'; until?: string }
type Site = { project_id: number; name: string; features: Feature[] }
type Usage = { shared: boolean; sites: Site[]; upsell: string }

const WORDS: Record<Feature['feature'], string> = { events: 'product events', errors: 'errors', replays: 'replays' }
const RANK = { ok: 0, warn: 1, totals: 2, paused: 3 }
const day = (iso: string) => new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })

export function UsageBanner({ orgId, projectId }: { orgId: number; projectId: number }) {
  const r = useResource<Usage>(`/api/orgs/${orgId}/usage`)
  const u = r.data
  const site = u?.shared ? u.sites.find((s) => s.project_id === projectId) : undefined
  // the one feature closest to its cap speaks; the rest wait their turn
  const f = site?.features.filter((x) => x.state !== 'ok').sort((a, b) => RANK[b.state] - RANK[a.state] || b.used / b.cap - a.used / a.cap)[0]
  if (!u || !site || !f) return null
  const what = WORDS[f.feature]
  const pct = Math.min(100, Math.round((100 * f.used) / Math.max(1, f.cap)))
  const text =
    f.state === 'warn'
      ? `${site.name} has used ${pct}% of this month's ${f.cap.toLocaleString()} free ${what}.`
      : f.state === 'totals'
        ? `${site.name} reached its free ${what} cap. Until ${f.until ? day(f.until) : 'the week ends'} we keep counting totals, without the detail.`
        : `${capFirst(what)} are paused for ${site.name} until ${f.until ? day(f.until) : 'next month'}. Everything stored stays.`
  return (
    <div role="status" className={`border-b border-line px-4 py-2.5 text-sm text-pretty sm:px-8 ${f.state === 'warn' ? 'bg-panel text-fg-2' : 'bg-[color-mix(in_oklab,var(--warning)_14%,var(--raised))] text-fg-1'}`}>
      <div className="mx-auto flex max-w-[1120px] flex-wrap items-center gap-x-3 gap-y-1">
        <span>{text}</span>
        <a href="https://clearlook.dev/limits" className="text-fg-1 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:decoration-fg-1">
          {u.upsell}
        </a>
      </div>
    </div>
  )
}

const capFirst = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)
