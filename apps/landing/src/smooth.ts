import Lenis from 'lenis'
import 'lenis/dist/lenis.css'
import { gsap } from 'gsap'
import { ScrollTrigger } from 'gsap/ScrollTrigger'

/* Smooth scrolling (Lenis) on GSAP's clock, so ScrollTrigger reads the same position every frame.
 * Anchor links glide to their section under the sticky nav. Off with reduced motion: the page
 * scrolls natively and every scroll effect shows its end state. */

gsap.registerPlugin(ScrollTrigger)

export const still = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches

export function startSmooth() {
  if (still) return
  const lenis = new Lenis({ lerp: 0.1, anchors: { offset: -72 } })
  lenis.on('scroll', ScrollTrigger.update)
  gsap.ticker.add((t) => lenis.raf(t * 1000))
  gsap.ticker.lagSmoothing(0)
}

export { gsap, ScrollTrigger }
