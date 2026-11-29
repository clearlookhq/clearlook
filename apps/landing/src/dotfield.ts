/* ─────────────────────────────────────────────────────────
 * KIT DOTS AS A FIELD, with the Kit's touch
 *   dots     fine, like the Kit illustrations: 6px pitch, 0.5 to 1.1px
 *   shape    `density(u, v, t)` says how strong each dot is (0 = not drawn)
 *   touch    the pointer pushes dots aside within 64px; each springs back
 *            (stiffness 0.08, damping 0.82), as the Kit pieces do
 *   pace     30 fps, paused off screen; still with reduced motion
 * ───────────────────────────────────────────────────────── */

const P = 6
const R = 64

export type Density = (u: number, v: number, t: number) => number

export function runField(c: HTMLCanvasElement, density: Density, colors: [string, string], still: boolean) {
  const g = c.getContext('2d')
  if (!g) return () => {}
  let w = 0
  let h = 0
  let xs: Float32Array, ys: Float32Array, dx: Float32Array, dy: Float32Array, vx: Float32Array, vy: Float32Array
  const size = () => {
    const dpr = Math.min(2, devicePixelRatio || 1)
    w = c.clientWidth
    h = c.clientHeight
    c.width = w * dpr
    c.height = h * dpr
    g.setTransform(dpr, 0, 0, dpr, 0, 0)
    const cols = Math.ceil(w / P)
    const rows = Math.ceil(h / P)
    const n = cols * rows
    xs = new Float32Array(n); ys = new Float32Array(n)
    dx = new Float32Array(n); dy = new Float32Array(n); vx = new Float32Array(n); vy = new Float32Array(n)
    for (let j = 0, k = 0; j < rows; j++) for (let i = 0; i < cols; i++, k++) { xs[k] = i * P + P / 2; ys[k] = j * P + P / 2 }
  }
  size()
  const ro = new ResizeObserver(size)
  ro.observe(c)

  let px = -1e4
  let py = -1e4
  const move = (e: PointerEvent) => {
    const r = c.getBoundingClientRect()
    px = e.clientX - r.left
    py = e.clientY - r.top
  }
  const leave = () => ((px = -1e4), (py = -1e4))
  addEventListener('pointermove', move, { passive: true })
  document.addEventListener('pointerleave', leave)

  let seen = true
  const io = new IntersectionObserver(([e]) => (seen = e.isIntersecting))
  io.observe(c)

  let raf = 0
  let last = 0
  const draw = (now: number) => {
    raf = requestAnimationFrame(draw)
    if (!seen || now - last < 33) return
    last = now
    const t = still ? 0 : now / 1000
    g.clearRect(0, 0, w, h)
    for (let k = 0; k < xs.length; k++) {
      const x0 = xs[k]
      const y0 = ys[k]
      const d = density(x0 / w, y0 / h, t)
      if (d <= 0.04) continue
      if (!still) {
        // the pointer pushes, the spring pulls home
        const ex = x0 + dx[k] - px
        const ey = y0 + dy[k] - py
        const dist2 = ex * ex + ey * ey
        if (dist2 < R * R) {
          const dist = Math.sqrt(dist2) || 1
          const f = (1 - dist / R) * 2.4
          vx[k] += (ex / dist) * f
          vy[k] += (ey / dist) * f
        }
        vx[k] = (vx[k] - dx[k] * 0.08) * 0.82
        vy[k] = (vy[k] - dy[k] * 0.08) * 0.82
        dx[k] += vx[k]
        dy[k] += vy[k]
      }
      const r = 0.5 + Math.min(1, d) * 0.6
      g.globalAlpha = Math.min(0.75, 0.2 + d * 0.6)
      g.fillStyle = d > 0.55 ? colors[1] : colors[0]
      g.beginPath()
      g.arc(x0 + dx[k], y0 + dy[k], r, 0, Math.PI * 2)
      g.fill()
    }
  }
  raf = requestAnimationFrame(draw)
  return () => {
    cancelAnimationFrame(raf)
    ro.disconnect()
    io.disconnect()
    removeEventListener('pointermove', move)
    document.removeEventListener('pointerleave', leave)
  }
}
