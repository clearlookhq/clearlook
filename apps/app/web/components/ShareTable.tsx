import { motion } from 'motion/react'
import type { ReactNode } from 'react'

/* ─────────────────────────────────────────────────────────
 * SHARE TABLE: the Revenue and Web pages' ranked rows, for any
 * card that lists things by how much of the total they are
 *   Head      the column names, small and quiet, on a hairline
 *   ShareRow  a soft bar behind the row for its share of the
 *             biggest row, an icon, the name, then the cells
 *   Pill      the row's share of the whole, in a small capsule
 *   Empty     one quiet line when there is nothing yet
 * Bars grow in once (0.5s, iOS curve); nothing moves with
 * reduced motion (MotionConfig at the root).
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

export function Head({ children }: { children: ReactNode }) {
  return <div className="flex h-[32px] items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 text-xs text-fg-4">{children}</div>
}

export function ShareRow({ icon, name, sub, share, onClick, cells, title }: { icon?: ReactNode; name: ReactNode; sub?: ReactNode; share: number; onClick?: () => void; cells: ReactNode; title?: string }) {
  const Tag = onClick ? 'button' : 'div'
  return (
    <li className="border-b border-[var(--neutral-5)] last:border-0">
      <Tag onClick={onClick} title={title} className={`group relative isolate flex w-full items-center gap-3 px-3.5 text-left ${sub ? 'h-[52px]' : 'h-[44px]'} ${onClick ? 'transition-colors duration-150 hover-fine:bg-surface' : ''}`}>
        <span aria-hidden className="pointer-events-none absolute inset-[5px] -z-10">
          <motion.span className="block h-full rounded-[5px] bg-[var(--neutral-3)]" initial={{ width: '0%' }} animate={{ width: `${Math.max(share * 100, 0.5)}%` }} transition={{ duration: 0.5, ease: EASE }} />
        </span>
        <span className="flex min-w-0 flex-1 items-center gap-2.5 text-md text-fg-2 group-hover:text-fg-1">
          {icon && (
            <span aria-hidden className="flex size-4 shrink-0 items-center justify-center text-fg-3 [&_svg]:size-4">
              {icon}
            </span>
          )}
          <span className="min-w-0">
            <span className="block truncate">{name}</span>
            {sub && <span className="block truncate text-xs text-fg-4">{sub}</span>}
          </span>
        </span>
        {cells}
      </Tag>
    </li>
  )
}

/** a row's share of the whole; width matches a "Share" column of w-[58px] */
export function Pill({ v, digits = 1 }: { v: number; digits?: number }) {
  return (
    <span className="flex w-[58px] shrink-0 justify-end">
      <span className="tabular rounded-full bg-raised px-2 py-0.5 text-xs text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{(v * 100).toFixed(digits)}%</span>
    </span>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className="px-3.5 py-4 text-sm text-pretty text-fg-3">{children}</p>
}

/** a footer line under a card's rows: words on the left, an action on the right */
export function Foot({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="mt-auto flex items-center gap-3 border-t border-[var(--neutral-5)] px-3.5 py-2.5">
      <p className="min-w-0 flex-1 text-sm text-pretty text-fg-3">{children}</p>
      {action}
    </div>
  )
}
