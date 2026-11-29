import { animate, useMotionValue, useMotionValueEvent } from 'motion/react'
import { useEffect, useRef, useState } from 'react'

/** A number that glides to its new value (0.6 s, eased out), like the reference film's figures.
 *  Tabular figures so nothing shifts; reduced motion jumps straight there. */
export function CountUp({ value, format = (n) => Math.round(n).toLocaleString(), className }: { value: number; format?: (n: number) => string; className?: string }) {
  const mv = useMotionValue(value)
  const [shown, setShown] = useState(value)
  const first = useRef(true)
  useMotionValueEvent(mv, 'change', setShown)
  useEffect(() => {
    if (first.current || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      first.current = false
      mv.set(value)
      setShown(value)
      return
    }
    const c = animate(mv, value, { duration: 0.6, ease: [0.22, 1, 0.36, 1] })
    return () => c.stop()
  }, [value, mv])
  return <span className={`tabular ${className ?? ''}`}>{format(shown)}</span>
}
