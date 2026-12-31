import type { ReactNode } from 'react'
import { CopyButton } from '@platform/ui/components/product'

/* ─────────────────────────────────────────────────────────
 * COPY FIELD: a label, one line of mono text and its Copy
 *   button, in a field with the inputs' rim. Setup pages use it
 *   for anything the maker pastes elsewhere (a DSN, an address,
 *   a header), so every one sits on the same left edge.
 * ───────────────────────────────────────────────────────── */

export function CopyField({ label, text, hint }: { label: ReactNode; text: string; hint?: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-sm font-medium text-fg-2">{label}</span>
      <div className="flex items-center gap-2 rounded-[12px] bg-raised py-1 pr-1 pl-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
        <span className={`min-w-0 flex-1 font-mono text-[12px] text-fg-1 ${text.includes('\n') ? 'self-center py-1.5 leading-5 break-words whitespace-pre-wrap' : 'truncate'}`} title={text}>
          {text}
        </span>
        <CopyButton text={text} label="Copy" size="sm" />
      </div>
      {hint && <p className="text-sm text-pretty text-fg-4">{hint}</p>}
    </div>
  )
}
