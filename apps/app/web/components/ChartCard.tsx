import { AnimatePresence, motion } from 'motion/react'
import type { ReactNode } from 'react'

/* ─────────────────────────────────────────────────────────
 * CHART CARD
 * The one hover card every chart uses: dark, a title line, one
 * row per value (an icon or a colour dot, a label, the number),
 * the focused row lifted, an optional footer under a hairline.
 * It follows the pointer on a stiff spring and flips to the
 * left near the right edge.
 * ───────────────────────────────────────────────────────── */

export type CardRow = { key: string; label: string; value: string; color?: string; icon?: ReactNode; iconClass?: string; on?: boolean }

export const CARD_W = 264

export function ChartCard({ hover, width, height = 280, title, note, rows, footer }: {
  hover: { x: number; y: number } | null
  /** width of the chart box, to flip the card near the right edge */
  width: number
  height?: number
  title: string
  note?: string
  rows: CardRow[]
  footer?: ReactNode
}) {
  const left = hover ? (hover.x + 20 + CARD_W > width ? hover.x - 20 - CARD_W : hover.x + 20) : 0
  const cardH = 52 + rows.length * 32 + (footer ? 44 : 0)
  const top = hover ? Math.min(Math.max(hover.y - 60, 0), Math.max(0, height - cardH)) : 0
  return (
    <AnimatePresence>
      {hover && rows.length > 0 && (
        <motion.div
          aria-hidden
          className="pointer-events-none absolute top-0 left-0 z-20"
          initial={{ opacity: 0, scale: 0.97, filter: 'blur(4px)', x: left, y: top }}
          animate={{ opacity: 1, scale: 1, filter: 'blur(0px)', x: left, y: top }}
          exit={{ opacity: 0, scale: 0.98, filter: 'blur(2px)', transition: { duration: 0.12 } }}
          transition={{ type: 'spring', duration: 0.35, bounce: 0, x: { type: 'spring', stiffness: 520, damping: 42 }, y: { type: 'spring', stiffness: 520, damping: 42 } }}
          style={{ width: CARD_W }}
        >
          <div className="rounded-[9px] bg-inverse p-1.5 text-inverse-fg shadow-[0_0_0_1px_oklch(0_0_0/0.4),inset_0_1px_0_oklch(1_0_0/0.06),0_16px_32px_-12px_oklch(0_0_0/0.45)]">
            <div className="flex items-baseline gap-2 px-2.5 pt-1.5 pb-1 text-sm">
              <span className="text-inverse-fg">{title}</span>
              {note && <span className="text-inverse-fg-2">· {note}</span>}
            </div>
            <ul className="flex flex-col">
              {rows.map((r) => (
                <li key={r.key} className={`flex h-8 items-center gap-2.5 rounded-[6px] px-2.5 ${r.on ? 'bg-inverse-raised' : ''}`}>
                  {r.icon ? (
                    <span className={`flex [&_svg]:size-4 [&_svg]:stroke-[1.75] ${r.iconClass ?? ''}`}>{r.icon}</span>
                  ) : (
                    <span className="flex size-4 items-center justify-center">
                      <span className="size-2 rounded-full" style={{ background: r.color }} />
                    </span>
                  )}
                  <span className="min-w-0 flex-1 truncate text-base">{r.label}</span>
                  <span className={`tabular text-base ${r.on ? 'text-inverse-fg' : 'text-inverse-fg-2'}`}>{r.value}</span>
                </li>
              ))}
            </ul>
            {footer && (
              <>
                <div className="mx-2.5 my-1.5 h-px bg-inverse-line" />
                {footer}
              </>
            )}
          </div>
        </motion.div>
      )}
    </AnimatePresence>
  )
}
