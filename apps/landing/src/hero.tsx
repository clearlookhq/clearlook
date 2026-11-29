import { useEffect, useRef, useState, type ReactNode } from 'react'
import { motion } from 'motion/react'
import { Play } from 'lucide-react'
import { Activity, BarChart3, Bell, Bug, Clapperboard, Database, Flame, Globe2, LayoutGrid, Link2, ShieldCheck, Users } from 'lucide-react'
import { Sidebar, type NavGroup } from '../../app/web/Sidebar'
import { WebPage } from '../../app/web/pages/Web'
import type { Me, Project } from '../../app/web/lib/api'
import { gsap, still } from './smooth'
import { runField } from './dotfield'

/* ─────────────────────────────────────────────────────────
 * HERO PIECES
 *   Tiles      Firecrawl's grid: rounded 101px tiles 1px apart, so the
 *              line colour shows only as a hairline with a concave star
 *              at each crossing; a dot in each tile; the words sit in
 *              one big rounded tile; sparks
 *              in rings on its top corners; a few cells hold glyphs
 *              code that moves: requests, a p95, a visitor count, a cursor
 *   Showcase   Attio's picture: the app in our modal ring, with a
 *              Slack alert, a terminal asking Clearlook through MCP
 *              and a replay around it, each in the same frosted ring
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
    <span aria-hidden className="absolute z-[1] flex size-12 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full bg-[oklch(0.2_0.06_258)]" style={{ left: `calc(50% + ${x}px)`, top: y, boxShadow: `inset 0 0 0 1px ${ink(0.12)}` }}>
      <motion.svg viewBox="0 0 16 16" className="size-4 text-[oklch(0.8_0.12_245)]" animate={still ? undefined : { rotate: [0, 90] }} transition={{ duration: 6, repeat: Infinity, ease: 'easeInOut', repeatType: 'mirror' }}>
        <path d="M8 0c.5 4.2 1.8 6.9 8 8-6.2 1.1-7.5 3.8-8 8-.5-4.2-1.8-6.9-8-8 6.2-1.1 7.5-3.8 8-8z" fill="currentColor" />
      </motion.svg>
    </span>
  )
}

const Label = ({ children }: { children: string }) => <span className="absolute top-3 left-3.5 font-mono text-[11px] tracking-[0.02em]" style={{ color: ink(0.28) }}>{children}</span>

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
  return <Code>p95 <span style={{ color: ink(0.55) }} className="tabular-nums">{ms}ms</span></Code>
}

function Requests() {
  const n = useTick(1100)
  const [m, path, code] = [['GET', '/', 200], ['GET', '/pricing', 200], ['POST', '/v1/b', 200], ['GET', '/docs', 304]][n % 4] as [string, string, number]
  return <Code>{m} {path} <span style={{ color: code === 200 ? 'oklch(0.78 0.13 150 / 0.75)' : ink(0.5) }}>{code}</span></Code>
}

function Visitors() {
  const n = useTick(2300)
  return <Code>visitors <span style={{ color: ink(0.6) }} className="tabular-nums">{(1284 + n).toLocaleString()}</span></Code>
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
  '4,6': <Code>w.js  2 KB</Code>,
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
  for (let r = 0; r < ROWS; r++) for (let c = -13; c <= 13; c++) {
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
    <div aria-hidden className={`pointer-events-none absolute inset-x-0 top-0 overflow-hidden ${fadeTop ? '[mask-image:linear-gradient(to_bottom,transparent,#000_30%,#000_80%,transparent)]' : '[mask-image:linear-gradient(to_bottom,#000_70%,transparent)]'}`} style={{ height: H }}>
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
    return runField(cv.current, (u, v, t) => {
      const hill = 0.42 + 0.22 * Math.sin(u * 9 - t * 0.9) + 0.13 * Math.sin(u * 23 + t * 1.4) + 0.07 * Math.sin(u * 51 - t * 2.1)
      const edge = Math.min(1, Math.abs(u - 0.5) / 0.34)
      const top = 1 - Math.max(0.04, hill * (0.18 + 0.82 * edge * edge))
      return v < top ? 0 : Math.min(1, ((v - top) / (1 - top + 0.001)) * 1.4 + 0.15)
    }, ['#dbe6ff', '#a9c0ff'], still)
  }, [height])
  return <canvas ref={cv} aria-hidden className={`pointer-events-none block w-full ${className}`} style={{ height }} />
}

/* ── the showcase: windows in our modal ring ── */

/** the frosted ring our dialogs wear, around any window */
function Ring({ children, className = '', dark = false }: { children: ReactNode; className?: string; dark?: boolean }) {
  return (
    <div className={`rounded-[20px] p-1.5 backdrop-blur-xl ${dark ? 'bg-[oklch(0.3_0.03_258/0.35)]' : 'bg-[color-mix(in_oklab,var(--raised)_55%,transparent)]'} shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_28px_64px_-16px_oklch(0.25_0.06_258/0.32),0_6px_16px_-6px_oklch(0.25_0.06_258/0.12)] ${className}`}>
      {children}
    </div>
  )
}

const Dots = ({ dark = false }: { dark?: boolean }) => (
  <span className="flex gap-1.5" aria-hidden>
    {['#ff5f57', '#febc2e', '#28c840'].map((c) => <span key={c} className="size-2.5 rounded-full" style={{ background: c, opacity: dark ? 0.9 : 1 }} />)}
  </span>
)

function SlackCard() {
  return (
    <Ring>
      <div className="w-[300px] overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]">
        <div className="flex items-center gap-3 border-b border-[var(--neutral-4)] px-3.5 py-2.5"><Dots /><span className="text-sm font-medium text-fg-1"># alerts</span><span className="ml-auto rounded-[6px] bg-[var(--neutral-3)] px-1.5 py-px text-xs text-fg-3">Example</span></div>
        <div className="flex gap-2.5 p-3.5">
          <span className="flex size-8 shrink-0 items-center justify-center rounded-[8px] bg-fg-1 text-panel">
            <svg viewBox="0 0 20 20" className="size-[18px]" aria-hidden><rect x="2.5" y="5" width="15" height="10" rx="5" fill="none" stroke="currentColor" strokeWidth="2.4" /><circle cx="12.5" cy="10" r="1.6" fill="currentColor" /></svg>
          </span>
          <div className="min-w-0 text-md text-fg-1">
            <div className="flex items-baseline gap-1.5"><span className="font-medium">Clearlook</span><span className="text-sm text-fg-4">14:09</span></div>
            <p className="text-pretty text-fg-2">Sign-ups dropped 38% on <span className="font-mono text-[12.5px]">/signup</span>. An error started at 14:05.</p>
          </div>
        </div>
      </div>
    </Ring>
  )
}

const ASK = 'why did sign-ups drop on tuesday?'

function Terminal() {
  const [n, setN] = useState(still ? ASK.length : 0)
  const [done, setDone] = useState(still)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (still) return
    let i = 0
    let timer: ReturnType<typeof setTimeout>
    const io = new IntersectionObserver(([e]) => {
      if (!e.isIntersecting) return
      io.disconnect()
      const type = () => {
        i++
        setN(i)
        if (i < ASK.length) timer = setTimeout(type, 45 + Math.random() * 50)
        else timer = setTimeout(() => setDone(true), 500)
      }
      timer = setTimeout(type, 600)
    })
    if (box.current) io.observe(box.current)
    return () => (io.disconnect(), clearTimeout(timer))
  }, [])
  return (
    <Ring dark>
      <div ref={box} className="w-[380px] overflow-hidden rounded-[14px] bg-[oklch(0.18_0.012_258)] font-mono text-[12px] leading-[19px] text-[oklch(0.86_0.01_258)] shadow-[0_0_0_1px_oklch(1_0_0/0.06)]">
        <div className="flex items-center gap-3 px-3.5 py-2.5"><Dots dark /><span className="text-[oklch(0.6_0.01_258)]">claude</span></div>
        <div className="min-h-[164px] px-4 pb-3">
          <div><span className="text-[oklch(0.72_0.12_245)]">&gt;</span> {ASK.slice(0, n)}{!done && <span className="ml-px inline-block h-3.5 w-[7px] translate-y-[2px] animate-[blink_1s_steps(1)_infinite] bg-[oklch(0.86_0.01_258)]" />}</div>
          {done && (
            <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.3 }} className="mt-2 flex flex-col gap-0.5 text-[oklch(0.68_0.01_258)]">
              <span><span className="text-[oklch(0.72_0.14_150)]">●</span> clearlook · web_overview <span className="text-[oklch(0.5_0.01_258)]">(tuesday vs last 4)</span></span>
              <span><span className="text-[oklch(0.72_0.14_150)]">●</span> clearlook · errors <span className="text-[oklch(0.5_0.01_258)]">(/signup, 14:00 to 18:00)</span></span>
              <span className="mt-1.5 text-[oklch(0.86_0.01_258)]">Sign-ups fell 38%, all on /signup. A TypeError</span>
              <span className="text-[oklch(0.86_0.01_258)]">spiked there from 14:05 until the 17:20 deploy.</span>
            </motion.div>
          )}
        </div>
        <div className="border-t border-[oklch(1_0_0/0.06)] px-4 py-2 text-[11px] text-[oklch(0.55_0.01_258)]"><span className="text-[oklch(0.72_0.12_245)]">▸▸</span> clearlook mcp · read only</div>
      </div>
    </Ring>
  )
}

function ReplayCard() {
  return (
    <Ring>
      <div className="w-[280px] overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]">
        <div className="flex items-center gap-3 border-b border-[var(--neutral-4)] px-3.5 py-2.5"><Dots /><span className="truncate text-sm font-medium text-fg-1">Replay · /signup</span></div>
        <div className="p-3">
          <div className="relative h-[150px] overflow-hidden rounded-[8px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)]" aria-hidden>
            <div className="absolute top-4 left-4 h-2.5 w-24 rounded-full bg-[var(--neutral-5)]" />
            <div className="absolute top-10 left-4 h-7 w-[200px] rounded-[6px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]" />
            <div className="absolute top-[86px] left-4 h-7 w-[200px] rounded-[6px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]" />
            <div className="absolute top-[124px] left-4 h-5 w-20 rounded-[6px] bg-[var(--accent)] opacity-80" />
            <motion.svg viewBox="0 0 16 16" className="absolute size-4 text-fg-1" animate={still ? { x: 60, y: 126 } : { x: [190, 120, 60, 60], y: [30, 60, 126, 126] }} transition={{ duration: 4, repeat: Infinity, ease: [0.32, 0.72, 0, 1], times: [0, 0.4, 0.75, 1] }}>
              <path d="M2 1l11 6.5-5 1.2-2.2 4.8z" fill="currentColor" />
            </motion.svg>
          </div>
          <div className="mt-2.5 flex items-center gap-2">
            <Play className="size-3.5 text-fg-2" />
            <div className="h-1 flex-1 overflow-hidden rounded-full bg-[var(--neutral-4)]">
              <motion.div className="h-full bg-fg-1" animate={still ? { width: '62%' } : { width: ['0%', '100%'] }} transition={{ duration: 4, repeat: Infinity, ease: 'linear' }} />
            </div>
            <span className="text-sm text-fg-3 tabular-nums">0:42</span>
          </div>
          <div className="mt-2 rounded-[7px] px-2.5 py-1.5 font-mono text-[11.5px] text-negative-text shadow-[0_0_0_1px_var(--neutral-4)]">TypeError: plan is undefined</div>
        </div>
      </div>
    </Ring>
  )
}

/* ── the real app: its Sidebar and Web page, answering from the sample site (sample.ts),
 *    drawn at the app's own size and scaled to fit the window; looked at, not used ── */

const NAV = [
  { id: 'web', label: 'Web', icon: <Globe2 /> },
  { id: 'replays', label: 'Replays', icon: <Clapperboard /> },
  { id: 'heatmaps', label: 'Heatmaps', icon: <Flame /> },
  { id: 'uptime', label: 'Uptime', icon: <Activity /> },
  { id: 'errors', label: 'Errors', icon: <Bug /> },
  { id: 'security', label: 'Security', icon: <ShieldCheck /> },
  { id: 'links', label: 'Links', icon: <Link2 /> },
  { id: 'alerts', label: 'Alerts', icon: <Bell /> },
  { id: 'insights', label: 'Insights', icon: <BarChart3 /> },
  { id: 'dashboards', label: 'Dashboards', icon: <LayoutGrid /> },
  { id: 'people', label: 'People', icon: <Users /> },
  { id: 'data', label: 'Data', icon: <Database /> },
] as const
const GROUPS: NavGroup[] = [
  { id: 'analytics', label: 'Analytics', items: ['web', 'replays', 'heatmaps', 'insights', 'dashboards', 'people'] },
  { id: 'monitoring', label: 'Monitoring', items: ['uptime', 'errors', 'security', 'alerts'] },
  { id: 'tools', label: 'Tools', items: ['links', 'data'] },
]
const PROJECT: Project = { id: 1, name: 'example.com', timezone: 'Europe/London', trackingMode: 'consent_free', org: 'Example', orgId: 1, keyPrefix: 'pk_live', role: 'viewer' }
const ME: Me = { user: { id: 1, email: 'you@example.com', name: 'Ada Okafor', admin: false, verified: true, hasPassword: true }, organisations: [{ id: 1, name: 'Example', role: 'owner', enforceSso: false }], projects: [PROJECT] }

const APP_W = 1360
const APP_H = 860
const SIDE = 248 // the sidebar's width

/* the demo plays itself: a cursor picks a metric, scrubs the chart, opens a tab; it loops until a
 * visitor's own pointer comes in, then steps aside and the window is theirs */
const TOUR: { find: string; act: 'click' | 'scrub' }[] = [
  { find: 'metric:Pageviews', act: 'click' },
  { find: 'chart', act: 'scrub' },
  { find: 'tab:Referrers', act: 'click' },
  { find: 'metric:Visitors', act: 'click' },
  { find: 'chart', act: 'scrub' },
  { find: 'tab:Channels', act: 'click' },
]

function locate(root: HTMLElement, what: string): HTMLElement | null {
  const [kind, label] = what.split(':')
  if (kind === 'chart') return root.querySelector('section[aria-label$="over time"]')
  const pool = kind === 'metric' ? root.querySelectorAll('[aria-label="Chart metric"] [role="tab"], [aria-label="Chart metric"] button') : root.querySelectorAll('[role="tab"], button')
  return ([...pool] as HTMLElement[]).find((e) => e.textContent?.trim().startsWith(label)) ?? null
}

function AppShot() {
  const box = useRef<HTMLDivElement>(null)
  const app = useRef<HTMLDivElement>(null)
  const cursor = useRef<HTMLDivElement>(null)
  const [k, setK] = useState(0.75)
  const [mine, setMine] = useState(false) // the visitor has taken over
  useEffect(() => {
    const el = box.current
    if (!el) return
    // a phone shows the page at a readable size, sidebar cropped away (Linear's phone hero), not the whole app shrunk
    const fit = () => setK(el.clientWidth < 640 ? Math.max(el.clientWidth / APP_W, el.clientWidth / (APP_W - SIDE) * 1.45) : el.clientWidth / APP_W)
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  useEffect(() => {
    if (still || mine) return
    let alive = true
    let seen = false
    const io = new IntersectionObserver(([e]) => (seen = e.isIntersecting))
    if (box.current) io.observe(box.current)
    const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))
    const glide = (x: number, y: number, ms = 900) =>
      new Promise<void>((r) => gsap.to(cursor.current, { x, y, duration: ms / 1000, ease: 'power2.inOut', onComplete: r }))
    const at = (el: HTMLElement, fx = 0.5, fy = 0.5) => {
      const b = box.current!.getBoundingClientRect()
      const r = el.getBoundingClientRect()
      return { x: r.left - b.left + r.width * fx, y: r.top - b.top + r.height * fy, cx: r.left + r.width * fx, cy: r.top + r.height * fy }
    }
    const fire = (el: Element, type: string, cx: number, cy: number) => {
      el.dispatchEvent(new PointerEvent(type.replace('mouse', 'pointer'), { bubbles: true, clientX: cx, clientY: cy, pointerType: 'mouse' }))
      el.dispatchEvent(new MouseEvent(type, { bubbles: true, clientX: cx, clientY: cy }))
    }
    ;(async () => {
      await wait(1800)
      for (let i = 0; alive; i = (i + 1) % TOUR.length) {
        if (!seen) {
          await wait(600)
          continue
        }
        const step = TOUR[i]
        const el = box.current && locate(box.current, step.find)
        if (!el) {
          await wait(400)
          continue
        }
        if (step.act === 'click') {
          const p = at(el)
          await glide(p.x, p.y)
          if (!alive) return
          gsap.fromTo(cursor.current, { scale: 0.86 }, { scale: 1, duration: 0.25, ease: 'power2.out' })
          el.click()
          await wait(1400)
        } else {
          const plot = (el.querySelector('canvas, svg') as HTMLElement | null) ?? el
          const a = at(plot, 0.15, 0.5)
          await glide(a.x, a.y)
          for (let s = 0; s <= 40 && alive; s++) {
            const p = at(plot, 0.15 + (0.7 * s) / 40, 0.5)
            gsap.set(cursor.current, { x: p.x, y: p.y })
            const target = document.elementFromPoint(p.cx, p.cy) ?? plot
            fire(target, 'mousemove', p.cx, p.cy)
            await wait(45)
          }
          await wait(900)
          const end = at(plot, 0.85, 0.5)
          fire(document.elementFromPoint(end.cx, end.cy) ?? plot, 'mouseleave', end.cx, end.cy)
          fire(plot, 'pointerleave', end.cx, end.cy)
        }
      }
    })()
    return () => {
      alive = false
      io.disconnect()
    }
  }, [mine])
  return (
    <div
      ref={box}
      onPointerEnter={(e) => e.isTrusted && setMine(true)}
      className="relative overflow-hidden rounded-[14px] bg-panel shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]"
      style={{ height: Math.min(APP_H * k, 520) }}
    >
      <div ref={app} className="flex origin-top-left" style={{ width: APP_W, height: APP_H, transform: `scale(${k})${k * APP_W > (box.current?.clientWidth ?? 1e9) + 1 ? ` translateX(-${SIDE}px)` : ''}` }} aria-label="A live demo of the Clearlook app with a sample site" role="region">
        <aside inert className="pointer-events-none h-full w-[248px] shrink-0 border-r border-line bg-[color-mix(in_oklab,var(--chrome)_50%,var(--panel))] select-none">
          <Sidebar project={PROJECT} me={ME} items={NAV} groups={GROUPS} section="web" collapsed={false} onCollapse={() => {}} onSignedOut={() => {}} />
        </aside>
        {/* the app\u2019s floating date dock shows when its top bar leaves the screen; in this window it would only cover the cards */}
        <main className="h-full min-w-0 flex-1 overflow-hidden [&_.fixed]:hidden">
          <WebPage project={PROJECT} />
        </main>
      </div>
      {/* the guide's cursor; it fades away when the visitor takes over */}
      <div ref={cursor} aria-hidden className={`pointer-events-none absolute top-0 left-0 z-10 transition-opacity duration-300 ${mine || still ? 'opacity-0' : 'opacity-100'}`} style={{ transform: 'translate(420px, 220px)' }}>
        <svg viewBox="0 0 20 20" className="size-5 -translate-x-[3px] -translate-y-[2px] drop-shadow-[0_2px_4px_oklch(0_0_0/0.25)]">
          <path d="M3 2l13 7.6-5.9 1.4-2.6 5.6z" fill="var(--fg-1)" stroke="white" strokeWidth="1.4" strokeLinejoin="round" />
        </svg>
      </div>
    </div>
  )
}

export function Showcase() {
  return (
    <div className="relative">
      <div data-win="main" className="relative z-[2] mx-auto max-w-[1040px]">
        <Ring><AppShot /></Ring>
      </div>
      <div data-win="slack" className="absolute top-[-44px] left-[-28px] z-[1] hidden lg:block xl:left-[-150px]"><SlackCard /></div>
      <div data-win="term" className="absolute bottom-[-56px] left-[-20px] z-[3] hidden md:block xl:left-[-110px]"><Terminal /></div>
      <div data-win="replay" className="absolute top-[120px] right-[-24px] z-[1] hidden lg:block xl:right-[-170px]"><ReplayCard /></div>
    </div>
  )
}
