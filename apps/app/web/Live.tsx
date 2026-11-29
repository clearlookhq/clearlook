import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import { cn } from '@platform/ui/components/cn'
import { useLive, type LiveData } from './lib/live'
import { navigate } from './lib/router'
import { ArrowRight } from 'lucide-react'
import { flag, countryName } from './lib/geo'

/* ─────────────────────────────────────────────────────────
 * LIVE CHIP + PANEL — STORYBOARD
 *
 *  One white surface. The chip and the panel are the same piece
 *  of paper, joined like a browser tab: the chip's sides run down
 *  into the panel with a concave fillet, and one ring and one soft
 *  shadow are drawn around the joined outline.
 *
 *  closed   white chip · green dot · number · "live"
 *           count changes → number blurs into the new one,
 *                           a soft green sweep crosses once
 *  open
 *       0ms   the chip's own ring fades; the shared outline takes over
 *       0ms   the panel unrolls downward out of the chip (clip, spring)
 *     160ms   content arrives (opacity, y 6 → 0, blur 4 → 0), 40ms apart
 *  close: content leaves first, the panel rolls back up into the chip
 *
 *  Geometry (px, from the chip's top right):
 *    chip 32 high · gap 8 · panel 340 wide · radius 12 · padding 12
 *    inner radius 6 · fillet 8
 * ───────────────────────────────────────────────────────── */

const PANEL_W = 340
const PANEL_TOP = 40 // chip 32 + gap 8

/* Open fast and settle (the iOS sheet curve); close quicker, accelerating away.
 * A spring on clip-path interpolates its keyframes evenly and reads as linear. */
const TIMING = {
  drop: { duration: 0.42, ease: [0.32, 0.72, 0, 1] } as const,
  drain: { duration: 0.24, ease: [0.4, 0, 1, 1], delay: 0.06 } as const,
  contentDelay: 0.12,
  stagger: 0.035,
}


const TABS = [
  { id: 1, label: 'Pages', dim: 'pathname' },
  { id: 2, label: 'Referrers', dim: 'referrer_domain' },
  { id: 3, label: 'Countries', dim: 'country_code' },
] as const

export function LivePill({ projectId }: { projectId: number }) {
  const [open, setOpen] = useState(false)
  const [paused, setPaused] = useState(false)
  const [tab, setTab] = useState<1 | 2 | 3>(1)
  // one shared answer with the Web page's Right now card, so the two always agree;
  // paused keeps the last answer on screen while the shared poll goes on
  const live = useLive(projectId)
  const frozen = useRef<LiveData | null>(null)
  if (!paused) frozen.current = live.data
  const q = { data: paused ? frozen.current : live.data }
  const now = q.data?.[0]?.[0]?.visitors ?? 0
  const wrap = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const content = useRef<HTMLDivElement>(null)

  // sizes the liquid shapes follow
  const [pw, setPw] = useState(80)
  const [ch, setCh] = useState(300)
  useEffect(() => {
    const el = button.current
    if (!el) return
    const ro = new ResizeObserver(() => setPw(el.offsetWidth))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  useEffect(() => {
    const el = content.current
    if (!el) return
    const ro = new ResizeObserver(() => setCh(el.offsetHeight))
    ro.observe(el)
    return () => ro.disconnect()
  }, [open, q.data])

  // a green sweep each time the number moves
  const [sweep, setSweep] = useState(0)
  const last = useRef(now)
  useEffect(() => {
    if (now !== last.current) setSweep((n) => n + 1)
    last.current = now
  }, [now])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
        button.current?.focus()
      }
    }
    const onDown = (e: PointerEvent) => wrap.current && !wrap.current.contains(e.target as Node) && setOpen(false)
    addEventListener('keydown', onKey)
    addEventListener('pointerdown', onDown)
    return () => {
      removeEventListener('keydown', onKey)
      removeEventListener('pointerdown', onDown)
    }
  }, [open])

  const rows = q.data?.[tab] ?? []
  const minutes = (q.data?.[4] ?? []).slice(-30)
  const maxMinute = Math.max(1, ...minutes.map((x) => x.value))
  const before = q.data?.[5]?.[0]?.visitors ?? 0
  const delta = now - before
  const [bar, setBar] = useState<number | null>(null)
  const hhmm = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })

  /** a row is a filter: open Web with it applied */
  const pick = (key: string) => {
    const m = location.pathname.match(/^\/p\/(\d+)/)
    if (!m) return
    const dim = TABS.find((t) => t.id === tab)!.dim
    const params = new URLSearchParams(location.pathname.includes('/web') ? location.search : '')
    const keep = params.getAll('f').filter((f) => !f.startsWith(`${dim}:`))
    params.delete('f')
    for (const f of keep) params.append('f', f)
    params.append('f', `${dim}:is:${key}`)
    setOpen(false)
    navigate(`/p/${m[1]}/web?${params}`)
  }

  const FILLET = 8
  const reveal = PANEL_TOP - 16 + ch // the unrolling part: from the chip's middle to the panel's bottom

  return (
    <div ref={wrap} className="relative z-50">
      {/* the paper: chip + its tab stem + panel, one white outline with one ring and one shadow.
          Like a browser tab: the chip's sides run straight down into the panel and a small
          concave fillet softens the inside corner. No blur, so every edge stays crisp. */}
      <div
        className={cn('pointer-events-none absolute top-0 right-0 transition-opacity duration-[var(--dur-2)]', open ? 'opacity-100' : 'opacity-0 delay-[260ms]')}
        style={{
          width: PANEL_W,
          height: PANEL_TOP + ch,
          filter:
            'drop-shadow(0 0 0.6px oklch(from var(--shadow-ink) l c h / 0.32)) drop-shadow(0 1px 1px oklch(from var(--shadow-ink) l c h / 0.06)) drop-shadow(0 14px 24px oklch(from var(--shadow-ink) l c h / 0.14))',
        }}
        aria-hidden
      >
        <div className="absolute top-0 right-0 h-8 rounded-full bg-raised" style={{ width: pw }} />
        <AnimatePresence>
          {open && (
            <motion.div
              className="absolute right-0"
              style={{ top: 16, width: PANEL_W, height: reveal }}
              initial={{ clipPath: 'inset(0 0 100% 0)' }}
              animate={{ clipPath: 'inset(0 0 0% 0)', transition: TIMING.drop }}
              exit={{ clipPath: 'inset(0 0 100% 0)', transition: TIMING.drain }}
            >
              {/* stem: the chip's lower half carried straight down into the panel */}
              <div className="absolute top-0 right-0 bg-raised" style={{ width: pw, height: PANEL_TOP - 16 + FILLET }} />
              {/* concave fillet where the stem meets the panel's top edge */}
              <div
                className="absolute"
                style={{
                  right: pw,
                  top: PANEL_TOP - 16 - FILLET,
                  width: FILLET,
                  height: FILLET,
                  background: `radial-gradient(circle at 0 0, transparent ${FILLET - 0.5}px, var(--raised) ${FILLET}px)`,
                }}
              />
              {/* the panel: square top right, where the stem joins it */}
              <div className="absolute right-0 rounded-[12px] rounded-tr-none bg-raised" style={{ top: PANEL_TOP - 16, width: PANEL_W, height: ch }} />
            </motion.div>
          )}
        </AnimatePresence>
      </div>

      {/* the chip */}
      <button
        ref={button}
        onClick={() => setOpen((o) => !o)}
        aria-expanded={open}
        aria-haspopup="dialog"
        aria-label={`${now} ${now === 1 ? 'visitor' : 'visitors'} on the site now. ${open ? 'Close' : 'Open'} live view`}
        className={cn(
          'press relative isolate flex h-8 items-center gap-2 overflow-hidden rounded-full bg-raised pr-3 pl-2.5 text-base text-fg-1',
          'transition-[box-shadow,background-color] duration-[var(--dur-2)]',
          // when open, the chip's own ring hands over to the shared outline
          open ? 'shadow-none' : 'shadow-control hover-fine:bg-hover',
        )}
      >
        <AnimatePresence>
          <motion.span
            key={sweep}
            aria-hidden
            className="absolute inset-y-0 -left-1/2 -z-10 w-[80%] bg-[linear-gradient(90deg,transparent,oklch(from_var(--accent)_l_c_h/0.16),transparent)]"
            initial={{ x: '-60%', opacity: sweep ? 1 : 0 }}
            animate={{ x: '260%', opacity: 1 }}
            transition={{ duration: 1.1, ease: [0.2, 0, 0, 1] }}
          />
        </AnimatePresence>
        <span className="relative flex size-2">
          {now > 0 && <span className="absolute inset-0 animate-ping rounded-full bg-positive opacity-40 motion-reduce:hidden" />}
          <span className={cn('relative size-2 rounded-full transition-colors', now > 0 ? 'bg-positive' : 'bg-fg-4')} />
        </span>
        <span className="relative flex h-5 min-w-[1ch] items-center overflow-hidden">
          <AnimatePresence mode="popLayout" initial={false}>
            <motion.span
              key={now}
              className="tabular font-medium"
              initial={{ opacity: 0, y: 6, filter: 'blur(4px)' }}
              animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
              exit={{ opacity: 0, y: -6, filter: 'blur(4px)' }}
              transition={{ type: 'spring', duration: 0.35, bounce: 0 }}
            >
              {now}
            </motion.span>
          </AnimatePresence>
        </span>
        <span className="hidden text-fg-3 sm:inline">live</span>
      </button>

      {/* panel content, on the paper */}
      <AnimatePresence>
        {open && q.data && (
          <motion.div
            role="dialog"
            aria-label="Live visitors"
            className="absolute right-0 text-fg-1"
            style={{ top: PANEL_TOP, width: PANEL_W }}
            initial="hidden"
            animate="shown"
            exit="hidden"
            variants={{
              shown: { transition: { delayChildren: TIMING.contentDelay, staggerChildren: TIMING.stagger } },
              hidden: { transition: { staggerChildren: 0.02, staggerDirection: -1 } },
            }}
          >
            <div ref={content} className="flex flex-col gap-3 p-3">
              {/* what you need first: how many, and which way it is going */}
              <Item>
                <div className="flex items-start gap-3 px-1 pt-0.5">
                  <div className="flex-1">
                    <div className="flex items-baseline gap-1.5">
                      <span className="tabular text-xl font-medium text-fg-1">{now}</span>
                      <span className="text-md text-fg-2">{now === 1 ? 'visitor' : 'visitors'} right now</span>
                    </div>
                    <div className="text-sm text-fg-3">Active in the last 5 minutes{paused && ' · updates paused'}</div>
                  </div>
                  {before > 0 && delta !== 0 && (
                    <span
                      className={cn('tabular mt-1 rounded-[5px] px-1.5 py-0.5 text-xs font-medium', delta > 0 ? 'bg-positive-soft text-positive-text' : 'bg-danger-soft text-danger-text')}
                      title={`${before} in the 5 minutes before`}
                    >
                      {delta > 0 ? '+' : ''}
                      {delta} vs 5 min before
                    </span>
                  )}
                </div>
              </Item>

              {/* where they are: tabs */}
              <Item>
                <div role="tablist" className="grid grid-cols-3 gap-1.5 px-1">
                  {TABS.map((t) => (
                    <button key={t.id} role="tab" aria-selected={tab === t.id} onClick={() => setTab(t.id)} className="group flex flex-col gap-1.5 text-left">
                      <span className="h-[3px] overflow-hidden rounded-full bg-pressed">
                        <motion.span
                          className="block h-full rounded-full bg-fg-1"
                          initial={false}
                          animate={{ width: tab === t.id ? '100%' : '0%' }}
                          transition={{ duration: 0.32, ease: [0.32, 0.72, 0, 1] }}
                        />
                      </span>
                      <span className={cn('text-sm transition-colors duration-[var(--dur-1)]', tab === t.id ? 'text-fg-1' : 'text-fg-3 group-hover:text-fg-2')}>{t.label}</span>
                    </button>
                  ))}
                </div>
              </Item>

              {/* each row is a filter */}
              <Item>
                <div className="flex flex-col gap-1">
                  {rows.length === 0 && <p className="px-1 py-2 text-sm text-fg-3">Nobody in the last 5 minutes.</p>}
                  {rows.map((r) => (
                    <button
                      key={r.key}
                      onClick={() => pick(r.key)}
                      aria-label={`${r.visitors} ${r.visitors === 1 ? 'visitor' : 'visitors'} on ${r.key}. Filter Web by it`}
                      className="group relative flex h-9 items-center gap-2 rounded-[6px] bg-surface px-2.5 text-left shadow-[inset_0_0_0_1px_var(--line)] transition-colors duration-[var(--dur-1)] hover-fine:bg-pressed"
                    >
                      <span className={cn('min-w-0 flex-1 truncate text-base text-fg-1', tab === 1 && 'font-mono text-[12.5px]')}>
                        {tab === 3 ? `${flag(r.key)}  ${countryName(r.key)}` : r.key}
                      </span>
                      <span className="tabular text-base text-fg-2 transition-opacity group-hover:opacity-0">
                        {r.visitors} <span className="text-fg-3">{r.visitors === 1 ? 'visitor' : 'visitors'}</span>
                      </span>
                      <span className="absolute right-2.5 flex items-center gap-1 text-sm text-accent-text opacity-0 transition-opacity group-hover:opacity-100" aria-hidden>
                        Filter <ArrowRight className="size-3.5" />
                      </span>
                    </button>
                  ))}
                </div>
              </Item>

              {/* when: people per minute, last 30 minutes, readable on hover */}
              <Item>
                <div className="px-1">
                  <div className="flex h-10 items-end gap-[3px]" onPointerLeave={() => setBar(null)}>
                    {minutes.map((p, i) => {
                      const current = i === minutes.length - 1
                      const on = bar === i
                      return (
                        <span
                          key={i}
                          onPointerEnter={() => setBar(i)}
                          className={cn('relative h-full flex-1 cursor-default', on && 'after:absolute after:inset-x-[-1px] after:inset-y-[-3px] after:rounded-[3px] after:bg-pressed after:-z-10')}
                        >
                          <span
                            className={cn('absolute inset-x-0 bottom-0 rounded-full transition-[height,opacity,background-color] duration-[var(--dur-3)]', current || on ? 'bg-accent' : 'bg-accent-line')}
                            style={{ height: p.value ? `${Math.max(14, (p.value / maxMinute) * 100)}%` : 3, opacity: p.value || on ? 1 : 0.5 }}
                          />
                        </span>
                      )
                    })}
                  </div>
                  <div className="mt-1.5 flex h-4 items-center text-xs text-fg-3">
                    {bar !== null && minutes[bar] ? (
                      <span className="tabular mx-auto text-fg-1">
                        {hhmm.format(new Date(minutes[bar].t))} · {minutes[bar].value} {minutes[bar].value === 1 ? 'visitor' : 'visitors'}
                      </span>
                    ) : (
                      <>
                        <span>30 min ago</span>
                        <span className="flex-1 text-center text-fg-4">visitors per minute</span>
                        <span>now</span>
                      </>
                    )}
                  </div>
                </div>
              </Item>

              {/* actions */}
              <Item>
                <div className="grid grid-cols-2 gap-2">
                  <button
                    onClick={() => {
                      setOpen(false)
                      const m = location.pathname.match(/^\/p\/(\d+)/)
                      if (m) navigate(`/p/${m[1]}/web?range=30m`)
                    }}
                    className="btn-solid btn-ink press h-9 rounded-[8px] text-base font-medium"
                  >
                    Open live view
                  </button>
                  <button onClick={() => setPaused((p) => !p)} aria-pressed={paused} className="btn-paper press h-9 rounded-[8px] text-base font-medium">
                    {paused ? 'Resume updates' : 'Pause updates'}
                  </button>
                </div>
              </Item>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

function Item({ children }: { children: React.ReactNode }) {
  return (
    <motion.div
      variants={{
        hidden: { opacity: 0, y: 4, filter: 'blur(3px)', transition: { duration: 0.12, ease: [0.4, 0, 1, 1] } },
        shown: { opacity: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.36, ease: [0.32, 0.72, 0, 1] } },
      }}
    >
      {children}
    </motion.div>
  )
}
