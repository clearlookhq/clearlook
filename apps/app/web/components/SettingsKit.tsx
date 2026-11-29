import { useState, type ReactNode } from 'react'
import { Check, Copy } from 'lucide-react'
import { cn } from '@platform/ui/components/cn'

/* ─────────────────────────────────────────────────────────
 * SETTINGS: one quiet shape for every settings page
 *   Shell       a grouped list on the left, the page on the right;
 *               on a phone the list becomes one scrolling row
 *   PageHead    the page's name, one line under it, a hairline
 *   Panel       a soft grey block; Settings inside are split by
 *               hairlines, never boxed one by one
 *   Setting     what it is on the left, the control on the right
 *               (stacked when the control is wide)
 *   ChoiceCard  a white card; picked = a dark outline
 *   Connection  a logo tile, a name, a status, one line, a menu
 *   Mono        a value in mono with a small copy button
 * ───────────────────────────────────────────────────────── */

export type NavItem = { id: string; label: string; icon: ReactNode }
export type NavGroup = { label: string; items: NavItem[] }

export function SettingsShell({ groups, active, onPick, children }: { groups: NavGroup[]; active: string; onPick: (id: string) => void; children: ReactNode }) {
  return (
    <div className="mx-auto flex w-full max-w-[1120px] flex-col gap-6 px-4 pt-6 pb-24 sm:px-8 lg:flex-row lg:gap-12 lg:pt-10">
      <nav aria-label="Settings" className="lg:sticky lg:top-6 lg:w-[208px] lg:shrink-0 lg:self-start">
        {/* phones: one scrolling row */}
        <div className="-mx-4 flex gap-1 overflow-x-auto px-4 pb-1 lg:hidden">
          {groups.flatMap((g) => g.items).map((it) => (
            <button key={it.id} type="button" onClick={() => onPick(it.id)} aria-current={it.id === active ? 'page' : undefined}
              className={cn('press flex h-8 shrink-0 items-center gap-1.5 rounded-[8px] px-2.5 text-md whitespace-nowrap [&_svg]:size-4', it.id === active ? 'bg-raised text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)]' : 'text-fg-3 hover-fine:text-fg-1')}>
              {it.icon}
              {it.label}
            </button>
          ))}
        </div>
        <div className="hidden flex-col gap-6 lg:flex">
          {groups.map((g) => (
            <div key={g.label}>
              <div className="px-2.5 pb-1.5 text-sm text-fg-4">{g.label}</div>
              <ul className="flex flex-col gap-0.5">
                {g.items.map((it) => (
                  <li key={it.id}>
                    <button type="button" onClick={() => onPick(it.id)} aria-current={it.id === active ? 'page' : undefined}
                      className={cn('press flex h-8 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-left text-md [&_svg]:size-4 [&_svg]:shrink-0',
                        it.id === active ? 'bg-[var(--neutral-3)] text-fg-1 [&_svg]:text-fg-2' : 'text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1 [&_svg]:text-fg-4')}>
                      {it.icon}
                      {it.label}
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </nav>
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  )
}

export function PageHead({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return (
    <header className="flex flex-wrap items-end justify-between gap-3 border-b border-[var(--neutral-5)] pb-5">
      <div className="min-w-0">
        <h1 className="text-xl leading-7 font-medium tracking-[-0.015em] text-fg-1">{title}</h1>
        {children && <p className="mt-1 max-w-[620px] text-md text-pretty text-fg-3">{children}</p>}
      </div>
      {action}
    </header>
  )
}

/** a soft block of settings; an optional heading sits on the grey above the rows */
export function Panel({ title, help, children, className }: { title?: ReactNode; help?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={cn('mt-6 rounded-[14px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1', className)}>
      {(title || help) && (
        <div className="px-4 pt-3 pb-2.5">
          {title && <h2 className="text-md font-medium text-fg-1">{title}</h2>}
          {help && <p className="mt-0.5 text-sm text-pretty text-fg-3">{help}</p>}
        </div>
      )}
      <div className="flex flex-col divide-y divide-[var(--neutral-4)] overflow-hidden rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)] [&_[role=table]]:rounded-none [&_[role=table]]:bg-transparent [&_[role=table]]:p-0 [&_[role=table]_[role=rowgroup]]:rounded-none [&_[role=table]_[role=rowgroup]]:bg-transparent [&_[role=table]_[role=rowgroup]]:shadow-[inset_0_1px_0_var(--neutral-4)] [&_[role=table]_[role=row]]:px-5">{children}</div>
    </section>
  )
}

/** one setting: words on the left, the control on the right (or below, with stack) */
export function Setting({ title, help, children, stack = false }: { title: ReactNode; help?: ReactNode; children?: ReactNode; stack?: boolean }) {
  return (
    <div className={cn('px-5 py-4', stack ? 'flex flex-col gap-3.5' : 'grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)] sm:gap-8')}>
      <div className="min-w-0">
        <div className="text-md font-medium text-fg-1">{title}</div>
        {help && <div className="mt-0.5 text-sm text-pretty text-fg-3">{help}</div>}
      </div>
      {children && <div className={cn('min-w-0', !stack && 'sm:justify-self-end sm:text-right')}>{children}</div>}
    </div>
  )
}

/** a white card to pick; the picked one wears a dark outline */
export function ChoiceCard({ icon, title, detail, aside, picked = false, disabled = false, onClick }: { icon?: ReactNode; title: ReactNode; detail?: ReactNode; aside?: ReactNode; picked?: boolean; disabled?: boolean; onClick?: () => void }) {
  return (
    <button type="button" onClick={onClick} disabled={disabled} aria-pressed={picked}
      className={cn('press flex w-full items-start gap-3 rounded-[10px] bg-raised px-3.5 py-3 text-left transition-[box-shadow] duration-150 disabled:cursor-default',
        picked ? 'shadow-[inset_0_0_0_1.5px_var(--fg-1)]' : 'shadow-[inset_0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)] hover-fine:enabled:shadow-[inset_0_0_0_1px_var(--neutral-8)]',
        disabled && 'opacity-55')}>
      {icon && <span className="flex size-8 shrink-0 items-center justify-center rounded-[8px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)] [&_svg]:size-4">{icon}</span>}
      <span className="min-w-0 flex-1">
        <span className="flex items-center justify-between gap-2 text-md font-medium text-fg-1">
          {title}
          {aside && <span className="shrink-0 text-sm font-normal text-fg-4">{aside}</span>}
        </span>
        {detail && <span className="mt-0.5 block text-sm text-pretty text-fg-3">{detail}</span>}
      </span>
    </button>
  )
}

const TONE = { ok: 'bg-[color-mix(in_oklab,var(--positive)_12%,transparent)] text-positive-text', busy: 'bg-[var(--neutral-3)] text-fg-2', warn: 'bg-[color-mix(in_oklab,var(--warning)_14%,transparent)] text-fg-1', bad: 'bg-[color-mix(in_oklab,var(--negative)_12%,transparent)] text-negative-text' } as const

export function Pill({ tone = 'busy', children }: { tone?: keyof typeof TONE; children: ReactNode }) {
  return <span className={cn('inline-flex h-5 items-center gap-1 rounded-[6px] px-1.5 text-sm whitespace-nowrap', TONE[tone])}>{children}</span>
}

/** a connected account or place: logo tile, name and status, one line, a menu */
export function Connection({ logo, name, status, meta, menu, children }: { logo: ReactNode; name: ReactNode; status?: ReactNode; meta?: ReactNode; menu?: ReactNode; children?: ReactNode }) {
  return (
    <div className="px-5 py-4">
      <div className="flex items-start gap-3.5">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-[10px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)] [&_svg]:size-5">{logo}</span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-md font-medium text-fg-1">{name}</span>
            {status}
          </div>
          {meta && <div className="mt-0.5 truncate text-sm text-fg-3">{meta}</div>}
        </div>
        {menu}
      </div>
      {children && <div className="mt-3 pl-[54px]">{children}</div>}
    </div>
  )
}

/** a value in mono with a quiet copy button */
export function Mono({ value, copy = true, className }: { value: string; copy?: boolean; className?: string }) {
  const [done, setDone] = useState(false)
  return (
    <span className={cn('inline-flex max-w-full items-center gap-1.5 rounded-[7px] bg-[var(--neutral-2)] py-1 pr-1 pl-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]', className)}>
      <code className="truncate font-mono text-[12px] text-fg-1" title={value}>{value}</code>
      {copy && (
        <button type="button" aria-label="Copy" onClick={() => (navigator.clipboard?.writeText(value).catch(() => {}), setDone(true), setTimeout(() => setDone(false), 1500))}
          className="press flex size-6 shrink-0 items-center justify-center rounded-[5px] text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
          {done ? <Check className="size-3.5 text-positive-text" /> : <Copy className="size-3.5" />}
        </button>
      )}
    </span>
  )
}
