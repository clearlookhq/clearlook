import { useEffect, useRef, useState } from 'react'
import { AnimatePresence, motion, useReducedMotion, useSpring, useTransform } from 'motion/react'
import { ChevronsUpDown } from 'lucide-react'
import { cn } from '@platform/ui/components/cn'
import { Scene, type SceneData, type Show } from './Scene'
import { Float, PANEL } from './Float'

/* ─────────────────────────────────────────────────────────
 * THE CARD'S SHAPE
 *   pill     the shape, drawn small, and its name
 *   board    a frame with the card in it. Its four edges run on to the sides of the board, as on a
 *            drawing table, and all of it springs to a shape as you pass over its name
 *   list     the ratio and the name. A press takes it, leaving puts the frame back
 * ───────────────────────────────────────────────────────── */

export type Size = 'portrait' | 'story' | 'square' | 'wide'
export const SIZES: { id: Size; label: string; ratio: string; w: number; h: number; use: string }[] = [
  { id: 'portrait', label: 'Portrait', ratio: '4:5', w: 1080, h: 1350, use: 'Instagram and Facebook posts' },
  { id: 'story', label: 'Story', ratio: '9:16', w: 1080, h: 1920, use: 'WhatsApp Status and stories' },
  { id: 'square', label: 'Square', ratio: '1:1', w: 1080, h: 1080, use: 'WhatsApp chats' },
  { id: 'wide', label: 'Wide', ratio: '1.9:1', w: 1200, h: 630, use: 'X, LinkedIn and links' },
]
export const dim = (z: Size) => SIZES.find((x) => x.id === z)!

const SPRING = { stiffness: 420, damping: 30, mass: 0.9 } // a hint of overshoot, and done in a quarter of a second
const BOARD = { w: 212, h: 138, most: 96 } // with its line of words, as tall as the four rows beside it

export function SizePick({ value, onChange, scenes, inks, show }: { value: Size; onChange: (z: Size) => void; scenes?: Record<Size, SceneData>; inks?: Record<string, string>; show?: Show }) {
  const [open, setOpen] = useState(false)
  const pill = useRef<HTMLButtonElement>(null)
  const z = dim(value)
  const k = 15 / Math.max(z.w, z.h)
  return (
    <>
      <button
        ref={pill}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`Size: ${z.label}, ${z.ratio}`}
        onClick={() => setOpen((o) => !o)}
        className={cn('press flex h-9 items-center gap-2 rounded-[10px] bg-raised pr-2.5 pl-2.5 text-md text-fg-1 shadow-control transition-[background-color,scale] duration-150 [@media(pointer:coarse)]:h-11', open ? 'bg-hover' : 'hover-fine:bg-hover')}
      >
        <span className="flex size-4 items-center justify-center">
          <motion.span className="rounded-[2.5px] shadow-[inset_0_0_0_1.5px_currentColor]" initial={false} animate={{ width: Math.round(z.w * k), height: Math.round(z.h * k) }} transition={{ type: 'spring', ...SPRING }} />
        </span>
        {z.label}
        <span className="tabular text-fg-4">{z.ratio}</span>
        <ChevronsUpDown className="size-3.5 text-fg-3" strokeWidth={1.75} aria-hidden />
      </button>
      <Float by={pill} open={open} onClose={() => setOpen(false)} label="Size" width={424} className="flex gap-2 max-[440px]:flex-col">
        <Shapes value={value} scenes={scenes} inks={inks} show={show} onPick={(v) => (onChange(v), setOpen(false), pill.current?.focus())} />
      </Float>
    </>
  )
}

function Shapes({ value, scenes, inks, show, onPick }: { value: Size; scenes?: Record<Size, SceneData>; inks?: Record<string, string>; show?: Show; onPick: (z: Size) => void }) {
  const [over, setOver] = useState<Size>(value)
  const still = useReducedMotion()
  const z = dim(over)
  const k = BOARD.most / Math.max(z.w, z.h)
  const w = useSpring(z.w * k, SPRING)
  const h = useSpring(z.h * k, SPRING)
  useEffect(() => {
    if (still) (w.jump(z.w * k), h.jump(z.h * k))
    else (w.set(z.w * k), h.set(z.h * k))
  }, [over])
  const left = useTransform(w, (v) => BOARD.w / 2 - v / 2)
  const right = useTransform(w, (v) => BOARD.w / 2 + v / 2)
  const top = useTransform(h, (v) => BOARD.h / 2 - 10 - v / 2)
  const foot = useTransform(h, (v) => BOARD.h / 2 - 10 + v / 2)
  const rows = useRef<HTMLDivElement>(null)
  const go = (by: number) => {
    const n = SIZES[(SIZES.findIndex((x) => x.id === over) + by + SIZES.length) % SIZES.length].id
    setOver(n)
    rows.current?.querySelector<HTMLElement>(`[data-id="${n}"]`)?.focus()
  }
  const rule = 'absolute bg-[color-mix(in_oklab,var(--fg-1)_12%,var(--raised))]'
  return (
    <>
      <div className={cn('relative shrink-0 overflow-hidden rounded-[16px] max-[440px]:mx-auto', PANEL)} style={{ width: BOARD.w, height: BOARD.h + 20 }} aria-hidden>
        <motion.span className={cn(rule, 'inset-y-0 w-px')} style={{ x: left }} />
        <motion.span className={cn(rule, 'inset-y-0 -left-px w-px')} style={{ x: right }} />
        <motion.span className={cn(rule, 'inset-x-0 h-px')} style={{ y: top }} />
        <motion.span className={cn(rule, 'inset-x-0 -top-px h-px')} style={{ y: foot }} />
        <motion.div className="absolute top-0 left-0 overflow-hidden rounded-[3px] bg-[color-mix(in_oklab,var(--fg-1)_12%,var(--raised))] shadow-[0_0_0_1.5px_var(--fg-1)]" style={{ x: left, y: top, width: w, height: h }}>
          <AnimatePresence initial={false}>
            <motion.div key={over} className="absolute inset-0" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.16 }}>
              {scenes && inks && show && <Scene scene={scenes[over]} inks={inks} show={show} label="" className="size-full" />}
            </motion.div>
          </AnimatePresence>
        </motion.div>
        <span className="absolute inset-x-0 bottom-0 bg-raised pt-1.5 pb-2.5 text-center text-sm text-fg-2">{z.use}</span>
      </div>
      <div ref={rows} role="radiogroup" aria-label="Size" onPointerLeave={() => setOver(value)} onKeyDown={(e) => (e.key === 'ArrowDown' || e.key === 'ArrowRight' ? (e.preventDefault(), go(1)) : e.key === 'ArrowUp' || e.key === 'ArrowLeft' ? (e.preventDefault(), go(-1)) : null)} className={cn('flex min-w-0 flex-1 flex-col rounded-[14px] p-1', PANEL)}>
        {SIZES.map((x) => (
          <button key={x.id} data-id={x.id} data-first={x.id === value || undefined} type="button" role="radio" aria-checked={x.id === value} aria-label={`${x.label}, ${x.ratio}. ${x.use}`} tabIndex={x.id === over ? 0 : -1} onPointerEnter={(e) => e.pointerType === 'mouse' && setOver(x.id)} onFocus={() => setOver(x.id)} onClick={() => onPick(x.id)} className="relative flex min-h-9 flex-1 items-center gap-3 rounded-[10px] px-3 text-left text-md outline-none">
            {x.id === over && <motion.span layoutId="size-over" className="absolute inset-0 rounded-[10px] bg-[color-mix(in_oklab,var(--fg-1)_7%,var(--raised))]" transition={{ type: 'spring', duration: 0.25, bounce: 0 }} />}
            <span className="tabular relative w-11 text-fg-1">{x.ratio}</span>
            <span className={cn('relative transition-colors duration-150', x.id === value || x.id === over ? 'text-fg-1' : 'text-fg-3')}>{x.label}</span>
            {x.id === value && <span className="relative ml-auto size-1.5 rounded-full bg-[var(--fg-1)]" />}
          </button>
        ))}
      </div>
    </>
  )
}
