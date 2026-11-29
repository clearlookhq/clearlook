import { useEffect, useRef, useState, type ReactNode } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import type { SimpleIcon } from 'simple-icons'
import { LineChart } from '../../app/web/components/LineChart'
import { Breakdown } from '../../app/web/components/MiniCharts'
import { DotMatrix, type Variant } from './dotmatrix'
import { still } from './smooth'
import { runField } from './dotfield'

/* ─────────────────────────────────────────────────────────
 * THE AI APPS, AS PRODUCT PICTURES (02)
 *   Stipple   the Kit's dot stipple as the stage's floor: dots on a
 *             grid, bigger and brighter toward the foot and the
 *             sides, a slow shimmer through them (Attio's lines, ours)
 *   Window    one app window per AI: a chat (Claude, ChatGPT, other
 *             apps), a terminal (Claude Code) or an editor (Cursor);
 *             each plays: the question, Clearlook reading (the dot
 *             matrix loader), the answer with a result card built
 *             from the app's own charts
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

/* ── the floor ── */

export function Stipple() {
  const cv = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    if (!cv.current) return
    // denser toward the foot and the sides, quiet in the middle, a slow shimmer through it
    return runField(cv.current, (u, v, t) => {
      const edge = Math.min(1, Math.abs(u - 0.5) / 0.5)
      return Math.max(0, 0.55 * v * v + 0.55 * edge * edge - 0.12) + 0.06 * Math.sin(u * 14 + v * 9 - t * 0.8)
    }, ['#7d8fbf', '#a9c0ff'], still)
  }, [])
  return <canvas ref={cv} aria-hidden className="pointer-events-none absolute inset-0 size-full" />
}

/* ── the result cards, from the app's own charts ── */

const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']

function VisitorsCard() {
  return (
    <div className="mt-2.5 rounded-[12px] bg-panel p-3.5 shadow-[0_0_0_1px_var(--neutral-5)]">
      <div className="flex items-baseline justify-between">
        <span className="text-sm text-fg-3">Visitors, launch week</span>
        <span className="text-sm text-positive-text tabular-nums">+31%</span>
      </div>
      <div className="mt-0.5 text-xl font-medium text-fg-1 tabular-nums">9,412</div>
      <div className="mt-2">
        <LineChart labels={DAYS} series={[980, 1120, 2410, 1720, 1310, 920, 952]} compare={[760, 820, 870, 900, 840, 610, 640]} format={(n) => n.toLocaleString()} height={92} name="Visitors" />
      </div>
    </div>
  )
}

function FunnelCard() {
  const steps = [['Visited /pricing', 100], ['Picked a plan', 46], ['Started checkout', 31], ['Paid', 19]] as const
  return (
    <div className="mt-2.5 rounded-[12px] bg-panel p-3.5 shadow-[0_0_0_1px_var(--neutral-5)]">
      <div className="text-sm text-fg-3">Pricing to paid, last 7 days</div>
      <div className="mt-3 flex flex-col gap-2">
        {steps.map(([name, pct], i) => (
          <div key={name} className="flex items-center gap-3">
            <span className="w-[118px] shrink-0 truncate text-sm text-fg-2">{name}</span>
            <div className="h-2 flex-1 overflow-hidden rounded-full bg-[var(--neutral-3)]">
              <motion.div className="h-full rounded-full bg-[var(--accent)]" initial={{ width: 0 }} animate={{ width: `${pct}%` }} transition={{ duration: 0.7, delay: i * 0.08, ease: EASE }} />
            </div>
            <span className="w-9 text-right text-sm text-fg-1 tabular-nums">{pct}%</span>
          </div>
        ))}
      </div>
    </div>
  )
}

function SourcesCard() {
  return (
    <div className="mt-2.5 rounded-[12px] bg-panel p-3.5 shadow-[0_0_0_1px_var(--neutral-5)]">
      <div className="mb-2 text-sm text-fg-3">Where sign-ups came from</div>
      <Breakdown items={[{ key: 'g', label: 'Google', value: 182 }, { key: 'c', label: 'ChatGPT', value: 96 }, { key: 'x', label: 'x.com', value: 61 }, { key: 'n', label: 'Newsletter', value: 44 }]} total={412} unit="sign-ups" restLabel="Everywhere else" ticks={36} />
    </div>
  )
}

/* ── the conversation that plays ── */

type Beat = 0 | 1 | 2 | 3 // nothing · question · reading · answer

function usePlay(key: string) {
  const [b, setB] = useState<Beat>(still ? 3 : 0)
  useEffect(() => {
    if (still) return
    setB(0)
    const ts = [setTimeout(() => setB(1), 250), setTimeout(() => setB(2), 1000), setTimeout(() => setB(3), 2600)]
    return () => ts.forEach(clearTimeout)
  }, [key])
  return b
}

const rise = { initial: { opacity: 0, y: 6, filter: 'blur(3px)' }, animate: { opacity: 1, y: 0, filter: 'blur(0px)' }, transition: { duration: 0.4, ease: EASE } }

function Reading({ b, tool, variant, dark = false }: { b: Beat; tool: string; variant: Variant; dark?: boolean }) {
  if (b < 2) return null
  return (
    <motion.div {...rise} className={`flex items-center gap-2 text-sm ${dark ? 'text-white/50' : 'text-fg-3'}`}>
      {b === 2 ? <DotMatrix variant={variant} size={12} /> : <span className={dark ? 'text-[oklch(0.75_0.14_150)]' : 'text-positive-text'}>✓</span>}
      <span className={b === 2 && !dark ? 'shimmer-text' : ''}>{b === 2 ? `Asking Clearlook: ${tool}…` : `Clearlook: ${tool}`}</span>
    </motion.div>
  )
}

/* ── the windows ── */

export type Kind = 'chat' | 'terminal' | 'editor'
export type Scene = { kind: Kind; app: string; icon?: SimpleIcon; q: string; tool: string; variant: Variant; answer: ReactNode; card?: 'visitors' | 'funnel' | 'sources' }

const CARD = { visitors: <VisitorsCard />, funnel: <FunnelCard />, sources: <SourcesCard /> }

const Dots = () => (
  <span className="flex gap-1.5" aria-hidden>
    {['#ff5f57', '#febc2e', '#28c840'].map((c) => <span key={c} className="size-2.5 rounded-full" style={{ background: c }} />)}
  </span>
)

function Chat({ s }: { s: Scene }) {
  const b = usePlay(s.app)
  return (
    <div className="flex h-full flex-col rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]">
      <div className="flex items-center gap-3 border-b border-[var(--neutral-4)] px-4 py-2.5">
        <Dots />
        <span className="flex items-center gap-1.5 text-md font-medium text-fg-1">
          {s.icon && <svg viewBox="0 0 24 24" className="size-4" fill="currentColor" aria-hidden><path d={s.icon.path} /></svg>}
          {s.app}
        </span>
        <span className="ml-auto flex items-center gap-1.5 rounded-full bg-[var(--neutral-2)] px-2 py-0.5 text-sm text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
          <span className="size-1.5 rounded-full bg-positive" /> Clearlook connected
        </span>
      </div>
      <div className="flex flex-1 flex-col justify-end gap-3 overflow-hidden px-5 pt-4 pb-5">
        {b >= 1 && <motion.div {...rise} className="max-w-[80%] self-end rounded-[14px] rounded-br-[6px] bg-[var(--neutral-3)] px-3.5 py-2 text-md text-fg-1">{s.q}</motion.div>}
        <Reading b={b} tool={s.tool} variant={s.variant} />
        {b >= 3 && (
          <motion.div {...rise} className="text-md text-pretty text-fg-1">
            {s.answer}
            {s.card && CARD[s.card]}
          </motion.div>
        )}
      </div>
    </div>
  )
}

function Terminal({ s }: { s: Scene }) {
  const b = usePlay(s.app)
  return (
    <div className="flex h-full flex-col rounded-[14px] bg-[oklch(0.17_0.012_258)] font-mono text-[12.5px] leading-[20px] text-[oklch(0.86_0.01_258)] shadow-[0_0_0_1px_oklch(1_0_0/0.08)]">
      <div className="flex items-center gap-3 px-4 py-2.5"><Dots /><span className="text-[oklch(0.6_0.01_258)]">~/shop · claude</span></div>
      <div className="flex flex-1 flex-col justify-end gap-2 overflow-hidden px-5 pb-5">
        {b >= 1 && <motion.div {...rise}><span className="text-[oklch(0.72_0.12_245)]">&gt;</span> {s.q}</motion.div>}
        <Reading b={b} tool={s.tool} variant={s.variant} dark />
        {b >= 3 && (
          <motion.div {...rise} className="flex flex-col gap-0.5 whitespace-pre">
            <span className="text-[oklch(0.55_0.01_258)]">  error                              count   first seen</span>
            <span>  <span className="text-[oklch(0.72_0.16_25)]">TypeError: plan is undefined</span>      412     14:05</span>
            <span>  NetworkError /api/cart               38     09:12</span>
            <span>  ChunkLoadError checkout.js           11     16:40</span>
            <span className="mt-1.5 whitespace-normal text-white">{s.answer}</span>
          </motion.div>
        )}
      </div>
      <div className="border-t border-white/5 px-5 py-2 text-[11px] text-[oklch(0.55_0.01_258)]"><span className="text-[oklch(0.72_0.12_245)]">▸▸</span> clearlook mcp · read only</div>
    </div>
  )
}

function Editor({ s }: { s: Scene }) {
  const b = usePlay(s.app)
  const code = ['export function Plans({ plan }) {', '  const price = plan.monthly', '  return <Price value={price} />', '}']
  return (
    <div className="grid h-full grid-cols-[1fr_300px] overflow-hidden rounded-[14px] bg-[oklch(0.19_0.012_258)] text-[oklch(0.86_0.01_258)] shadow-[0_0_0_1px_oklch(1_0_0/0.08)]">
      <div className="flex flex-col border-r border-white/5">
        <div className="flex items-center gap-3 px-4 py-2.5"><Dots /><span className="font-mono text-[12px] text-white/50">src/pricing/Plans.tsx</span></div>
        <div className="flex-1 px-4 py-3 font-mono text-[12.5px] leading-[22px]">
          {code.map((l, i) => (
            <div key={i} className={`flex gap-4 rounded-[4px] px-1 transition-colors duration-500 ${b >= 3 && i === 1 ? 'bg-[oklch(0.62_0.19_25/0.18)]' : ''}`}>
              <span className="w-4 text-right text-white/25">{i + 12}</span>
              <span className="whitespace-pre">{l}</span>
            </div>
          ))}
        </div>
      </div>
      <div className="flex flex-col justify-end gap-3 p-4 text-md">
        {b >= 1 && <motion.div {...rise} className="rounded-[12px] bg-white/8 px-3 py-2 text-white">{s.q}</motion.div>}
        <Reading b={b} tool={s.tool} variant={s.variant} dark />
        {b >= 3 && <motion.div {...rise} className="text-pretty text-white/85">{s.answer}</motion.div>}
      </div>
    </div>
  )
}

export function AppWindow({ s }: { s: Scene }) {
  return (
    <AnimatePresence mode="wait" initial={false}>
      <motion.div
        key={s.app}
        initial={{ opacity: 0, y: 16, scale: 0.98, filter: 'blur(6px)' }}
        animate={{ opacity: 1, y: 0, scale: 1, filter: 'blur(0px)' }}
        exit={{ opacity: 0, y: -10, scale: 0.99, filter: 'blur(6px)' }}
        transition={{ duration: 0.5, ease: EASE }}
        className="rounded-[20px] bg-[oklch(1_0_0/0.08)] p-1.5 shadow-[0_0_0_1px_oklch(1_0_0/0.08),0_40px_80px_-30px_oklch(0_0_0/0.7)] backdrop-blur-xl"
      >
        <div className="h-[340px] sm:h-[440px]">{s.kind === 'chat' ? <Chat s={s} /> : s.kind === 'terminal' ? <Terminal s={s} /> : <Editor s={s} />}</div>
      </motion.div>
    </AnimatePresence>
  )
}
