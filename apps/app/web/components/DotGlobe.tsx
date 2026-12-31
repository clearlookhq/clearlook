import { useEffect, useMemo, useRef, useState } from 'react'
import { geoBounds, geoCentroid, geoContains, geoDistance, geoOrthographic } from 'd3-geo'
import { feature } from 'topojson-client'
import type { GeometryCollection, Topology } from 'topojson-specification'
import world110 from 'world-atlas/countries-110m.json'
import { ATLAS_ISO } from '../lib/atlasIso'
import { countryName, flag } from '../lib/geo'

/* ─────────────────────────────────────────────────────────
 * DOT GLOBE (Web › Locations): the world as dots on a ball
 *   world    land drawn as an even field of small dots; countries
 *            with visitors in our blue, stronger where there are
 *            more; the rest soft grey; a faint sphere and rim
 *   motion   turns slowly on its own; drag to spin it (it keeps a
 *            little of your throw); hovering a list row turns the
 *            globe to that country over 0.7s
 *   hover    a dark tooltip by the pointer: flag, name, visitors
 *            ("No visitors" when none); the country's dots brighten
 *   click    filters the page by that country
 *   quiet    no spin with reduced motion; drawing stops while the
 *            card is off screen or the tab is hidden
 * ───────────────────────────────────────────────────────── */

type Land = { iso: string; f: GeoJSON.Feature; box: [[number, number], [number, number]] }
type Dot = { lon: number; lat: number; iso: string }

const STEP = 1.6 // degrees between dots at the equator
const SPIN = 4 // degrees a second when idle
const TILT = -18 // the camera looks a little from above

type World = { lands: Land[]; dots: Dot[] }
let cache: World | null = null
let making: Promise<World> | null = null

/** the land as dots, made once per session (a few thousand points tested against 177 shapes). It is
 *  most of a second's work on a phone, so it runs 8 ms at a time and the page stays responsive */
const build = () => (making ??= make())
async function make(): Promise<World> {
  const topo = world110 as unknown as Topology<{ countries: GeometryCollection }>
  const fc = feature(topo, topo.objects.countries) as GeoJSON.FeatureCollection
  const lands: Land[] = fc.features
    .map((f) => ({ iso: ATLAS_ISO[String(f.id ?? (f.properties as { name?: string })?.name)] ?? '', f, box: geoBounds(f) as Land['box'] }))
    .filter((l) => l.iso && l.iso !== 'AQ')
  const dots: Dot[] = []
  let t0 = performance.now()
  for (let lat = -56; lat <= 78; lat += STEP) {
    const step = STEP / Math.max(0.2, Math.cos((lat * Math.PI) / 180))
    for (let lon = -180; lon < 180; lon += step) {
      if (performance.now() - t0 > 8) {
        await new Promise((r) => setTimeout(r, 4))
        t0 = performance.now()
      }
      for (const l of lands) {
        const [[x0, y0], [x1, y1]] = l.box
        if (lat < y0 || lat > y1) continue
        // shapes over the date line have x0 > x1
        if (x0 <= x1 ? lon < x0 || lon > x1 : lon < x0 && lon > x1) continue
        if (geoContains(l.f, [lon, lat])) {
          dots.push({ lon, lat, iso: l.iso })
          break
        }
      }
    }
  }
  return (cache = { lands, dots })
}

const css = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim()

export function DotGlobe({ rows, focus, onPick, of = ['visitor', 'visitors'] }: { of?: [string, string]; rows: { key: string; visitors: number }[]; focus?: string | null; onPick?: (iso: string) => void }) {
  const wrap = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [data, setData] = useState<World | null>(cache)
  const [tip, setTip] = useState<{ x: number; y: number; iso: string } | null>(null)
  const counts = useMemo(() => new Map(rows.map((r) => [r.key, Number(r.visitors)])), [rows])
  const max = Math.max(1, ...counts.values())

  // the live state the frame loop reads (refs, so a frame never waits on React)
  const st = useRef({ lon: -10, lat: TILT, vel: 0, drag: null as null | { x: number; y: number; lon: number; lat: number; t: number }, hover: '' as string, to: null as null | { lon: number; lat: number; from: { lon: number; lat: number }; t0: number }, seen: true })
  const live = useRef({ counts, max, focus, data })
  live.current = { counts, max, focus, data }

  useEffect(() => {
    if (data) return
    // only once the card is nearly on screen
    let alive = true
    const io = new IntersectionObserver(
      (es) => {
        if (!es.some((e) => e.isIntersecting)) return
        io.disconnect()
        void build().then((w) => alive && setData(w))
      },
      { rootMargin: '300px 0px' },
    )
    if (wrap.current) io.observe(wrap.current)
    return () => {
      alive = false
      io.disconnect()
    }
  }, [data])

  // a row hovered in the list: turn to it
  useEffect(() => {
    const d = live.current.data
    if (!focus || !d) return
    const land = d.lands.find((l) => l.iso === focus)
    if (!land) return
    const [lon, lat] = geoCentroid(land.f)
    const s = st.current
    s.to = { lon: -lon, lat: Math.max(-40, Math.min(40, -lat)), from: { lon: s.lon, lat: s.lat }, t0: performance.now() }
  }, [focus])

  useEffect(() => {
    const el = canvas.current
    const box = wrap.current
    if (!el || !box || !data) return
    const ctx = el.getContext('2d')!
    const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches
    let colours = { accent: css('--accent'), land: css('--neutral-8'), sea: css('--neutral-2'), rim: css('--neutral-6') }
    const theme = new MutationObserver(() => (colours = { accent: css('--accent'), land: css('--neutral-8'), sea: css('--neutral-2'), rim: css('--neutral-6') }))
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'data-theme', 'style'] })
    const io = new IntersectionObserver(([e]) => (st.current.seen = e.isIntersecting))
    io.observe(box)

    let raf = 0
    let last = performance.now()
    const frame = (now: number) => {
      raf = requestAnimationFrame(frame)
      const dt = Math.min(0.05, (now - last) / 1000)
      last = now
      const s = st.current
      if (!s.seen || document.hidden) return
      // motion: a flight to a focused country, else the throw decaying into the idle spin
      if (s.to) {
        const k = Math.min(1, (now - s.to.t0) / 700)
        const e = 1 - Math.pow(1 - k, 3)
        const dl = ((((s.to.lon - s.to.from.lon) % 360) + 540) % 360) - 180
        s.lon = s.to.from.lon + dl * e
        s.lat = s.to.from.lat + (s.to.lat - s.to.from.lat) * e
        if (k >= 1) s.to = null
      } else if (!s.drag) {
        s.vel *= Math.pow(0.04, dt)
        s.lon += (s.vel + (reduce || s.hover ? 0 : SPIN)) * dt
      }

      const w = box.clientWidth
      const h = box.clientHeight
      const dpr = Math.min(2, devicePixelRatio || 1)
      if (el.width !== Math.round(w * dpr) || el.height !== Math.round(h * dpr)) {
        el.width = Math.round(w * dpr)
        el.height = Math.round(h * dpr)
      }
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
      ctx.clearRect(0, 0, w, h)
      const r = Math.max(0, Math.min(w, h) / 2 - 10)
      const cx = w / 2
      const cy = h / 2
      const proj = geoOrthographic().scale(r).translate([cx, cy]).rotate([s.lon, s.lat]).clipAngle(90)
      const centre: [number, number] = [-s.lon, -s.lat]

      // the ball
      ctx.fillStyle = colours.sea
      ctx.beginPath()
      ctx.arc(cx, cy, r, 0, Math.PI * 2)
      ctx.fill()
      ctx.strokeStyle = colours.rim
      ctx.lineWidth = 1
      ctx.stroke()

      // the dots, facing us only; size and fade fall off towards the edge
      const { counts: cn, max: mx, data: d } = live.current
      const hov = s.hover || live.current.focus || ''
      for (const p of d!.dots) {
        const dist = geoDistance([p.lon, p.lat], centre)
        if (dist > Math.PI / 2 - 0.02) continue
        const xy = proj([p.lon, p.lat])
        if (!xy) continue
        const edge = Math.cos(dist) // 1 facing, 0 at the rim
        const v = cn.get(p.iso) ?? 0
        const lit = p.iso === hov
        ctx.globalAlpha = (0.35 + 0.65 * edge) * (v ? 0.45 + 0.55 * Math.sqrt(v / mx) : 0.8)
        if (lit) ctx.globalAlpha = Math.min(1, ctx.globalAlpha + 0.35)
        ctx.fillStyle = v || lit ? colours.accent : colours.land
        const size = (v ? 1.5 : 1.1) * (0.55 + 0.45 * edge) * (lit ? 1.25 : 1)
        ctx.beginPath()
        ctx.arc(xy[0], xy[1], size, 0, Math.PI * 2)
        ctx.fill()
      }
      ctx.globalAlpha = 1
    }
    raf = requestAnimationFrame(frame)
    return () => {
      cancelAnimationFrame(raf)
      theme.disconnect()
      io.disconnect()
    }
  }, [data])

  // which country is under the pointer
  const at = (x: number, y: number) => {
    const box = wrap.current
    const d = live.current.data
    if (!box || !d) return ''
    const w = box.clientWidth
    const h = box.clientHeight
    const r = Math.max(0, Math.min(w, h) / 2 - 10)
    if (Math.hypot(x - w / 2, y - h / 2) > r) return ''
    const s = st.current
    const ll = geoOrthographic().scale(r).translate([w / 2, h / 2]).rotate([s.lon, s.lat]).invert?.([x, y])
    if (!ll) return ''
    return d.lands.find((l) => geoContains(l.f, ll))?.iso ?? ''
  }

  const local = (e: React.PointerEvent) => {
    const b = wrap.current!.getBoundingClientRect()
    return { x: e.clientX - b.left, y: e.clientY - b.top }
  }

  const v = tip ? counts.get(tip.iso) ?? 0 : 0
  return (
    <div
      ref={wrap}
      className="relative size-full touch-none select-none"
      style={{ cursor: st.current.drag ? 'grabbing' : tip ? 'pointer' : 'grab' }}
      onPointerDown={(e) => {
        const { x, y } = local(e)
        const s = st.current
        s.to = null
        s.drag = { x, y, lon: s.lon, lat: s.lat, t: performance.now() }
        ;(e.target as Element).setPointerCapture(e.pointerId)
      }}
      onPointerMove={(e) => {
        const { x, y } = local(e)
        const s = st.current
        if (s.drag) {
          const k = 0.4
          const lon = s.drag.lon + (x - s.drag.x) * k
          const now = performance.now()
          s.vel = ((lon - s.lon) / Math.max(1, now - s.drag.t)) * 1000 * 0.5
          s.drag.t = now
          s.lon = lon
          s.lat = Math.max(-50, Math.min(50, s.drag.lat - (y - s.drag.y) * k))
          setTip(null)
          return
        }
        const iso = at(x, y)
        s.hover = iso
        setTip(iso ? { x, y, iso } : null)
      }}
      onPointerUp={(e) => {
        const s = st.current
        const moved = s.drag && Math.abs(s.lon - s.drag.lon) + Math.abs(s.lat - s.drag.lat) > 1
        s.drag = null
        if (!moved) {
          const { x, y } = local(e)
          const iso = at(x, y)
          if (iso) onPick?.(iso)
        }
      }}
      onPointerLeave={() => {
        st.current.hover = ''
        setTip(null)
      }}
      role="img"
      aria-label={`Globe of where ${of[1]} are; drag to turn it`}
    >
      <canvas ref={canvas} className="absolute inset-0 size-full" />
      {tip && (
        <div
          className="pointer-events-none absolute z-10 flex flex-col rounded-[8px] bg-[var(--inverse)] px-2.5 py-1.5 text-[12px] leading-4 text-[var(--inverse-fg)] shadow-[0_6px_16px_-6px_oklch(0_0_0/0.4)]"
          style={{ left: Math.min(tip.x + 12, (wrap.current?.clientWidth ?? 0) - 140), top: tip.y + 12 }}
        >
          <span className="flex items-center gap-1.5 font-medium">
            <span className="text-[13px] leading-none">{flag(tip.iso)}</span>
            {countryName(tip.iso)}
          </span>
          <span className="tabular opacity-70">{v ? `${v.toLocaleString()} ${of[v === 1 ? 0 : 1]}` : `No ${of[1]}`}</span>
        </div>
      )}
    </div>
  )
}
