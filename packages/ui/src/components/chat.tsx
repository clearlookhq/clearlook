import { useState, type ReactNode } from 'react'
import { ChevronRight, Copy, Info, Reply, SmilePlus } from 'lucide-react'
import { cn } from './cn'
import { AvatarStack, IconButton } from './primitives'

/* ─────────────────────────────────────────────────────────
 * CONVERSATION (Streams reference)
 * Their messages sit in a grey card, yours in the accent tint.
 * Reactions are chips; the one you added is tinted. Actions
 * are quiet icons that brighten on hover.
 * ───────────────────────────────────────────────────────── */

export function Bubble({ from, children, thread }: { from: 'them' | 'me'; children: ReactNode; thread?: { people: { name: string; src?: string }[]; replies: number } }) {
  return (
    <div className={cn('flex', from === 'me' && 'justify-end')}>
      <div
        className={cn(
          'max-w-[520px] rounded-2xl px-4 py-3 text-lg',
          from === 'them' ? 'bg-surface text-fg-1 shadow-xs' : 'bg-accent-soft text-fg-1 shadow-[inset_0_0_0_1px_oklch(from_var(--accent)_l_c_h/0.1)]',
        )}
      >
        {children}
        {thread && (
          <button className="group mt-3 flex w-full items-center gap-2 border-t border-line pt-2.5 text-base text-fg-3 hover-fine:text-fg-2 [--stack-ring:var(--surface)]">
            <AvatarStack people={thread.people} size="sm" />
            <span className="tabular">{thread.replies} replies</span>
            <ChevronRight className="size-3.5 transition-transform duration-[var(--dur-1)] group-hover:translate-x-0.5" />
          </button>
        )}
      </div>
    </div>
  )
}

export function Reaction({ emoji, count: initial, mine: initialMine }: { emoji: string; count: number; mine?: boolean }) {
  const [mine, setMine] = useState(!!initialMine)
  const count = initial + (mine && !initialMine ? 1 : 0) - (!mine && initialMine ? 1 : 0)
  return (
    <button
      aria-pressed={mine}
      onClick={() => setMine((m) => !m)}
      className={cn(
        'press inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-base',
        mine ? 'bg-accent-soft-2 text-fg-1' : 'bg-surface text-fg-2 hover-fine:bg-hover',
      )}
    >
      <span className="text-[15px] leading-none">{emoji}</span>
      <span className="tabular">{count}</span>
    </button>
  )
}

export function MessageActions() {
  return (
    <div className="flex items-center gap-0.5">
      <IconButton label="Add reaction" size="sm">
        <SmilePlus strokeWidth={1.5} />
      </IconButton>
      <IconButton label="Copy" size="sm">
        <Copy strokeWidth={1.5} />
      </IconButton>
      <IconButton label="Reply" size="sm">
        <Reply strokeWidth={1.5} />
      </IconButton>
      <IconButton label="Details" size="sm">
        <Info strokeWidth={1.5} />
      </IconButton>
    </div>
  )
}
