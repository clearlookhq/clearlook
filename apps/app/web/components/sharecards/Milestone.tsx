import { useState } from 'react'
import { X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, useResource, type Project } from '../../lib/api'
import { openCard, useCards } from './open'

type Found = { metric: string; value: number; currency?: string; text: string }

const short = (n: number) => new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 }).format(n)

/** a round number just passed: one at a time, for 7 days or until it is made or put away */
export function MilestonePrompt({ project }: { project: Project }) {
  const on = useCards(project)
  const root = `/api/projects/${project.id}/share-milestones`
  const r = useResource<{ milestones: Found[] }>(on ? root : null)
  const [gone, setGone] = useState<string[]>([])
  const key = (m: Found) => `${m.metric} ${m.value}`
  const m = r.data?.milestones.find((x) => !gone.includes(key(x)))
  if (!on || !m) return null
  const put = () => {
    setGone((l) => [...l, key(m)])
    api(`${root}/close`, { metric: m.metric, value: m.value }).catch(() => {})
  }
  return (
    <section aria-label="Worth sharing" className="relative mt-5 flex items-center gap-4 rounded-[16px] bg-raised p-2 pr-12 shadow-sm">
      <Coin>{short(m.value)}</Coin>
      <div className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-4 gap-y-2 py-1">
        <p className="text-md font-medium text-pretty text-fg-1">{m.text}</p>
        <Button size="sm" onClick={() => openCard(m.metric === 'payments' ? { type: 'first_sale' } : { type: 'milestone', metric: m.metric })}>Make a card</Button>
      </div>
      <button type="button" onClick={put} aria-label="Put away" className="hit press absolute top-1/2 right-3 flex size-7 -translate-y-1/2 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
        <X className="size-4" aria-hidden />
      </button>
    </section>
  )
}

// its side, a step at a time up and to the left
const SIDE = Array.from({ length: 9 }, (_, i) => `${-(i + 1)}px ${-(i + 1) * 0.45}px #f58fc6`).join(', ')

/** the card to be, in miniature: the number, standing up off its ground */
function Coin({ children }: { children: string }) {
  return (
    <span aria-hidden className="relative flex h-14 w-[72px] shrink-0 items-center justify-center overflow-hidden rounded-[10px] bg-[#8f86dd] select-none">
      <span className="translate-x-[3px] translate-y-[3px] -skew-y-12 text-[25px] leading-none font-extrabold tracking-[-0.05em] text-[#ffe3f1]" style={{ textShadow: SIDE }}>{children}</span>
    </span>
  )
}
