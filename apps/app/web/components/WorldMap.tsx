import { useEffect, useMemo, useRef, useState } from 'react'
import { geoCentroid, geoDistance, geoGraticule10, geoInterpolate, geoOrthographic, geoPath, type GeoPermissibleObjects } from 'd3-geo'
import { feature, mesh } from 'topojson-client'
import type { GeometryCollection, Topology } from 'topojson-specification'
import world110 from 'world-atlas/countries-110m.json'
import { ATLAS_ISO } from '../lib/atlasIso'
import { countryName, flag } from '../lib/geo'

/* ─────────────────────────────────────────────────────────
 * WORLD MAP: a light globe, Clearlook's own colours
 *   land      panel-coloured countries on a soft grey sphere,
 *             hairline borders, faint ocean and continent names
 *   data      countries with visitors tinted by share; a column
 *             rises from each one's centre, height by visitors
 *   labels    a dot and a pill ("Nigeria 53") for the biggest,
 *             never overlapping
 *   select    a country turns to face you and the globe zooms
 *             in (650 ms), the sharper 1:50m borders load then
 *   idle      turns slowly until dragged; reduced motion: still
 * ───────────────────────────────────────────────────────── */

export type MapRow = { code: string; visitors: number }

type FC = { type: 'FeatureCollection'; features: { id?: string | number; properties: { name: string }; geometry: GeoPermissibleObjects }[] }
const asTopo = (t: unknown) => t as Topology<{ countries: GeometryCollection }>
const load = (t: Topology<{ countries: GeometryCollection }>) => ({
  countries: feature(t, t.objects.countries) as unknown as FC,
  borders: mesh(t, t.objects.countries, (a, b) => a !== b),
})
const base = load(asTopo(world110))

const OCEANS: { name: string; at: [number, number]; wide?: boolean }[] = [
  { name: 'North Atlantic Ocean', at: [-40, 30] },
  { name: 'South Atlantic Ocean', at: [-15, -25] },
  { name: 'Pacific Ocean', at: [-150, 5] },
  { name: 'Pacific Ocean', at: [170, 15] },
  { name: 'Indian Ocean', at: [78, -20] },
  { name: 'Mediterranean Sea', at: [18, 35.5] },
  { name: 'EUROPE', at: [15, 52], wide: true },
  { name: 'AFRICA', at: [20, 6], wide: true },
  { name: 'ASIA', at: [90, 48], wide: true },
  { name: 'NORTH AMERICA', at: [-100, 47], wide: true },
  { name: 'SOUTH AMERICA', at: [-60, -14], wide: true },
  { name: 'OCEANIA', at: [134, -25], wide: true },
]

const ease = (t: number) => 1 - Math.pow(1 - t, 3)
const reduced = () => typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches

function token(el: Element, name: string, fallback: string) {
  const v = getComputedStyle(el).getPropertyValue(name).trim()
  return v || fallback
}

export function WorldMap({ rows, selected, onSelect, height = 620 }: { rows: MapRow[]; selected: string | null; onSelect: (code: string | null) => void; height?: number }) {
  const wrap = useRef<HTMLDivElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const [w, setW] = useState(900)
  const [geo, setGeo] = useState(base)
  // view: rotation [λ, φ] and zoom (1 = whole globe)
  const view = useRef({ lambda: -10, phi: -18, zoom: 1 })
  const [, setFrame] = useState(0)
  const drag = useRef<{ x: number; y: number; lambda: number; phi: number } | null>(null)
  const idle = useRef(!selected)

  useEffect(() => {
    const ro = new ResizeObserver(([e]) => setW(Math.round(e.contentRect.width)))
    if (wrap.current) ro.observe(wrap.current)
    return () => ro.disconnect()
  }, [])

  // the country features keyed by code, and each one's centre
  const byCode = useMemo(() => {
    const m = new Map<string, { f: FC['features'][number]; c: [number, number] }>()
    for (const f of geo.countries.features) {
      const code = ATLAS_ISO[String(f.id ?? f.properties.name)]
      if (code && !m.has(code)) m.set(code, { f, c: geoCentroid(f as never) as [number, number] })
    }
    return m
  }, [geo])
  const data = useMemo(() => rows.filter((r) => byCode.has(r.code) && r.visitors > 0).sort((a, b) => b.visitors - a.visitors), [rows, byCode])
  const max = Math.max(1, ...data.map((r) => r.visitors))

  // a selected country: turn to face it and zoom to its size; then the sharper borders
  useEffect(() => {
    idle.current = !selected
    const target = selected ? byCode.get(selected) : null
    const from = { ...view.current }
    let to = { lambda: from.lambda, phi: -18, zoom: 1 }
    if (target) {
      const [lon, lat] = target.c
      // how far the country reaches from its centre decides the zoom
      let reach = 0.05
      const coords = JSON.stringify((target.f.geometry as { coordinates?: unknown }).coordinates ?? []).match(/-?\d+(\.\d+)?,-?\d+(\.\d+)?/g) ?? []
      for (let i = 0; i < coords.length; i += Math.max(1, Math.floor(coords.length / 400))) {
        const [x, y] = coords[i].split(',').map(Number)
        reach = Math.max(reach, geoDistance([x, y], [lon, lat]))
      }
      to = { lambda: -lon, phi: -lat + 4, zoom: Math.min(5, Math.max(1.4, 0.24 / Math.sin(Math.min(reach, 1.4)))) }
      import('world-atlas/countries-50m.json').then((m) => setGeo(load(asTopo(m.default)))).catch(() => {})
    }
    if (reduced()) {
      view.current = to
      setFrame((f) => f + 1)
      return
    }
    // the shortest way round
    let dl = to.lambda - from.lambda
    dl = ((((dl + 180) % 360) + 360) % 360) - 180
    const turn = geoInterpolate([-from.lambda, -from.phi], [-(from.lambda + dl), -to.phi])
    const start = performance.now()
    const dur = 650 + Math.min(500, Math.abs(dl) * 2)
    let raf = 0
    const step = (t: number) => {
      const k = ease(Math.min(1, (t - start) / dur))
      const [lon, lat] = turn(k)
      view.current = { lambda: -lon, phi: -lat, zoom: from.zoom + (to.zoom - from.zoom) * k }
      setFrame((f) => f + 1)
      if (k < 1) raf = requestAnimationFrame(step)
    }
    raf = requestAnimationFrame(step)
    return () => cancelAnimationFrame(raf)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, byCode.size])

  // idle spin
  useEffect(() => {
    if (reduced()) return
    let raf = 0
    let last = performance.now()
    const tick = (t: number) => {
      if (idle.current && !drag.current) {
        view.current.lambda += (t - last) * 0.0035
        setFrame((f) => f + 1)
      }
      last = t
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [])

  const h = height
  const r0 = Math.min(w, h) * 0.46
  const { lambda, phi, zoom } = view.current
  const R = r0 * zoom
  const cx = w / 2
  const cy = h / 2 + 30
  const proj = useMemo(() => geoOrthographic().clipAngle(90), [])
  proj.scale(R).translate([cx, cy]).rotate([lambda, phi])

  // depth of a projected surface point (towards the viewer), 0 at the rim
  const depth = (x: number, y: number) => Math.sqrt(Math.max(0, R * R - (x - cx) ** 2 - (y - cy) ** 2))
  const visible = (lon: number, lat: number) => geoDistance([lon, lat], [-lambda, -phi]) < Math.PI / 2 - 0.02

  // columns: a footprint on the map with an upright bar on it, as if the camera leans over the
  // globe; height by the square root of visitors, shorter towards the rim
  const columns = data
    .map((r) => {
      const c = byCode.get(r.code)!.c
      if (!visible(c[0], c[1])) return null
      const share = r.visitors / max
      const half = (1.1 + 2 * Math.sqrt(share)) / Math.max(1, zoom * 0.7)
      const ring: [number, number][] = [
        [c[0] - half, c[1] + half * 0.75],
        [c[0] + half, c[1] + half * 0.75],
        [c[0] + half, c[1] - half * 0.75],
        [c[0] - half, c[1] - half * 0.75],
      ]
      const raw = ring.map((p) => proj(p)).filter(Boolean) as [number, number][]
      if (raw.length < 4) return null
      const mid = proj(c)!
      // seen from above at a slant: the footprint flattens, so the top shows as a lid
      const b = raw.map(([x, y]) => [x, mid[1] + (y - mid[1]) * 0.5] as [number, number])
      const z = depth(mid[0], mid[1])
      const lift = (10 + 86 * Math.sqrt(share)) * Math.min(1.6, Math.sqrt(zoom)) * (0.35 + 0.65 * (z / R))
      const t = b.map(([x, y]) => [x, y - lift] as [number, number])
      return { code: r.code, visitors: r.visitors, share, b, t, z, mid, top: [mid[0], mid[1] - lift] as [number, number] }
    })
    .filter((x): x is NonNullable<typeof x> => !!x)
    .sort((a, b) => a.mid[1] - b.mid[1])

  // draw the land on canvas
  useEffect(() => {
    const cv = canvas.current
    if (!cv) return
    const dpr = Math.min(2, window.devicePixelRatio || 1)
    cv.width = w * dpr
    cv.height = h * dpr
    const ctx = cv.getContext('2d')!
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.clearRect(0, 0, w, h)
    const el = cv
    const sea = token(el, '--neutral-3', '#efefef')
    const landC = token(el, '--panel', '#fff')
    const line = token(el, '--neutral-6', '#ddd')
    const accent = token(el, '--accent', '#2f6fed')
    const path = geoPath(proj, ctx)
    // the sphere, lit from the top left
    const g = ctx.createRadialGradient(cx - R * 0.35, cy - R * 0.4, R * 0.1, cx, cy, R)
    g.addColorStop(0, sea)
    g.addColorStop(1, token(el, '--neutral-4', '#e6e6e6'))
    ctx.beginPath()
    ctx.arc(cx, cy, R, 0, Math.PI * 2)
    ctx.fillStyle = g
    ctx.fill()
    ctx.beginPath()
    path(geoGraticule10())
    ctx.strokeStyle = line
    ctx.globalAlpha = 0.35
    ctx.lineWidth = 0.5
    ctx.stroke()
    ctx.globalAlpha = 1
    ctx.beginPath()
    path(geo.countries as never)
    ctx.fillStyle = landC
    ctx.fill()
    // countries with visitors, tinted by share
    for (const r of data) {
      const f = byCode.get(r.code)!.f
      ctx.beginPath()
      path(f as never)
      ctx.fillStyle = accent
      ctx.globalAlpha = r.code === selected ? 0.28 : 0.06 + 0.16 * Math.sqrt(r.visitors / max)
      ctx.fill()
    }
    ctx.globalAlpha = 1
    ctx.beginPath()
    path(geo.borders as never)
    ctx.strokeStyle = line
    ctx.lineWidth = zoom > 2 ? 0.8 : 0.6
    ctx.stroke()
    // the rim
    ctx.beginPath()
    ctx.arc(cx, cy, R, 0, Math.PI * 2)
    ctx.strokeStyle = line
    ctx.lineWidth = 1
    ctx.stroke()
  })

  // labels: the biggest first, skipped when they'd overlap one already placed
  const placed: { x: number; y: number; w: number }[] = []
  const pills = columns
    .slice()
    .sort((a, b) => b.visitors - a.visitors)
    .filter((c) => {
      const pw = 34 + countryName(c.code).length * 7 + String(c.visitors).length * 7
      const x = c.top[0] + 12
      const y = c.top[1]
      if (x + pw > w - 8) return false
      if (placed.some((p) => Math.abs(p.y - y) < 30 && x < p.x + p.w + 6 && p.x < x + pw + 6)) return false
      if (placed.length >= (zoom > 1.5 ? 12 : 8)) return false
      placed.push({ x, y, w: pw })
      return true
    })

  const oceans = OCEANS.map((o) => {
    if (!visible(o.at[0], o.at[1])) return null
    const p = proj(o.at)
    if (!p) return null
    const edge = 1 - Math.hypot(p[0] - cx, p[1] - cy) / R
    return { ...o, x: p[0], y: p[1], o: Math.min(1, edge * 3) }
  }).filter(Boolean) as { name: string; wide?: boolean; x: number; y: number; o: number }[]

  return (
    <div
      ref={wrap}
      className="relative w-full touch-none overflow-hidden select-none"
      style={{ height: h }}
      onPointerDown={(e) => {
        drag.current = { x: e.clientX, y: e.clientY, lambda: view.current.lambda, phi: view.current.phi }
        ;(e.target as Element).setPointerCapture?.(e.pointerId)
      }}
      onPointerMove={(e) => {
        const d = drag.current
        if (!d) return
        const k = 0.25 / view.current.zoom
        view.current.lambda = d.lambda + (e.clientX - d.x) * k
        view.current.phi = Math.max(-80, Math.min(80, d.phi - (e.clientY - d.y) * k))
        idle.current = false
        setFrame((f) => f + 1)
      }}
      onPointerUp={() => (drag.current = null)}
      onPointerCancel={() => (drag.current = null)}
      onDoubleClick={() => onSelect(null)}
    >
      <canvas ref={canvas} className="absolute inset-0 h-full w-full" style={{ width: w, height: h }} aria-hidden />
      <svg className="pointer-events-none absolute inset-0" width={w} height={h} aria-hidden>
        {oceans.map((o, i) => (
          <text key={i} x={o.x} y={o.y} textAnchor="middle" opacity={o.o} className={o.wide ? 'fill-[var(--fg-4)] text-[11px] tracking-[0.32em]' : 'fill-[var(--fg-4)] text-[10px] tracking-[0.18em] italic'}>
            {o.name}
          </text>
        ))}
        <defs>
          <linearGradient id="col-side" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--accent)" stopOpacity="0.55" />
            <stop offset="1" stopColor="var(--accent)" stopOpacity="0.15" />
          </linearGradient>
        </defs>
        {columns.map((c) => {
          const sides = [0, 1, 2, 3]
            .map((i) => {
              const j = (i + 1) % 4
              return { i, j, z: (c.b[i][1] + c.b[j][1]) / 2 }
            })
            .sort((a, b) => a.z - b.z)
          const on = c.code === selected
          return (
            <g key={c.code} opacity={selected && !on ? 0.55 : 1}>
              {sides.map(({ i, j }) => {
                // the face's outward direction: towards the viewer (down the screen) is darker
                const dx = c.b[j][0] - c.b[i][0]
                const dy = c.b[j][1] - c.b[i][1]
                const facing = dx / Math.max(1e-6, Math.hypot(dx, dy))
                const shade = facing > 0.5 ? 0.62 : facing < -0.5 ? 0.3 : 0.46
                return (
                  <polygon key={i} points={[c.b[i], c.b[j], c.t[j], c.t[i]].map((p) => p.join(',')).join(' ')} fill="var(--accent)" fillOpacity={shade * (on ? 1.2 : 1)} stroke="var(--accent)" strokeOpacity="0.35" strokeWidth="0.5" />
                )
              })}
              <polygon points={c.t.map((p) => p.join(',')).join(' ')} fill="oklch(from var(--accent) calc(l + 0.18) calc(c * 0.7) h)" fillOpacity="0.96" stroke="var(--panel)" strokeOpacity="0.7" strokeWidth="0.6" />
            </g>
          )
        })}
      </svg>
      {pills.map((c) => (
        <button
          key={c.code}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={() => onSelect(c.code === selected ? null : c.code)}
          className="absolute flex -translate-y-1/2 items-center gap-1.5 rounded-full bg-panel py-1 pr-2.5 pl-2 text-sm whitespace-nowrap text-fg-1 shadow-[0_0_0_1px_var(--neutral-6),0_2px_8px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.14)] transition-transform duration-150 active:scale-[0.96]"
          style={{ left: c.top[0] + 12, top: c.top[1] }}
        >
          <span className="text-[13px] leading-none">{flag(c.code)}</span>
          {countryName(c.code)}
          <span className="tabular text-accent-text">{c.visitors.toLocaleString()}</span>
        </button>
      ))}
      {pills.map((c) => (
        <span key={`d-${c.code}`} className="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent shadow-[0_0_0_3px_var(--panel),0_0_0_7px_oklch(from_var(--accent)_l_c_h/0.18)]" style={{ left: c.top[0], top: c.top[1] }} />
      ))}
    </div>
  )
}
