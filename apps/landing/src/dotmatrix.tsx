/* ─────────────────────────────────────────────────────────
 * DOT MATRIX LOADER (after transitions.dev's "Matrix dot loader")
 *   16 dots, 4 × 4, all on one pulse (1.2 s, ease-in-out) from a
 *   quiet dot to our blue; the variant only changes who goes when:
 *   scan     a diagonal sweep, corner to corner
 *   twinkle  a fixed shuffle, every dot once a cycle
 *   orbit    the outer ring runs round; the centre four hold
 *   pulse    rings from the centre out
 *   Still with reduced motion: the dots sit at their quiet tone.
 * ───────────────────────────────────────────────────────── */

export type Variant = 'scan' | 'twinkle' | 'orbit' | 'pulse'

const CYCLE = 1200
const TWINKLE = [9, 2, 14, 6, 0, 11, 4, 15, 7, 12, 1, 10, 5, 13, 3, 8]
// the ring, clockwise from the top left
const RING = [0, 1, 2, 3, 7, 11, 15, 14, 13, 12, 8, 4]

function delay(v: Variant, i: number) {
  const r = Math.floor(i / 4)
  const c = i % 4
  switch (v) {
    case 'scan':
      return ((r + c) / 7) * CYCLE * 0.6
    case 'twinkle':
      return (TWINKLE.indexOf(i) / 16) * CYCLE
    case 'orbit':
      return RING.includes(i) ? (RING.indexOf(i) / 12) * CYCLE : -1
    case 'pulse': {
      const d = Math.max(Math.abs(r - 1.5), Math.abs(c - 1.5)) // 0.5 centre, 1.5 ring
      return (d - 0.5) * CYCLE * 0.35
    }
  }
}

export function DotMatrix({ variant = 'scan', size = 14, className = '' }: { variant?: Variant; size?: number; className?: string }) {
  const dot = size / 7 // 4 dots and 3 gaps of the same size
  const round = variant === 'orbit' || variant === 'pulse'
  return (
    <span role="presentation" className={`inline-grid shrink-0 ${className}`} style={{ gridTemplateColumns: `repeat(4, ${dot}px)`, gap: dot, width: size, height: size }}>
      {Array.from({ length: 16 }, (_, i) => {
        const d = delay(variant, i)
        return (
          <span
            key={i}
            className={d < 0 ? 'dm-hold' : 'dm-dot'}
            style={{ width: dot, height: dot, borderRadius: round ? '50%' : dot / 4, animationDelay: d < 0 ? undefined : `${Math.round(d)}ms` }}
          />
        )
      })}
    </span>
  )
}
