import { motion } from 'motion/react'
import { useId, type ReactNode } from 'react'
import { cn } from './cn'
import { Count } from './primitives'

/* ─────────────────────────────────────────────────────────
 * TOP TABS
 * Sits on the grainy chrome. The selected tab is a soft pill
 * that glides between tabs (layout animation, spring, no bounce).
 * Counts are quiet, never a red badge.
 * ───────────────────────────────────────────────────────── */

export type TabItem = { id: string; label: string; count?: number; icon?: ReactNode }

export function TopTabs({
  items,
  value,
  onChange,
  size = 'md',
  className,
}: {
  items: TabItem[]
  value: string
  onChange: (id: string) => void
  size?: 'sm' | 'md'
  className?: string
}) {
  const group = useId()
  return (
    <div role="tablist" className={cn('flex items-center gap-0.5', className)}>
      {items.map((t) => {
        const on = t.id === value
        return (
          <button type="button"
            key={t.id}
            role="tab"
            aria-selected={on}
            onClick={() => onChange(t.id)}
            className={cn(
              'press relative inline-flex items-center gap-1.5 rounded-full font-medium',
              size === 'md' ? 'h-8 px-3.5 text-md' : 'h-7 px-3 text-base',
              on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-2',
            )}
          >
            {on && (
              <motion.span
                layoutId={`${group}-pill`}
                className="absolute inset-0 rounded-full bg-[oklch(from_var(--fg-1)_l_c_h/0.07)] shadow-[inset_0_0_0_1px_oklch(from_var(--fg-1)_l_c_h/0.04)]"
                transition={{ type: 'spring', duration: 0.32, bounce: 0 }}
              />
            )}
            {t.icon && <span className="relative flex [&_svg]:size-4">{t.icon}</span>}
            <span className="relative flex">{t.label}</span>
            {t.count !== undefined && <Count className="relative">{t.count}</Count>}
          </button>
        )
      })}
    </div>
  )
}

/* ── Segmented control (inside panels) ──────────────────── */

export function Segmented({
  items,
  value,
  onChange,
  className,
}: {
  items: { id: string; label: ReactNode }[]
  value: string
  onChange: (id: string) => void
  className?: string
}) {
  const group = useId()
  return (
    <div role="radiogroup" className={cn('inline-flex h-8 items-center gap-0.5 rounded-[10px] bg-pressed p-1', className)}>
      {items.map((t) => {
        const on = t.id === value
        return (
          <button type="button"
            key={t.id}
            role="radio"
            aria-checked={on}
            onClick={() => onChange(t.id)}
            className={cn('press relative flex h-6 items-center rounded-[6px] px-2.5 text-sm transition-colors duration-150', on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1')}
          >
            {on && (
              <motion.span
                layoutId={`${group}-seg`}
                className="absolute inset-0 rounded-[6px] bg-raised shadow-[0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.12),0_1px_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]"
                transition={{ type: 'spring', duration: 0.28, bounce: 0 }}
              />
            )}
            <span className="relative flex">{t.label}</span>
          </button>
        )
      })}
    </div>
  )
}

/* ── Underline tabs (inside cards: Pages / Entry / Exit) ──── */

export function LineTabs({
  items,
  value,
  onChange,
}: {
  items: { id: string; label: string }[]
  value: string
  onChange: (id: string) => void
}) {
  const group = useId()
  return (
    <div role="tablist" className="flex items-center gap-4">
      {items.map((t) => {
        const on = t.id === value
        return (
          <button type="button"
            key={t.id}
            role="tab"
            aria-selected={on}
            onClick={() => onChange(t.id)}
            className={cn('relative py-1.5 text-sm font-medium', on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-2')}
          >
            {t.label}
            {on && (
              <motion.span
                layoutId={`${group}-line`}
                className="absolute inset-x-0 -bottom-px h-[1.5px] rounded-full bg-fg-1"
                transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
              />
            )}
          </button>
        )
      })}
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * SIDEBAR
 * Sections are plain grey labels. Items are quiet until active:
 * active text and icon turn accent and a 3px bar sits on the
 * panel's outer edge (Streams reference). No filled row.
 * ───────────────────────────────────────────────────────── */

export function SidebarSection({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex flex-col">
      <div className="flex h-8 items-center justify-between px-3 text-sm text-fg-3">
        <span>{title}</span>
        {action}
      </div>
      <div className="flex flex-col gap-px">{children}</div>
    </div>
  )
}

export function SidebarItem({
  icon,
  label,
  meta,
  active,
  emphasis,
  onClick,
  barOffset = -12,
}: {
  icon?: ReactNode
  label: string
  meta?: ReactNode
  active?: boolean
  /** slightly bolder ink, used for folders / owners */
  emphasis?: boolean
  onClick?: () => void
  /** where the active bar sits relative to the item (the panel edge) */
  barOffset?: number
}) {
  return (
    <button type="button"
      onClick={onClick}
      aria-current={active ? 'page' : undefined}
      className={cn(
        'group relative flex h-8 w-full items-center gap-2.5 rounded-sm px-3 text-left text-md',
        'transition-colors duration-[var(--dur-1)]',
        active ? 'text-accent-text' : emphasis ? 'text-fg-1 hover-fine:bg-hover' : 'text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1',
      )}
    >
      {active && (
        <motion.span
          layoutId="sidebar-active-bar"
          style={{ left: barOffset }}
          className="absolute top-1.5 bottom-1.5 w-[3px] rounded-r-full bg-accent"
          transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
        />
      )}
      {icon && (
        <span className={cn('flex shrink-0 [&_svg]:size-[18px] [&_svg]:stroke-[1.5]', active ? 'text-accent-text' : 'text-fg-4 group-hover:text-fg-3')}>
          {icon}
        </span>
      )}
      <span className={cn('min-w-0 flex-1 truncate', emphasis && 'font-medium')}>{label}</span>
      {meta && <span className="tabular shrink-0 text-fg-4">{meta}</span>}
    </button>
  )
}
