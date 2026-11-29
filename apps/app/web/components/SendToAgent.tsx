import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, type ApiError } from '../lib/api'
import { FormError } from './ErrorNote'

/* ─────────────────────────────────────────────────────────
 * SEND TO YOUR CODING AGENT (Databuddy PRD DD-3)
 *   On every empty setup page: one prompt that sets the whole thing
 *   up for that feature. It carries a one-time setup code (this
 *   project and its keys, nothing secret in chat) and points the
 *   agent at /setup.md, then says what this page needs.
 *   Cursor opens with the prompt filled in; Claude Code and Codex
 *   get a command to paste; Copilot and the rest, the prompt.
 * ───────────────────────────────────────────────────────── */

export type AgentFeature = 'events' | 'replays' | 'revenue' | 'errors' | 'heatmaps' | 'uptime' | 'crawlers'

const NEXT: Record<AgentFeature, (base: string) => string> = {
  events: (b) => `Then add custom events for the three or four moments that matter in this app (sign up, start a trial, pay, invite) with window.clearlook.capture('name', { ... }), and call window.clearlook.identify(userId) once someone signs in, as ${b}/SKILL.md describes. Make each of those events a goal with the create_goal tool.`,
  replays: () =>
    "Then make sure session replays can record: don't load the script with data-replay=\"false\"; if the site has a cookie banner, call window.clearlook.setConsent('granted') when the visitor accepts (replays only record with consent); and add data-replay-mask to any element that shows private data (account numbers, addresses, messages).",
  revenue: () =>
    "Then tie payments to visits: where the app starts a checkout in its own code, read the ids with window.clearlook.checkout() and pass them to the payment provider (Paystack metadata, Stripe client_reference_id and metadata, Paddle custom_data, Lemon Squeezy checkout_data.custom, Polar metadata, Flutterwave meta). Never block or delay checkout if Clearlook isn't loaded.",
  errors: (b) => `Then make sure errors arrive: follow the error capture step of the setup, and upload source maps on each build as ${b}/SKILL.md describes, so stack traces show the real files.`,
  heatmaps: () => 'Then check the script loads on every page people click on: heatmaps need nothing else.',
  crawlers: (b) =>
    `Then report AI crawlers, which don't run the browser script: add a small server middleware that, for requests whose User-Agent contains one of GPTBot, ChatGPT-User, OAI-SearchBot, ClaudeBot, Claude-User, Claude-SearchBot, PerplexityBot, Perplexity-User, Applebot, CCBot, Bytespider, Amazonbot, Meta-ExternalAgent, GoogleOther or DuckAssistBot, sends POST ${b}/v1/crawl with JSON {"key": the project's write key (the public pk_ key from get_install_config), "ua": the User-Agent, "path": the request path}. Send it without waiting (Next.js middleware: event.waitUntil(fetch(...)); Express: fire and forget; Cloudflare: ctx.waitUntil), ignore its errors, and never slow or change the response.`,
  uptime: () => "Then add an uptime check for the site's main address and its health endpoint with the create_monitor tool, and say which status page should show them.",
}

export function agentPrompt(base: string, setupLine: string, feature: AgentFeature) {
  return `${setupLine}\n\n${NEXT[feature](base.replace(/\/$/, ''))}`
}

export function SendToAgent({ projectId, feature, compact = false }: { projectId: number; feature: AgentFeature; compact?: boolean }) {
  const [prompt, setPrompt] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [done, setDone] = useState<string | null>(null)
  const get = async () => {
    if (prompt) return prompt
    try {
      const r = await api<{ prompt: string }>(`/api/projects/${projectId}/setup-code`, {})
      const p = agentPrompt(location.origin, r.prompt, feature)
      setPrompt(p)
      return p
    } catch (e) {
      setErr(e as ApiError)
      return null
    }
  }
  const copy = async (id: string, make: (p: string) => string) => {
    const p = await get()
    if (!p) return
    navigator.clipboard?.writeText(make(p))
    setDone(id)
    setTimeout(() => setDone(null), 1600)
  }
  const shell = (p: string) => p.replace(/'/g, "'\\''")
  const tools: { id: string; label: string; run: () => void }[] = [
    {
      id: 'cursor',
      label: 'Cursor',
      run: async () => {
        const p = await get()
        if (p) location.href = `cursor://anysphere.cursor-deeplink/prompt?text=${encodeURIComponent(p)}`
      },
    },
    { id: 'claude', label: 'Claude Code', run: () => copy('claude', (p) => `claude '${shell(p)}'`) },
    { id: 'codex', label: 'Codex', run: () => copy('codex', (p) => `codex '${shell(p)}'`) },
    { id: 'copilot', label: 'Copilot', run: () => copy('copilot', (p) => p) },
  ]
  return (
    <div className={`flex flex-col items-center gap-2 ${compact ? '' : 'mt-1'}`}>
      <p className="text-sm text-fg-3">Send to your coding agent</p>
      <div className="flex flex-wrap justify-center gap-1.5">
        {tools.map((t) => (
          <Button key={t.id} size="sm" variant="secondary" onClick={t.run}>
            {done === t.id ? <Check className="size-4" aria-hidden /> : t.id === 'cursor' ? null : <Copy className="size-4" aria-hidden />} {t.label}
          </Button>
        ))}
      </div>
      {done && done !== 'cursor' && <p className="text-xs text-fg-4">{done === 'copilot' ? 'Copied: paste it into Copilot Chat.' : 'Copied: paste it into your terminal.'}</p>}
      <FormError error={err} />
    </div>
  )
}
