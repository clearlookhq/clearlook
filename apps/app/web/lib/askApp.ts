import { api } from './api'

/* ─────────────────────────────────────────────────────────
 * ASK IN YOUR OWN AI APP (Databuddy PRD AK-1, AK-3)
 *   Clearlook holds no model keys: a question typed in Clearlook
 *   opens the person's own AI app (Claude, ChatGPT, Cursor) with
 *   the question and the project filled in. That app answers with
 *   Clearlook's MCP tools, so the numbers match everywhere.
 *   The app picked last is remembered (this browser only); the
 *   first time, the one already connected to Clearlook wins.
 * ───────────────────────────────────────────────────────── */

// Ask is off for now (decided 30 Nov 2026): the top-bar button, the panel, Ask about this on
// cards, Ask in ⌘K and the box on Insights all hide. Set true to bring every one back.
export const ASK_ON = false

export type AskApp = 'claude' | 'chatgpt' | 'cursor'

export const ASK_APPS: { id: AskApp; label: string; open: (prompt: string) => string }[] = [
  { id: 'claude', label: 'Claude', open: (p) => `https://claude.ai/new?q=${encodeURIComponent(p)}` },
  { id: 'chatgpt', label: 'ChatGPT', open: (p) => `https://chatgpt.com/?q=${encodeURIComponent(p)}` },
  { id: 'cursor', label: 'Cursor', open: (p) => `cursor://anysphere.cursor-deeplink/prompt?text=${encodeURIComponent(p)}` },
]

/** the words sent to the AI app: the project by name and id, the question, how to answer */
export function askPrompt(project: { id: number; name?: string }, question: string, context?: string) {
  const where = project.name ? `the project "${project.name}" (id ${project.id})` : `the project with id ${project.id}`
  return `In Clearlook, for ${where}: ${context ? `${context}. ` : ''}${question.trim()}\n\nUse the Clearlook tools. Give each number with its date range and its Clearlook link, and say when the data is incomplete.`
}

type Conn = { name: string; host: string }
let conns: Promise<Conn[]> | null = null
/** AI apps connected to Clearlook by this person (empty when none, or when it can't be read) */
export function connectedApps(): Promise<Conn[]> {
  conns ??= api<{ connections: Conn[] }>('/api/ai/connections')
    .then((r) => r.connections ?? [])
    .catch(() => ((conns = null), []))
  return conns
}

const KEY = 'ask.app'
export function rememberedApp(): AskApp | null {
  try {
    const v = localStorage.getItem(KEY)
    return ASK_APPS.some((a) => a.id === v) ? (v as AskApp) : null
  } catch {
    return null
  }
}
export function rememberApp(a: AskApp) {
  try {
    localStorage.setItem(KEY, a)
  } catch {
    /* private window: picked again next time */
  }
}

/** which app a connection is, from its name or host */
export function appOf(c: Conn): AskApp | null {
  const s = `${c.name} ${c.host}`.toLowerCase()
  if (s.includes('claude') || s.includes('anthropic')) return 'claude'
  if (s.includes('chatgpt') || s.includes('openai')) return 'chatgpt'
  if (s.includes('cursor')) return 'cursor'
  return null
}

export function openAsk(app: AskApp, prompt: string) {
  const a = ASK_APPS.find((x) => x.id === app)!
  rememberApp(app)
  const url = a.open(prompt)
  if (url.startsWith('https:')) window.open(url, '_blank', 'noopener,noreferrer')
  else location.href = url
}
