import type { ReactNode } from 'react'
import { motion, useReducedMotion } from 'motion/react'
import { Poster, type Texture } from './diagnosis/Poster'

/* ─────────────────────────────────────────────────────────
 * LINK STAGE: the one shape for a Links › App links page's lead
 *   rim      a grey rim round a white card (the Switch card)
 *   scene    soft tinted paper with the thing drawn from real
 *            pieces: brand tiles, link chips, the app's icon
 *   footer   a title, one short line, the action on the right
 *
 *   entrance  scene parts rise in order, 60ms apart, once
 * ───────────────────────────────────────────────────────── */

export const EASE = [0.22, 1, 0.36, 1] as const
export const RIM = 'rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]'
const LIFT = 'shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]'
export const TILE = `rounded-[12px] bg-raised ${LIFT}`

export function Stage({ hue, texture = 'grid', scene, title, line, action, children }: { hue: number; texture?: Texture; scene: ReactNode; title: ReactNode; line?: ReactNode; action?: ReactNode; children?: ReactNode }) {
  return (
    <div className="rounded-[18px] bg-[var(--neutral-3)] p-[3px]">
      <article className={`${RIM} overflow-hidden`}>
        <Poster hue={hue} texture={texture} className="m-1 rounded-[10px] px-5 py-8">
          {scene}
        </Poster>
        <div className="flex flex-wrap items-center justify-between gap-x-8 gap-y-4 px-6 pt-5 pb-6">
          <div className="min-w-0">
            <h2 className="text-lg font-medium tracking-[-0.01em] text-balance text-fg-1">{title}</h2>
            {line && <div className="mt-1 text-md text-pretty text-fg-3">{line}</div>}
          </div>
          {action && <div className="flex flex-wrap items-center gap-2">{action}</div>}
        </div>
        {children}
      </article>
    </div>
  )
}

/** a scene part that rises into place; i orders them */
export function Rise({ i = 0, className = '', children }: { i?: number; className?: string; children: ReactNode }) {
  const still = useReducedMotion()
  return (
    <motion.div className={className} initial={still ? false : { opacity: 0, y: 8, filter: 'blur(4px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.45, ease: EASE, delay: 0.08 + i * 0.06 }}>
      {children}
    </motion.div>
  )
}

/** a hairline arrow between scene parts: across on wide screens, down on phones */
export function Arrow({ dashed = false }: { dashed?: boolean }) {
  return (
    <span aria-hidden className="flex shrink-0 rotate-90 items-center text-[var(--p-rest)] sm:rotate-0">
      <span className={`w-7 ${dashed ? 'border-t-[1.5px] border-dashed border-current' : 'h-[1.5px] bg-current'}`} />
      <svg width="6" height="8" viewBox="0 0 6 8" className="-ml-px">
        <path d="M0 0l6 4-6 4z" fill="currentColor" />
      </svg>
    </span>
  )
}

/** the app's own icon: the owner's upload, or its first letter on a tinted square */
export function AppIcon({ name, size = 40, src }: { name: string; size?: number; src?: string }) {
  if (src)
    return <img src={src} alt="" width={size} height={size} style={{ width: size, height: size }} className="shrink-0 rounded-[28%] object-cover outline outline-1 -outline-offset-1 outline-black/10 dark:outline-white/10" />
  return (
    <span style={{ width: size, height: size, fontSize: size * 0.45 }} className="flex shrink-0 items-center justify-center rounded-[28%] bg-[oklch(0.62_0.16_250)] font-semibold text-white shadow-[inset_0_1px_0_oklch(1_0_0/0.25),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.2)]">
      {name.trim()[0]?.toUpperCase() ?? 'A'}
    </span>
  )
}
