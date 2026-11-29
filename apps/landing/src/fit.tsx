import { useLayoutEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'

/* ─────────────────────────────────────────────────────────
 * ONE PAGE COLUMN, PICTURES THAT SHRINK WHOLE (Linear's way)
 *   PAGE    1344px of content, 32px gutters (24px on phones), on every
 *           section, so every edge lines up from phone to 2560 wide
 *   Fit     a picture is drawn at the size it was designed for and scaled
 *           down as one piece when its box is narrower, never clipped or
 *           squeezed; it never scales up
 * ───────────────────────────────────────────────────────── */

export const PAGE = 'mx-auto w-full max-w-[1408px] px-6 sm:px-8'

export function Fit({ w, h, children, className = '' }: { w: number; h: number; children: ReactNode; className?: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const [k, setK] = useState(1)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const f = () => setK(Math.min(1, el.clientWidth / w))
    f()
    const ro = new ResizeObserver(f)
    ro.observe(el)
    return () => ro.disconnect()
  }, [w])
  return (
    <div ref={ref} className={`relative w-full shrink-0 ${className}`} style={{ height: h * k }}>
      <div className="absolute top-0 left-1/2 origin-top" style={{ width: w, height: h, transform: `translateX(-50%) scale(${k})` }}>
        {children}
      </div>
    </div>
  )
}

const q = typeof matchMedia === 'function' ? matchMedia('(max-width: 639px)') : null
/** true below 640px wide (a phone) */
export function useNarrow() {
  return useSyncExternalStore(
    (on) => (q?.addEventListener('change', on), () => q?.removeEventListener('change', on)),
    () => q?.matches ?? false,
    () => false,
  )
}
