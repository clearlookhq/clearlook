import { Share } from 'lucide-react'
import type { Project } from '../../lib/api'
import { openCard, useCards, type CardStart } from './open'

/** the small share button beside a number or a chart: opens the card editor with it */
export function CardButton({ project, start, what }: { project: Project; start: CardStart; what: string }) {
  if (!useCards(project)) return null
  return (
    <button type="button" onClick={() => openCard(start)} aria-label={`Make a picture of ${what} to post`} title="Make a picture to post" className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
      <Share className="size-3.5" strokeWidth={1.75} />
    </button>
  )
}
