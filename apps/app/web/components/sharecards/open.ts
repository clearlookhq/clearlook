import { customDays, type Preset } from '../../lib/dates'
import { useShare, type Project } from '../../lib/api'

/* Opening the share card editor from anywhere: a button says what it stands beside, and the one
 * editor in App opens with it. Only owners and admins see these buttons, and nobody on a shared link. */

export type CardType = 'weekly' | 'milestone' | 'single' | 'growth' | 'revenue' | 'customer_proof' | 'launch' | 'first_sale' | 'uptime' | 'app' | 'year'
export type CardStart = { type?: CardType; metric?: string; period?: string; from?: string; to?: string }

export const openCard = (start: CardStart = {}) => dispatchEvent(new CustomEvent('clearlook:card', { detail: start }))

export function useCards(project: Project): boolean {
  const share = useShare()
  return !share && project.role === 'admin' && project.cards !== false
}

/** a page's dates as a card's: 7 days is a recap, anything else one number */
export function cardFrom(metric: string, preset: string): CardStart {
  const c = customDays(preset as Preset)
  if (c) return { type: 'single', metric, period: 'custom', from: c.from, to: c.to }
  const period = { today: 'today', '24h': 'today', '30m': 'today', '7d': '7d', '30d': '30d', '90d': '30d', mtd: 'this_month', '12mo': 'this_year' }[preset] ?? '7d'
  return { type: period === '7d' ? 'weekly' : 'single', metric, period }
}
