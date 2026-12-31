import type { ReactNode } from 'react'
import { cn } from '@platform/ui/components/cn'

/* ─────────────────────────────────────────────────────────
 * DATA TABLE (measured from the reference table)
 *   band      neutral-3 (≈ #f0f0f0), no stroke, column labels in fg-3
 *   card      page colour, inset 3px, neutral-6 hairline (≈ #dfdfdf),
 *             lit top edge, soft drop; radius 10 outside, 7 inside
 *   rows      48px (wrap: at least 48px, growing with the text), neutral-5 hairlines (≈ #ededed), text fg-2
 *   columns   left aligned, numbers tabular
 * The band stays put; long bodies scroll inside the card.
 * ───────────────────────────────────────────────────────── */

export type Column<R> = { key: string; label: string; cell: (row: R) => ReactNode; width?: string }

export function DataTable<R>({ columns, rows, rowKey, maxHeight = 360, caption, onRowClick, rowLabel, wrap }: {
  columns: Column<R>[]
  rows: R[]
  rowKey: (row: R, i: number) => string
  maxHeight?: number
  caption?: string
  /** rows become buttons: Enter or a click opens them */
  onRowClick?: (row: R) => void
  rowLabel?: (row: R) => string
  /** long text wraps and the row grows, instead of cutting it off */
  wrap?: boolean
}) {
  const template = columns.map((c) => c.width ?? '1fr').join(' ')
  return (
    <div role="table" aria-label={caption} className="rounded-[10px] bg-[var(--neutral-3)] p-[3px] pt-0">
      <div role="row" className="grid h-12 items-center px-3.5 text-md text-fg-3" style={{ gridTemplateColumns: template }}>
        {columns.map((c) => (
          <div key={c.key} role="columnheader" className="truncate pr-4">
            {c.label}
          </div>
        ))}
      </div>
      <div
        role="rowgroup"
        className="overflow-auto rounded-[7px] bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]"
        style={{ maxHeight }}
      >
        {rows.map((r, i) => (
          <div
            key={rowKey(r, i)}
            role="row"
            tabIndex={onRowClick ? 0 : undefined}
            aria-label={onRowClick && rowLabel ? rowLabel(r) : undefined}
            onClick={onRowClick ? () => onRowClick(r) : undefined}
            onKeyDown={onRowClick ? (e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onRowClick(r)) : undefined}
            className={cn(
              'grid items-center px-3.5 text-md text-fg-2',
              wrap ? 'min-h-12 py-2.5' : 'h-12',
              i < rows.length - 1 && 'border-b border-[var(--neutral-5)]',
              onRowClick && 'cursor-pointer outline-offset-[-2px] transition-colors duration-[var(--dur-1)] hover-fine:bg-hover',
            )}
            style={{ gridTemplateColumns: template }}
          >
            {columns.map((c) => (
              <div key={c.key} role="cell" className={cn('tabular pr-4', wrap ? 'min-w-0' : 'truncate')}>
                {c.cell(r)}
              </div>
            ))}
          </div>
        ))}
      </div>
    </div>
  )
}
