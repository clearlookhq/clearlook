import { useState } from 'react'
import { ArrowUpRight } from 'lucide-react'
import { siClaude, siGithubcopilot, siOpenai } from 'simple-icons'
import { Button } from '@platform/ui/components/primitives'
import { CopyMark, useCopy } from '@platform/ui/components/product'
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
    `Then report AI crawlers, which don't run the browser script: add a small server middleware that, for requests whose User-Agent contains one of GPTBot, ChatGPT-User, OAI-SearchBot, ClaudeBot, Claude-User, Claude-SearchBot, PerplexityBot, Perplexity-User, Applebot, CCBot, Bytespider, Amazonbot, Meta-ExternalAgent, GoogleOther or DuckAssistBot, sends POST ${b}/v1/crawl with JSON {"key": the project's write key (the public pk_ key from get_install_config), "ua": the User-Agent, "path": the request path, "ip": the visitor's IP address}. The IP is only compared with each bot's own published addresses, to tell real ones from copies, and is never stored. Send it without waiting (Next.js middleware: event.waitUntil(fetch(...)); Express: fire and forget; Cloudflare: ctx.waitUntil), ignore its errors, and never slow or change the response.`,
  uptime: () => "Then add an uptime check for the site's main address and its health endpoint with the create_monitor tool, and say which status page should show them.",
}

export function agentPrompt(base: string, setupLine: string, feature: AgentFeature) {
  return `${setupLine}\n\n${NEXT[feature](base.replace(/\/$/, ''))}`
}

const TOOL_MARK: Record<string, string> = {
  // Cursor's cube, drawn here: the icon set doesn't carry it
  cursor: 'M12 1.5 21.2 6.8v10.4L12 22.5 2.8 17.2V6.8zM4.9 7.6 12 11.8v8.4l6.9-12.6z',
  claude: siClaude.path,
  codex: siOpenai.path,
  copilot: siGithubcopilot.path,
}

export function SendToAgent({ projectId, feature, compact = false, tiles = false }: { projectId: number; feature: AgentFeature; compact?: boolean; /** four big tiles with the tools' logos, for a dialog where this is the one thing to do */ tiles?: boolean }) {
  const [prompt, setPrompt] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const { done: copied, copy: copyText } = useCopy()
  const [which, setWhich] = useState<string | null>(null)
  const done = copied ? which : null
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
    setWhich(id)
    await copyText(make(p))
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
  if (tiles)
    return (
      <div>
        <p className="mb-2.5 text-md font-medium text-fg-1">Pick your coding tool. It does the setup.</p>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          {tools.map((t) => (
            <button key={t.id} type="button" onClick={t.run} className="press flex flex-col items-center gap-2.5 rounded-[12px] bg-raised px-2 pt-5 pb-3.5 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)] transition-[box-shadow,background-color] duration-150 hover-fine:bg-[var(--neutral-2)] hover-fine:shadow-[0_0_0_1px_var(--neutral-7),0_6px_14px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.3)]">
              <svg viewBox="0 0 24 24" className="size-7" fill={t.id === 'claude' ? `#${siClaude.hex}` : 'var(--fg-1)'} aria-hidden>
                <path d={TOOL_MARK[t.id]} />
              </svg>
              <span className="text-md font-medium text-fg-1">{t.label}</span>
              <span className={`flex items-center gap-1 text-sm ${done === t.id ? 'text-positive-text' : 'text-fg-3'} [&_svg]:size-3.5`}>
                {t.id === 'cursor' ? <ArrowUpRight aria-hidden /> : <CopyMark done={done === t.id} />}
                {done === t.id ? 'Copied' : t.id === 'cursor' ? 'Open' : 'Copy'}
              </span>
            </button>
          ))}
        </div>
        <p className="mt-3 min-h-5 text-sm text-fg-3" aria-live="polite">
          {done ? (done === 'copilot' ? 'Copied. Paste it into Copilot Chat.' : 'Copied. Paste it into your terminal.') : ''}
        </p>
        <FormError error={err} />
      </div>
    )
  return (
    <div className="flex flex-col items-center gap-2.5">
      <p className={`${compact ? 'text-xs' : 'text-sm'} text-fg-3`}>Send to your coding agent</p>
      <div className="flex flex-wrap justify-center gap-1.5">
        {tools.map((t) => (
          <Button key={t.id} size="sm" variant="secondary" leading={t.id === 'cursor' ? <ArrowUpRight aria-hidden /> : <CopyMark done={done === t.id} />} onClick={t.run}>
            {t.label}
          </Button>
        ))}
      </div>
      {/* the note keeps its line so the buttons never jump */}
      <p className="h-4 text-xs text-fg-4" aria-live="polite">{done && done !== 'cursor' ? (done === 'copilot' ? 'Copied. Paste it into Copilot Chat.' : 'Copied. Paste it into your terminal.') : ''}</p>
      <FormError error={err} />
    </div>
  )
}
