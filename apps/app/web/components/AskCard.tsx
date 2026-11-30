import { Sparkles } from 'lucide-react'
import { useLocation } from '../lib/router'
import { askAbout } from './AskPanel'
import { ASK_ON } from '../lib/askApp'

/* ─────────────────────────────────────────────────────────
 * ASK ABOUT THIS (Databuddy PRD DD-5)
 *   A small sparkle in every card's header opens Ask with that card
 *   as the question's context and starters for it. The person's own
 *   AI app answers (Claude, ChatGPT, Cursor over MCP), or the
 *   server's model where the operator set one. No keys, no credits.
 * ───────────────────────────────────────────────────────── */

const STARTERS: Record<string, string[]> = {
  Sources: ['Which source grew most this week?', 'Which source brings visitors who stay longest?'],
  Pages: ['Which page do people leave from most?', 'Which page grew most this week?'],
  Locations: ['Which country grew most this week?', 'Where do my longest visits come from?'],
  Devices: ['Is mobile doing worse than desktop?', 'Which browser has the most bounces?'],
  'Page speed': ['Which page is slowest, and why might it be?'],
  Goals: ['Which source converts best?', 'Why did conversions change this week?'],
  Events: ['Which event happens most before people sign up?'],
  Funnels: ['Where do most people drop off?'],
  'Revenue by source': ['Which source made the most money this month?', 'Which post brought paying customers?'],
}

export function AskAbout({ label }: { label: string }) {
  const { path } = useLocation()
  const id = Number(path.split('/')[2])
  const page = { web: 'Web overview', map: 'Map', revenue: 'Revenue page' }[path.split('/')[3] ?? ''] ?? 'page'
  if (!ASK_ON || !id) return null
  return (
    <button onClick={() => askAbout({ context: `About the ${label} card on the ${page}`, starters: STARTERS[label] })} aria-label={`Ask about ${label}`} title={`Ask about ${label}`} className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
      <Sparkles className="size-3.5" strokeWidth={1.75} />
    </button>
  )
}
