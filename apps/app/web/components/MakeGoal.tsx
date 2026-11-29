import { useState } from 'react'
import { Check, Target } from 'lucide-react'
import { buttonClass } from '@platform/ui/components/primitives'
import { api, useQuery, type ApiError } from '../lib/api'
import { eventLabel } from '../lib/eventNames'

/* "Make this a goal" (PRD 34.1, RP-22): any custom event that arrives becomes a goal in one
 * click, so nothing waits for a goal to be set up first. */

export function MakeGoal({ projectId, event, done, onMade }: { projectId: number; event: string; done?: boolean; onMade?: () => void }) {
  const [state, setState] = useState<'idle' | 'busy' | 'made'>(done ? 'made' : 'idle')
  const [err, setErr] = useState('')
  if (state === 'made')
    return (
      <span className="inline-flex h-7 items-center gap-1 text-sm text-fg-3">
        <Check className="size-3.5" /> Goal
      </span>
    )
  return (
    <button
      type="button"
      title={err || `Count ${eventLabel(event)} as a goal`}
      disabled={state === 'busy'}
      onClick={async (e) => {
        e.stopPropagation()
        setState('busy')
        try {
          await api(`/api/projects/${projectId}/goals`, { name: eventLabel(event), kind: 'event', match: event })
          setState('made')
          onMade?.()
        } catch (x) {
          setErr((x as ApiError).message)
          setState('idle')
        }
      }}
      className={buttonClass({ size: 'sm', leading: true, className: 'disabled:opacity-60' })}
    >
      <Target /> {state === 'busy' ? 'Making' : 'Make goal'}
    </button>
  )
}

/** the custom events already arriving, each one click from being a goal */
export function GoalSuggestions({ projectId, taken, onMade }: { projectId: number; taken: string[]; onMade: () => void }) {
  const q = useQuery<{ event: string; total: number }[][]>(projectId, { kind: 'event_names' })
  const list = (q.data?.[0] ?? []).filter((r) => !r.event.startsWith('$') && !taken.includes(r.event)).slice(0, 4)
  if (!list.length) return null
  return (
    <div className="mt-4 flex w-full max-w-[360px] flex-col gap-1.5 text-left">
      <p className="text-sm text-fg-3">Arriving now:</p>
      {list.map((r) => (
        <div key={r.event} className="flex items-center justify-between gap-3 rounded-[8px] px-2 py-1 hover-fine:bg-hover">
          <span className="min-w-0 truncate text-md text-fg-1">{eventLabel(r.event)}</span>
          <MakeGoal projectId={projectId} event={r.event} onMade={onMade} />
        </div>
      ))}
    </div>
  )
}
