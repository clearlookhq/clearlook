import { useEffect, useId, useMemo, useState } from 'react'
import './cards.css'
import { CELL, DOT, LIGHTS, N } from './dither'

/* ─────────────────────────────────────────────────────────
 * A CARD, DRAWN IN THE BROWSER
 *   The server works out where everything goes (internal/sharecards/layout.go) and sends a list.
 *   This draws the list as SVG and decides nothing, as the server's painter does for the PNG.
 *   An element with `if` shows only when its switch says so; `bind` takes the typed caption.
 * ───────────────────────────────────────────────────────── */

export type El = {
  t: 'text' | 'rect' | 'path' | 'fade' | 'photo' | 'set'
  if?: string
  x?: number
  y?: number
  w?: number
  h?: number
  r?: number
  c: string
  o?: number
  s?: string
  size?: number
  weight?: number
  anchor?: 'start' | 'middle' | 'end'
  track?: number
  bind?: 'caption'
  max?: number
  min?: number
  d?: string
  stroke?: number
  rot?: number
  px?: number
  py?: number
  c2?: string
  o2?: number
  dots?: Dots
}
/** the squares that shade a shape: how many are lit runs from a, at y, to b, h further down */
type Dots = { c: string; y: number; h: number; a: number; b: number }
export type SceneData = { w: number; h: number; paper: string; els: El[] }
export type Show = { site: boolean; link: boolean; caption: string }

const REST = '"Card Arabic", "Card Hebrew", "Card Deva", sans-serif'
// the weights the server asks for (type.go): 500 and 600 to read, the others to look at
const FACES: Record<number, [family: string, weight: number]> = {
  400: [`"Card Brush", "Card Display", ${REST}`, 400],
  500: [`"Card Inter", ${REST}`, 500],
  550: [`"Card Display", ${REST}`, 500],
  600: [`"Card Inter", ${REST}`, 600],
  800: [`"Card Display", ${REST}`, 800],
}
const face = (w = 500) => FACES[w] ?? FACES[500]
const RTL = /^[^A-Za-zÀ-ɏͰ-ӿऀ-ॿ]*[֐-׿؀-ۿݐ-ݿ]/

const shown = (cond: string | undefined, s: Show) =>
  !cond ||
  cond.split(' ').every((c) => {
    const k = c.replace('no-', '')
    const on = k === 'site' ? s.site : k === 'link' ? s.link : !!s.caption
    return on !== c.startsWith('no-')
  })

// one tile of dots, as wide as the scatter and as tall as the range. The server lights the same ones (art.go)
const tiles = new Map<string, string>()
const tileKey = (d: Dots) => `${d.y} ${d.h} ${d.a} ${d.b}`
function tile(d: Dots) {
  const key = tileKey(d)
  let s = tiles.get(key)
  if (s !== undefined) return s
  s = ''
  for (let r = Math.floor(d.y / CELL); r * CELL < d.y + d.h; r++) {
    const t = Math.max(0, Math.min(1, (r * CELL + CELL / 2 - d.y) / Math.max(1, d.h)))
    const tone = Math.floor((d.a + (d.b - d.a) * t) * 256 + 0.5)
    const row = (((r % N) + N) % N) * N
    for (let q = 0; q < N; q++) if (LIGHTS[row + q] < tone) s += `M${q * CELL} ${r * CELL}h${DOT}v${DOT}h-${DOT}z`
  }
  if (tiles.size > 400) tiles.clear()
  tiles.set(key, s)
  return s
}

let pen: CanvasRenderingContext2D | null = null
function wide(s: string, size: number, weight: number, track: number) {
  pen ??= document.createElement('canvas').getContext('2d')
  if (!pen) return 0
  const [family, w] = face(weight)
  pen.font = `${w} ${size}px ${family}`
  return pen.measureText(s).width + s.length * track * size
}

/** smaller until it fits, then cut, as the server does */
function fit(s: string, e: El): [string, number] {
  const weight = e.weight ?? 500
  const track = e.track ?? 0
  const max = e.max ?? 0
  let size = e.size ?? 16
  const w = wide(s, size, weight, track)
  if (!max || w <= max) return [s, size]
  const least = e.min ?? size
  for (size = Math.max(least, Math.floor(((size * max) / w) * 2) / 2); ; size = Math.max(least, size - 1)) {
    if (wide(s, size, weight, track) <= max) return [s, size]
    if (size === least) break
  }
  const r = [...s]
  while (r.length > 1 && wide(r.join('') + '…', size, weight, track) > max) r.pop()
  return [r.join('').trim() + '…', size]
}

const LETTERS = ['500 20px "Card Inter"', '600 20px "Card Inter"', '500 20px "Card Display"', '800 20px "Card Display"', '400 20px "Card Brush"']

/** redraw once the card's letters are here: a caption is measured with them */
function useLetters() {
  const [ready, set] = useState(() => LETTERS.every((f) => document.fonts.check(f)))
  useEffect(() => {
    if (!ready) Promise.all(LETTERS.map((f) => document.fonts.load(f))).finally(() => set(true))
  }, [ready])
  return ready
}

export function Scene({ scene, inks, show, label, className }: { scene: SceneData; inks: Record<string, string>; show: Show; label: string; className?: string }) {
  const ready = useLetters()
  const id = useId()
  const els = useMemo(() => scene.els.filter((e) => shown(e.if, show)), [scene, show.site, show.link, show.caption])
  // shapes shaded alike share a tile
  const shades = useMemo(() => {
    const m = new Map<string, Dots>()
    for (const e of els) if (e.dots) m.set(`${e.dots.c} ${tileKey(e.dots)}`, e.dots)
    return m
  }, [els])
  const names = [...shades.keys()]
  const dotted = (d: Dots) => `url(#${id}dots${names.indexOf(`${d.c} ${tileKey(d)}`)})`
  return (
    <svg viewBox={`0 0 ${scene.w} ${scene.h}`} role="img" aria-label={label} className={`card-scene ${className ?? ''}`} style={{ background: inks[scene.paper], opacity: ready ? 1 : 0, transition: 'background-color 220ms ease' }}>
      <defs>
        {[...shades.values()].map((d, i) => (
          <pattern key={i} id={`${id}dots${i}`} width={N * CELL} height={scene.h + CELL} patternUnits="userSpaceOnUse">
            <path d={tile(d)} fill={inks[d.c]} />
          </pattern>
        ))}
      </defs>
      {els.map((e, i) => {
        const fill = inks[e.c]
        const turn = e.rot ? `rotate(${e.rot} ${e.px ?? 0} ${e.py ?? 0})` : undefined
        // a photo fills its place; one of our own pictures sits at its own size. Either may be cut to a shape
        if (e.t === 'photo' || e.t === 'set') {
          const pic = <image href={e.s} x={e.x ?? 0} y={e.y ?? 0} width={e.w} height={e.h} preserveAspectRatio={e.t === 'photo' ? 'xMidYMid slice' : 'none'} />
          if (!e.d) return <g key={i}>{pic}</g>
          return (
            <g key={i} clipPath={`url(#${id}${i})`}>
              <clipPath id={`${id}${i}`}>
                <path d={e.d} />
              </clipPath>
              {pic}
            </g>
          )
        }
        if (e.t === 'fade')
          return (
            <g key={i}>
              <linearGradient id={`${id}${i}`} x1="0" x2="0" y1="0" y2="1">
                <stop stopColor={fill} stopOpacity={e.o || 0} />
                <stop offset="1" stopColor={inks[e.c2 ?? e.c]} stopOpacity={e.o2 || 0} />
              </linearGradient>
              <rect x={e.x ?? 0} y={e.y ?? 0} width={e.w} height={e.h} fill={`url(#${id}${i})`} shapeRendering="crispEdges" />
            </g>
          )
        if (e.t === 'rect') {
          const box = { x: e.x ?? 0, y: e.y ?? 0, width: e.w, height: e.h, rx: Math.min(e.r ?? 0, (e.w ?? 0) / 2, (e.h ?? 0) / 2) }
          return (
            <g key={i} transform={turn}>
              <rect {...box} fill={fill} opacity={e.o || 1} />
              {e.dots && <rect {...box} fill={dotted(e.dots)} />}
            </g>
          )
        }
        if (e.t === 'path')
          return (
            <g key={i} transform={turn}>
              <path d={e.d} fill={e.stroke ? 'none' : fill} stroke={e.stroke ? fill : undefined} strokeWidth={e.stroke} strokeLinecap={(e.stroke ?? 0) > 3 ? 'round' : 'butt'} strokeLinejoin="round" opacity={e.o || 1} />
              {e.dots && <path d={e.d} fill={dotted(e.dots)} />}
            </g>
          )
        const [s, size] = e.bind === 'caption' ? fit(show.caption, e) : [e.s ?? '', e.size ?? 16]
        const rtl = RTL.test(s)
        // the anchor is the side as seen; SVG's follows the way the text reads
        const anchor = e.anchor === 'middle' ? 'middle' : (e.anchor === 'end') !== rtl ? 'end' : 'start'
        const [family, weight] = face(e.weight)
        return (
          <text key={i} x={e.x ?? 0} y={e.y ?? 0} fill={fill} fontFamily={family} fontWeight={weight} fontSize={size} textAnchor={anchor} direction={rtl ? 'rtl' : 'ltr'} transform={turn} style={{ letterSpacing: rtl || !e.track ? undefined : `${e.track}em`, fontKerning: 'normal' }}>
            {s}
          </text>
        )
      })}
    </svg>
  )
}
