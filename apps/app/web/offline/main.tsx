import { StrictMode, useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { DotArt } from '@platform/ui/kit/DotArt'
import { satellite } from '../../../../packages/ui/src/kit/ills/satellite'

/* ─────────────────────────────────────────────────────────
 * OFFLINE PAGE (the service worker shows it when the server
 * cannot be reached). Built into one file by
 * scripts/build-offline.mjs: it must work with nothing to fetch.
 *   art      the real Kit satellite, moving; its dots part round
 *            the pointer
 *   wait     the page asks the server every 5s and loads the app
 *            the moment it answers
 *   game     Bricks, full screen: a wall of dot bricks, a paddle and a ball.
 *            Bricks burst into falling dots; 3 lives; each cleared
 *            wall comes back a little faster; best score kept here
 * ───────────────────────────────────────────────────────── */

const dark = () => matchMedia('(prefers-color-scheme: dark)').matches

/** ask the server every 5s; the moment it answers, load the page the person asked for */
function useReturn() {
  useEffect(() => {
    let live = true
    const ask = async () => {
      try {
        const r = await fetch('/healthz', { cache: 'no-store' })
        if (live && r.ok) location.reload()
      } catch {
        /* still down */
      }
    }
    const t = setInterval(ask, 5000)
    return () => ((live = false), clearInterval(t))
  }, [])
}

function App() {
  const [playing, setPlaying] = useState(false)
  useReturn()
  return (
    <main>
      {playing ? (
        <Bricks onQuit={() => setPlaying(false)} />
      ) : (
        <>
          <div className="art" aria-hidden="true">
            <DotArt ill={satellite} maxPitch={3.4} />
          </div>
          <h1>Cannot reach the server</h1>
          <p>It may be restarting, or your connection dropped. We keep checking and open it the moment it is back.</p>
          <div className="row">
            <button className="primary" onClick={() => location.reload()}>
              Try again
            </button>
            <button className="ghost" onClick={() => setPlaying(true)}>
              Play while you wait
            </button>
          </div>
        </>
      )}
    </main>
  )
}

/* ── Bricks ─────────────────────────────────────────────── */

type Brick = { x: number; y: number; w: number; h: number; hue: number; hp: number }
type Bit = { x: number; y: number; vx: number; vy: number; life: number; hue: number }

// the court is the whole window; the wall is at most this wide, centred
const MAX_WALL = 880
const COLS = 10
const ROWS = 5
const PITCH = 5 // dot spacing inside a brick
const HUES = [255, 285, 200, 160, 40]

function wall(level: number, W: number): Brick[] {
  const gap = 8
  const width = Math.min(MAX_WALL, W - 32)
  const left = (W - width) / 2
  const bw = (width - gap * (COLS - 1)) / COLS
  const out: Brick[] = []
  for (let r = 0; r < ROWS; r++)
    for (let c = 0; c < COLS; c++) {
      // later walls leave gaps in a pattern, and the top row takes two hits
      if (level > 1 && (r + c + level) % 5 === 0) continue
      out.push({ x: left + c * (bw + gap), y: 96 + r * 26, w: bw, h: 18, hue: HUES[r % HUES.length], hp: level > 2 && r === 0 ? 2 : 1 })
    }
  return out
}

const best = {
  get: () => {
    try {
      return Number(localStorage.getItem('clearlook-bricks-best')) || 0
    } catch {
      return 0
    }
  },
  set: (n: number) => {
    try {
      localStorage.setItem('clearlook-bricks-best', String(n))
    } catch {
      /* private window */
    }
  },
}

function Bricks({ onQuit }: { onQuit: () => void }) {
  const cv = useRef<HTMLCanvasElement>(null)
  const [hud, setHud] = useState({ score: 0, lives: 3, level: 1, best: best.get(), state: 'ready' as 'ready' | 'play' | 'over' | 'clear' })
  const g = useRef({
    W: innerWidth,
    H: innerHeight,
    px: innerWidth / 2,
    bx: innerWidth / 2,
    by: innerHeight - 60,
    vx: 0,
    vy: 0,
    stuck: true,
    bricks: wall(1, innerWidth),
    bits: [] as Bit[],
    score: 0,
    lives: 3,
    level: 1,
    state: 'ready' as 'ready' | 'play' | 'over' | 'clear',
    keys: { l: false, r: false },
  })

  const launch = () => {
    const s = g.current
    if (s.state === 'over') {
      Object.assign(s, { bricks: wall(1, s.W), bits: [], score: 0, lives: 3, level: 1 })
    }
    if (s.state === 'clear') {
      s.level += 1
      s.bricks = wall(s.level, s.W)
    }
    if (s.stuck) {
      const speed = Math.min(620, 360 + s.H * 0.15 + s.level * 35)
      const a = (-Math.PI / 2) + (Math.random() - 0.5) * 0.6
      s.vx = Math.cos(a) * speed
      s.vy = Math.sin(a) * speed
      s.stuck = false
    }
    s.state = 'play'
    setHud((h) => ({ ...h, state: 'play', score: s.score, lives: s.lives, level: s.level }))
  }

  useEffect(() => {
    const el = cv.current!
    const ctx = el.getContext('2d')!
    const dpr = Math.min(2, devicePixelRatio || 1)
    const s = g.current
    // the court follows the window
    const fit = () => {
      s.W = innerWidth
      s.H = innerHeight
      el.width = s.W * dpr
      el.height = s.H * dpr
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    }
    fit()
    addEventListener('resize', fit)
    const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches
    const PH = 12
    const R = 7

    const key = (e: KeyboardEvent, on: boolean) => {
      if (e.key === 'ArrowLeft' || e.key === 'a') s.keys.l = on
      if (e.key === 'ArrowRight' || e.key === 'd') s.keys.r = on
      if (on && (e.key === ' ' || e.key === 'Enter') && s.state !== 'play') (e.preventDefault(), launch())
      if (on && e.key === 'Escape') onQuit()
    }
    const down = (e: KeyboardEvent) => key(e, true)
    const up = (e: KeyboardEvent) => key(e, false)
    addEventListener('keydown', down)
    addEventListener('keyup', up)

    const burst = (b: Brick) => {
      if (reduce) return
      for (let y = b.y + 2; y < b.y + b.h; y += PITCH)
        for (let x = b.x + 2; x < b.x + b.w; x += PITCH)
          s.bits.push({ x, y, vx: (x - (b.x + b.w / 2)) * 3 + (Math.random() - 0.5) * 40, vy: -60 - Math.random() * 80, life: 1, hue: b.hue })
    }

    let last = performance.now()
    let raf = 0
    const frame = (now: number) => {
      raf = requestAnimationFrame(frame)
      const dt = Math.min(0.033, (now - last) / 1000)
      last = now
      const { W, H } = s
      const PW = Math.max(90, Math.min(150, W * 0.11))
      const floor = H - 48
      const ink = dark() ? '#e4e4e7' : '#27272a'
      const faint = dark() ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.06)'

      // paddle: pointer or keys
      if (s.keys.l) s.px -= W * 0.7 * dt
      if (s.keys.r) s.px += W * 0.7 * dt
      s.px = Math.max(PW / 2 + 6, Math.min(W - PW / 2 - 6, s.px))

      if (s.stuck) {
        s.bx = s.px
        s.by = floor - PH - R
      } else if (s.state === 'play') {
        // move in small steps so a fast ball never skips a brick
        const steps = Math.ceil((Math.hypot(s.vx, s.vy) * dt) / 4)
        for (let i = 0; i < steps; i++) {
          s.bx += (s.vx * dt) / steps
          s.by += (s.vy * dt) / steps
          if (s.bx < R) (s.bx = R), (s.vx = Math.abs(s.vx))
          if (s.bx > W - R) (s.bx = W - R), (s.vx = -Math.abs(s.vx))
          if (s.by < R + 64) (s.by = R + 64), (s.vy = Math.abs(s.vy))
          // paddle: where it hits sets the angle
          const py = floor - PH
          if (s.vy > 0 && s.by + R >= py && s.by + R <= py + PH + 6 && Math.abs(s.bx - s.px) <= PW / 2 + R) {
            const off = (s.bx - s.px) / (PW / 2)
            const speed = Math.hypot(s.vx, s.vy) * 1.01
            const a = -Math.PI / 2 + off * 1.05
            s.vx = Math.cos(a) * speed
            s.vy = Math.sin(a) * speed
            s.by = py - R
          }
          for (const b of s.bricks) {
            if (b.hp <= 0) continue
            if (s.bx + R < b.x || s.bx - R > b.x + b.w || s.by + R < b.y || s.by - R > b.y + b.h) continue
            const ox = Math.min(s.bx + R - b.x, b.x + b.w - (s.bx - R))
            const oy = Math.min(s.by + R - b.y, b.y + b.h - (s.by - R))
            if (ox < oy) s.vx = -s.vx
            else s.vy = -s.vy
            b.hp -= 1
            if (b.hp <= 0) {
              burst(b)
              s.score += 10 * s.level
            } else s.score += 5
            break
          }
        }
        s.bricks = s.bricks.filter((b) => b.hp > 0)
        if (!s.bricks.length) {
          s.state = 'clear'
          s.stuck = true
          s.score += 100
        }
        if (s.by > H + 20) {
          s.lives -= 1
          s.stuck = true
          s.state = s.lives > 0 ? 'ready' : 'over'
        }
        if (s.state !== 'play') {
          const b = Math.max(best.get(), s.score)
          best.set(b)
          setHud({ score: s.score, lives: s.lives, level: s.level, best: b, state: s.state })
        } else if (Math.random() < 0.15) setHud((h) => (h.score === s.score ? h : { ...h, score: s.score }))
      }

      // falling dots
      for (const p of s.bits) {
        p.vy += 420 * dt
        p.x += p.vx * dt
        p.y += p.vy * dt
        p.life -= dt * 0.9
      }
      s.bits = s.bits.filter((p) => p.life > 0 && p.y < H + 10)

      // draw
      ctx.clearRect(0, 0, W, H)
      // the court: a faint dot grid
      ctx.fillStyle = faint
      for (let y = 72; y < H; y += 20) for (let x = 10; x < W; x += 20) ctx.fillRect(x, y, 1.3, 1.3)
      // bricks as dots, lit from the top
      for (const b of s.bricks) {
        for (let y = b.y + 2; y < b.y + b.h; y += PITCH)
          for (let x = b.x + 2; x < b.x + b.w; x += PITCH) {
            const l = 0.6 + (dark() ? 0.08 : 0) - ((y - b.y) / b.h) * 0.12
            ctx.fillStyle = `oklch(${l} ${b.hp > 1 ? 0.2 : 0.16} ${b.hue})`
            ctx.beginPath()
            ctx.arc(x, y, 1.6, 0, 6.283)
            ctx.fill()
          }
      }
      for (const p of s.bits) {
        ctx.globalAlpha = Math.max(0, p.life)
        ctx.fillStyle = `oklch(0.64 0.16 ${p.hue})`
        ctx.beginPath()
        ctx.arc(p.x, p.y, 1.35, 0, 6.283)
        ctx.fill()
      }
      ctx.globalAlpha = 1
      // paddle
      ctx.fillStyle = ink
      ctx.beginPath()
      ctx.roundRect(s.px - PW / 2, floor - PH, PW, PH, PH / 2)
      ctx.fill()
      // ball, with a short soft trail
      if (!s.stuck && !reduce) {
        ctx.fillStyle = dark() ? 'rgba(125,162,255,0.25)' : 'rgba(47,111,228,0.2)'
        ctx.beginPath()
        ctx.arc(s.bx - s.vx * 0.02, s.by - s.vy * 0.02, R * 0.8, 0, 6.283)
        ctx.fill()
      }
      ctx.fillStyle = dark() ? '#7da2ff' : '#2f6fe4'
      ctx.beginPath()
      ctx.arc(s.bx, s.by, R, 0, 6.283)
      ctx.fill()
    }
    raf = requestAnimationFrame(frame)
    return () => (cancelAnimationFrame(raf), removeEventListener('keydown', down), removeEventListener('keyup', up), removeEventListener('resize', fit))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const steer = (e: React.PointerEvent) => {
    g.current.px = e.clientX
  }

  const msg = {
    ready: hud.score ? ['Ball lost', 'Click or press space to go again.'] : ['Bricks', 'Move with your mouse, finger or the arrow keys. Click or press space to start.'],
    over: ['Game over', `You scored ${hud.score.toLocaleString()}. Click to play again.`],
    clear: ['Wall cleared', `On to wall ${hud.level + 1}, a little faster. Click to go on.`],
    play: null,
  }[hud.state]

  return (
    <section className="game" aria-label="Bricks, a game to play while the server comes back">
      <div className="hud">
        <span>
          Score <b>{hud.score.toLocaleString()}</b>
        </span>
        <span>
          Wall <b>{hud.level}</b>
        </span>
        <span className="lives" aria-label={`${hud.lives} lives`}>
          {[0, 1, 2].map((i) => (
            <i key={i} className={i < hud.lives ? 'on' : ''} />
          ))}
        </span>
        <span className="grow" />
        <span>
          Best <b>{hud.best.toLocaleString()}</b>
        </span>
        <button className="quit" onClick={onQuit} aria-label="Stop playing">
          ×
        </button>
      </div>
      <div className="court">
        <canvas ref={cv} onPointerMove={steer} onPointerDown={(e) => (steer(e), hud.state !== 'play' && launch())} />
        {msg && (
          <button className="overlay" onClick={launch}>
            <strong>{msg[0]}</strong>
            <span>{msg[1]}</span>
          </button>
        )}
      </div>
    </section>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
