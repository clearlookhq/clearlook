import { useEffect, useRef, useState, type ReactNode } from 'react'
import { AnimatePresence, motion, useInView } from 'motion/react'
import { Activity, AlertCircle, Bug, Clapperboard, Filter, Globe, Keyboard, Link2, Maximize2, MoreHorizontal, MousePointer2, Pause, Play, Share2, Users } from 'lucide-react'
import { siBitly, siGoogleanalytics, siHotjar, siMixpanel, siPingdom, siSentry, siSlack, type SimpleIcon } from 'simple-icons'
import { still } from './smooth'
import { Fit, PAGE } from './fit'
import { Chip, Face, Float, TileField } from './faces'

/* ─────────────────────────────────────────────────────────
 * 03 EVERYTHING IN ONE PLACE, drawn to Bindplane's detail
 *   card     white to #f9fafa, radius 12, title 24/500 tight, grey line
 *   window   white, hairline, a very soft wide shadow, over a dot grid
 *   tiles    112px, white to light grey, soft shadow and a lit top edge;
 *            filled grey icons with a light-to-dark grey fill; a 18/500
 *            label under them
 *   lines    in: a grey striped bar that flows; out: a thin dotted line
 *            with a small arrowhead; rates above in mono
 *   panels   uppercase grey header (sans), rows on hairlines, blue checks
 *   badge    the processor's soft yellow count
 *   size     each diagram is drawn at a fixed size and scaled to its card
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const INK = '#17191c'

/* the Clearlook mark, in ink, where Bindplane puts a destination logo */
const Mark = ({ size = 32 }: { size?: number }) => (
  <span className="flex items-center justify-center rounded-[8px]" style={{ width: size, height: size, background: INK }}>
    <svg viewBox="0 0 20 20" width={size * 0.6} height={size * 0.6} aria-hidden><rect x="2.5" y="5" width="15" height="10" rx="5" fill="none" stroke="#fff" strokeWidth="2.4" /><circle cx="12.5" cy="10" r="1.6" fill="#fff" /></svg>
  </span>
)

/* measured off bindplane.com: everything is small and quiet */
const LINE = '#e3e5e8'

/* ─────────────────────────────────────────────────────────
 * THE TWO BENTO CELLS, to Plain's cells (saaspo): words on top, then one real fragment of the
 * app at full size, cropped by the cell and fading at its foot. No diagrams.
 * ───────────────────────────────────────────────────────── */
function Cell({ title, line, className = '', h = 500, children }: { title: string; line: string; className?: string; h?: number; children: ReactNode }) {
  return (
    <motion.li initial={{ opacity: 0, y: 10 }} whileInView={{ opacity: 1, y: 0 }} viewport={{ once: true, margin: '-60px' }} transition={{ duration: 0.6, ease: EASE }}
      className={`relative flex list-none flex-col overflow-hidden rounded-[12px] lg:h-[var(--h)] ${className}`} style={{ ['--h' as string]: `${h}px`, background: 'linear-gradient(180deg,#ffffff,#f9fafa)', boxShadow: `0 0 0 1px ${LINE}` }}>
      <div className="relative z-10 p-6 pb-0 sm:px-[36px] sm:pt-[36px]">
        <h3 className="text-[22px] leading-[1.1] font-medium tracking-[-0.03em] sm:text-[24px]" style={{ color: INK }}>{title}</h3>
        <p className="mt-[12px] max-w-[440px] text-[16px] leading-snug tracking-[-0.01em] text-pretty" style={{ color: '#5c6370' }}>{line}</p>
      </div>
      <div className="relative mt-[28px] min-h-[300px] flex-1 overflow-hidden px-6 sm:px-[36px]">
        <TileField seed={title.length} />
        <div className="relative pt-[6px]">{children}</div>
        {/* the foot melts into the card: a soft blur under a fade (Bindplane's blend) */}
        <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-[120px] backdrop-blur-[3px] [mask-image:linear-gradient(to_bottom,transparent,#000_70%)]" />
        <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-[120px]" style={{ background: 'linear-gradient(to bottom, rgba(249,250,250,0), rgba(249,250,250,0.85) 70%, #f9fafa)' }} />
      </div>
    </motion.li>
  )
}

/* ── 1 · see every real visit ─────────────────────────────
 * ANIMATION STORYBOARD (a live feed, one visit every 1.1 s, when the cell is in view)
 *    a visit arrives at the top and the list makes room (layout spring, no bounce)
 *    a real visitor is counted: a green dot, the counted number ticks up
 *    a bot or your own visit is left out: a grey label, the row dims and its words strike through
 * ───────────────────────────────────────────────────────── */
type Visit = { who: string; where: string; path: string; out?: string }
const FEED: Visit[] = [
  { who: 'Ada', where: 'Lagos, iPhone', path: '/pricing' },
  { who: 'Googlebot', where: 'Mountain View', path: '/sitemap.xml', out: 'Bot' },
  { who: 'Tomás', where: 'Lisbon, Mac', path: '/products/kenya-aa' },
  { who: 'You', where: 'your office', path: '/admin/orders', out: 'Your own visit' },
  { who: 'Mei', where: 'Singapore, Android', path: '/' },
  { who: 'HeadlessChrome', where: 'a data centre', path: '/pricing', out: 'Bot' },
  { who: 'Jonas', where: 'Berlin, Windows', path: '/blog/brewing' },
  { who: 'Aisha', where: 'Nairobi, iPhone', path: '/signup' },
  { who: 'AhrefsBot', where: 'Singapore', path: '/robots.txt', out: 'Bot' },
  { who: 'Léa', where: 'Paris, Mac', path: '/products/ethiopia-guji' },
]
const SHOWN = 6
function LiveVisits() {
  const ref = useRef<HTMLDivElement>(null)
  const seen = useInView(ref, { margin: '-10% 0px' }) || still
  const [n, setN] = useState(SHOWN) // how many have arrived; the newest is on top
  useEffect(() => {
    if (still || !seen) return
    const t = setInterval(() => setN((v) => v + 1), 1500)
    return () => clearInterval(t)
  }, [seen])
  const rows = Array.from({ length: SHOWN }, (_, i) => ({ k: n - 1 - i, v: FEED[(n - 1 - i) % FEED.length] }))
  const arrived = 1180 + n * 3
  const counted = 980 + Array.from({ length: n }, (_, i) => (FEED[i % FEED.length].out ? 0 : 3)).reduce<number>((a, b) => a + b, 0)
  const STAGGER = [0, 96, 32, 128, 56, 112] // Wiza's offset cards
  return (
    <div ref={ref} className="relative">
      {/* the count, as a floating pill */}
      <Float className="mb-[14px] inline-flex items-center gap-[12px] !rounded-full px-[14px] py-[8px] text-[13px]">
        <span className="relative flex size-[8px]">
          {!still && <span className="absolute inset-0 animate-ping rounded-full opacity-40" style={{ background: INK }} />}
          <span className="relative size-[8px] rounded-full" style={{ background: INK }} />
        </span>
        <span style={{ color: INK }}>Live visits</span>
        <span className="tabular-nums" style={{ color: FAINT }}><span className="font-medium" style={{ color: INK }}>{counted.toLocaleString()}</span> counted of {arrived.toLocaleString()}</span>
      </Float>
      {/* the connector the cards hang on */}
      <span aria-hidden className="absolute top-[52px] bottom-0 left-[34px] w-px" style={{ background: 'linear-gradient(#dfe2e7, transparent)' }} />
      <div className="relative flex flex-col gap-[10px]">
        <AnimatePresence initial={false} mode="popLayout">
          {rows.map(({ k, v }, i) => (
            <motion.div key={k} layout initial={{ opacity: 0, y: -10, filter: 'blur(4px)' }} animate={{ opacity: v.out ? 0.78 : 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, filter: 'blur(4px)' }}
              transition={{ type: 'spring', duration: 0.5, bounce: 0 }} style={{ marginLeft: STAGGER[k % STAGGER.length] }} className="w-[min(100%,540px)]">
              <Float className="flex items-center gap-[12px] px-[14px] py-[11px]">
                <Face seed={v.who} size={38} unknown={!!v.out && v.out === 'Bot'} />
                <div className="min-w-0 flex-1">
                  <div className={`truncate text-[14px] ${v.out ? 'line-through decoration-[#c9cdd2]' : ''}`} style={{ color: v.out ? FAINT : INK }}>{v.who}</div>
                  <div className="truncate text-[12.5px]" style={{ color: FAINT }}>{v.where}</div>
                </div>
                <div className="flex shrink-0 flex-col items-end gap-[4px]">
                  <span className="font-mono text-[11.5px]" style={{ color: v.out ? '#b4b9c0' : SUB }}>{v.path}</span>
                  {v.out ? <Chip>Left out · {v.out}</Chip> : <Chip>Counted</Chip>}
                </div>
              </Float>
            </motion.div>
          ))}
        </AnimatePresence>
      </div>
    </div>
  )
}

/* ── 2 · know when something breaks ───────────────────────
 * ANIMATION STORYBOARD (once, when the cell comes into view)
 *    0.2s  the uptime check on /api/checkout fails three times
 *    0.6s  errors spike: 48 TypeErrors in 5 minutes
 *    1.2s  one message lands in #alerts, both reasons in it
 *    2.0s  the same alert on the phone
 * ───────────────────────────────────────────────────────── */
const ALERT = { signals: 0.2, gap: 0.4, slack: 1.2, phone: 2.0 }
function OneAlert() {
  const ref = useRef<HTMLDivElement>(null)
  const go = useInView(ref, { once: true, margin: '-15% 0px' }) || still
  const show = (delay: number, from = 10) => ({
    initial: still ? false : { opacity: 0, y: from, filter: 'blur(4px)' },
    animate: go ? { opacity: 1, y: 0, filter: 'blur(0px)' } : undefined,
    transition: { type: 'spring' as const, duration: 0.55, bounce: 0, delay },
  })
  return (
    <div ref={ref} className="relative flex flex-col gap-[10px]">
      <span aria-hidden className="absolute top-[24px] bottom-[60px] left-[28px] w-px" style={{ background: '#dfe2e7' }} />
      {/* what went wrong, twice over */}
      <motion.div {...show(ALERT.signals)} className="relative w-[88%]">
        <Float className="flex items-center gap-[11px] px-[12px] py-[10px] text-[13px]">
          <span className="flex size-[32px] items-center justify-center rounded-full" style={{ background: '#fdeeee', boxShadow: '0 0 0 3px #fff' }}><Activity className="size-[15px]" style={{ color: RED }} /></span>
          <span className="min-w-0 flex-1 leading-tight"><span className="block truncate" style={{ color: INK }}>Checkout stopped answering</span><span className="font-mono text-[11.5px]" style={{ color: FAINT }}>/api/checkout · 3 failed checks</span></span>
          <Chip tone="red">Down</Chip>
        </Float>
      </motion.div>
      <motion.div {...show(ALERT.signals + ALERT.gap)} className="relative ml-[36px] w-[84%]">
        <Float className="flex items-center gap-[11px] px-[12px] py-[10px] text-[13px]">
          <span className="flex size-[32px] items-center justify-center rounded-full" style={{ background: '#fdeeee', boxShadow: '0 0 0 3px #fff' }}><Bug className="size-[15px]" style={{ color: RED }} /></span>
          <span className="min-w-0 flex-1 leading-tight"><span className="block truncate" style={{ color: INK }}>48 TypeErrors in 5 minutes</span><span className="font-mono text-[11.5px]" style={{ color: FAINT }}>plan is undefined</span></span>
          <Chip tone="red">Spike</Chip>
        </Float>
      </motion.div>
      {/* one message, where the team already is */}
      <motion.div {...show(ALERT.slack, 14)} className="relative">
        <Float className="overflow-hidden">
          <div className="flex items-center gap-[7px] border-b px-[14px] py-[9px] text-[12.5px]" style={{ borderColor: 'rgba(23,25,28,0.06)', color: SUB }}>
            <svg viewBox="0 0 24 24" width="13" height="13" fill={FAINT} aria-hidden><path d={siSlack.path} /></svg>
            <span style={{ color: INK }}># alerts</span>
            <span className="ml-auto"><Chip>1 alert, 2 reasons</Chip></span>
          </div>
          <div className="flex gap-[11px] px-[14px] py-[12px]">
            <span className="shrink-0"><Mark size={34} /></span>
            <div className="min-w-0 flex-1">
              <div className="flex items-baseline gap-[6px] text-[13px]">
                <span className="font-semibold" style={{ color: INK }}>Clearlook</span>
                <span className="rounded-[3px] px-[3px] text-[9.5px] font-semibold tracking-[0.03em]" style={{ background: '#eef0f2', color: SUB }}>APP</span>
                <span className="text-[11.5px]" style={{ color: FAINT }}>09:42</span>
              </div>
              <div className="mt-[3px] text-[13.5px] font-semibold" style={{ color: INK }}>Checkout is failing</div>
              <div className="mt-[6px] border-l-[3px] pl-[10px] text-[12.5px] leading-[1.45]" style={{ borderColor: RED, color: '#3b4048' }}>
                <span className="font-mono text-[11.5px]">/api/checkout</span> has been down since 09:41, and 31 visitors hit <span className="font-mono text-[11.5px]">TypeError: plan is undefined</span>. It started after release <span className="font-mono text-[11.5px]">B-6ec1</span>.
              </div>
              <div className="mt-[10px] flex items-center gap-[6px]">
                <span className="flex -space-x-[6px]">{['Ada', 'Tomás', 'Mei'].map((x) => <Face key={x} seed={x} size={20} ring />)}</span>
                <span className="text-[12px]" style={{ color: FAINT }}>31 visitors affected</span>
              </div>
            </div>
          </div>
        </Float>
      </motion.div>
      {/* and on the phone, cropped by the cell's foot */}
      <motion.div {...show(ALERT.phone, 14)} className="mx-auto w-[86%]">
        <Float className="flex items-center gap-[10px] !rounded-[18px] px-[12px] py-[10px]">
          <Mark size={28} />
          <div className="min-w-0 flex-1 text-[12.5px] leading-tight">
            <div className="flex justify-between"><span className="font-semibold" style={{ color: INK }}>Clearlook</span><span style={{ color: FAINT }}>now</span></div>
            <div className="truncate" style={{ color: '#3b4048' }}>Checkout is failing. 31 visitors hit an error.</div>
          </div>
        </Float>
      </motion.div>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * THE TWO WIDE CARDS, to the finish of Plain, Rayon and Mintlify (saaspo):
 *   split    words on the left with a short list that follows the picture; on the right one
 *            Clearlook window at full size, cropped by the card's right and bottom edges, so it
 *            reads as a slice of the real app, never a scaled-down diagram
 *   content  real-looking data: a recognisable page, names, numbers, colour; 13px type
 *   colour   ink and greys, one blue for what's chosen, one red for what broke
 * ───────────────────────────────────────────────────────── */
const SUB = '#6b7280'
const FAINT = '#9aa0a8'
const RED = '#d93636'

/* the list beside a window: a thin bar marks the item the window is showing (Mintlify) */
function Steps({ items, on }: { items: { title: string; line?: string; icon?: ReactNode }[]; on: number }) {
  return (
    <ul className="flex flex-col">
      {items.map((x, i) => {
        const now = i === on
        return (
          <li key={x.title} className="relative py-[9px] pl-[16px]">
            <span className="absolute top-0 bottom-0 left-0 w-[2px] rounded-full" style={{ background: LINE }} />
            <motion.span className="absolute top-0 bottom-0 left-0 w-[2px] rounded-full" style={{ background: INK, originY: 0 }} initial={false}
              animate={{ scaleY: now ? 1 : 0, opacity: now ? 1 : 0 }} transition={{ type: 'spring', duration: 0.35, bounce: 0 }} />
            <span className="flex items-center gap-[8px] text-[15px] transition-colors duration-300" style={{ color: now ? INK : FAINT }}>
              {x.icon}
              {x.title}
            </span>
            {x.line && (
              <motion.span className="block overflow-hidden text-[14px] leading-snug" style={{ color: SUB }} initial={false}
                animate={{ height: now ? 'auto' : 0, opacity: now ? 1 : 0 }} transition={{ type: 'spring', duration: 0.4, bounce: 0 }}>
                <span className="block pt-[4px]">{x.line}</span>
              </motion.span>
            )}
          </li>
        )
      })}
    </ul>
  )
}

/* a wide card: words and the list on the left, the window on the right, bleeding off the edges */
function Split({ title, line, aside, children, h = 520, win }: { title: string; line: string; aside: ReactNode; children: ReactNode; h?: number; win: { w: number; h: number } }) {
  return (
    <motion.li initial={{ opacity: 0, y: 10 }} whileInView={{ opacity: 1, y: 0 }} viewport={{ once: true, margin: '-60px' }} transition={{ duration: 0.6, ease: EASE }}
      className="relative grid list-none overflow-hidden rounded-[12px] lg:col-span-12 lg:h-[var(--h)] lg:grid-cols-[400px_minmax(0,1fr)]" style={{ ['--h' as string]: `${h}px`, background: 'linear-gradient(180deg,#ffffff,#f9fafa)', boxShadow: `0 0 0 1px ${LINE}` }}>
      <div className="relative z-10 flex flex-col p-6 sm:p-[36px]">
        <h3 className="text-[22px] leading-[1.1] font-medium tracking-[-0.03em] sm:text-[24px]" style={{ color: INK }}>{title}</h3>
        <p className="mt-[12px] text-[16px] leading-snug tracking-[-0.01em] text-pretty" style={{ color: '#5c6370' }}>{line}</p>
        <div className="mt-[28px]">{aside}</div>
      </div>
      {/* the window: full size from lg up, cropped by the card; scaled to fit below that */}
      <div className="relative min-h-[300px] overflow-hidden">
        <TileField seed={title.length + 3} />
        <div className="hidden lg:block">
          <div className="absolute top-[52px] left-[40px]" style={{ width: win.w, height: win.h }}>{children}</div>
        </div>
        <div className="hidden lg:block">
        {/* the foot melts into the card: a soft blur under a fade (Bindplane's blend) */}
        <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-[120px] backdrop-blur-[3px] [mask-image:linear-gradient(to_bottom,transparent,#000_70%)]" />
        <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-[120px]" style={{ background: 'linear-gradient(to bottom, rgba(249,250,250,0), rgba(249,250,250,0.85) 70%, #f9fafa)' }} />
        </div>
        <div className="px-6 pb-6 lg:hidden"><Fit w={win.w} h={win.h}>{children}</Fit></div>
      </div>
    </motion.li>
  )
}

/* the app's window: a hairline frame, a soft wide shadow, an 8px white ring */
function AppWindow({ children, w, h }: { children: ReactNode; w: number; h: number }) {
  return (
    <div className="overflow-hidden rounded-[12px] bg-white" style={{ width: w, height: h, boxShadow: `0 0 0 1px ${LINE}, 0 24px 48px -24px rgba(23,25,28,0.18), 0 2px 6px rgba(23,25,28,0.04)` }}>{children}</div>
  )
}

/* who: an avatar and a name in the app's sans, the same on both cards */
function Who({ here, note }: { here: string; note?: string }) {
  return (
    <span className="flex items-center gap-[8px] text-[13px]">
      <Face seed="Ada" size={24} />
      <span className="font-medium" style={{ color: INK }}>Ada</span>
      <span style={{ color: FAINT }}>Lagos, iPhone</span>
      <span style={{ color: '#c3c7cd' }}>/</span>
      <span style={{ color: INK }}>{here}</span>
      {note && <span className="ml-[4px] rounded-full px-[7px] py-[1px] text-[11px]" style={{ background: '#f2f3f5', color: SUB }}>{note}</span>}
    </span>
  )
}

/* masked text, as the recorder hides it in the browser */
const Mask = ({ w, h = 7, tone = '#e3e5e8', className = '' }: { w: number | string; h?: number; tone?: string; className?: string }) => <span className={`block rounded-full ${className}`} style={{ width: w, height: h, background: tone }} />

/* ── 3 · replays: watch what happened ────────────────────
 * ANIMATION STORYBOARD (an 8 s recording, then 3 s of the heatmap, looping)
 *    0.0s  Ada arrives on the shop; the cursor comes in
 *    2.6s  she picks Kenya AA (the card rings blue)
 *    4.8s  she types her email (masked dots)
 *    6.2s  three rage clicks on Join, then the error toast
 *    8.0s  the view flips to the heatmap of the same page
 * The list on the left follows: clicks and scrolls, then the error, then the heatmap.
 * ───────────────────────────────────────────────────────── */
const REC = { length: 8000, heat: 3000 }
const COFFEE = [
  { tone: '#e9ebee', name: 'Kenya AA' },
  { tone: '#eef0f2', name: 'Ethiopia Guji' },
  { tone: '#e6e8eb', name: 'House espresso' },
]
const MOMENTS: { at: string; icon: ReactNode; what: ReactNode; t: number; bad?: boolean }[] = [
  { at: '00:02', icon: <Globe />, what: <>Opened the shop</>, t: 0.06 },
  { at: '00:14', icon: <MousePointer2 />, what: <>Clicked <b className="font-medium">Kenya AA</b></>, t: 0.33 },
  { at: '00:27', icon: <Keyboard />, what: <>Typed in <b className="font-medium">Email</b></>, t: 0.6 },
  { at: '00:35', icon: <MousePointer2 />, what: <>Rage clicked <b className="font-medium">Join</b></>, t: 0.78 },
  { at: '00:35', icon: <AlertCircle />, what: <>TypeError: plan is undefined</>, t: 0.8, bad: true },
]

/** one clock for the recording, shared by the window and the list beside it */
function useRecording(on: boolean) {
  const [t, setT] = useState(still ? 1 : 0)
  const [heat, setHeat] = useState(still)
  useEffect(() => {
    if (still || !on) return
    let raf = 0
    let start = performance.now()
    let last = 0
    const tick = (now: number) => {
      raf = requestAnimationFrame(tick)
      if (now - last < 33) return
      last = now
      const p = (now - start) / REC.length
      if (p >= 1 + REC.heat / REC.length) {
        start = now
        setHeat(false)
      } else if (p >= 1) setHeat(true)
      setT(Math.max(0, Math.min(1, p)))
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [on])
  return { t, heat }
}

const RW = 980
const RH = 540
function ReplayWindow({ t, heat }: { t: number; heat: boolean }) {
  // the cursor's path, in page pixels: in from the right, to Kenya AA, to the email field, to Join
  const path = [[640, 40], [116, 214], [220, 300], [478, 300]]
  const seg = Math.max(0, Math.min(path.length - 2, Math.floor(t * 3)))
  const k = Math.min(1, t * 3 - seg)
  const e = k < 0.5 ? 2 * k * k : 1 - Math.pow(-2 * k + 2, 2) / 2
  const cx = path[seg][0] + (path[seg + 1][0] - path[seg][0]) * e
  const cy = path[seg][1] + (path[seg + 1][1] - path[seg][1]) * e
  const rage = t > 0.76 && t < 0.86
  const errored = t >= 0.8
  const picked = t > 0.3
  const secs = Math.round(t * 46)
  const playing = MOMENTS.filter((x) => x.t <= t).length - 1
  const btn = 'flex size-[28px] items-center justify-center rounded-[7px] [&_svg]:size-[15px]'
  return (
    <AppWindow w={RW} h={RH}>
      <div className="flex items-center justify-between border-b px-[14px] py-[9px]" style={{ borderColor: LINE }}>
        <Who here="Replay" note="46 s" />
        <span className="flex items-center gap-[6px]" style={{ color: FAINT }}>
          <span className="flex rounded-[8px] p-[2px] text-[12px]" style={{ background: '#f2f3f5' }}>
            {['Replay', 'Heatmap'].map((x, i) => (
              <span key={x} className="rounded-[6px] px-[10px] py-[3px] transition-[background-color,color,box-shadow] duration-200" style={(i === 1) === heat ? { background: '#fff', color: INK, boxShadow: `0 0 0 1px ${LINE}, 0 1px 2px rgba(23,25,28,0.06)` } : { color: SUB }}>{x}</span>
            ))}
          </span>
          <span className={btn}><Share2 /></span>
          <span className={btn}><MoreHorizontal /></span>
        </span>
      </div>
      <div className="grid h-[calc(100%-47px)] grid-cols-[minmax(0,1fr)_300px]">
        <div className="flex flex-col p-[12px]" style={{ borderRight: `1px solid ${LINE}` }}>
          {/* the shop as Ada saw it; its text hidden in her browser */}
          <div className="relative h-[330px] shrink-0 overflow-hidden rounded-[8px] bg-white" style={{ boxShadow: `inset 0 0 0 1px ${LINE}` }}>
            <div className="flex items-center justify-between px-[16px] py-[11px]" style={{ borderBottom: '1px solid #f0f1f3' }}>
              <span className="flex items-center gap-[12px]"><span className="size-[14px] rounded-[4px]" style={{ background: INK }} /><Mask w={70} h={7} tone="#d9dce0" /><Mask w={34} /><Mask w={40} /></span>
              <span className="flex h-[20px] w-[54px] items-center justify-center rounded-full" style={{ background: '#f2f3f5' }}><Mask w={26} h={5} tone="#d9dce0" /></span>
            </div>
            <div className="px-[16px] pt-[14px]">
              {/* the hero */}
              <div className="flex h-[92px] items-end rounded-[10px] p-[14px]" style={{ background: '#f2f3f5' }}>
                <div><Mask w={180} h={10} tone="#d9dce0" /><Mask w={240} h={6} tone="#e3e5e8" className="mt-[8px]" /></div>
              </div>
              {/* the coffees */}
              <div className="mt-[12px] grid grid-cols-3 gap-[12px]">
                {COFFEE.map((c, i) => {
                  const on = i === 0 && picked
                  return (
                    <div key={c.name} className="overflow-hidden rounded-[10px] bg-white transition-[box-shadow] duration-300" style={{ boxShadow: on ? `0 0 0 1.5px ${INK}, 0 6px 16px -6px rgba(23,25,28,0.25)` : `0 0 0 1px ${LINE}` }}>
                      <div className="h-[46px]" style={{ background: c.tone }} />
                      <div className="flex items-center justify-between px-[10px] py-[9px]"><Mask w={64} /><span className="font-mono text-[11px]" style={{ color: '#b4b9c0' }}>$••</span></div>
                    </div>
                  )
                })}
              </div>
              {/* join for 10% off */}
              <div className="mt-[14px] flex items-center gap-[10px]">
                <div className="flex h-[30px] flex-1 items-center rounded-[8px] bg-white px-[10px] text-[12px] tracking-[0.2em]" style={{ boxShadow: `inset 0 0 0 1px ${LINE}`, color: '#a9aeb5' }}>{t > 0.5 ? '•••••••••••••' : ''}</div>
                <div className="flex h-[30px] w-[110px] items-center justify-center rounded-[8px]" style={{ background: INK }}><Mask w={46} h={6} tone="rgba(255,255,255,0.75)" /></div>
              </div>
            </div>
            {errored && !heat && (
              <motion.div initial={{ opacity: 0, y: 6, filter: 'blur(2px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ type: 'spring', duration: 0.4, bounce: 0 }}
                className="absolute right-[12px] bottom-[12px] flex items-center gap-[8px] rounded-[9px] bg-white px-[11px] py-[8px] text-[12px]" style={{ boxShadow: `0 0 0 1px ${LINE}, 0 10px 24px -10px rgba(23,25,28,0.3)`, color: INK }}>
                <span className="size-[7px] rounded-full" style={{ background: RED }} />
                <span className="font-mono text-[11.5px]">TypeError: plan is undefined</span>
              </motion.div>
            )}
            <motion.div className="pointer-events-none absolute inset-0" initial={false} animate={{ opacity: heat ? 1 : 0 }} transition={{ duration: 0.4 }}
              style={{ background: 'radial-gradient(circle at 478px 300px, rgba(255,70,40,0.7), rgba(255,170,40,0.4) 24px, rgba(255,220,80,0.12) 48px, transparent 66px), radial-gradient(circle at 116px 214px, rgba(255,140,40,0.5), rgba(255,220,80,0.18) 30px, transparent 54px), radial-gradient(circle at 220px 300px, rgba(255,200,60,0.32), transparent 42px)' }} />
            {!heat && (
              <svg viewBox="0 0 24 24" className="absolute size-[22px] drop-shadow-[0_2px_4px_rgba(0,0,0,0.2)]" style={{ left: cx, top: cy }} aria-hidden>
                <path d="M4 3l15 7.2-6.4 1.8-2.7 6.3z" fill="#fff" stroke={INK} strokeWidth="1.4" strokeLinejoin="round" />
              </svg>
            )}
            {rage && !heat && [0, 1, 2].map((i) => (
              <motion.span key={i} className="absolute size-[28px] rounded-full" style={{ left: 478 - 9, top: 300 - 9, border: `1.5px solid ${RED}` }} initial={{ scale: 0.3, opacity: 0.9 }} animate={{ scale: 1.6, opacity: 0 }} transition={{ duration: 0.6, delay: i * 0.18, repeat: Infinity, repeatDelay: 0.2 }} />
            ))}
          </div>
          <div className="mt-[11px] flex items-center gap-[10px] px-[2px] font-mono text-[11.5px] tabular-nums" style={{ color: FAINT }}>
            <span className="flex size-[18px] items-center justify-center [&_svg]:size-[13px]" style={{ color: INK }}>{heat ? <Play fill={INK} /> : <Pause fill={INK} />}</span>
            <span style={{ color: INK }}>00:{String(secs).padStart(2, '0')}</span>
            <span className="relative h-[3px] flex-1 rounded-full" style={{ background: '#e6e8eb' }}>
              <span className="absolute inset-y-0 left-0 rounded-full" style={{ width: `${t * 100}%`, background: INK }} />
              {MOMENTS.map((x, i) => <span key={i} className="absolute -top-[3px] h-[9px] w-[2px] -translate-x-1/2 rounded-full" style={{ left: `${x.t * 100}%`, background: x.bad ? RED : '#b4b9c0' }} />)}
            </span>
            <span>00:46</span>
            <span>1x</span>
            <span className="flex size-[18px] items-center justify-center [&_svg]:size-[13px]"><Maximize2 /></span>
          </div>
        </div>
        <div className="flex min-w-0 flex-col">
          <div className="flex gap-[16px] border-b px-[14px] pt-[11px] text-[13px]" style={{ borderColor: LINE }}>
            {['Activity', 'Console', 'Network'].map((x, i) => <span key={x} className="pb-[9px]" style={i === 0 ? { color: INK, boxShadow: `inset 0 -1.5px 0 ${INK}` } : { color: FAINT }}>{x}</span>)}
          </div>
          <div className="flex flex-col gap-[2px] p-[8px]">
            {MOMENTS.map((x, i) => {
              const now = i === playing && !heat
              const seen = i <= playing
              return (
                <div key={i} className="flex items-center gap-[10px] rounded-[8px] px-[8px] py-[8px] text-[13px] transition-[background-color,color] duration-300" style={{ background: now ? '#f4f6f9' : 'transparent', color: !seen ? '#b4b9c0' : x.bad ? RED : INK }}>
                  <span className="w-[38px] shrink-0 font-mono text-[11px] tabular-nums" style={{ color: '#b4b9c0' }}>{x.at}</span>
                  <span className="flex size-[26px] shrink-0 items-center justify-center rounded-[7px] [&_svg]:size-[14px]" style={{ background: x.bad && seen ? '#fdecec' : '#f2f3f5', color: x.bad && seen ? RED : FAINT }}>{x.icon}</span>
                  <span className="min-w-0 flex-1 leading-[1.35] whitespace-nowrap">{x.what}</span>
                </div>
              )
            })}
          </div>
        </div>
      </div>
    </AppWindow>
  )
}

function ReplayCard() {
  const ref = useRef<HTMLDivElement>(null)
  const seen = useInView(ref, { once: true, margin: '-15% 0px' }) || still
  const { t, heat } = useRecording(seen)
  const on = heat ? 2 : t >= 0.76 ? 1 : 0
  return (
    <Split title="Watch what happened" line="Replays show the clicks, scrolls and errors that led to a problem, with text hidden in the visitor's browser."
      win={{ w: RW, h: RH }} h={612}
      aside={
        <div ref={ref}>
          <Steps on={on} items={[
            { title: 'Every click and scroll', line: 'The page as they saw it, played back to the second.' },
            { title: 'Rage clicks and errors, marked', line: 'The moment it broke sits on the timeline, with the error beside it.' },
            { title: 'The heatmap of the same page', line: 'Flip from one visit to where everyone clicks.' },
          ]} />
        </div>
      }>
      <div className="relative">
        <ReplayWindow t={t} heat={heat} />
      </div>
    </Split>
  )
}

/* ── 4 · one app instead of six ───────────────────────────
 * ANIMATION STORYBOARD (once, when the card comes into view)
 *    0.0s  the six tools sit in the list, grey; Ada's page in Clearlook is empty
 *    0.4s  one by one (0.7 s apart), a tool lights up and its moment lands in her timeline
 *    4.6s  all six are in one place; the list says so
 * ───────────────────────────────────────────────────────── */
const STEP = 700
const RIVALS: { icon: SimpleIcon; tool: string; job: string; mark: ReactNode; at: string; what: ReactNode; bad?: boolean }[] = [
  { icon: siBitly, tool: 'Bitly', job: 'links', mark: <Link2 />, at: '09:11', what: <>Clicked <span className="font-mono text-[12px]">clk.ly/spring</span> in the newsletter</> },
  { icon: siGoogleanalytics, tool: 'Google Analytics', job: 'visitors', mark: <Globe />, at: '09:12', what: <>Landed on <span className="font-mono text-[12px]">/pricing</span></> },
  { icon: siMixpanel, tool: 'Mixpanel', job: 'funnels', mark: <Filter />, at: '09:13', what: <>Reached step 2 of 3 in <b className="font-medium">Sign up</b></> },
  { icon: siHotjar, tool: 'Hotjar', job: 'replays', mark: <Clapperboard />, at: '09:13', what: <>Recorded, 46 s</> },
  { icon: siSentry, tool: 'Sentry', job: 'errors', mark: <Bug />, at: '09:14', what: <>TypeError: plan is undefined</>, bad: true },
  { icon: siPingdom, tool: 'Pingdom', job: 'uptime', mark: <Activity />, at: '09:14', what: <><span className="font-mono text-[12px]">/api/signup</span> up, answered in 142 ms</> },
]
const NAV: [ReactNode, string][] = [[<Globe />, 'Web'], [<Clapperboard />, 'Replays'], [<Bug />, 'Errors'], [<Activity />, 'Uptime'], [<Link2 />, 'Links'], [<Users />, 'People']]

const FW = 960
const FH = 470
function OneWindow({ landed }: { landed: number }) {
  return (
    <AppWindow w={FW} h={FH}>
      <div className="grid h-full grid-cols-[188px_minmax(0,1fr)]">
        {/* the app's sidebar */}
        <div className="flex flex-col gap-[2px] p-[10px]" style={{ background: '#fafafb', borderRight: `1px solid ${LINE}` }}>
          <span className="mb-[10px] flex items-center gap-[8px] px-[6px] pt-[2px] text-[13px] font-medium" style={{ color: INK }}><Mark size={20} /> Clearlook Coffee</span>
          {NAV.map(([ic, name]) => (
            <span key={name} className="flex items-center gap-[9px] rounded-[7px] px-[8px] py-[6px] text-[13px] [&_svg]:size-[15px]" style={name === 'People' ? { background: '#fff', color: INK, boxShadow: `0 0 0 1px ${LINE}` } : { color: SUB }}>
              {ic}
              {name}
            </span>
          ))}
        </div>
        {/* Ada's page: everything she did, from every part of the app */}
        <div className="flex min-w-0 flex-col">
          <div className="flex items-center justify-between border-b px-[16px] py-[11px]" style={{ borderColor: LINE }}>
            <Who here="Timeline" />
            <span className="text-[12px]" style={{ color: FAINT }}>Today</span>
          </div>
          <div className="flex flex-col p-[8px]">
            {RIVALS.map((r, i) => (
              <motion.div key={r.job} className="flex items-center gap-[12px] rounded-[8px] px-[10px] py-[9px] text-[13.5px]"
                initial={still ? false : { opacity: 0, y: 6, filter: 'blur(3px)' }} animate={i < landed ? { opacity: 1, y: 0, filter: 'blur(0px)' } : { opacity: 0, y: 6, filter: 'blur(3px)' }}
                transition={{ type: 'spring', duration: 0.45, bounce: 0 }}>
                <span className="w-[40px] shrink-0 font-mono text-[11.5px] tabular-nums" style={{ color: FAINT }}>{r.at}</span>
                <span className="flex size-[26px] shrink-0 items-center justify-center rounded-[7px] [&_svg]:size-[14px]" style={{ background: r.bad ? '#fdecec' : '#f2f3f5', color: r.bad ? RED : SUB }}>{r.mark}</span>
                <span className="min-w-0 flex-1 truncate" style={{ color: r.bad ? RED : INK }}>{r.what}</span>
              </motion.div>
            ))}
          </div>
          <div className="px-[18px] pt-[6px] pb-[4px] text-[11.5px] font-medium tracking-[0.04em] uppercase" style={{ color: FAINT }}>Earlier this week</div>
          <div className="flex flex-col px-[8px]">
            {[['Mon', <Globe key="g" />, 'Landed on / from Google'], ['Mon', <Clapperboard key="c" />, 'Recorded, 1 min 12 s']].map(([d, ic, w]) => (
              <div key={w as string} className="flex items-center gap-[12px] px-[10px] py-[9px] text-[13.5px]" style={{ color: SUB }}>
                <span className="w-[40px] shrink-0 font-mono text-[11.5px]" style={{ color: FAINT }}>{d}</span>
                <span className="flex size-[26px] shrink-0 items-center justify-center rounded-[7px] [&_svg]:size-[14px]" style={{ background: '#f2f3f5', color: FAINT }}>{ic}</span>
                {w}
              </div>
            ))}
          </div>
        </div>
      </div>
    </AppWindow>
  )
}

function FiveCard() {
  const ref = useRef<HTMLDivElement>(null)
  const seen = useInView(ref, { once: true, margin: '-15% 0px' }) || still
  const [landed, setLanded] = useState(still ? RIVALS.length : 0)
  useEffect(() => {
    if (still || !seen) return
    let n = 0
    const t = setInterval(() => {
      n += 1
      setLanded(n)
      if (n >= RIVALS.length) clearInterval(t)
    }, STEP)
    return () => clearInterval(t)
  }, [seen])
  return (
    <Split title="One app instead of six" line="Six tools, six logins and six places to look, each holding one piece of the same visitor. Clearlook keeps the whole visit together."
      win={{ w: FW, h: FH }} h={472}
      aside={
        <div ref={ref}>
          <div className="mb-[10px] text-[12px] font-medium tracking-[0.04em] uppercase" style={{ color: FAINT }}>Instead of</div>
          <ul className="flex flex-col">
            {RIVALS.map((r, i) => {
              const now = i < landed
              return (
                <li key={r.tool} className="flex items-center gap-[10px] py-[6px] text-[15px] transition-colors duration-300" style={{ color: now ? INK : '#b4b9c0' }}>
                  <svg viewBox="0 0 24 24" width="15" height="15" fill="currentColor" aria-hidden><path d={r.icon.path} /></svg>
                  <span className={now ? 'line-through decoration-[#c9cdd2]' : ''}>{r.tool}</span>
                  <span className="text-[14px]" style={{ color: FAINT }}>for {r.job}</span>
                </li>
              )
            })}
          </ul>
        </div>
      }>
      <OneWindow landed={landed} />
    </Split>
  )
}

export function Everything() {
  return (
    <section id="everything" className="scroll-mt-20 py-24 sm:py-32">
      <div className={PAGE}>
        <motion.div initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} whileInView={{ opacity: 1, y: 0, filter: 'blur(0px)' }} viewport={{ once: true, margin: '-80px' }} transition={{ duration: 0.6, ease: EASE }}
          className="mb-14 flex flex-col items-center text-center">
          <span className="rounded-[7px] bg-[color-mix(in_oklab,var(--accent)_10%,transparent)] px-2 py-0.5 text-sm font-medium text-[var(--accent)]">Everything in one place</span>
          <h2 className="mt-6 max-w-[820px] text-[28px] leading-[1.2] font-medium tracking-[-0.03em] text-balance text-fg-1 sm:text-[38px]">
            Six tools&rsquo; worth of answers. <span className="text-fg-3">Visitors, funnels, replays, errors, uptime and links, flowing into one app.</span>
          </h2>
        </motion.div>
        <ul className="grid gap-4 lg:grid-cols-12">
          <Cell className="lg:col-span-7" title="See every real visit" line="Bots and scrapers are left out as each visit arrives, before anything is counted."><LiveVisits /></Cell>
          <Cell className="lg:col-span-5" title="Know when something breaks" line="A failing page and a spike of errors become one alert, sent where your team already is."><OneAlert /></Cell>
          <ReplayCard />
          
          <FiveCard />
          
        </ul>
      </div>
    </section>
  )
}
