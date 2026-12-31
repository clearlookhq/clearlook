import { motion, AnimatePresence } from 'motion/react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Check, Copy, Play, Sparkles } from 'lucide-react'
import { LineChart } from '../../app/web/components/LineChart'
import { Breakdown, Spark } from '../../app/web/components/MiniCharts'
import { CHANNEL_LOGOS } from '../../app/web/components/ChannelLogos'
import { Mark } from '../../app/web/Mark'
import { enter } from './pre'
import { DotArt, useArt, type ArtKey } from '@platform/ui/kit/DotArt'

/* ─────────────────────────────────────────────────────────
 * PRODUCT PICTURES for clearlook.dev, made from the app's own
 * components (LineChart, Breakdown, Spark, Kit dot art, the
 * channel logos), filled with a sample site. Nothing here is a
 * screenshot, so it stays sharp, themed and alive.
 * ───────────────────────────────────────────────────────── */

export const EASE = [0.32, 0.72, 0, 1] as const

/** fades up 8px out of a 2px blur the first time it scrolls in */
export function Reveal({ children, delay = 0, className }: { children: ReactNode; delay?: number; className?: string }) {
  return (
    <motion.div className={className} initial={enter({ opacity: 0, y: 8, filter: 'blur(2px)' })} whileInView={{ opacity: 1, y: 0, filter: 'blur(0px)' }} viewport={{ once: true, margin: '-60px' }} transition={{ duration: 0.5, delay, ease: EASE }}>
      {children}
    </motion.div>
  )
}

/** the piece loads and is measured only when it is nearly on screen: each one costs a phone about 50 ms */
export function Art({ k, className = 'h-[88px] w-[112px]', pitch = 2.4 }: { k: ArtKey; className?: string; pitch?: number }) {
  const box = useRef<HTMLDivElement>(null)
  const [near, setNear] = useState(false)
  useEffect(() => {
    const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && (setNear(true), io.disconnect()), { rootMargin: '300px 0px' })
    if (box.current) io.observe(box.current)
    return () => io.disconnect()
  }, [])
  return (
    <div ref={box} className={className}>
      {near && <Piece k={k} pitch={pitch} />}
    </div>
  )
}

function Piece({ k, pitch }: { k: ArtKey; pitch: number }) {
  const ill = useArt(k)
  return ill && <DotArt ill={ill} maxPitch={pitch} />
}

/** a soft window: the app's raised surface with a hairline and a long shadow */
export function Frame({ children, className = '' }: { children: ReactNode; className?: string }) {
  return (
    <div className={`overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05),0_24px_60px_-24px_oklch(from_var(--shadow-ink)_l_c_h/0.25)] ${className}`}>
      {children}
    </div>
  )
}

/* ── the hero picture: the Web page for a sample site ── */

const DAYS = ['Nov 1', 'Nov 2', 'Nov 3', 'Nov 4', 'Nov 5', 'Nov 6', 'Nov 7', 'Nov 8', 'Nov 9', 'Nov 10', 'Nov 11', 'Nov 12', 'Nov 13', 'Nov 14']
const VISITORS = [820, 940, 910, 1080, 1240, 980, 860, 1120, 1310, 1290, 1480, 1390, 1620, 1710]
const BEFORE = [760, 800, 870, 900, 1010, 930, 790, 880, 990, 1040, 1100, 1060, 1180, 1220]

export function WebShot() {
  const stats = [
    { label: 'Visitors', value: '17.2k', delta: '+18%' },
    { label: 'Pageviews', value: '48.9k', delta: '+12%' },
    { label: 'Bounce rate', value: '41%', delta: '-4%' },
    { label: 'Visit length', value: '2m 14s', delta: '+9%' },
  ]
  const sources = [
    { key: 'g', label: 'Google', value: 6120 },
    { key: 'd', label: 'Direct', value: 4380 },
    { key: 'ai', label: 'ChatGPT', value: 1840 },
    { key: 'x', label: 'x.com', value: 1210 },
    { key: 'n', label: 'Newsletter', value: 980 },
  ]
  return (
    <Frame>
      <div className="flex items-center gap-2 border-b border-[var(--neutral-4)] px-4 py-2.5">
        <span className="flex gap-1.5" aria-hidden>
          {['#ff5f57', '#febc2e', '#28c840'].map((c) => <span key={c} className="size-2.5 rounded-full" style={{ background: c }} />)}
        </span>
        <span className="mx-auto rounded-[6px] bg-[var(--neutral-2)] px-3 py-0.5 text-sm text-fg-3">app.clearlook.dev</span>
      </div>
      <div className="flex">
        <aside className="hidden w-[180px] shrink-0 flex-col gap-0.5 border-r border-[var(--neutral-4)] p-3 md:flex">
          <div className="mb-3 flex items-center gap-2 px-1.5"><Mark size={20} /><span className="text-md font-medium text-fg-1">example.com</span></div>
          {['Web', 'Product', 'Replays', 'Errors', 'Uptime', 'Security', 'Links'].map((x, i) => (
            <span key={x} className={`rounded-[7px] px-2 py-1.5 text-md ${i === 0 ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-3'}`}>{x}</span>
          ))}
        </aside>
        <div className="min-w-0 flex-1 p-4 sm:p-5">
          <div className="flex items-center justify-between">
            <div className="text-lg font-medium text-fg-1">Web</div>
            <span className="flex items-center gap-1.5 rounded-[6px] bg-[color-mix(in_oklab,var(--positive)_12%,transparent)] px-1.5 py-0.5 text-sm text-positive-text">
              <span className="size-1.5 animate-pulse rounded-full bg-positive" /> 24 here now
            </span>
          </div>
          <div className="mt-4 grid grid-cols-2 gap-px overflow-hidden rounded-[10px] bg-[var(--neutral-4)] shadow-[0_0_0_1px_var(--neutral-4)] sm:grid-cols-4">
            {stats.map((s) => (
              <div key={s.label} className="bg-raised px-3.5 py-3">
                <div className="text-sm text-fg-3">{s.label}</div>
                <div className="mt-0.5 flex items-baseline gap-1.5"><span className="text-xl font-medium text-fg-1 tabular-nums">{s.value}</span><span className="text-sm text-positive-text tabular-nums">{s.delta}</span></div>
              </div>
            ))}
          </div>
          <div className="mt-4">
            <LineChart labels={DAYS} series={VISITORS} compare={BEFORE} format={(n) => n.toLocaleString()} height={190} name="Visitors" />
          </div>
          <div className="mt-4 hidden grid-cols-2 gap-4 sm:grid">
            <div className="rounded-[10px] p-3 shadow-[0_0_0_1px_var(--neutral-4)]">
              <div className="mb-2 text-md font-medium text-fg-1">Sources</div>
              <Breakdown items={sources} total={17200} unit="visitors" restLabel="Everywhere else" ticks={40} />
            </div>
            <div className="rounded-[10px] p-3 shadow-[0_0_0_1px_var(--neutral-4)]">
              <div className="mb-2 text-md font-medium text-fg-1">Pages</div>
              <Breakdown items={[{ key: '/', label: '/', value: 7020 }, { key: 'p', label: '/pricing', value: 3110 }, { key: 'b', label: '/blog/launch', value: 2440 }, { key: 'd', label: '/docs', value: 1380 }]} total={17200} unit="visitors" restLabel="Other pages" ticks={40} />
            </div>
          </div>
        </div>
      </div>
    </Frame>
  )
}

/* ── the install demo: pick a platform and a way, see the step, watch the first visit land ── */

const PLATFORMS = ['WordPress', 'Shopify', 'Webflow', 'Wix', 'Next.js', 'React', 'Other'] as const
const WAYS = ['Your AI tool', 'By hand', 'Code'] as const
type Platform = (typeof PLATFORMS)[number]
type Way = (typeof WAYS)[number]

const SCRIPT = '<script defer src="https://app.clearlook.dev/s/latest/w.js" data-key="pk_live_…"></script>'
const HAND: Record<Platform, string[]> = {
  WordPress: ['Install the free WPCode plugin.', 'Open Code Snippets, Header and Footer.', 'Paste the line into Header and save.'],
  Shopify: ['Open Online Store, Themes, Edit code.', 'Open theme.liquid.', 'Paste the line just before </head> and save.'],
  Webflow: ['Open Site settings, Custom code.', 'Paste the line into Head code.', 'Save and publish.'],
  Wix: ['Open Settings, Custom code.', 'Add code to the Head of all pages.', 'Paste the line and apply.'],
  'Next.js': ['Open app/layout.tsx.', 'Add the line inside <head>.', 'Deploy.'],
  React: ['Open index.html.', 'Paste the line inside <head>.', 'Deploy.'],
  Other: ['Open your site’s main template.', 'Paste the line inside <head>.', 'Publish.'],
}

function Chips<T extends string>({ label, items, value, onPick }: { label: string; items: readonly T[]; value: T; onPick: (v: T) => void }) {
  return (
    <div>
      <div className="mb-2 text-sm text-fg-3">{label}</div>
      <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label={label}>
        {items.map((x) => (
          <button key={x} type="button" role="radio" aria-checked={value === x} onClick={() => onPick(x)}
            className={`press h-8 rounded-[8px] px-2.5 text-md transition-[background-color,box-shadow,color] duration-150 ${value === x ? 'bg-raised text-fg-1 shadow-[0_0_0_1.5px_var(--fg-1)]' : 'bg-raised text-fg-2 shadow-[0_0_0_1px_var(--neutral-5)] hover-fine:shadow-[0_0_0_1px_var(--neutral-8)]'}`}>
            {x}
          </button>
        ))}
      </div>
    </div>
  )
}

export function CopyLine({ text, label = 'Copy' }: { text: string; label?: string }) {
  const [done, setDone] = useState(false)
  return (
    <div className="relative">
      <pre className="overflow-x-auto rounded-[10px] bg-[var(--neutral-2)] py-3 pr-12 pl-3.5 font-mono text-[12.5px] leading-5 whitespace-pre-wrap text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{text}</pre>
      <button type="button" aria-label={label} onClick={() => (navigator.clipboard?.writeText(text).catch(() => {}), setDone(true), setTimeout(() => setDone(false), 1500))}
        className="press absolute top-2 right-2 flex size-8 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
        {done ? <Check className="size-4 text-positive-text" /> : <Copy className="size-4" />}
      </button>
    </div>
  )
}

export function InstallDemo() {
  const [platform, setPlatform] = useState<Platform>('WordPress')
  const [way, setWay] = useState<Way>('Your AI tool')
  const [seen, setSeen] = useState(0)
  // after each pick the check waits a moment, then the first visit lands
  useEffect(() => {
    setSeen(0)
    const t = setTimeout(() => setSeen(1), 1600)
    return () => clearTimeout(t)
  }, [platform, way])
  const prompt = `Set up Clearlook in my ${platform} site by following https://app.clearlook.dev/setup.md`
  return (
    <div className="rounded-[18px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1 shadow-[0_24px_60px_-28px_oklch(from_var(--shadow-ink)_l_c_h/0.3)]">
      <div className="flex flex-col gap-5 rounded-[14px] bg-raised p-5 shadow-[0_0_0_1px_var(--neutral-5)]">
        <Chips label="Your site is built with" items={PLATFORMS} value={platform} onPick={setPlatform} />
        <Chips label="Add it with" items={WAYS} value={way} onPick={setWay} />
        <AnimatePresence mode="wait" initial={false}>
          <motion.div key={platform + way} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -4 }} transition={{ duration: 0.2, ease: EASE }}>
            {way === 'Your AI tool' ? (
              <>
                <p className="mb-2 text-sm text-fg-3">Paste this into Claude Code, Cursor or Codex.</p>
                <CopyLine text={prompt} label="Copy the prompt" />
              </>
            ) : way === 'By hand' ? (
              <ol className="flex flex-col gap-2">
                {HAND[platform].map((s, i) => (
                  <li key={s} className="flex gap-3 text-md text-fg-1">
                    <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-sm text-fg-2 tabular-nums">{i + 1}</span>
                    {s}
                  </li>
                ))}
              </ol>
            ) : (
              <>
                <p className="mb-2 text-sm text-fg-3">One line in your site's head.</p>
                <CopyLine text={SCRIPT} label="Copy the script" />
              </>
            )}
          </motion.div>
        </AnimatePresence>
      </div>
      <div className="flex items-center gap-3 px-4 py-3" role="status">
        <AnimatePresence mode="wait" initial={false}>
          {seen ? (
            <motion.span key="ok" initial={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }} animate={{ scale: 1, opacity: 1, filter: 'blur(0px)' }} transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
              className="flex size-6 items-center justify-center rounded-full bg-positive text-white"><Check className="size-3.5" strokeWidth={3} /></motion.span>
          ) : (
            <motion.span key="wait" exit={{ opacity: 0 }} className="flex size-6 items-center justify-center"><span className="size-2 animate-pulse rounded-full bg-[var(--neutral-8)]" /></motion.span>
          )}
        </AnimatePresence>
        <span className="text-md text-fg-1">{seen ? 'First visit received' : 'Listening for your first visit'}</span>
        <span className="ml-auto w-[96px]">{seen ? <Spark values={[0, 1, 1, 2, 4, 3, 6]} height={22} /> : null}</span>
      </div>
    </div>
  )
}

/* ── the AI answer card ── */

export function AskCard() {
  return (
    <Frame className="p-5">
      <div className="flex justify-end">
        <p className="max-w-[80%] rounded-[14px] rounded-br-[6px] bg-[var(--neutral-3)] px-3.5 py-2 text-md text-fg-1">Why did sign-ups drop on Tuesday?</p>
      </div>
      <div className="mt-4 flex gap-3">
        <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-2)] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]"><Sparkles className="size-3.5" /></span>
        <div className="min-w-0 flex-1 text-md text-pretty text-fg-1">
          <p>Sign-ups fell 38% on Tuesday, all on <span className="font-mono text-[13px]">/signup</span>. From 14:05 an error spiked there:</p>
          <div className="mt-2.5 rounded-[10px] px-3 py-2.5 shadow-[0_0_0_1px_var(--neutral-5)]">
            <div className="flex items-center justify-between gap-3">
              <span className="truncate font-mono text-[12.5px] text-fg-1">TypeError: plan is undefined</span>
              <span className="shrink-0 text-sm text-danger-text tabular-nums">412 times</span>
            </div>
            <div className="mt-1.5"><Spark values={[1, 0, 2, 1, 3, 40, 62, 58, 9, 2]} height={22} /></div>
          </div>
          <p className="mt-2.5 text-fg-2">It stopped after the 17:20 deploy.</p>
          <span className="mt-2 inline-flex items-center gap-1.5 text-md font-medium text-fg-1"><Play className="size-3.5" /> Watch a replay of it happening</span>
        </div>
      </div>
    </Frame>
  )
}

/* ── small pictures for the eight tools ── */

export function ToolPicture({ id }: { id: string }) {
  switch (id) {
    case 'web':
      return <div className="px-1"><Spark values={VISITORS} height={64} /></div>
    case 'product':
      return (
        <div className="flex h-[64px] items-end gap-2 px-1" aria-hidden>
          {[100, 64, 41, 27].map((v, i) => (
            <motion.div key={i} className="flex-1 rounded-t-[5px] bg-[var(--accent)]" style={{ opacity: 1 - i * 0.18 }} initial={{ height: 0 }} whileInView={{ height: `${v}%` }} viewport={{ once: true }} transition={{ duration: 0.6, delay: i * 0.08, ease: EASE }} />
          ))}
        </div>
      )
    case 'replays':
      return (
        <div className="relative h-[64px] overflow-hidden rounded-[8px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)]" aria-hidden>
          <div className="absolute top-2 left-2 h-2 w-16 rounded-full bg-[var(--neutral-5)]" />
          <div className="absolute top-6 left-2 h-2 w-24 rounded-full bg-[var(--neutral-4)]" />
          <div className="absolute top-10 left-2 h-4 w-14 rounded-[5px] bg-[var(--accent)] opacity-80" />
          <motion.svg viewBox="0 0 16 16" className="absolute size-4 text-fg-1" initial={{ x: 140, y: 6 }} whileInView={{ x: [140, 60, 40], y: [6, 30, 42] }} viewport={{ once: true }} transition={{ duration: 1.6, ease: EASE }}>
            <path d="M2 1l11 6.5-5 1.2-2.2 4.8z" fill="currentColor" />
          </motion.svg>
          <div className="absolute right-0 bottom-0 left-0 h-1 bg-[var(--neutral-4)]"><motion.div className="h-full bg-fg-1" initial={{ width: 0 }} whileInView={{ width: '62%' }} viewport={{ once: true }} transition={{ duration: 1.6, ease: EASE }} /></div>
        </div>
      )
    case 'errors':
      return (
        <div className="flex flex-col gap-1.5" aria-hidden>
          {[['TypeError: plan is undefined', '412'], ['NetworkError on /api/cart', '38']].map(([t, n]) => (
            <div key={t} className="flex items-center justify-between gap-2 rounded-[7px] px-2.5 py-1.5 shadow-[0_0_0_1px_var(--neutral-4)]">
              <span className="truncate font-mono text-[11.5px] text-fg-1">{t}</span>
              <span className="text-sm text-fg-3 tabular-nums">{n}</span>
            </div>
          ))}
        </div>
      )
    case 'uptime':
      return (
        <div className="flex h-[64px] items-center gap-[3px]" aria-hidden>
          {Array.from({ length: 36 }, (_, i) => (
            <motion.span key={i} className={`h-8 flex-1 rounded-[2px] ${i === 23 ? 'bg-[var(--warning)]' : 'bg-positive'}`} initial={{ opacity: 0, scaleY: 0.3 }} whileInView={{ opacity: 1, scaleY: 1 }} viewport={{ once: true }} transition={{ duration: 0.35, delay: i * 0.015, ease: EASE }} />
          ))}
        </div>
      )
    case 'security':
      return (
        <div className="flex items-center gap-3" aria-hidden>
          <span className="flex size-14 items-center justify-center rounded-[12px] bg-[color-mix(in_oklab,var(--positive)_12%,transparent)] text-2xl font-semibold text-positive-text">A</span>
          <div className="flex flex-col gap-1 text-sm text-fg-2">
            <span>Certificate good for 81 days</span>
            <span>No new scripts this week</span>
          </div>
        </div>
      )
    case 'links':
      return (
        <div className="flex items-center gap-3" aria-hidden>
          <span className="rounded-[7px] bg-[var(--neutral-2)] px-2.5 py-1.5 font-mono text-[12px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">clk.to/launch</span>
          <div className="flex-1"><Spark values={[2, 5, 9, 14, 11, 18, 26]} height={36} /></div>
        </div>
      )
    case 'alerts':
      return (
        <div className="flex flex-wrap items-center gap-2" aria-hidden>
          {Object.entries(CHANNEL_LOGOS).slice(0, 8).map(([k, logo]) => (
            <span key={k} className="flex size-9 items-center justify-center rounded-[9px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)] [&_svg]:size-4">{logo}</span>
          ))}
        </div>
      )
  }
  return null
}

/** the visitors line growing point by point; its scale is fixed so the drawn part never jumps */
function LiveLine({ values, shown }: { values: number[]; shown: number }) {
  const max = Math.max(...values) * 1.1
  const pts = values.slice(0, Math.max(1, shown)).map((v, i) => [(i / (values.length - 1)) * 100, 100 - (v / max) * 100] as const)
  const line = pts.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(2)} ${y.toFixed(2)}`).join(' ')
  const last = pts[pts.length - 1]
  return (
    <svg viewBox="0 0 100 100" preserveAspectRatio="none" className="block h-[120px] w-full overflow-visible" aria-hidden>
      {pts.length > 1 && <path d={`${line} L${last[0].toFixed(2)} 100 L0 100 Z`} fill="var(--accent)" opacity={0.08} />}
      <path d={line} fill="none" stroke="var(--accent)" strokeWidth={1.75} vectorEffect="non-scaling-stroke" strokeLinejoin="round" strokeLinecap="round" />
    </svg>
  )
}

/* ── the hero card (terms.so's "Draft with AI" card, our way) ──
 *   left    your site: the platform chips and the way in, then the step
 *   right   your dashboard: waits, ticks green, and the visitors line fills
 *   play    it walks through the platforms on its own every 5 s; the button
 *           pauses it, and picking a chip yourself pauses it too */

const STEP_MS = 5000
const LIVE = [0, 1, 1, 3, 2, 5, 4, 7, 9, 8, 12, 14]

export function HeroDemo() {
  const [platform, setPlatform] = useState<Platform>('WordPress')
  const [way, setWay] = useState<Way>('Your AI tool')
  const [playing, setPlaying] = useState(true)
  const [shown, setShown] = useState(0) // points of the live line drawn so far
  useEffect(() => {
    if (!playing) return
    const t = setInterval(() => {
      setPlatform((p) => PLATFORMS[(PLATFORMS.indexOf(p) + 1) % PLATFORMS.length])
      setWay((w) => WAYS[(WAYS.indexOf(w) + 1) % WAYS.length])
    }, STEP_MS)
    return () => clearInterval(t)
  }, [playing])
  useEffect(() => {
    setShown(0)
    let n = 0
    const t = setInterval(() => {
      n++
      setShown(n)
      if (n >= LIVE.length) clearInterval(t)
    }, 220)
    return () => clearInterval(t)
  }, [platform, way])
  const pick = <T,>(set: (v: T) => void) => (v: T) => (setPlaying(false), set(v))
  const seen = shown > 3
  const prompt = `Set up Clearlook in my ${platform} site by following https://app.clearlook.dev/setup.md`
  return (
    <div className="overflow-hidden rounded-[24px] bg-raised shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_40px_80px_-40px_oklch(0.25_0.08_255/0.45)]">
      <div className="flex items-start justify-between gap-6 px-6 pt-6 pb-5 sm:px-8 sm:pt-7">
        <div>
          <h2 className="text-lg font-medium text-fg-1">Set up in two minutes</h2>
          <p className="mt-1 text-md text-pretty text-fg-3">Pick how your site is built. Watch the first visit arrive.</p>
        </div>
        <button type="button" onClick={() => setPlaying(!playing)} aria-label={playing ? 'Pause the demo' : 'Play the demo'}
          className="press flex size-9 shrink-0 items-center justify-center rounded-full text-fg-1 hover-fine:bg-hover">
          {playing ? (
            <svg viewBox="0 0 16 16" className="size-4" aria-hidden><rect x="3.5" y="2.5" width="3" height="11" rx="1" fill="currentColor" /><rect x="9.5" y="2.5" width="3" height="11" rx="1" fill="currentColor" /></svg>
          ) : (
            <svg viewBox="0 0 16 16" className="size-4" aria-hidden><path d="M4.5 2.8v10.4a.8.8 0 0 0 1.2.7l8.3-5.2a.8.8 0 0 0 0-1.4L5.7 2.1a.8.8 0 0 0-1.2.7z" fill="currentColor" /></svg>
          )}
        </button>
      </div>
      <div className="grid border-t border-[var(--neutral-4)] md:grid-cols-2">
        <div className="flex flex-col gap-5 p-6 sm:p-8 md:border-r md:border-[var(--neutral-4)]">
          <div className="text-sm text-fg-3">Your site</div>
          <Chips label="Built with" items={PLATFORMS} value={platform} onPick={pick(setPlatform)} />
          <Chips label="Add it with" items={WAYS} value={way} onPick={pick(setWay)} />
          <div className="min-h-[124px]">
            <AnimatePresence mode="wait" initial={false}>
              <motion.div key={platform + way} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -4 }} transition={{ duration: 0.2, ease: EASE }}>
                {way === 'Your AI tool' ? (
                  <CopyLine text={prompt} label="Copy the prompt" />
                ) : way === 'By hand' ? (
                  <ol className="flex flex-col gap-2">
                    {HAND[platform].map((s, i) => (
                      <li key={s} className="flex gap-3 text-md text-fg-1">
                        <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-sm text-fg-2 tabular-nums">{i + 1}</span>
                        {s}
                      </li>
                    ))}
                  </ol>
                ) : (
                  <CopyLine text={SCRIPT} label="Copy the script" />
                )}
              </motion.div>
            </AnimatePresence>
          </div>
        </div>
        <div className="flex flex-col bg-[var(--neutral-1)]">
          <div className="flex items-center justify-between border-b border-[var(--neutral-4)] px-6 py-3.5 sm:px-8">
            <span className="flex items-center gap-2 text-md text-fg-2"><Mark size={18} /> example.com</span>
            <AnimatePresence mode="wait" initial={false}>
              {seen ? (
                <motion.span key="ok" initial={{ opacity: 0, scale: 0.9, filter: 'blur(4px)' }} animate={{ opacity: 1, scale: 1, filter: 'blur(0px)' }} transition={{ type: 'spring', duration: 0.3, bounce: 0 }} className="flex items-center gap-1.5 text-md text-positive-text">
                  <Check className="size-4" strokeWidth={2.5} /> First visit received
                </motion.span>
              ) : (
                <motion.span key="wait" exit={{ opacity: 0 }} className="flex items-center gap-2 text-md text-fg-3">
                  <span className="size-1.5 animate-pulse rounded-full bg-[var(--neutral-8)]" /> Listening
                </motion.span>
              )}
            </AnimatePresence>
          </div>
          <div className="flex flex-1 flex-col p-6 sm:p-8">
            <div className="text-sm text-fg-3">Visitors today</div>
            <div className="mt-1 text-[40px] leading-none font-semibold tracking-[-0.03em] text-fg-1 tabular-nums">{LIVE[Math.max(0, shown - 1)] ?? 0}</div>
            <div className="mt-5 flex-1">
              <LiveLine values={LIVE} shown={shown} />
            </div>
            <div className="mt-4 grid grid-cols-3 gap-px overflow-hidden rounded-[10px] bg-[var(--neutral-4)] shadow-[0_0_0_1px_var(--neutral-4)]">
              {[['Top page', '/pricing'], ['Source', 'ChatGPT'], ['Country', 'Nigeria']].map(([k, v]) => (
                <div key={k} className="bg-raised px-3 py-2.5">
                  <div className="text-sm text-fg-3">{k}</div>
                  <div className={`mt-0.5 truncate text-md text-fg-1 transition-opacity duration-300 ${seen ? 'opacity-100' : 'opacity-0'}`}>{v}</div>
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
