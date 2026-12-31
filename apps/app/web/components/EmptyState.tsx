import { motion } from 'motion/react'
import type { ReactNode } from 'react'
import { DotArt, useArt, type ArtKey } from '@platform/ui/kit/DotArt'

/* ─────────────────────────────────────────────────────────
 * EMPTY STATE: never a plain "nothing here"
 *   art      a dot matrix piece from Kit (kit.orevbajohn.me) in our
 *            blue; loop pieces move on their own, the rest play on
 *            hover, and the dots part round the pointer
 *   words    a title, one or two lines saying what fills it and how
 *   actions  the next step, when there is one (one row)
 *   footer   a second, quieter way in (Send to your coding agent),
 *            under a hairline so it never shares the actions' row
 *   sizes    page (a whole view is empty) and inline (a card or tile)
 *   motion   rises 6px out of a blur, 0.4s iOS curve; the art fades
 *            in once its drawing code has arrived
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

export function EmptyState({ art, title, body, children, footer, size = 'page' }: { art: ArtKey; title?: string; body?: ReactNode; children?: ReactNode; footer?: ReactNode; size?: 'page' | 'inline' }) {
  const ill = useArt(art)
  const big = size === 'page'
  return (
    <motion.div
      // fills whatever holds it and sits in its middle, both ways
      className={`flex w-full flex-1 flex-col items-center justify-center self-stretch text-center ${big ? 'px-6 py-12' : 'px-4 py-8'}`}
      initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
      animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
      transition={{ duration: 0.4, ease: EASE }}
    >
      <div className={big ? 'h-[150px] w-[190px]' : 'h-[88px] w-[112px]'}>
        {ill && (
          <motion.div className="size-full" initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.5 }}>
            <DotArt ill={ill} maxPitch={big ? 3.2 : 2.2} />
          </motion.div>
        )}
      </div>
      <h2 className={`${big ? 'mt-8 text-lg' : 'mt-6 text-md'} font-medium tracking-[-0.01em] text-balance text-fg-1`}>{title ?? ill?.title ?? ''}</h2>
      {(body ?? ill?.body) && <p className={`mt-1 max-w-[400px] text-pretty text-fg-3 ${big ? 'text-md' : 'text-sm'}`}>{body ?? ill?.body}</p>}
      {children && <div className="mt-5 flex flex-wrap items-center justify-center gap-2">{children}</div>}
      {footer && <div className={`w-full max-w-[400px] border-t border-[var(--neutral-4)] ${big ? 'mt-8 pt-6' : 'mt-6 pt-5'}`}>{footer}</div>}
    </motion.div>
  )
}
