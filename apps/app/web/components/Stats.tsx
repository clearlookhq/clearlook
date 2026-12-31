import type { ReactNode } from 'react'
import { cn } from '@platform/ui/components/cn'
import { ListRow } from './Profile'

/* ── the Web page's metric strip: label, big number, a change badge in meaning colour ── */

export type Stat = { label: string; value: ReactNode; change?: number | null; better?: 'up' | 'down'; note?: string }

export function Strip({ items }: { items: Stat[] }) {
  return (
    <div className="dotted-rules mt-8 grid grid-cols-2 gap-x-6 gap-y-5 sm:grid-cols-3 lg:grid-cols-6">
      {items.map((m) => (
        <div key={m.label} className="flex flex-col items-start pb-3">
          <span className="text-md text-fg-3">{m.label}</span>
          <span className="tabular mt-1 text-[32px] leading-[38px] font-medium tracking-[-0.02em] text-fg-1">{m.value}</span>
          <span className="mt-1.5 flex h-5 items-center gap-2">
            {m.change != null && <Change change={m.change} better={m.better} />}
            {m.note && <span className="truncate text-sm text-fg-4">{m.note}</span>}
          </span>
        </div>
      ))}
    </div>
  )
}

/** the strip's change badge: +12% in meaning colour (amber when it barely moved) */
export function Change({ change, better = 'up' }: { change: number; better?: 'up' | 'down' }) {
  const good = Math.abs(change) < 0.5 ? null : better === 'up' ? change > 0 : change < 0
  return (
    <span className={cn('tabular shrink-0 rounded-2xs px-1.5 py-px text-xs font-medium', good === null ? 'bg-forecast-soft text-forecast-text' : good ? 'bg-positive-soft text-positive-text' : 'bg-danger-soft text-danger-text')}>
      {change >= 0 ? '+' : ''}
      {Math.round(change)}%
    </span>
  )
}

/* ── a fact row: name, value, and a state word in meaning colour when it matters ── */

export type Tone = 'ok' | 'amber' | 'red'
export function State({ tone }: { tone: Tone }) {
  if (tone === 'ok') return null
  return <span className={cn('rounded-2xs px-1.5 py-px text-xs font-medium', tone === 'red' ? 'bg-danger-soft text-danger-text' : 'bg-forecast-soft text-forecast-text')}>{tone === 'red' ? 'Act now' : 'Watch'}</span>
}
export function Line({ label, value, note, tone = 'ok' }: { label: string; value: ReactNode; note?: ReactNode; tone?: Tone }) {
  return (
    <ListRow>
      <span className="min-w-0 flex-1 truncate text-fg-2">{label}</span>
      {note && <span className="hidden truncate text-sm text-fg-4 sm:inline">{note}</span>}
      <State tone={tone} />
      <span className="tabular shrink-0 text-right text-fg-1">{value}</span>
    </ListRow>
  )
}
