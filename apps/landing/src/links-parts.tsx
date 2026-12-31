import { useEffect, useState, type ReactNode } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { still } from './smooth'
import { EASE } from './parts'

/* ─────────────────────────────────────────────────────────
 * PIECES FOR THE FIREBASE DYNAMIC LINKS PAGES
 *   DotNumber   digits drawn in Kit dots (5 × 7), each dot eases
 *               between lit and quiet when the digit changes
 *   Countdown   days : hours : minutes : seconds to the shutdown
 *   Phones      one tap, two endings: a Firebase link lands on a 404,
 *               a Clearlook link opens the app on the right screen
 *   Morph       an address that rewrites itself, letter by letter
 * ───────────────────────────────────────────────────────── */

const GLYPH: Record<string, string[]> = {
  '0': ['01110', '10001', '10011', '10101', '11001', '10001', '01110'],
  '1': ['00100', '01100', '00100', '00100', '00100', '00100', '01110'],
  '2': ['01110', '10001', '00001', '00010', '00100', '01000', '11111'],
  '3': ['11110', '00001', '00001', '01110', '00001', '00001', '11110'],
  '4': ['00010', '00110', '01010', '10010', '11111', '00010', '00010'],
  '5': ['11111', '10000', '11110', '00001', '00001', '10001', '01110'],
  '6': ['00110', '01000', '10000', '11110', '10001', '10001', '01110'],
  '7': ['11111', '00001', '00010', '00100', '01000', '01000', '01000'],
  '8': ['01110', '10001', '10001', '01110', '10001', '10001', '01110'],
  '9': ['01110', '10001', '10001', '01111', '00001', '00010', '01100'],
}

/** one digit, 5 × 7 dots; `pitch` is the distance between dots */
export function DotDigit({ d, pitch = 9, on, off }: { d: string; pitch?: number; on: string; off: string }) {
  const g = GLYPH[d] ?? GLYPH['0']
  const r = pitch * 0.34
  return (
    <svg width={pitch * 5} height={pitch * 7} viewBox={`0 0 ${pitch * 5} ${pitch * 7}`} aria-hidden className="block shrink-0">
      {g.flatMap((row, y) =>
        [...row].map((c, x) => (
          <circle
            key={`${x}-${y}`}
            cx={x * pitch + pitch / 2}
            cy={y * pitch + pitch / 2}
            r={c === '1' ? r : r * 0.55}
            style={{ fill: c === '1' ? on : off, transition: 'fill 420ms cubic-bezier(0.32,0.72,0,1), r 420ms cubic-bezier(0.32,0.72,0,1)' }}
          />
        )),
      )}
    </svg>
  )
}

export function DotNumber({ value, digits = 2, pitch = 9, on = 'var(--accent)', off = 'var(--neutral-4)' }: { value: number; digits?: number; pitch?: number; on?: string; off?: string }) {
  const s = String(Math.max(0, value)).padStart(digits, '0')
  return (
    <span className="flex" style={{ gap: pitch * 0.9 }}>
      {[...s].map((d, i) => (
        <DotDigit key={i} d={d} pitch={pitch} on={on} off={off} />
      ))}
    </span>
  )
}

/** the time left until `to`, ticking every second (still with reduced motion: every minute) */
export function useLeft(to: string) {
  const end = Date.parse(to)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const i = setInterval(() => setNow(Date.now()), still ? 60_000 : 1000)
    return () => clearInterval(i)
  }, [])
  const ms = Math.max(0, end - now)
  return { ms, past: now >= end, d: Math.floor(ms / 864e5), h: Math.floor(ms / 36e5) % 24, m: Math.floor(ms / 6e4) % 60, s: Math.floor(ms / 1e3) % 60, since: Math.floor((now - end) / 864e5) }
}

export function Countdown({ to, pitch = 9 }: { to: string; pitch?: number }) {
  const t = useLeft(to)
  const on = 'oklch(0.86 0.1 245)'
  const off = 'oklch(1 0 0 / 0.07)'
  const parts: [number, string, number][] = [
    [t.d, 'days', t.d > 99 ? 3 : 2],
    [t.h, 'hours', 2],
    [t.m, 'minutes', 2],
    [t.s, 'seconds', 2],
  ]
  return (
    <div role="timer" aria-label={`${t.d} days, ${t.h} hours and ${t.m} minutes left`} className="flex flex-wrap items-start gap-x-[clamp(14px,3vw,34px)] gap-y-6">
      {parts.map(([v, label, n], i) => (
        <div key={label} className={`flex flex-col gap-3 ${i === 3 ? 'max-sm:hidden' : ''}`}>
          <DotNumber value={v} digits={n} pitch={pitch} on={i === 0 ? 'oklch(0.97 0.02 245)' : on} off={off} />
          <span className="font-mono text-[11px] tracking-[0.12em] text-[oklch(1_0_0/0.4)] uppercase">{label}</span>
        </div>
      ))}
    </div>
  )
}

/* ── the two phones ── */

function Phone({ children, label, tone, bare = false }: { children: ReactNode; label: string; tone: 'bad' | 'good'; bare?: boolean }) {
  return (
    <figure className="flex flex-col items-center gap-4">
      <div className="relative h-[452px] w-[226px] rounded-[40px] bg-[oklch(0.2_0.02_258)] p-[7px] shadow-[0_0_0_1px_oklch(0_0_0/0.25),0_30px_60px_-28px_oklch(0.25_0.08_258/0.55),inset_0_1px_0_oklch(1_0_0/0.18)]">
        <div className="relative h-full w-full overflow-hidden rounded-[33px] bg-raised">
          <div className="absolute top-2 left-1/2 z-20 h-[22px] w-[74px] -translate-x-1/2 rounded-full bg-[oklch(0.17_0.02_258)]" />
          {children}
        </div>
      </div>
      {!bare && <figcaption className="flex items-center gap-2 text-[14px] text-fg-2">
        <span aria-hidden className={`size-2 rounded-full ${tone === 'bad' ? 'bg-[oklch(0.62_0.2_25)]' : 'bg-[oklch(0.62_0.15_150)]'}`} />
        {label}
      </figcaption>}
    </figure>
  )
}

/** the chat both phones start from: a friend sends a link */
function Chat({ link, tapped }: { link: string; tapped: boolean }) {
  return (
    <div className="absolute inset-0 flex flex-col bg-[var(--neutral-2)] pt-11">
      <div className="mx-3 flex items-center gap-2 border-b border-[var(--neutral-4)] pb-2.5">
        <span className="grid size-7 place-items-center rounded-full bg-[oklch(0.85_0.08_60)] text-[12px] font-medium text-[oklch(0.35_0.08_60)]">A</span>
        <span className="text-[13px] font-medium text-fg-1">Ada</span>
      </div>
      <div className="flex flex-1 flex-col justify-end gap-2 px-3 pb-6">
        <span className="max-w-[80%] self-start rounded-[16px] rounded-bl-[6px] bg-raised px-3 py-2 text-[12.5px] leading-[1.45] text-fg-1 shadow-[0_0_0_1px_var(--neutral-4)]">The jacket is half price till Sunday!</span>
        <span className="relative max-w-[88%] self-start overflow-hidden rounded-[16px] rounded-bl-[6px] bg-raised text-[12px] shadow-[0_0_0_1px_var(--neutral-4)]">
          <span className="block h-[74px] bg-[linear-gradient(135deg,oklch(0.86_0.07_60),oklch(0.78_0.11_40))]" />
          <span className="block px-3 pt-2 font-medium text-fg-1">Spring sale · Tandem</span>
          <span className="block px-3 pb-2 font-mono text-[11px] text-[var(--accent)]">{link}</span>
          {tapped && (
            <motion.span
              aria-hidden
              className="absolute top-[64%] left-[38%] size-10 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[oklch(0.55_0.17_255/0.25)]"
              initial={{ scale: 0.3, opacity: 1 }}
              animate={{ scale: 1.6, opacity: 0 }}
              transition={{ duration: 0.6, ease: EASE }}
            />
          )}
        </span>
      </div>
    </div>
  )
}

function NotFound() {
  return (
    <div className="absolute inset-0 flex flex-col bg-raised pt-11">
      <div className="mx-3 flex h-8 items-center rounded-[10px] bg-[var(--neutral-3)] px-3 font-mono text-[10.5px] text-fg-3">tandem.page.link/spring</div>
      <div className="flex flex-1 flex-col items-center justify-center gap-4 px-5 text-center">
        <span className="flex gap-1.5">
          {['4', '0', '4'].map((d, i) => (
            <DotDigit key={i} d={d} pitch={7} on="oklch(0.62 0.2 25)" off="var(--neutral-3)" />
          ))}
        </span>
        <span className="text-[14px] font-medium text-fg-1">Not Found</span>
        <span className="text-[12px] leading-[1.5] text-fg-3">The requested URL was not found on this server.</span>
      </div>
    </div>
  )
}

function AppScreen() {
  return (
    <div className="absolute inset-0 flex flex-col bg-raised pt-11">
      <div className="flex items-center justify-between px-4 pb-2">
        <span className="text-[15px] font-semibold tracking-[-0.01em] text-fg-1">Tandem</span>
        <span className="size-6 rounded-full bg-[var(--neutral-3)]" />
      </div>
      <div className="mx-3 h-[150px] rounded-[16px] bg-[linear-gradient(135deg,oklch(0.86_0.07_60),oklch(0.78_0.11_40))] p-3">
        <span className="rounded-full bg-raised/85 px-2 py-0.5 text-[10.5px] font-medium text-[oklch(0.45_0.12_40)]">Half price</span>
      </div>
      <div className="px-4 pt-3">
        <div className="text-[14px] font-medium text-fg-1">Rain jacket</div>
        <div className="mt-0.5 text-[13px] text-fg-3">
          <span className="mr-1.5 text-fg-1">$45</span>
          <span className="line-through">$90</span>
        </div>
      </div>
      <div className="mx-3 mt-auto mb-4 flex h-10 items-center justify-center rounded-[12px] bg-[oklch(0.25_0.03_258)] text-[13px] font-medium text-white">Add to bag</div>
      <motion.div
        className="absolute right-3 bottom-[68px] left-3 flex items-center gap-2 rounded-[12px] bg-raised/95 px-3 py-2 text-[11px] text-fg-2 shadow-[0_0_0_1px_var(--neutral-4),0_8px_20px_-10px_oklch(0_0_0/0.25)] backdrop-blur"
        initial={{ y: 12, opacity: 0 }}
        animate={{ y: 0, opacity: 1 }}
        transition={{ delay: 0.35, duration: 0.45, ease: EASE }}
      >
        <span className="size-1.5 rounded-full bg-[oklch(0.62_0.15_150)]" />
        Opened on the jacket, from the link
      </motion.div>
    </div>
  )
}

/* ─────────────────────────────────────────────────────────
 * TWO PHONES, ONE TAP (usePhoneStage drives both)
 *    0ms   both phones show the chat with the link
 * 1600ms   the tap: a ripple on the link card
 * 2200ms   left lands on a 404, right opens the jacket
 * 6200ms   back to the chat, and round again
 * ───────────────────────────────────────────────────────── */
const TAP = 1600
const OPEN = 2200
const LOOP = 6200

/** the shared clock both phones run on, so they tap together */
export function usePhoneStage() {
  const [stage, setStage] = useState(still ? 2 : 0)
  useEffect(() => {
    if (still) return
    let ts: number[] = []
    const run = () => {
      setStage(0)
      ts = [window.setTimeout(() => setStage(1), TAP), window.setTimeout(() => setStage(2), OPEN)]
    }
    run()
    const i = setInterval(run, LOOP)
    return () => (clearInterval(i), ts.forEach(clearTimeout))
  }, [])
  return stage
}

/** one of the two phones: `bad` lands on a 404, `good` opens the app */
export function PhoneOne({ kind, stage }: { kind: 'bad' | 'good'; stage: number }) {
  const link = kind === 'bad' ? 'tandem.page.link/spring' : 'tandem.clearlook.link/spring'
  return (
    <Phone bare tone={kind} label="">
      <AnimatePresence initial={false} mode="popLayout">
        <motion.div key={stage === 2 ? 'end' : 'chat'} className="absolute inset-0" initial={{ opacity: 0, scale: 0.98 }} animate={{ opacity: 1, scale: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.35, ease: EASE }}>
          {stage === 2 ? kind === 'bad' ? <NotFound /> : <AppScreen /> : <Chat link={link} tapped={stage === 1} />}
        </motion.div>
      </AnimatePresence>
    </Phone>
  )
}

/* ── an address that rewrites itself ── */

const GLYPHS = 'abcdefghijklmnopqrstuvwxyz.'

/** scrambles from `from` to `to` and back, letter by letter, from the left */
export function Morph({ from, to, hold = 2600 }: { from: string; to: string; hold?: number }) {
  const [text, setText] = useState(from)
  useEffect(() => {
    if (still) return setText(to)
    let target = to
    let frame = 0
    let raf = 0
    let wait = 0
    const start = text
    const step = (src: string) => {
      const n = Math.max(src.length, target.length)
      const done = Math.floor(frame / 2)
      let out = ''
      for (let i = 0; i < n; i++) {
        if (i < done) out += target[i] ?? ''
        else if (i < done + 4) out += target[i] || src[i] ? GLYPHS[(i * 7 + frame * 3) % GLYPHS.length] : ''
        else out += src[i] ?? ''
      }
      setText(out)
      frame++
      if (done <= n) raf = requestAnimationFrame(() => step(src))
      else {
        setText(target)
        wait = window.setTimeout(() => {
          const prev = target
          target = target === to ? from : to
          frame = 0
          step(prev)
        }, hold)
      }
    }
    wait = window.setTimeout(() => step(start), 900)
    return () => (cancelAnimationFrame(raf), clearTimeout(wait))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [from, to, hold])
  const ours = text === to
  return (
    <span className="inline-flex items-center gap-2 font-mono tabular-nums">
      <span aria-hidden className={`size-2 rounded-full transition-colors duration-300 ${ours ? 'bg-[oklch(0.62_0.15_150)]' : 'bg-[oklch(0.75_0.14_80)]'}`} />
      <span aria-label={to}>{text}</span>
    </span>
  )
}
