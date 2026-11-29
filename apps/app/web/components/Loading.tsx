import { useEffect, useState } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { DotArt, useArt } from '@platform/ui/kit/DotArt'

/* ─────────────────────────────────────────────────────────
 * LOADING: our empty states, in motion
 *
 *     0ms   nothing (a fast answer never flashes a loader)
 *   180ms   the Kit "loading" piece fades up: a ring of blocks
 *           lighting one after another; a short line under it
 *  4000ms   still waiting: the line changes to say so, so a slow
 *           question never looks stuck (the ring keeps going)
 *
 *   sizes   screen (the whole window, while the app starts)
 *           page   (where a list or a page will be)
 *           inline (a card, a tile, a menu)
 *   Screen readers hear the line once; reduced motion keeps the
 *   art still (DotArt already honours it).
 * ───────────────────────────────────────────────────────── */

const TIMING = { appear: 180, slow: 4000 }
const EASE = [0.32, 0.72, 0, 1] as const

type Size = 'screen' | 'page' | 'inline'

export function Loading({ label = 'Loading', size = 'page', slowLabel = 'Still working. Big ranges take a little longer.' }: { label?: string; size?: Size; slowLabel?: string }) {
  const [stage, setStage] = useState<0 | 1 | 2>(0)
  useEffect(() => {
    const a = setTimeout(() => setStage(1), TIMING.appear)
    const b = setTimeout(() => setStage(2), TIMING.slow)
    return () => (clearTimeout(a), clearTimeout(b))
  }, [])
  const slow = stage === 2
  const ill = useArt('loading')
  const big = size !== 'inline'
  const box = big ? 'h-[150px] w-[190px]' : 'h-[72px] w-[96px]'
  const wrap = size === 'screen' ? 'flex min-h-dvh items-center justify-center bg-panel' : size === 'page' ? 'flex w-full flex-1 items-center justify-center self-stretch px-6 py-14' : 'flex w-full flex-1 items-center justify-center self-stretch px-4 py-6'
  return (
    <div className={wrap} role="status" aria-live="polite" aria-busy="true">
      <AnimatePresence>
        {stage > 0 && (
          <motion.div
            className="flex flex-col items-center text-center"
            initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
            animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
            transition={{ duration: 0.4, ease: EASE }}
          >
            <div className={`relative ${box}`}>
              {ill && (
                <div className="absolute inset-0">
                  <DotArt ill={ill} maxPitch={big ? 3.2 : 2} />
                </div>
              )}
            </div>
            <AnimatePresence initial={false} mode="wait">
              <motion.p
                key={slow ? 'slow' : 'now'}
                className={`shimmer-text max-w-[320px] text-pretty ${big ? 'mt-7 text-md' : 'mt-4 text-sm'}`}
                initial={{ opacity: 0, y: 3 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -3 }}
                transition={{ duration: 0.2, ease: EASE }}
              >
                {slow ? slowLabel : label}
              </motion.p>
            </AnimatePresence>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
