import { useMemo, type ReactNode } from 'react'
import { createAvatar } from '@dicebear/core'
import { notionists } from '@dicebear/collection'

/* ─────────────────────────────────────────────────────────
 * WIZA'S PIECES, in our colours (wiza.co via saaspo):
 *   faces   people are portraits (Notionists by Zoish, CC0), each on a soft tinted disc;
 *           an unknown visitor (a bot) is a quiet "?" disc
 *   float   records are cards that float: white at 90%, a soft wide shadow, a hairline ring
 *   field   behind them, a scatter of faint rounded tiles (a few lightly filled) and large
 *           faint outline frames, over a cool-to-warm tint
 * ───────────────────────────────────────────────────────── */

const TINTS = ['f1f2f4']
const cache = new Map<string, string>()
function face(seed: string) {
  let uri = cache.get(seed)
  if (!uri) {
    const tint = TINTS[[...seed].reduce((a, c) => a + c.charCodeAt(0), 0) % TINTS.length]
    uri = createAvatar(notionists, { seed, backgroundColor: [tint], radius: 50 }).toDataUri()
    cache.set(seed, uri)
  }
  return uri
}

/** a person's face; `unknown` draws Wiza's quiet "?" disc instead (a bot, a scraper) */
export function Face({ seed, size = 32, unknown = false, ring = false }: { seed: string; size?: number; unknown?: boolean; ring?: boolean }) {
  const src = useMemo(() => (unknown ? '' : face(seed)), [seed, unknown])
  const shadow = ring ? '0 0 0 3px #fff, 0 6px 16px -6px rgba(23,25,28,0.25)' : '0 0 0 1px rgba(23,25,28,0.06)'
  if (unknown)
    return (
      <span className="flex shrink-0 items-center justify-center rounded-full" style={{ width: size, height: size, background: 'radial-gradient(circle at 40% 35%, #f7f7f8, #e9eaec)', boxShadow: shadow }}>
        <span className="flex items-center justify-center rounded-full font-medium" style={{ width: size * 0.5, height: size * 0.5, fontSize: size * 0.3, color: '#b9bdc4', boxShadow: 'inset 0 0 0 1.5px #d6d9dd' }}>?</span>
      </span>
    )
  return <img src={src} alt="" width={size} height={size} className="shrink-0 rounded-full" style={{ boxShadow: shadow }} />
}

/** a record card that floats */
export function Float({ children, className = '', style }: { children: ReactNode; className?: string; style?: React.CSSProperties }) {
  return (
    <div className={`rounded-[16px] ${className}`} style={{ background: 'rgba(255,255,255,0.92)', backdropFilter: 'blur(10px)', boxShadow: '0 0 0 1px rgba(23,25,28,0.06), 0 18px 40px -20px rgba(23,25,28,0.18), 0 2px 6px rgba(23,25,28,0.03)', ...style }}>
      {children}
    </div>
  )
}

/** a small chip, Wiza's "Updated" / "Unknown" */
export function Chip({ children, tone = 'grey' }: { children: ReactNode; tone?: 'grey' | 'red' }) {
  const t = {
    grey: { bg: 'rgba(23,25,28,0.035)', fg: '#8a9099', ring: 'rgba(23,25,28,0.06)' },
    red: { bg: '#fdeeee', fg: '#c23030', ring: '#f6d3d3' },
  }[tone]
  return <span className="inline-flex items-center gap-[5px] rounded-[7px] px-[8px] py-[3px] text-[12px] whitespace-nowrap" style={{ background: t.bg, color: t.fg, boxShadow: `inset 0 0 0 1px ${t.ring}` }}>{children}</span>
}

/* the field: faint rounded tiles at fixed spots (deterministic, so it never jumps), some filled */
function rand(seed: number) {
  let s = seed
  return () => ((s = (s * 16807) % 2147483647) - 1) / 2147483646
}
export function TileField({ seed = 7, cols = 26, rows = 14, size = 44, gap = 8, keep = 0.16, clear }: { seed?: number; cols?: number; rows?: number; size?: number; gap?: number; keep?: number; clear?: { x0: number; x1: number; y0: number; y1: number } }) {
  const tiles = useMemo(() => {
    const r = rand(seed)
    const out: { x: number; y: number; fill: boolean }[] = []
    for (let y = 0; y < rows; y++)
      for (let x = 0; x < cols; x++) {
        const v = r()
        const fx = x / cols
        const fy = y / rows
        if (clear && fx > clear.x0 && fx < clear.x1 && fy > clear.y0 && fy < clear.y1) continue
        if (v < keep) out.push({ x, y, fill: r() < 0.18 })
      }
    return out
  }, [seed, cols, rows, keep, clear])
  return (
    <div aria-hidden className="pointer-events-none absolute inset-0 overflow-hidden">
      {/* the tiles frame the cards from the edges: clear in the middle, fading in toward the sides */}
      <div className="absolute inset-0 [mask-image:radial-gradient(ellipse_60%_70%_at_45%_50%,transparent_35%,#000_95%)]">
        {tiles.map((t, i) => (
          <span key={i} className="absolute rounded-[10px]" style={{ left: t.x * (size + gap), top: t.y * (size + gap), width: size, height: size, background: t.fill ? 'rgba(23,25,28,0.025)' : 'transparent', boxShadow: 'inset 0 0 0 1px rgba(23,25,28,0.06)' }} />
        ))}
      </div>
    </div>
  )
}
