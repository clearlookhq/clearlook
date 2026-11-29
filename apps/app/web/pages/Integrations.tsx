import { useState } from 'react'
import { Activity, Banknote, Bot, Plus, SearchCheck, ShieldX, Upload } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { api, del, put, useResource, type ApiError, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { CHANNEL_LOGOS, DEPLOY_LOGOS } from '../components/ChannelLogos'
import { Dialog } from '../components/Dialog'
import { FormError } from '../components/ErrorNote'
import { Connection, Mono, Panel, Pill } from '../components/SettingsKit'

/* ─────────────────────────────────────────────────────────
 * INTEGRATIONS (Databuddy PRD DD-6): one place for everything
 * Clearlook connects to, with what's connected and when it last
 * heard something.
 *   deploys  GitHub (webhook, set up here) and Vercel (marketplace);
 *            both draw deploy markers on the charts
 *   alerts   the channels set up on the Alerts page, PagerDuty too
 *   data     Search Console, revenue, AI crawlers, imports
 * ───────────────────────────────────────────────────────── */

type Item = { id: string; connected: boolean; detail?: string; last?: string; count?: number; failing?: boolean }
const ALERT_NAMES: Record<string, string> = {
  slack_webhook: 'Slack', email: 'Email', push: 'Phone', discord: 'Discord', teams: 'Microsoft Teams', google_chat: 'Google Chat',
  telegram_bot: 'Telegram', ntfy: 'ntfy', webhook: 'Webhook', pagerduty: 'PagerDuty',
}
const PROVIDERS: Record<string, string> = { paystack: 'Paystack', stripe: 'Stripe', paddle: 'Paddle', lemonsqueezy: 'Lemon Squeezy', polar: 'Polar', flutterwave: 'Flutterwave', manual: 'Added by hand' }
const IMPORTS: Record<string, string> = { ga4: 'GA4', plausible: 'Plausible', posthog: 'PostHog', mixpanel: 'Mixpanel', amplitude: 'Amplitude' }
const names = (csv: string | undefined, map: Record<string, string>) => (csv ?? '').split(',').filter(Boolean).map((x) => map[x.trim()] ?? x.trim()).join(', ')
const ago = (iso?: string) => {
  if (!iso) return ''
  const s = (Date.now() - Date.parse(iso)) / 1000
  if (s < 90) return 'just now'
  if (s < 5400) return `${Math.round(s / 60)} minutes ago`
  if (s < 129600) return `${Math.round(s / 3600)} hours ago`
  return `${Math.round(s / 86400)} days ago`
}

function GitHubSetup({ project, onDone }: { project: Project; onDone: () => void }) {
  const [hook, setHook] = useState<{ webhook_url: string; secret: string } | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const make = async () => {
    setBusy(true)
    setErr(null)
    try {
      setHook(await api(`/api/projects/${project.id}/github`, {}))
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  return (
    <Dialog
      open
      title="Deploys from GitHub"
      help="Each push to your main branch and each finished deployment shows as a marker on your charts."
      onClose={onDone}
      width={560}
      footer={hook ? <Button onClick={onDone}>Done</Button> : <Button onClick={make} disabled={busy}>Make the webhook</Button>}
    >
      {!hook ? (
        <p className="text-md text-pretty text-fg-2">Clearlook makes an address and a secret for this project. You add them to your repository on GitHub. Making them again replaces the old ones.</p>
      ) : (
        <ol className="flex flex-col gap-3 text-md text-fg-2">
          <li>1. On GitHub, open the repository, then Settings, Webhooks, Add webhook.</li>
          <li className="flex flex-col gap-1.5">
            2. Payload URL:
            <Mono value={hook.webhook_url} />
          </li>
          <li>3. Content type: application/json.</li>
          <li className="flex flex-col gap-1.5">
            4. Secret (shown this once):
            <Mono value={hook.secret} />
          </li>
          <li>5. Pick "Let me select individual events", tick Pushes and Deployment statuses, then Add webhook.</li>
        </ol>
      )}
      <FormError error={err} />
    </Dialog>
  )
}

type Health = { refused: { origin: string; n: number; last: string; muted: boolean }[]; muted: string[]; visitors_2h: number; visitors_24h: number }

/** tracking health (DD-7): visits arriving, and addresses whose events were refused */
function Tracking({ project }: { project: Project }) {
  const r = useResource<Health>(`/api/projects/${project.id}/tracking`)
  const [err, setErr] = useState<ApiError | null>(null)
  const admin = project.role === 'admin'
  const h = r.data
  if (!h) return null
  const mute = async (origin: string, muted: boolean) => {
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/tracking/muted`, { origin, muted })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const quiet = h.visitors_2h === 0 && h.visitors_24h > 24
  const host = (o: string) => o.replace(/^https?:\/\//, '').replace(/[:/].*$/, '')
  const covers = (m: string, o: string) => m === o || (m.startsWith('*.') && (host(o) === m.slice(2) || host(o).endsWith(m.slice(1))))
  // muted addresses with nothing refused under them this week (a wildcard covers its subdomains)
  const loose = h.muted.filter((m) => !h.refused.some((x) => covers(m, x.origin)))
  return (
    <Panel title="Tracking" help="Whether visits arrive, and addresses that sent events this project's key doesn't allow.">
      <Connection
        logo={<Activity className={quiet ? 'text-warning-text' : 'text-fg-2'} />}
        name="Visits"
        status={h.visitors_24h < 0 ? null : quiet ? <Pill tone="warn">None in 2 hours</Pill> : h.visitors_24h > 0 ? <Pill tone="ok">Arriving</Pill> : <Pill>None yet</Pill>}
        meta={h.visitors_24h > 0 ? `${Math.round(h.visitors_24h).toLocaleString()} visitors in the last 24 hours, ${Math.round(h.visitors_2h).toLocaleString()} in the last 2` : 'Visits show here once the script is on your site'}
      />
      {h.refused.map((x) => (
        <Connection
          key={x.origin}
          logo={<ShieldX className="text-fg-2" />}
          name={x.origin}
          status={x.muted ? <Pill>Muted</Pill> : <Pill tone="bad">Refused</Pill>}
          meta={`${x.n.toLocaleString()} ${x.n === 1 ? 'event' : 'events'} turned away this week, last ${ago(x.last)}. ${x.muted ? `Muted by ${h.muted.find((m) => covers(m, x.origin)) ?? x.origin}, so no emails about it.` : "Add it to the key's allowed origins if it's your site."}`}
          menu={
            admin && (
              <div className="flex gap-1.5">
                {!x.muted && (
                  <Button size="sm" variant="secondary" onClick={() => navigate(`/p/${project.id}/settings?tab=keys`)}>
                    Allow
                  </Button>
                )}
                <Button size="sm" variant="secondary" onClick={() => mute(x.muted ? (h.muted.find((m) => covers(m, x.origin)) ?? x.origin) : x.origin, !x.muted)}>
                  {x.muted ? 'Unmute' : 'Mute'}
                </Button>
              </div>
            )
          }
        />
      ))}
      {loose.map((m) => (
        <Connection
          key={m}
          logo={<ShieldX className="text-fg-4" />}
          name={m}
          status={<Pill>Muted</Pill>}
          meta="Nothing refused from here this week"
          menu={
            admin && (
              <Button size="sm" variant="secondary" onClick={() => mute(m, false)}>
                Unmute
              </Button>
            )
          }
        />
      ))}
      {admin && <MuteNew onMute={(o) => mute(o, true)} />}
      <div className="px-5 empty:hidden">
        <FormError error={err} />
      </div>
    </Panel>
  )
}

function MuteNew({ onMute }: { onMute: (origin: string) => void }) {
  const [v, setV] = useState('')
  return (
    <form
      className="flex flex-wrap items-center gap-2 px-5 py-3.5"
      onSubmit={(e) => {
        e.preventDefault()
        if (v.trim()) onMute(v.trim())
        setV('')
      }}
    >
      <Input value={v} onChange={(e) => setV(e.target.value)} placeholder="*.vercel.app or https://staging.example.com" aria-label="Address to mute" className="min-w-0 flex-1" spellCheck={false} autoComplete="off" />
      <Button size="sm" variant="secondary" type="submit" disabled={!v.trim()}>
        Mute
      </Button>
    </form>
  )
}

export function IntegrationsSettings({ project }: { project: Project }) {
  const r = useResource<{ items: Item[] }>(`/api/projects/${project.id}/integrations`)
  const [github, setGithub] = useState(false)
  const admin = project.role === 'admin'
  const items = r.data?.items ?? []
  const get = (id: string) => items.find((x) => x.id === id)
  const go = (section: string) => navigate(`/p/${project.id}/${section}`)
  const status = (x?: Item, failing?: boolean) => (failing ? <Pill tone="bad">Failing</Pill> : x?.connected ? <Pill tone="ok">Connected</Pill> : null)
  const gh = get('github')
  const vc = get('vercel')
  const alerts = items.filter((x) => x.id.startsWith('alerts:'))
  const data: { id: string; logo: React.ReactNode; name: string; off: string; on: (x: Item) => string; section: string }[] = [
    { id: 'search_console', logo: <SearchCheck />, name: 'Google Search Console', off: 'The searches that bring people, and what they pay', on: (x) => x.detail?.replace(/^sc-domain:/, '') || 'Pick a property', section: 'search' },
    { id: 'revenue', logo: <Banknote />, name: 'Payments', off: 'Paystack, Stripe, Paddle, Lemon Squeezy, Polar, Flutterwave', on: (x) => `${names(x.detail, PROVIDERS)}${x.last ? `, last payment event ${ago(x.last)}` : ''}`, section: 'revenue' },
    { id: 'crawlers', logo: <Bot />, name: 'AI crawlers', off: 'Your server reports the AI bots that read your pages', on: (x) => `${x.count} bots${x.last ? `, last read ${ago(x.last)}` : ''}`, section: 'agents' },
    { id: 'imports', logo: <Upload />, name: 'Imports', off: 'Bring history from GA4, Plausible, PostHog, Mixpanel or Amplitude', on: (x) => `From ${names(x.detail, IMPORTS) || 'a file'}`, section: 'data' },
  ]
  return (
    <div>
      <Tracking project={project} />
      <Panel title="Deploys" help="Deploys show as markers on your charts, so a change in traffic or errors points at the deploy behind it.">
        <Connection
          logo={DEPLOY_LOGOS.github}
          name="GitHub"
          status={status(gh)}
          meta={gh?.connected ? `${gh.detail || 'No delivery yet'}${gh.last ? `, last delivery ${ago(gh.last)}` : ''}` : 'Pushes to main and finished deployments'}
          menu={
            admin &&
            (gh?.connected ? (
              <div className="flex gap-1.5">
                <Button size="sm" variant="secondary" onClick={() => setGithub(true)}>
                  New secret
                </Button>
                <Button size="sm" variant="secondary" onClick={() => del(`/api/projects/${project.id}/github`).then(r.reload)}>
                  Disconnect
                </Button>
              </div>
            ) : (
              <Button size="sm" onClick={() => setGithub(true)}>
                Connect
              </Button>
            ))
          }
        />
        <Connection
          logo={DEPLOY_LOGOS.vercel}
          name="Vercel"
          status={status(vc)}
          meta={vc?.connected ? vc.detail : 'Deploys, plus error and log drains, from the Vercel marketplace'}
          menu={
            !vc?.connected && (
              <Button size="sm" variant="secondary" onClick={() => window.open('https://vercel.com/integrations/clearlook', '_blank', 'noopener')}>
                Add from Vercel
              </Button>
            )
          }
        />
      </Panel>
      <Panel title="Alerts" help="Where Clearlook tells you when something breaks.">
        {alerts.map((x) => {
          const kind = x.id.slice(7)
          return (
            <Connection
              key={x.id}
              logo={CHANNEL_LOGOS[kind]}
              name={ALERT_NAMES[kind] ?? kind}
              status={status(x, x.failing)}
              meta={`${x.count} ${x.count === 1 ? 'place' : 'places'}${x.last ? `, last sent ${ago(x.last)}` : ''}`}
              menu={
                <Button size="sm" variant="secondary" onClick={() => go('alerts')}>
                  Open
                </Button>
              }
            />
          )
        })}
        <Connection
          logo={<Plus className="text-fg-3" />}
          name={alerts.length ? 'Add another' : 'Add where alerts go'}
          meta="Slack, Discord, Teams, PagerDuty, Google Chat, Telegram, email, phone or a webhook"
          menu={
            <Button size="sm" variant="secondary" onClick={() => go('alerts')}>
              {alerts.length ? 'Add' : 'Set up'}
            </Button>
          }
        />
      </Panel>
      <Panel title="Data">
        {data.map((d) => {
          const x = get(d.id)
          return (
            <Connection
              key={d.id}
              logo={d.logo}
              name={d.name}
              status={status(x)}
              meta={x?.connected ? d.on(x) : d.off}
              menu={
                <Button size="sm" variant="secondary" onClick={() => go(d.section)}>
                  {x?.connected ? 'Open' : 'Set up'}
                </Button>
              }
            />
          )
        })}
      </Panel>
      {github && <GitHubSetup project={project} onDone={() => (setGithub(false), r.reload())} />}
    </div>
  )
}
