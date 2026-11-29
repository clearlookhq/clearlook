import { AnimatePresence, motion } from 'motion/react'
import type { HTMLAttributes, ReactNode } from 'react'
import { X, ChevronRight } from 'lucide-react'
import { cn } from './cn'

/* ─────────────────────────────────────────────────────────
 * SURFACES, back to front
 *
 *   canvas   the desk (flat grey)
 *   chrome   app frame, grainy, holds the top tabs
 *   panel    white working sheet, inset from the chrome
 *   surface  grey inset card (Objective card shell)
 *   raised   pure white card inside a surface
 *   inverse  dark, grainy, floats over everything (dock, popover)
 *
 * Radii nest: outer = inner + gap. Objective card: 24 outer,
 * 8 gap, 16 inner.
 * ───────────────────────────────────────────────────────── */

export function AppFrame({ className, children, ...rest }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div className={cn('grain grain-strong rounded-[12px] bg-chrome shadow-md', className)} {...rest}>
      {children}
    </div>
  )
}

export function Panel({ className, children, ...rest }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div className={cn('rounded-[9px] bg-panel shadow-sm', className)} {...rest}>
      {children}
    </div>
  )
}

/** Grey shell with a header, holds one or more raised cards */
export function InsetCard({
  icon,
  title,
  action,
  children,
  className,
}: {
  icon?: ReactNode
  title?: ReactNode
  action?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={cn('rounded-3xl bg-surface p-2 shadow-xs', className)}>
      {title && (
        <header className="flex items-center gap-2.5 px-3 pt-2.5 pb-1">
          {icon && <span className="flex text-fg-4 [&_svg]:size-[18px] [&_svg]:stroke-[1.5]">{icon}</span>}
          <h3 className="flex-1 text-md font-medium text-fg-2">{title}</h3>
          {action}
        </header>
      )}
      {children}
    </section>
  )
}

/** White card that sits inside an InsetCard (radius 24 - 8 = 16) */
export function RaisedCard({ className, children, ...rest }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div className={cn('rounded-xl bg-raised p-4 shadow-sm', className)} {...rest}>
      {children}
    </div>
  )
}

/** Plain bordered card for dashboards */
export function Card({
  title,
  description,
  action,
  children,
  className,
  bodyClassName,
}: {
  title?: ReactNode
  description?: ReactNode
  action?: ReactNode
  children: ReactNode
  className?: string
  bodyClassName?: string
}) {
  return (
    <section className={cn('flex flex-col rounded-xl bg-raised shadow-sm', className)}>
      {(title || action) && (
        <header className="flex min-h-11 items-center gap-3 px-4 pt-3">
          <div className="min-w-0 flex-1">
            {title && <h3 className="text-base font-medium text-fg-1">{title}</h3>}
            {description && <p className="text-sm text-fg-3">{description}</p>}
          </div>
          {action}
        </header>
      )}
      <div className={cn('p-4', bodyClassName)}>{children}</div>
    </section>
  )
}

/* ─────────────────────────────────────────────────────────
 * DOCK (Visitors reference)
 * A dark floating sheet at the bottom of a canvas view. Rows
 * are label + value pill + chevron; an icon bar switches views.
 * ───────────────────────────────────────────────────────── */

export type DockRow = { label: string; value: ReactNode; icon?: ReactNode; count?: number; onOpen?: () => void }

export function Dock({
  rows,
  tabs,
  value,
  onChange,
  className,
}: {
  rows: DockRow[]
  tabs: { id: string; label: string; icon: ReactNode; count?: number }[]
  value: string
  onChange: (id: string) => void
  className?: string
}) {
  return (
    <div
      className={cn(
        'grain grain-strong w-full max-w-[420px] rounded-[12px] bg-inverse p-2 text-inverse-fg',
        'shadow-[0_0_0_1px_oklch(0_0_0/0.4),inset_0_1px_0_oklch(1_0_0/0.06),0_18px_40px_-12px_oklch(0_0_0/0.45)]',
        className,
      )}
    >
      <div className="flex flex-col gap-1.5 p-1">
        <AnimatePresence initial={false} mode="popLayout">
          {rows.map((r, i) => (
            <motion.div
              key={`${value}-${r.label}`}
              initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
              animate={{ opacity: 1, y: 0, filter: 'blur(0px)', transition: { delay: i * 0.04, type: 'spring', duration: 0.35, bounce: 0 } }}
              exit={{ opacity: 0, y: -3, transition: { duration: 0.12 } }}
              className="grid grid-cols-[96px_1fr_auto] items-center gap-2"
            >
              <span className="pl-2 text-base">{r.label}</span>
              <span className="flex h-9 min-w-0 items-center gap-2 rounded-[7px] bg-inverse-raised px-3 shadow-[inset_0_1px_0_oklch(1_0_0/0.04)]">
                {r.icon && <span className="flex shrink-0 [&_svg]:size-4">{r.icon}</span>}
                <span className="min-w-0 flex-1 truncate">{r.value}</span>
                {r.count !== undefined && <span className="tabular text-inverse-fg-2">{r.count}</span>}
              </span>
              <button
                aria-label={`Open ${r.label}`}
                onClick={r.onOpen}
                className="hit press flex size-6 items-center justify-center rounded-full bg-inverse-raised text-inverse-fg-2 hover-fine:bg-inverse-hover hover-fine:text-inverse-fg"
              >
                <ChevronRight className="size-3.5" strokeWidth={2} />
              </button>
            </motion.div>
          ))}
        </AnimatePresence>
      </div>
      <div role="tablist" className="mt-1 flex items-center justify-center gap-1 pb-0.5">
        {tabs.map((t) => {
          const on = t.id === value
          return (
            <button
              key={t.id}
              role="tab"
              aria-selected={on}
              aria-label={t.label}
              title={t.label}
              onClick={() => onChange(t.id)}
              className={cn(
                'press relative flex h-10 items-center gap-1.5 rounded-full px-2.5 [&_svg]:size-5 [&_svg]:stroke-[1.5]',
                on ? 'text-inverse-accent' : 'text-inverse-fg-2 hover-fine:text-inverse-fg',
              )}
            >
              {on && (
                <motion.span
                  layoutId="dock-tab"
                  className="absolute inset-0 rounded-full bg-[oklch(from_var(--inverse-accent)_l_c_h/0.14)]"
                  transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
                />
              )}
              <span className="relative flex">{t.icon}</span>
              {on && t.count !== undefined && <span className="tabular relative text-base font-medium">{t.count}</span>}
            </button>
          )
        })}
      </div>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * INVERSE POPOVER (Holloway Demo reference)
 * Dark grainy card with icon-led rows, a pair of pill actions,
 * and a close button that cuts out of the corner.
 * ───────────────────────────────────────────────────────── */

export function InversePopover({
  open,
  onClose,
  rows,
  actions,
  className,
}: {
  open: boolean
  onClose: () => void
  rows: { icon: ReactNode; content: ReactNode; trailing?: ReactNode }[]
  actions?: ReactNode
  className?: string
}) {
  return (
    <AnimatePresence initial={false}>
      {open && (
        <motion.div
          initial={{ opacity: 0, y: 8, scale: 0.97, filter: 'blur(4px)' }}
          animate={{ opacity: 1, y: 0, scale: 1, filter: 'blur(0px)' }}
          exit={{ opacity: 0, y: 4, scale: 0.98, transition: { duration: 0.14, ease: [0.4, 0, 1, 1] } }}
          transition={{ type: 'spring', duration: 0.38, bounce: 0 }}
          style={{ transformOrigin: 'bottom center' }}
          className={cn('relative w-full max-w-[380px]', className)}
        >
          <div
            className={cn(
              'grain grain-strong rounded-3xl bg-inverse p-2 text-inverse-fg',
              'bg-[linear-gradient(180deg,transparent,oklch(0_0_0/0.18))]',
              'shadow-[0_0_0_1px_oklch(0_0_0/0.45),inset_0_1px_0_oklch(1_0_0/0.07),0_24px_48px_-16px_oklch(0_0_0/0.5)]',
            )}
          >
            <div className="flex flex-col gap-3.5 px-4 pt-5 pb-4">
              {rows.map((r, i) => (
                <div key={i} className="flex items-center gap-3.5">
                  <span className="flex w-6 shrink-0 justify-center text-inverse-fg-2 [&_svg]:size-5 [&_svg]:stroke-[1.5]">{r.icon}</span>
                  <div className="flex min-w-0 flex-1 items-center gap-2 text-lg">{r.content}</div>
                  {r.trailing && <span className="shrink-0 text-lg text-inverse-fg-2 tabular">{r.trailing}</span>}
                </div>
              ))}
            </div>
            {actions && <div className="grid grid-cols-2 gap-1.5">{actions}</div>}
          </div>
          {/* close: a raised disc with a canvas-coloured ring that cuts the corner */}
          <button
            aria-label="Close"
            onClick={onClose}
            className={cn(
              'press absolute -top-3.5 -right-3.5 flex size-9 items-center justify-center rounded-full bg-inverse text-inverse-fg-2',
              'shadow-[0_0_0_3px_var(--panel),0_0_0_4px_var(--line),0_4px_10px_-2px_oklch(0_0_0/0.35)] hover-fine:text-inverse-fg',
            )}
          >
            <X className="size-4" strokeWidth={1.75} />
          </button>
        </motion.div>
      )}
    </AnimatePresence>
  )
}

/* ── Tooltip: CSS only, appears after a short delay ─────── */

export function Tooltip({ label, children, side = 'top' }: { label: string; children: ReactNode; side?: 'top' | 'bottom' }) {
  return (
    <span className="group/tt relative inline-flex">
      {children}
      <span
        role="tooltip"
        className={cn(
          'pointer-events-none absolute left-1/2 z-50 -translate-x-1/2 rounded-sm bg-inverse px-2 py-1 text-xs whitespace-nowrap text-inverse-fg shadow-md',
          'opacity-0 transition-[opacity,translate] duration-[var(--dur-1)] ease-[var(--ease-out)]',
          side === 'top' ? 'bottom-full mb-1.5 translate-y-0.5' : 'top-full mt-1.5 -translate-y-0.5',
          'group-hover/tt:translate-y-0 group-hover/tt:opacity-100 group-hover/tt:delay-300',
          'group-focus-within/tt:translate-y-0 group-focus-within/tt:opacity-100',
        )}
      >
        {label}
      </span>
    </span>
  )
}
