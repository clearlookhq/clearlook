import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { ChevronsUpDown, Pipette, Plus, X } from 'lucide-react'
import { cn } from '@platform/ui/components/cn'

/* ─────────────────────────────────────────────────────────
 * ANY COLOUR
 *   field    across for how strong, down for how dark; under it the hue, and a dropper to take a
 *            colour from anywhere on the screen, where the browser has one
 *   values   typed as hex, RGB or HSL: the button beside them goes round the three
 *   saved    colours kept for next time, on this device
 *   The knobs follow the finger at once; the card is told as they move.
 * ───────────────────────────────────────────────────────── */

type HSV = [h: number, s: number, v: number]
const clamp = (n: number, a = 0, b = 1) => Math.min(b, Math.max(a, n))
const rgb = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16))
const toHex = (c: number[]) => '#' + c.map((x) => Math.round(clamp(x, 0, 255)).toString(16).padStart(2, '0')).join('')

function hsv(hex: string): HSV {
  const [r, g, b] = rgb(hex).map((x) => x / 255)
  const v = Math.max(r, g, b)
  const d = v - Math.min(r, g, b)
  const h = !d ? 0 : v === r ? ((g - b) / d + 6) % 6 : v === g ? (b - r) / d + 2 : (r - g) / d + 4
  return [h * 60, v ? d / v : 0, v]
}
function hexOf([h, s, v]: HSV) {
  const f = (n: number) => {
    const k = (n + h / 60) % 6
    return 255 * (v - v * s * Math.max(0, Math.min(k, 4 - k, 1)))
  }
  return toHex([f(5), f(3), f(1)])
}
function hsl([h, s, v]: HSV) {
  const l = v * (1 - s / 2)
  return [Math.round(h), Math.round(l === 0 || l === 1 ? 0 : ((v - l) / Math.min(l, 1 - l)) * 100), Math.round(l * 100)]
}
function fromHSL([h, s, l]: number[]): HSV {
  const v = l / 100 + (s / 100) * Math.min(l / 100, 1 - l / 100)
  return [h % 360, v ? 2 * (1 - l / 100 / v) : 0, v]
}

type Way = 'HEX' | 'RGB' | 'HSL'
const WAYS: Way[] = ['HEX', 'RGB', 'HSL']
type Dropper = new () => { open: () => Promise<{ sRGBHex: string }> }
const KEEP = 'card-colors'
const saved = (): string[] => {
  try {
    const l = JSON.parse(localStorage.getItem(KEEP) ?? '[]')
    return Array.isArray(l) ? l.filter((x) => /^#[0-9a-f]{6}$/.test(x)).slice(0, 6) : []
  } catch {
    return []
  }
}

const KNOB = 'pointer-events-none absolute size-[18px] -translate-x-1/2 -translate-y-1/2 rounded-full border-[3px] border-white shadow-[0_0_0_1px_oklch(0_0_0/0.14),0_1px_4px_oklch(0_0_0/0.35)]'
const TRAY = 'bg-[color-mix(in_oklab,var(--fg-1)_7%,var(--raised))] text-fg-1'

export function ColorPick({ value, onChange, onClose }: { value: string; onChange: (hex: string) => void; onClose: () => void }) {
  const [c, set] = useState<HSV>(() => hsv(value))
  const hex = hexOf(c)
  const told = useRef(value)
  const [way, setWay] = useState<Way>('HEX')
  const [kept, keep] = useState(saved)
  // a colour from outside (a saved one, the dropper) moves the knobs; our own does not come back to us
  const take = (h: string) => (set(hsv(h)), tell(h))
  const tell = (h: string) => {
    if (h === told.current) return
    told.current = h
    onChange(h)
  }
  const move = (n: HSV) => (set(n), tell(hexOf(n)))
  const store = (l: string[]) => {
    keep(l)
    try {
      localStorage.setItem(KEEP, JSON.stringify(l))
    } catch {
      /* private window: not kept */
    }
  }
  const Drop = (window as unknown as { EyeDropper?: Dropper }).EyeDropper
  return (
    <div className="flex flex-col gap-3 p-3.5">
      <div className="flex h-6 items-center justify-between">
        <span className="text-md font-medium text-fg-1">Your colour</span>
        <button type="button" aria-label="Close" onClick={onClose} className="hit press -mr-1 flex size-6 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1"><X className="size-4" aria-hidden /></button>
      </div>

      <Slide2 label="How strong and how dark" x={c[1]} y={1 - c[2]} onMove={(x, y) => move([c[0], x, 1 - y])} className="h-[148px] rounded-[10px]" style={{ background: `linear-gradient(to top, #000, transparent), linear-gradient(to right, #fff, hsl(${c[0]} 100% 50%))` }} knob={hex} first />

      <div className="flex items-center gap-2.5">
        <Slide2 label="Hue" x={c[0] / 360} onMove={(x) => move([Math.min(359.9, x * 360), c[1], c[2]])} className="h-3.5 flex-1 rounded-full" style={{ background: 'linear-gradient(to right, #f00, #ff0 17%, #0f0 33%, #0ff 50%, #00f 67%, #f0f 83%, #f00)' }} knob={`hsl(${c[0]} 100% 50%)`} />
        {Drop && (
          <button type="button" aria-label="Take a colour from the screen" title="Take a colour from the screen" onClick={() => new Drop().open().then((r) => take(toHex(rgb(r.sRGBHex))), () => {})} className={cn('press flex h-9 w-12 items-center justify-center rounded-[9px] transition-colors duration-150 hover-fine:bg-[color-mix(in_oklab,var(--fg-1)_12%,var(--raised))]', TRAY)}>
            <Pipette className="size-4" aria-hidden />
          </button>
        )}
      </div>

      <div className="flex gap-2.5">
        <div className={cn('flex h-9 min-w-0 flex-1 divide-x divide-[var(--raised)] overflow-hidden rounded-[9px] focus-within:shadow-[0_0_0_2px_var(--focus)]', TRAY)}>
          {way === 'HEX' ? (
            <Typed key="hex" label="Hex" value={hex.slice(1).toUpperCase()} onType={(t) => { const m = t.replace(/[^0-9a-f]/gi, '').toLowerCase(); if (m.length === 6) take('#' + m); else if (m.length === 3) take('#' + [...m].map((x) => x + x).join('')) }} />
          ) : (
            (way === 'RGB' ? rgb(hex) : hsl(c)).map((n, i, all) => (
              <Typed key={way + i} label={{ RGB: ['Red', 'Green', 'Blue'], HSL: ['Hue', 'Saturation', 'Lightness'] }[way][i]} value={String(n)} onType={(t) => {
                const v = parseInt(t, 10)
                if (Number.isNaN(v)) return
                const l = all.map((o, j) => (j === i ? clamp(v, 0, way === 'RGB' ? 255 : i ? 100 : 360) : o))
                if (way === 'RGB') take(toHex(l))
                else move(fromHSL(l))
              }} />
            ))
          )}
        </div>
        <button type="button" aria-label={`Written as ${way}. Change`} onClick={() => setWay(WAYS[(WAYS.indexOf(way) + 1) % 3])} className={cn('press flex h-9 w-[72px] items-center justify-between rounded-[9px] px-2.5 text-base transition-colors duration-150 hover-fine:bg-[color-mix(in_oklab,var(--fg-1)_12%,var(--raised))]', TRAY)}>
          {way}
          <ChevronsUpDown className="size-3.5 text-fg-3" aria-hidden />
        </button>
      </div>

      <div className="-mx-3.5 -mb-3.5 flex h-12 items-center gap-2.5 border-t border-[var(--neutral-4)] px-3.5">
        {kept.length ? (
          <div className="flex items-center gap-2">
            {kept.map((k) => (
              <button key={k} type="button" aria-label={`Use ${k}`} title={k.toUpperCase()} onClick={() => take(k)} className={cn('hit press size-6 rounded-full transition-shadow duration-150', k === hex ? 'shadow-[0_0_0_2px_var(--raised),0_0_0_3.5px_var(--fg-1)]' : 'shadow-[inset_0_0_0_1px_oklch(0_0_0/0.12)]')} style={{ background: k }} />
            ))}
          </div>
        ) : (
          <span className="text-base text-fg-3">Saved colours</span>
        )}
        <button type="button" aria-label={kept.includes(hex) ? 'Remove this colour' : 'Save this colour'} title={kept.includes(hex) ? 'Remove this colour' : 'Save this colour'} onClick={() => store(kept.includes(hex) ? kept.filter((k) => k !== hex) : [hex, ...kept].slice(0, 6))} className="hit press -mr-1 ml-auto flex size-7 items-center justify-center rounded-[8px] text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1">
          <Plus className={cn('size-4 transition-transform duration-200 ease-out', kept.includes(hex) && 'rotate-45')} aria-hidden />
        </button>
      </div>
    </div>
  )
}

/** a field or a track with a knob. Without y it only goes across */
function Slide2({ label, x, y, onMove, knob, className, style, first }: { label: string; x: number; y?: number; onMove: (x: number, y: number) => void; knob: string; className: string; style: React.CSSProperties; first?: boolean }) {
  const el = useRef<HTMLDivElement>(null)
  const [held, hold] = useState(false)
  const to = (e: PointerEvent) => {
    const b = el.current!.getBoundingClientRect()
    onMove(clamp((e.clientX - b.left) / b.width), clamp((e.clientY - b.top) / b.height))
  }
  const key = (e: KeyboardEvent) => {
    const n = e.shiftKey ? 0.1 : 0.01
    const d = ({ ArrowLeft: [-n, 0], ArrowRight: [n, 0], ArrowUp: y === undefined ? [n, 0] : [0, -n], ArrowDown: y === undefined ? [-n, 0] : [0, n] } as Record<string, number[]>)[e.key]
    if (!d) return
    e.preventDefault()
    onMove(clamp(x + d[0]), clamp((y ?? 0) + d[1]))
  }
  return (
    <div
      ref={el}
      role="slider"
      tabIndex={0}
      data-first={first || undefined}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(x * 100)}
      aria-valuetext={y === undefined ? `${Math.round(x * 360)} degrees` : `${Math.round(x * 100)} strong, ${Math.round(y * 100)} dark`}
      onKeyDown={key}
      onPointerDown={(e) => (e.currentTarget.setPointerCapture(e.pointerId), hold(true), to(e))}
      onPointerMove={(e) => held && to(e)}
      onPointerUp={() => hold(false)}
      onPointerCancel={() => hold(false)}
      className={cn('relative cursor-pointer touch-none shadow-[inset_0_0_0_1px_oklch(0_0_0/0.08)] outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--focus)]', className)}
      style={style}
    >
      <span className={cn(KNOB, 'transition-[scale] duration-150 ease-out', held && 'scale-[1.2]')} style={{ left: y === undefined ? `clamp(7px, ${x * 100}%, calc(100% - 7px))` : `${x * 100}%`, top: `${(y ?? 0.5) * 100}%`, background: knob }} />
    </div>
  )
}

/** a value that can be typed over: it follows the knobs until it is being written in */
function Typed({ label, value, onType }: { label: string; value: string; onType: (t: string) => void }) {
  const [text, set] = useState(value)
  const writing = useRef(false)
  useEffect(() => {
    if (!writing.current) set(value)
  }, [value])
  return <input aria-label={label} value={text} spellCheck={false} onFocus={(e) => ((writing.current = true), e.target.select())} onBlur={() => ((writing.current = false), set(value))} onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()} onChange={(e) => (set(e.target.value), onType(e.target.value))} className="tabular h-full w-full min-w-0 bg-transparent px-2.5 text-base outline-none max-sm:text-[16px]" />
}
