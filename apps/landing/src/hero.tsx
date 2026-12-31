import { useEffect, useRef, useState, type ReactNode } from 'react'
import { motion } from 'motion/react'
import { still } from './smooth'
import { runField } from './dotfield'

/* ─────────────────────────────────────────────────────────
 * HERO PIECES
 *   Tiles      Firecrawl's grid: rounded 101px tiles 1px apart, so the
 *              line colour shows only as a hairline with a concave star
 *              at each crossing; a dot in each tile; the words sit in
 *              one big rounded tile; sparks
 *              in rings on its top corners; a few cells hold glyphs
 *              code that moves: requests, a p95, a visitor count, a cursor
 *   (the app picture below the hero is showcase.tsx)
 * ───────────────────────────────────────────────────────── */

export const CELL = 101 // Firecrawl's tile
const RADIUS = 6
const ROWS = 8
// the merged tile the words sit in: columns -5 … 5, rows 1 … 4
export const M = { c0: -5, c1: 5, r0: 1, r1: 4 }

const ink = (a: number) => `oklch(1 0 0 / ${a})`

/** a four-point spark in a hairline ring; it turns slowly */
function Spark({ x, y }: { x: number; y: number }) {
  return (
    <span
      aria-hidden
      className="absolute z-[1] flex size-12 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full bg-[oklch(0.2_0.06_258)]"
      style={{ left: `calc(50% + ${x}px)`, top: y, boxShadow: `inset 0 0 0 1px ${ink(0.12)}` }}
    >
      <motion.svg viewBox="0 0 16 16" className="size-4 text-[oklch(0.8_0.12_245)]" animate={still ? undefined : { rotate: [0, 90] }} transition={{ duration: 6, repeat: Infinity, ease: 'easeInOut', repeatType: 'mirror' }}>
        <path d="M8 0c.5 4.2 1.8 6.9 8 8-6.2 1.1-7.5 3.8-8 8-.5-4.2-1.8-6.9-8-8 6.2-1.1 7.5-3.8 8-8z" fill="currentColor" />
      </motion.svg>
    </span>
  )
}

const Label = ({ children }: { children: string }) => (
  <span className="absolute top-3 left-3.5 font-mono text-[11px] tracking-[0.02em]" style={{ color: ink(0.28) }}>
    {children}
  </span>
)

/* code that lives in tiles: short mono lines, some of them ticking */

const Code = ({ children, className = '' }: { children: ReactNode; className?: string }) => (
  <span className={`absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 font-mono text-[10.5px] whitespace-nowrap ${className}`} style={{ color: ink(0.32) }} aria-hidden>
    {children}
  </span>
)

/** a value that moves on its own every so often */
function useTick(ms: number) {
  const [n, setN] = useState(0)
  useEffect(() => {
    if (still) return
    const i = setInterval(() => setN((v) => v + 1), ms)
    return () => clearInterval(i)
  }, [ms])
  return n
}

function P95() {
  const n = useTick(1400)
  const ms = [182, 176, 191, 168, 185, 179][n % 6]
  return (
    <Code>
      p95{' '}
      <span style={{ color: ink(0.55) }} className="tabular-nums">
        {ms}ms
      </span>
    </Code>
  )
}

function Requests() {
  const n = useTick(1100)
  const [m, path, code] = [
    ['GET', '/', 200],
    ['GET', '/pricing', 200],
    ['POST', '/v1/b', 200],
    ['GET', '/docs', 304],
  ][n % 4] as [string, string, number]
  return (
    <Code>
      {m} {path} <span style={{ color: code === 200 ? 'oklch(0.78 0.13 150 / 0.75)' : ink(0.5) }}>{code}</span>
    </Code>
  )
}

function Visitors() {
  const n = useTick(2300)
  return (
    <Code>
      visitors{' '}
      <span style={{ color: ink(0.6) }} className="tabular-nums">
        {(1284 + n).toLocaleString()}
      </span>
    </Code>
  )
}

function Cursor() {
  return (
    <Code className="flex items-center gap-1">
      <span>$ clearlook</span>
      <span className="inline-block h-3 w-[6px] animate-[blink_1.1s_steps(1)_infinite]" style={{ background: ink(0.5) }} />
    </Code>
  )
}

const GLYPHS: Record<string, ReactNode> = {
  '-6,0': <Code>{'<script defer>'}</Code>,
  '3,0': <Requests />,
  '-7,3': <P95 />,
  '6,2': <Visitors />,
  '-6,5': <Cursor />,
  '7,4': <Code>0 cookies</Code>,
  '-3,6': <Code>{'{ "$pageview" }'}</Code>,
  '4,6': <Code>w.js 2 KB</Code>,
}
const LABELS: Record<string, string> = { '-6,1': '[ 200 OK ]', '6,1': '[ $PAGEVIEW ]', '-6,4': '[ SQL ]', '6,4': '[ MCP ]' }

/** fadeTop: for the closing band, the grid comes out of the page instead of fading into it */
export function Tiles({ fadeTop = false }: { fadeTop?: boolean } = {}) {
  // Firecrawl's way: one sheet of line colour with a rounded hole for every tile. The tiles sit
  // 1px apart, so the colour shows only as a hairline, and at each crossing the four rounded
  // corners leave a small concave star. There is never a second line.
  const X0 = -13.5 * CELL
  const W = 27 * CELL
  const H = ROWS * CELL
  const holes: ReactNode[] = []
  const cells: ReactNode[] = []
  for (let r = 0; r < ROWS; r++)
    for (let c = -13; c <= 13; c++) {
      if (c >= M.c0 && c <= M.c1 && r >= M.r0 && r <= M.r1) continue
      const x = c * CELL - CELL / 2
      holes.push(<rect key={`${c},${r}`} x={x + 0.5} y={r * CELL + 0.5} width={CELL - 1} height={CELL - 1} rx={RADIUS} fill="#000" />)
      const key = `${c},${r}`
      cells.push(
        <div key={key} className="absolute" style={{ left: `calc(50% + ${x}px)`, top: r * CELL, width: CELL, height: CELL }}>
          {LABELS[key] && <Label>{LABELS[key]}</Label>}
          {GLYPHS[key] ?? <span className="absolute top-1/2 left-1/2 size-[3px] -translate-x-1/2 -translate-y-1/2 rounded-full" style={{ background: ink(0.16) }} />}
        </div>,
      )
    }
  const mx = (M.c0 - 0.5) * CELL
  const my = M.r0 * CELL
  holes.push(<rect key="merged" x={mx + 0.5} y={my + 0.5} width={(M.c1 - M.c0 + 1) * CELL - 1} height={(M.r1 - M.r0 + 1) * CELL - 1} rx={RADIUS} fill="#000" />)
  return (
    <div
      aria-hidden
      data-tiles
      className={`pointer-events-none absolute inset-x-0 top-0 overflow-hidden ${fadeTop ? '[mask-image:linear-gradient(to_bottom,transparent,#000_30%,#000_80%,transparent)]' : '[mask-image:linear-gradient(to_bottom,#000_70%,transparent)]'}`}
      style={{ height: H }}
    >
      <svg className="absolute top-0 left-1/2" width={W} height={H} viewBox={`${X0} 0 ${W} ${H}`} style={{ marginLeft: X0 }}>
        <defs>
          <mask id="tile-holes" maskUnits="userSpaceOnUse" x={X0} y={0} width={W} height={H}>
            <rect x={X0} y={0} width={W} height={H} fill="#fff" />
            {holes}
          </mask>
        </defs>
        <rect x={X0} y={0} width={W} height={H} fill={ink(0.075)} mask="url(#tile-holes)" />
      </svg>
      {cells}
      {!fadeTop && (
        <>
          <Spark x={(M.c0 - 0.5) * CELL} y={M.r0 * CELL} />
          <Spark x={(M.c1 + 0.5) * CELL} y={M.r0 * CELL} />
        </>
      )}
    </div>
  )
}

/* ── Kit dots: the stipple our illustrations are drawn in, as a field of traffic ──
 * A grid of dots whose size follows rolling hills of visits; denser at the sides, quiet in the
 * middle under the words, drifting left to right. Canvas, 30 fps, still with reduced motion. */

export function DotField({ height = 220, className = '' }: { height?: number; className?: string }) {
  const cv = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    if (!cv.current) return
    // rolling hills of traffic, quiet in the middle under the words
    return runField(
      cv.current,
      (u, v, t) => {
        const hill = 0.42 + 0.22 * Math.sin(u * 9 - t * 0.9) + 0.13 * Math.sin(u * 23 + t * 1.4) + 0.07 * Math.sin(u * 51 - t * 2.1)
        const edge = Math.min(1, Math.abs(u - 0.5) / 0.34)
        const top = 1 - Math.max(0.04, hill * (0.18 + 0.82 * edge * edge))
        return v < top ? 0 : Math.min(1, ((v - top) / (1 - top + 0.001)) * 1.4 + 0.15)
      },
      ['#dbe6ff', '#a9c0ff'],
      still,
    )
  }, [height])
  return <canvas ref={cv} aria-hidden className={`pointer-events-none block w-full ${className}`} style={{ height }} />
}

/* ── the showcase: windows in our modal ring ── */

/** the frosted ring our dialogs wear, around any window */
