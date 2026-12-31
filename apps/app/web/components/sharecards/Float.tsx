import { useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence, motion } from 'motion/react'
import { cn } from '@platform/ui/components/cn'

/** a small panel beside the thing that opened it, over everything: opens and leaves like our menus */
export function Float({ by, open, onClose, label, align = 'start', width, className, children }: { by: RefObject<HTMLElement | null>; open: boolean; onClose: () => void; label: string; align?: 'start' | 'end'; width: number; className?: string; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null)
  const [at, setAt] = useState<{ left: number; top: number; up: boolean } | null>(null)
  const shut = useRef(onClose)
  shut.current = onClose

  useLayoutEffect(() => {
    if (!open) return setAt(null)
    const place = () => {
      const t = by.current?.getBoundingClientRect()
      if (!t) return
      const h = box.current?.offsetHeight ?? 340
      const w = Math.min(width, innerWidth - 16)
      const below = innerHeight - t.bottom - 16
      const up = below < h && t.top - 16 > below
      const top = up ? t.top - 8 - h : t.bottom + 8
      setAt({ left: Math.max(8, Math.min(innerWidth - w - 8, align === 'start' ? t.left : t.right - w)), top: Math.max(8, Math.min(innerHeight - h - 8, top)), up })
    }
    place()
    const then = requestAnimationFrame(() => {
      place() // once more, now its height is known
      ;(box.current?.querySelector<HTMLElement>('[data-first]') ?? box.current)?.focus({ preventScroll: true })
    })
    const away = (e: PointerEvent) => {
      const t = e.target as Node
      if (!box.current?.contains(t) && !by.current?.contains(t)) shut.current()
    }
    addEventListener('pointerdown', away)
    addEventListener('scroll', place, true)
    addEventListener('resize', place)
    return () => {
      cancelAnimationFrame(then)
      removeEventListener('pointerdown', away)
      removeEventListener('scroll', place, true)
      removeEventListener('resize', place)
    }
  }, [open, align, width, by])

  return createPortal(
    <AnimatePresence>
      {open && at && (
        <motion.div
          ref={box}
          role="dialog"
          aria-label={label}
          tabIndex={-1}
          onKeyDown={(e) => {
            if (e.key !== 'Escape') return
            e.stopPropagation() // the card's own window stays open
            shut.current()
            by.current?.focus()
          }}
          initial={{ opacity: 0, scale: 0.97, y: at.up ? 4 : -4, filter: 'blur(4px)' }}
          animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.24, ease: [0.32, 0.72, 0, 1] } }}
          exit={{ opacity: 0, scale: 0.98, y: at.up ? 2 : -2, filter: 'blur(2px)', transition: { duration: 0.14, ease: [0.4, 0, 1, 1] } }}
          style={{ left: at.left, top: at.top, width, maxWidth: 'calc(100vw - 16px)', transformOrigin: `${at.up ? 'bottom' : 'top'} ${align === 'start' ? 'left' : 'right'}` }}
          className={cn('fixed z-[100] outline-none', className)}
        >
          {children}
        </motion.div>
      )}
    </AnimatePresence>,
    document.body,
  )
}

export const PANEL = 'bg-raised shadow-[0_0_0_1px_var(--line),0_16px_40px_-10px_oklch(from_var(--shadow-ink)_l_c_h/0.28),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]'
