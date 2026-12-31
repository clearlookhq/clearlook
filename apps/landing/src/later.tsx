import { useEffect, useRef, useState, type ComponentType, type CSSProperties } from 'react'
import { phone } from './pre'

/* ─────────────────────────────────────────────────────────
 * LATER: heavy parts of a page (the app picture, the scenes) load after first paint.
 *   before    the prerender leaves these blocks empty and writes their height, on a wide screen
 *             and on a phone, so nothing below them moves when they load
 *   load      when the block comes within 800px of the screen; on wide screens also once the page
 *             is idle. A phone loads only what it is scrolled to: mounting them all froze it
 *   then      the real component replaces its copy, in place, at the same size
 * Without a prerendered copy (the dev server) the block is empty until it loads.
 * ───────────────────────────────────────────────────────── */

const heights = new Map<string, CSSProperties>()

/** call before React renders: remember the heights the prerender wrote */
export function keepPrerendered() {
  document.querySelectorAll<HTMLElement>('#root [data-later]').forEach((el) => {
    const h = el.style.getPropertyValue('--h')
    if (h) heights.set(el.dataset.later!, { '--h': h, '--hp': el.style.getPropertyValue('--hp') } as CSSProperties)
  })
}

export function Later({ id, load, className }: { id: string; load: () => Promise<ComponentType>; className?: string }) {
  const [C, setC] = useState<ComponentType | null>(null)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    let done = false
    const go = () => {
      if (done) return
      done = true
      load().then((c) => setC(() => c))
    }
    const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && go(), { rootMargin: '800px 0px' })
    // the page itself comes first: nothing heavy starts until it has loaded
    const watch = () => ref.current && io.observe(ref.current)
    const idle = () => ('requestIdleCallback' in window ? requestIdleCallback(go, { timeout: 3000 }) : setTimeout(go, 1500))
    const ready = () => {
      watch()
      if (!phone) idle()
    }
    if (document.readyState === 'complete') ready()
    else addEventListener('load', ready, { once: true })
    return () => {
      done = true
      io.disconnect()
      removeEventListener('load', ready)
    }
  }, [load])
  return (
    // until it loads, the block answers to its section's name, so /#everything still lands here
    <div ref={ref} data-later={id} id={C ? undefined : id} className={`scroll-mt-20 ${className ?? ''}`} style={C ? undefined : heights.get(id)}>
      {C ? <C /> : null}
    </div>
  )
}
