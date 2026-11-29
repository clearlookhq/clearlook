import type { ReactNode } from 'react'
import { Plus } from 'lucide-react'

/* ── panel pieces: grey band, inset white card, hairline rows ── */

export function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="rounded-[10px] bg-[var(--neutral-3)] p-[3px] pt-0">
      <h2 className="flex h-8 items-center px-3 text-sm text-fg-3">{title}</h2>
      <div className="rounded-[7px] bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">{children}</div>
    </section>
  )
}

export function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-10 items-center gap-3 border-b border-[var(--neutral-5)] pr-1.5 pl-3 last:border-b-0">
      <span className="shrink-0 text-sm text-fg-3">{label}</span>
      <span className="flex min-w-0 flex-1 justify-end">{children}</span>
    </div>
  )
}

export function RowIcon({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button aria-label={label} title={label} onClick={onClick} className="hit flex size-6 shrink-0 items-center justify-center rounded-[6px] text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1 [&_svg]:size-3.5">
      {children}
    </button>
  )
}

export function AddRow({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <button onClick={onClick} className="flex h-9 w-full items-center gap-2 rounded-b-[7px] border-t border-[var(--neutral-5)] px-3 text-sm text-fg-3 transition-colors duration-150 hover-fine:bg-hover hover-fine:text-fg-1 first:rounded-t-[7px] first:border-t-0">
      <Plus className="size-3.5" />
      {children}
    </button>
  )
}

