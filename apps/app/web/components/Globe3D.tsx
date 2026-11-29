import { useEffect, useMemo, useRef, useState } from 'react'
import * as THREE from 'three'
import { geoCentroid, geoDistance, geoEquirectangular, geoPath } from 'd3-geo'
import { feature, mesh } from 'topojson-client'
import type { GeometryCollection, Topology } from 'topojson-specification'
import { ATLAS_ISO } from '../lib/atlasIso'
import { countryName, flag } from '../lib/geo'

/* ─────────────────────────────────────────────────────────
 * GLOBE 3D: the map, after the reference film
 *   world    a light globe: soft grey sea, white land, hairline
 *            borders as real lines (sharp at any zoom); a dot and a
 *            pill ("United Kingdom 2.18K") on the busiest countries
 *   zoom     picking a country flies the camera down and tilts it,
 *            the globe's edge becomes the horizon, and a field of
 *            white blocks rises over the land around it (staggered
 *            from the centre out, 1.1 s); blue blocks are visitors,
 *            denser and taller where there are more of them
 *   motion   drag to turn; idle spin in the world view; reduced
 *            motion: no spin, no rise, cuts instead of flights
 *   theme    colours from the app's tokens, redrawn on a switch
 * ───────────────────────────────────────────────────────── */

export type GlobeRow = { code: string; visitors: number }
/** a state or province with visitors (its name, or an ISO 3166-2 code) */
export type RegionRow = { name: string; visitors: number }
/** a city with visitors and where it is */
export type CityRow = { name: string; region: string; visitors: number; lat: number; lon: number }
type Admin = { code: string; features: { name: string; iso: string; nation: string; feature: GeoJSON.Feature }[]; topo: Topology }

const fold = (v: string) => v.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().trim()
/** the state polygons a region name stands for: by name, by ISO code, or a whole nation (England) */
function regionShapes(admin: Admin | null, name: string) {
  if (!admin || !name) return []
  const n = fold(name)
  const exact = admin.features.filter((f) => fold(f.name) === n || fold(f.iso) === n)
  if (exact.length) return exact
  const nation = admin.features.filter((f) => fold(f.nation) === n)
  if (nation.length) return nation
  return admin.features.filter((f) => fold(f.name).startsWith(n) || n.startsWith(fold(f.name)))
}
const asCollection = (fs: { feature: GeoJSON.Feature }[]): GeoJSON.FeatureCollection => ({ type: 'FeatureCollection', features: fs.map((f) => f.feature) })

type Topo = Topology<{ countries: GeometryCollection }>
type Country = { code: string; feature: GeoJSON.Feature; centroid: [number, number]; reach: number }

const TEX_W = 4096
const TEX_H = 2048
const ID_W = 2048
const ID_H = 1024

const reduced = () => typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
const ease = (t: number) => (t < 0 ? 0 : t > 1 ? 1 : 1 - Math.pow(1 - t, 3))
const easeInOut = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2)
const rad = (d: number) => (d * Math.PI) / 180

/** lon/lat to a point on the unit sphere, matching three's equirectangular sphere UVs */
function dir(lon: number, lat: number, out = new THREE.Vector3()) {
  const a = rad(lat)
  const o = rad(lon)
  return out.set(Math.cos(a) * Math.cos(o), Math.sin(a), -Math.cos(a) * Math.sin(o))
}
/** a stable random number per cell */
function hash(x: number, y: number) {
  const s = Math.sin(x * 127.1 + y * 311.7) * 43758.5453
  return s - Math.floor(s)
}

function css(name: string, fallback: string) {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  return v || fallback
}
/** any CSS colour (oklch included) to a three colour, through a 1 px canvas */
const probe = typeof document !== 'undefined' ? document.createElement('canvas').getContext('2d', { willReadFrequently: true }) : null
function color(v: string) {
  if (!probe) return new THREE.Color(v)
  probe.clearRect(0, 0, 1, 1)
  probe.fillStyle = '#000'
  probe.fillStyle = v
  probe.fillRect(0, 0, 1, 1)
  const [r, g, b] = probe.getImageData(0, 0, 1, 1).data
  return new THREE.Color(r / 255, g / 255, b / 255).convertSRGBToLinear()
}

type Palette = { sea: string; land: string; line: string; block: string; blue: string; dark: boolean }
function palette(): Palette {
  const dark = document.documentElement.classList.contains('dark') || document.documentElement.dataset.theme === 'dark' || (document.documentElement.dataset.theme !== 'light' && window.matchMedia('(prefers-color-scheme: dark)').matches && !document.documentElement.classList.contains('light'))
  return {
    // land always the lighter one, as in the film
    sea: dark ? css('--neutral-2', '#1d1e20') : css('--neutral-4', '#e7e8ea'),
    land: dark ? css('--neutral-5', '#34363a') : css('--neutral-3', '#f1f1f2'),
    line: css('--neutral-6', dark ? '#3b3d41' : '#d6d7da'),
    block: dark ? '#4a4c52' : '#ffffff',
    blue: dark ? 'oklch(0.74 0.1 228)' : 'oklch(0.82 0.11 232)',
    dark,
  }
}

const OCEANS: { name: string; at: [number, number]; caps?: boolean }[] = [
  { name: 'North Atlantic Ocean', at: [-40, 30] },
  { name: 'South Atlantic Ocean', at: [-15, -25] },
  { name: 'North Pacific Ocean', at: [-150, 25] },
  { name: 'South Pacific Ocean', at: [-130, -25] },
  { name: 'Indian Ocean', at: [78, -18] },
  { name: 'Mediterranean Sea', at: [18, 35.2] },
  { name: 'Europe', at: [18, 54], caps: true },
  { name: 'Africa', at: [20, 8], caps: true },
  { name: 'Asia', at: [92, 48], caps: true },
  { name: 'North America', at: [-102, 46], caps: true },
  { name: 'South America', at: [-60, -14], caps: true },
  { name: 'Oceania', at: [134, -25], caps: true },
]

export function Globe3D({
  rows,
  selected,
  onSelect,
  regions = [],
  cities = [],
  region = null,
  onRegion,
  height = 680,
}: {
  rows: GlobeRow[]
  selected: string | null
  onSelect: (code: string | null) => void
  regions?: RegionRow[]
  cities?: CityRow[]
  region?: string | null
  onRegion?: (name: string | null) => void
  height?: number
}) {
  const [admin, setAdmin] = useState<Admin | null>(null)
  // a picked country's states and provinces (Natural Earth, served with the app): thin lines and pills only
  useEffect(() => {
    if (!selected) return setAdmin(null)
    let live = true
    fetch(`/geo/admin1/${selected}.json`)
      .then((r) => (r.ok ? r.json() : null))
      .then((t: Topology | null) => {
        if (!live || !t) return
        const obj = Object.values(t.objects)[0] as GeometryCollection
        const fc = feature(t, obj) as unknown as GeoJSON.FeatureCollection
        setAdmin({
          code: selected,
          topo: t,
          features: fc.features.map((f) => {
            const p = (f.properties ?? {}) as { name?: string; iso_3166_2?: string; geonunit?: string }
            return { name: p.name ?? '', iso: p.iso_3166_2 ?? '', nation: p.geonunit ?? '', feature: f }
          }),
        })
      })
      .catch(() => {})
    return () => {
      live = false
    }
  }, [selected])
  const host = useRef<HTMLDivElement>(null)
  const [topo, setTopo] = useState<Topo | null>(null)
  const [, setTick] = useState(0)
  const st = useRef<{
    renderer?: THREE.WebGLRenderer
    scene?: THREE.Scene
    camera?: THREE.PerspectiveCamera
    globe?: THREE.Mesh
    lines?: THREE.LineSegments
    stateLines?: THREE.LineSegments
    white?: THREE.InstancedMesh
    blue?: THREE.InstancedMesh
    tex?: THREE.CanvasTexture
    ids?: Uint8ClampedArray
    countries: Country[]
    // camera: where it looks and from where; animated between views
    view: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }
    orbit: { lon: number; lat: number }
    zoomed: boolean
    flight?: { from: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }; to: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }; start: number; dur: number }
    rise?: { start: number; items: { m: THREE.InstancedMesh; i: number; base: THREE.Matrix4; h: number; delay: number }[] }
    drag?: { x: number; y: number; lon: number; lat: number; moved: boolean; close?: { lon: number; lat: number; span: number } }
    // the close-up: the point under the middle of the view and how much of the world it spans
    close?: { lon: number; lat: number; span: number }
    lastBuild?: { lon: number; lat: number; reach?: number }
    dirty: boolean
    w: number
    h: number
  }>({ countries: [], view: { pos: new THREE.Vector3(0, 0, 3.1), look: new THREE.Vector3(), up: new THREE.Vector3(0, 1, 0) }, orbit: { lon: 10, lat: 24 }, zoomed: false, dirty: true, w: 900, h: height })

  // the map data: 1:50m countries, loaded with the page
  useEffect(() => {
    let live = true
    import('world-atlas/countries-50m.json').then((m) => live && setTopo(m.default as unknown as Topo))
    return () => {
      live = false
    }
  }, [])

  const countries = useMemo<Country[]>(() => {
    if (!topo) return []
    const fc = feature(topo, topo.objects.countries) as unknown as GeoJSON.FeatureCollection
    const out: Country[] = []
    for (const f of fc.features) {
      const code = ATLAS_ISO[String(f.id ?? (f.properties as { name?: string })?.name)]
      if (!code || out.some((c) => c.code === code)) continue
      const c = geoCentroid(f) as [number, number]
      let reach = 0.03
      const pts = JSON.stringify((f.geometry as { coordinates?: unknown }).coordinates ?? []).match(/-?\d+(\.\d+)?,-?\d+(\.\d+)?/g) ?? []
      for (let i = 0; i < pts.length; i += Math.max(1, Math.floor(pts.length / 300))) {
        const [x, y] = pts[i].split(',').map(Number)
        reach = Math.max(reach, geoDistance([x, y], c))
      }
      out.push({ code, feature: f, centroid: c, reach: Math.min(reach, 0.5) })
    }
    return out
  }, [topo])
  const byCode = useMemo(() => new Map(countries.map((c) => [c.code, c])), [countries])
  const data = useMemo(() => rows.filter((r) => r.visitors > 0 && byCode.has(r.code)).sort((a, b) => b.visitors - a.visitors), [rows, byCode])
  const max = Math.max(1, ...data.map((r) => r.visitors))
  const visitorsOf = useMemo(() => new Map(data.map((r) => [r.code, r.visitors])), [data])

  // the scene, once
  useEffect(() => {
    const el = host.current
    if (!el) return
    const s = st.current
    const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: true, powerPreference: 'high-performance' })
    renderer.setPixelRatio(Math.min(2, window.devicePixelRatio || 1))
    renderer.outputColorSpace = THREE.SRGBColorSpace
    renderer.domElement.style.display = 'block'
    el.prepend(renderer.domElement)
    const scene = new THREE.Scene()
    const camera = new THREE.PerspectiveCamera(32, 1, 0.001, 50)
    scene.add(camera)
    scene.add(new THREE.HemisphereLight(0xffffff, 0xb9c0c8, 1.5))
    // close up: light from straight above the place, so roofs are bright and walls soft grey
    const zen = new THREE.DirectionalLight(0xffffff, 0)
    scene.add(zen)
    scene.add(zen.target)
    scene.add(new THREE.AmbientLight(0xffffff, 0.35))
    const sun = new THREE.DirectionalLight(0xffffff, 1.1)
    sun.position.set(-1.5, 4, 2.5)
    camera.add(sun)
    camera.add(sun.target)
    sun.target.position.set(0, 0, -1)
    Object.assign(s, { renderer, scene, camera, zen })

    const size = () => {
      s.w = el.clientWidth
      s.h = el.clientHeight
      renderer.setSize(s.w, s.h)
      camera.aspect = s.w / Math.max(1, s.h)
      camera.updateProjectionMatrix()
      s.dirty = true
    }
    size()
    const ro = new ResizeObserver(size)
    ro.observe(el)

    let raf = 0
    let last = performance.now()
    const loop = (t: number) => {
      const dt = t - last
      last = t
      // idle spin in the world view
      if (!s.zoomed && !s.drag && !s.flight && !reduced()) {
        s.orbit.lon -= dt * 0.0022
        worldView(s, false)
      }
      if (s.flight) {
        const k = easeInOut(Math.min(1, (t - s.flight.start) / s.flight.dur))
        const { from, to } = s.flight
        const len = THREE.MathUtils.lerp(from.pos.length(), to.pos.length(), k)
        s.view.pos.copy(from.pos).normalize().lerp(to.pos.clone().normalize(), k).normalize().multiplyScalar(len)
        s.view.look.copy(from.look).lerp(to.look, k)
        s.view.up.copy(from.up).lerp(to.up, k).normalize()
        if (k >= 1) s.flight = undefined
        s.dirty = true
      }
      if (s.rise) {
        const m = new THREE.Matrix4()
        const sc = new THREE.Matrix4()
        let done = true
        for (const it of s.rise.items) {
          const k = ease((t - s.rise.start - it.delay) / 700)
          if (k < 1) done = false
          sc.makeScale(1, Math.max(0.0001, k), 1)
          m.copy(it.base).multiply(sc)
          it.m.setMatrixAt(it.i, m)
        }
        s.white && (s.white.instanceMatrix.needsUpdate = true)
        s.blue && (s.blue.instanceMatrix.needsUpdate = true)
        if (done) s.rise = undefined
        s.dirty = true
      }
      if (s.dirty) {
        const zl = (s as { zen?: THREE.DirectionalLight }).zen
        if (zl) {
          const P = s.view.look.clone().normalize()
          zl.position.copy(P).multiplyScalar(3).addScaledVector(new THREE.Vector3().crossVectors(P, s.view.up).normalize(), -0.6)
          zl.target.position.copy(P)
          zl.intensity = s.zoomed ? 3.4 : 0
        }
        camera.position.copy(s.view.pos)
        camera.up.copy(s.view.up)
        camera.lookAt(s.view.look)
        renderer.render(scene, camera)
        s.dirty = false
        setTick((n) => (n + 1) % 1e6)
      }
      raf = requestAnimationFrame(loop)
    }
    raf = requestAnimationFrame(loop)
    return () => {
      cancelAnimationFrame(raf)
      ro.disconnect()
      renderer.dispose()
      scene.traverse((o) => {
        const m = o as THREE.Mesh
        m.geometry?.dispose?.()
        const mat = m.material as THREE.Material | THREE.Material[] | undefined
        if (Array.isArray(mat)) mat.forEach((x) => x.dispose())
        else mat?.dispose?.()
      })
      renderer.domElement.remove()
    }
  }, [])

  // the globe: texture (sea, land, the tint of countries with visitors), border lines, an id map
  const [theme, setTheme] = useState(0)
  useEffect(() => {
    const mo = new MutationObserver(() => setTheme((n) => n + 1))
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'data-theme', 'style'] })
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const on = () => setTheme((n) => n + 1)
    mq.addEventListener('change', on)
    return () => (mo.disconnect(), mq.removeEventListener('change', on))
  }, [])

  useEffect(() => {
    const s = st.current
    if (!topo || !s.scene) return
    const p = palette()
    const proj = geoEquirectangular().scale(TEX_W / (2 * Math.PI)).translate([TEX_W / 2, TEX_H / 2])
    const cv = document.createElement('canvas')
    cv.width = TEX_W
    cv.height = TEX_H
    const ctx = cv.getContext('2d')!
    ctx.fillStyle = p.sea
    ctx.fillRect(0, 0, TEX_W, TEX_H)
    const path = geoPath(proj, ctx)
    ctx.beginPath()
    path(feature(topo, topo.objects.countries) as never)
    ctx.fillStyle = p.land
    ctx.fill()
    // countries with visitors, faintly tinted
    for (const c of countries) {
      const v = visitorsOf.get(c.code)
      if (!v) continue
      ctx.beginPath()
      path(c.feature as never)
      ctx.globalAlpha = p.dark ? 0.1 + 0.18 * Math.sqrt(v / max) : 0.04 + 0.08 * Math.sqrt(v / max)
      ctx.fillStyle = p.blue
      ctx.fill()
    }
    ctx.globalAlpha = 1
    // the id map: which country a point on land belongs to
    const idc = document.createElement('canvas')
    idc.width = ID_W
    idc.height = ID_H
    const ictx = idc.getContext('2d', { willReadFrequently: true })!
    const iproj = geoEquirectangular().scale(ID_W / (2 * Math.PI)).translate([ID_W / 2, ID_H / 2])
    const ipath = geoPath(iproj, ictx)
    countries.forEach((c, i) => {
      ictx.beginPath()
      ipath(c.feature as never)
      const n = i + 1
      ictx.fillStyle = `rgb(${n & 255},${(n >> 8) & 255},7)`
      ictx.fill()
    })
    s.ids = ictx.getImageData(0, 0, ID_W, ID_H).data

    s.tex?.dispose()
    const tex = new THREE.CanvasTexture(cv)
    tex.colorSpace = THREE.SRGBColorSpace
    tex.anisotropy = s.renderer!.capabilities.getMaxAnisotropy()
    s.tex = tex
    if (!s.globe) {
      s.globe = new THREE.Mesh(new THREE.SphereGeometry(1, 160, 120), new THREE.MeshBasicMaterial({ map: tex }))
      s.scene.add(s.globe)
    } else {
      ;(s.globe.material as THREE.MeshBasicMaterial).map = tex
      ;(s.globe.material as THREE.MeshBasicMaterial).needsUpdate = true
    }
    // borders and coasts as lines just above the surface
    if (s.lines) {
      s.scene.remove(s.lines)
      s.lines.geometry.dispose()
    }
    const ml = mesh(topo, topo.objects.countries) as unknown as GeoJSON.MultiLineString
    const pos: number[] = []
    const v = new THREE.Vector3()
    for (const line of ml.coordinates)
      for (let i = 1; i < line.length; i++) {
        dir(line[i - 1][0], line[i - 1][1], v).multiplyScalar(1.0004)
        pos.push(v.x, v.y, v.z)
        dir(line[i][0], line[i][1], v).multiplyScalar(1.0004)
        pos.push(v.x, v.y, v.z)
      }
    const lg = new THREE.BufferGeometry()
    lg.setAttribute('position', new THREE.Float32BufferAttribute(pos, 3))
    s.lines = new THREE.LineSegments(lg, new THREE.LineBasicMaterial({ color: color(p.line), transparent: true, opacity: p.dark ? 0.9 : 1 }))
    s.scene.add(s.lines)
    s.countries = countries
    s.dirty = true
  }, [topo, countries, visitorsOf, max, theme])

  // the view: world, or flown down over the picked country with its blocks
  useEffect(() => {
    const s = st.current
    if (!s.scene || !countries.length) return
    const c = selected ? byCode.get(selected) : null
    const from = { pos: s.view.pos.clone(), look: s.view.look.clone(), up: s.view.up.clone() }
    clearBlocks(s)
    if (!c) {
      s.zoomed = false
      const to = worldView(s, true)
      fly(s, from, to)
      return
    }
    s.zoomed = true
    const [lon, lat] = c.centroid
    const reachDeg = Math.max(2.5, Math.min(18, (c.reach * 180) / Math.PI))
    s.close = { lon, lat, span: rad(reachDeg) }
    s.orbit = { lon, lat }
    fly(s, from, closeView(s.close))
    buildBlocks(s, c, lon, lat, reachDeg, visitorsOf, max, citiesRef.current)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [selected, countries, visitorsOf, max, theme])

  // cities arriving (or changing) after the flight: the same field, blue at the real cities
  const citiesRef = useRef<CityRow[]>([])
  citiesRef.current = cities
  useEffect(() => {
    const s = st.current
    const c = selected ? byCode.get(selected) : null
    if (!s.scene || !c || !s.lastBuild || !cities.length) return
    const at = s.lastBuild
    clearBlocks(s)
    buildBlocks(s, c, at.lon, at.lat, at.reach ?? Math.max(2.5, Math.min(18, (c.reach * 180) / Math.PI)), visitorsOf, max, cities)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cities])

  // state lines, quiet, just above the country borders
  useEffect(() => {
    const s = st.current
    if (!s.scene) return
    if (s.stateLines) {
      s.scene.remove(s.stateLines)
      s.stateLines.geometry.dispose()
      s.stateLines = undefined
    }
    if (!admin || admin.code !== selected) return
    const obj = Object.values(admin.topo.objects)[0] as GeometryCollection
    const ml = mesh(admin.topo, obj, (a, b) => a !== b) as unknown as GeoJSON.MultiLineString
    const pos: number[] = []
    const v = new THREE.Vector3()
    for (const line of ml.coordinates)
      for (let i = 1; i < line.length; i++) {
        dir(line[i - 1][0], line[i - 1][1], v).multiplyScalar(1.0005)
        pos.push(v.x, v.y, v.z)
        dir(line[i][0], line[i][1], v).multiplyScalar(1.0005)
        pos.push(v.x, v.y, v.z)
      }
    const g = new THREE.BufferGeometry()
    g.setAttribute('position', new THREE.Float32BufferAttribute(pos, 3))
    const p = palette()
    s.stateLines = new THREE.LineSegments(g, new THREE.LineBasicMaterial({ color: color(p.line), transparent: true, opacity: 0.7 }))
    s.scene.add(s.stateLines)
    s.dirty = true
  }, [admin, selected, theme])

  // a picked state: a gentle pan over it, same height, same blocks
  useEffect(() => {
    const s = st.current
    if (!s.close || !selected || !admin || admin.code !== selected) return
    const c = byCode.get(selected)
    if (!c) return
    const shapes = region ? regionShapes(admin, region) : []
    const [lon, lat] = shapes.length ? (geoCentroid(asCollection(shapes)) as [number, number]) : c.centroid
    const from = { pos: s.view.pos.clone(), look: s.view.look.clone(), up: s.view.up.clone() }
    s.close = { ...s.close, lon, lat }
    fly(s, from, closeView(s.close))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [region, admin])

  // pointer: drag turns the world; close up, drag moves over the ground and scroll or pinch zooms
  const onDown = (e: React.PointerEvent) => {
    const s = st.current
    s.drag = { x: e.clientX, y: e.clientY, lon: s.orbit.lon, lat: s.orbit.lat, moved: false, close: s.close && { ...s.close } }
    ;(e.target as Element).setPointerCapture?.(e.pointerId)
  }
  const onMove = (e: React.PointerEvent) => {
    const s = st.current
    const d = s.drag
    if (!d) return
    const dx = e.clientX - d.x
    const dy = e.clientY - d.y
    if (Math.hypot(dx, dy) > 3) d.moved = true
    s.flight = undefined
    if (s.zoomed && s.close && d.close) {
      const per = (d.close.span * 180) / Math.PI / Math.max(320, s.h * 0.55)
      s.close.lat = Math.max(-80, Math.min(80, d.close.lat + dy * per))
      s.close.lon = d.close.lon - (dx * per) / Math.max(0.2, Math.cos(rad(s.close.lat)))
      setView(s, closeView(s.close))
      return
    }
    s.orbit.lon = d.lon - dx * 0.25
    s.orbit.lat = Math.max(-70, Math.min(75, d.lat + dy * 0.25))
    worldView(s, false)
  }
  const onUp = () => {
    const s = st.current
    const moved = s.drag?.moved && s.zoomed
    s.drag = undefined
    // moved far over the ground: lay the blocks out around where you are now
    if (moved && s.close) {
      const c = selected ? byCode.get(selected) : null
      if (c && geoDistance([s.close.lon, s.close.lat], [s.lastBuild?.lon ?? c.centroid[0], s.lastBuild?.lat ?? c.centroid[1]]) > s.close.span * 0.8) {
        clearBlocks(s)
        buildBlocks(s, c, s.close.lon, s.close.lat, (s.close.span * 180) / Math.PI, visitorsOf, max, cities)
      }
    }
  }
  const leave = useRef<() => void>(undefined)
  leave.current = () => onSelect(null)
  // the wheel zooms only close up, so the page still scrolls over the world view
  useEffect(() => {
    const el = host.current
    if (!el) return
    const wheel = (e: WheelEvent) => {
      const s = st.current
      if (!s.zoomed || !s.close) return
      e.preventDefault()
      s.flight = undefined
      const next = s.close.span * Math.exp(e.deltaY * (e.ctrlKey ? 0.01 : 0.0016))
      // zoomed out past the country: back to the whole world
      if (next > rad(40)) {
        leave.current?.()
        return
      }
      s.close.span = Math.max(rad(0.6), next)
      setView(s, closeView(s.close))
    }
    el.addEventListener('wheel', wheel, { passive: false })
    return () => el.removeEventListener('wheel', wheel)
  }, [])

  // labels: projected each frame
  const s = st.current
  const cam = s.camera
  const W = s.w
  const H = s.h
  const project = (lon: number, lat: number, lift = 1) => {
    if (!cam) return null
    const p = dir(lon, lat).multiplyScalar(lift)
    const toCam = cam.position.clone().sub(p)
    const facing = p.clone().normalize().dot(toCam.normalize())
    if (facing < 0.08) return null
    const q = p.clone().project(cam)
    if (q.z > 1) return null
    return { x: (q.x * 0.5 + 0.5) * W, y: (-q.y * 0.5 + 0.5) * H, fade: Math.min(1, (facing - 0.08) * 4) }
  }
  const placed: { x: number; y: number; w: number }[] = []
  type Small = { key: string; label: string; visitors: number; x: number; y: number; fade: number; on: boolean; act?: () => void }
  const small: Small[] = []
  if (selected && admin && admin.code === selected) {
    const list: { key: string; label: string; visitors: number; lon: number; lat: number; on: boolean; act?: () => void }[] = []
    if (region) for (const c of cities.filter((x) => (x.lat || x.lon) && fold(x.region) === fold(region)).slice(0, 10)) list.push({ key: `c:${c.name}`, label: c.name, visitors: c.visitors, lon: c.lon, lat: c.lat, on: false })
    if (!list.length)
      for (const r of regions.slice(0, 12)) {
        const shapes = regionShapes(admin, r.name)
        if (!shapes.length) continue
        const [lon, lat] = geoCentroid(asCollection(shapes)) as [number, number]
        list.push({ key: `r:${r.name}`, label: r.name, visitors: r.visitors, lon, lat, on: region === r.name, act: () => onRegion?.(region === r.name ? null : r.name) })
      }
    for (const it of list) {
      const p = project(it.lon, it.lat, 1.004)
      if (!p) continue
      const w = 36 + it.label.length * 6.8 + short(it.visitors).length * 7
      if (p.x + 14 + w > W - 8 || p.x < 8 || p.y < 20 || p.y > H - 20) continue
      if (placed.some((q) => Math.abs(q.y - p.y) < 28 && p.x < q.x + q.w + 10 && q.x < p.x + w + 10)) continue
      placed.push({ x: p.x, y: p.y, w })
      small.push({ ...it, x: p.x, y: p.y, fade: p.fade })
    }
  }
  const pills = (selected ? (small.length ? [] : data.filter((r) => r.code === selected)) : data.slice(0, 14))
    .map((r) => {
      const c = byCode.get(r.code)!
      const p = project(c.centroid[0], c.centroid[1], selected ? 1.006 : 1.002)
      if (!p) return null
      const w = 40 + countryName(r.code).length * 7.4 + short(r.visitors).length * 7.5
      if (!selected) {
        if (p.x + 14 + w > W - 8 || p.x < 8 || p.y < 20 || p.y > H - 20) return null
        if (placed.some((q) => Math.abs(q.y - p.y) < 30 && p.x < q.x + q.w + 10 && q.x < p.x + w + 10)) return null
        if (placed.length >= 7) return null
      }
      placed.push({ x: p.x, y: p.y, w })
      return { ...r, ...p }
    })
    .filter(Boolean) as (GlobeRow & { x: number; y: number; fade: number })[]
  const labels = selected
    ? []
    : (OCEANS.map((o) => {
        const p = project(o.at[0], o.at[1])
        return p ? { ...o, ...p } : null
      }).filter(Boolean) as ((typeof OCEANS)[number] & { x: number; y: number; fade: number })[])

  return (
    <div
      ref={host}
      className="relative w-full cursor-grab touch-none overflow-hidden select-none active:cursor-grabbing"
      style={{ height }}
      onPointerDown={onDown}
      onPointerMove={onMove}
      onPointerUp={onUp}
      onPointerCancel={onUp}
      onDoubleClick={() => onSelect(null)}
    >
      <div className="pointer-events-none absolute inset-0">
        {labels.map((o, i) => (
          <span
            key={i}
            className={`absolute -translate-x-1/2 -translate-y-1/2 whitespace-nowrap text-fg-4 ${o.caps ? 'text-[13px] tracking-[0.34em] uppercase' : 'text-[12px] tracking-[0.22em]'}`}
            style={{ left: o.x, top: o.y, opacity: o.fade * 0.85 }}
          >
            {o.name}
          </span>
        ))}
      </div>
      {small.map((p) => (
        <div key={p.key} className="absolute" style={{ left: p.x, top: p.y, opacity: p.fade }}>
          <span className="pointer-events-none absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[oklch(0.68_0.15_238)] shadow-[0_0_0_3px_var(--panel),0_0_0_7px_oklch(0.68_0.15_238/0.16)]" />
          <button
            onPointerDown={(e) => e.stopPropagation()}
            onClick={p.act}
            aria-pressed={p.act ? p.on : undefined}
            className={`absolute left-3.5 flex -translate-y-1/2 items-center gap-1.5 rounded-full py-[4px] pr-2.5 pl-2.5 text-sm whitespace-nowrap text-fg-1 shadow-[0_0_0_1px_var(--neutral-5),0_4px_14px_-4px_oklch(from_var(--shadow-ink)_l_c_h/0.18)] transition-transform duration-150 active:scale-[0.96] ${p.on ? 'bg-accent-soft' : 'bg-panel'}`}
          >
            {p.label}
            <span className="tabular text-[oklch(0.62_0.15_238)]">{short(p.visitors)}</span>
          </button>
        </div>
      ))}
      {pills.map((p) => (
        <div key={p.code} className="absolute" style={{ left: p.x, top: p.y, opacity: p.fade }}>
          <span className="pointer-events-none absolute size-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-[oklch(0.68_0.15_238)] shadow-[0_0_0_3px_var(--panel),0_0_0_9px_oklch(0.68_0.15_238/0.16)]" />
          <button
            onPointerDown={(e) => e.stopPropagation()}
            onClick={() => onSelect(p.code === selected ? null : p.code)}
            className="absolute left-4 flex -translate-y-1/2 items-center gap-1.5 rounded-full bg-panel py-[5px] pr-3 pl-2.5 text-md whitespace-nowrap text-fg-1 shadow-[0_0_0_1px_var(--neutral-5),0_4px_14px_-4px_oklch(from_var(--shadow-ink)_l_c_h/0.18)] transition-transform duration-150 active:scale-[0.96]"
          >
            <span className="text-[13px] leading-none">{flag(p.code)}</span>
            {countryName(p.code)}
            <span className="tabular text-[oklch(0.62_0.15_238)]">{short(p.visitors)}</span>
          </button>
        </div>
      ))}
    </div>
  )
}

export const short = (n: number) => (n >= 1e6 ? `${(n / 1e6).toFixed(2)}M` : n >= 1000 ? `${(n / 1000).toFixed(2)}K` : String(Math.round(n)))

/* ── camera ───────────────────────────────────────────── */

function worldView(s: { orbit: { lon: number; lat: number }; view: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }; dirty: boolean; h: number; w: number }, only: boolean) {
  // the globe large, its top third off the page like the film: look a little below the centre
  // the whole globe, sitting low in the frame with open space above it, as in the film
  // about a third of the page wide, low in the frame, open space above (the film's proportions)
  const d = s.w < 700 ? 5.8 : 5
  const eye = dir(s.orbit.lon, s.orbit.lat)
  const upish = new THREE.Vector3(0, 1, 0).sub(eye.clone().multiplyScalar(eye.y)).normalize()
  const to = { pos: eye.clone().multiplyScalar(d), look: upish.multiplyScalar(0.18), up: new THREE.Vector3(0, 1, 0) }
  if (!only) {
    s.view.pos.copy(to.pos)
    s.view.look.copy(to.look)
    s.view.up.copy(to.up)
    s.dirty = true
  }
  return to
}

/** the close-up camera over a point, leaning in so the horizon shows */
function closeView(c: { lon: number; lat: number; span: number }) {
  const P = dir(c.lon, c.lat)
  const north = new THREE.Vector3(-Math.sin(rad(c.lat)) * Math.cos(rad(c.lon)), Math.cos(rad(c.lat)), Math.sin(rad(c.lat)) * Math.sin(rad(c.lon))).normalize()
  return {
    // the place sits in the upper middle of the frame, clear of the cards over the bottom
    // looking down at about 45° from the south, the city filling most of the view (the film)
    pos: P.clone().multiplyScalar(1 + c.span * 2.1).add(north.clone().multiplyScalar(-c.span * 1.8)),
    look: P.clone().add(north.clone().multiplyScalar(-c.span * 0.15)),
    up: P.clone(),
  }
}

function setView(s: { view: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }; dirty: boolean }, to: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }) {
  s.view.pos.copy(to.pos)
  s.view.look.copy(to.look)
  s.view.up.copy(to.up)
  s.dirty = true
}

function fly(s: { flight?: unknown; view: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }; dirty: boolean }, from: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }, to: { pos: THREE.Vector3; look: THREE.Vector3; up: THREE.Vector3 }) {
  if (reduced()) {
    s.view.pos.copy(to.pos)
    s.view.look.copy(to.look)
    s.view.up.copy(to.up)
    s.flight = undefined
    s.dirty = true
    return
  }
  const turn = from.pos.clone().normalize().angleTo(to.pos.clone().normalize())
  s.flight = { from, to, start: performance.now(), dur: 900 + Math.min(700, turn * 400) }
}

/* ── blocks ───────────────────────────────────────────── */

function clearBlocks(s: { scene?: THREE.Scene; white?: THREE.InstancedMesh; blue?: THREE.InstancedMesh; rise?: unknown }) {
  for (const m of [s.white, s.blue]) {
    if (!m) continue
    s.scene?.remove(m)
    m.geometry.dispose()
    ;(m.material as THREE.Material).dispose()
  }
  s.white = s.blue = undefined
  s.rise = undefined
}

function buildBlocks(
  s: { scene?: THREE.Scene; ids?: Uint8ClampedArray; countries: Country[]; lastBuild?: { lon: number; lat: number; reach?: number }; white?: THREE.InstancedMesh; blue?: THREE.InstancedMesh; rise?: { start: number; items: { m: THREE.InstancedMesh; i: number; base: THREE.Matrix4; h: number; delay: number }[] }; dirty: boolean },
  c: Country,
  clon: number,
  clat: number,
  reachDeg: number,
  visitorsOf: Map<string, number>,
  max: number,
  cities: CityRow[] = [],
) {
  if (!s.scene || !s.ids) return
  s.lastBuild = { lon: clon, lat: clat, reach: reachDeg }
  const p = palette()
  // the film's city: one round cluster of buildings around the place, over land and sea alike,
  // tallest and bluest in the middle, thinning and lowering towards its edge; about 22 across
  const radius = Math.max(0.8, reachDeg * 0.95)
  const step = radius / 11
  const coslat = Math.max(0.2, Math.cos(rad(clat)))
  const v0 = visitorsOf.get(c.code) ?? 0
  const share0 = v0 / max
  const box = new THREE.BoxGeometry(1, 1, 1)
  box.translate(0, 0.5, 0)
  // flat-shaded like the film: roofs full colour, walls fixed softer tones (one wall lighter than
  // the other), blue walls fading to white at the base; no lights involved, so it reads the same
  // from any angle and in any theme
  const shaded = (hex: string, fade: boolean) => {
    const m = new THREE.MeshBasicMaterial({ color: color(hex) })
    m.onBeforeCompile = (sh) => {
      sh.vertexShader = sh.vertexShader
        .replace('#include <common>', '#include <common>\nvarying vec3 vN;\nvarying float vH;')
        .replace('#include <begin_vertex>', '#include <begin_vertex>\nvN = normal;\nvH = position.y;')
      sh.fragmentShader = sh.fragmentShader
        .replace('#include <common>', '#include <common>\nvarying vec3 vN;\nvarying float vH;')
        .replace(
          '#include <color_fragment>',
          `#include <color_fragment>
          float roof = step(0.5, vN.y);
          float wall = mix(${p.dark ? '0.62' : '0.72'}, ${p.dark ? '0.78' : '0.84'}, step(0.5, abs(vN.x)));
          diffuseColor.rgb *= mix(wall, 1.0, roof);
          ${fade ? `diffuseColor.rgb = mix(mix(vec3(${p.dark ? '0.2' : '1.0'}), diffuseColor.rgb, 0.3 + 0.7 * smoothstep(0.0, 0.9, vH)), diffuseColor.rgb, roof);` : ''}`,
        )
    }
    return m
  }
  const whiteM = shaded(p.block, false)
  const blueM = shaded(p.blue, true)
  const placed = cities.filter((x) => x.lat || x.lon)
  type Cell = { lon: number; lat: number; code: string; d: number; r: number; blue: boolean; h: number }
  const plan: Cell[] = []
  for (let y = -radius; y <= radius + 1e-9; y += step)
    for (let x = -radius; x <= radius + 1e-9; x += step) {
      const jx = (hash(x, y) - 0.5) * step * 0.18
      const jy = (hash(y, x) - 0.5) * step * 0.18
      const d = Math.hypot(x + jx, y + jy)
      if (d > radius) continue
      const t = d / radius // 0 in the middle, 1 at the edge
      const r = hash(x * 3.1 + clon, y * 2.7 + clat)
      // full in the middle, gaps opening towards the edge
      if (r > 0.92 - 0.55 * t * t) continue
      const lat = clat + y + jy
      const lon = clon + (x + jx) / coslat
      const centre = Math.pow(1 - t, 0.7)
      // the place's own blue: about half the buildings near the middle when it has visitors
      const pBlue = placed.length ? 0 : v0 ? (0.22 + 0.32 * Math.sqrt(share0)) * (0.35 + 0.65 * centre) : 0
      const blue = hash(lat * 9.1, lon * 5.3) < pBlue
      const hr = hash(lon * 1.7, lat * 1.3)
      const tall = blue ? 0.9 + (1.0 + 2.0 * hr) * centre : 0.45 + (0.6 + 1.5 * Math.pow(hr, 1.3)) * centre
      plan.push({ lon, lat, code: c.code, d, r, blue, h: rad(step) * tall })
    }
  // a cluster of blue blocks at each real city, more and taller with more visitors
  const cmax = Math.max(1, ...placed.map((x) => x.visitors))
  for (const city of placed) {
    const share = city.visitors / cmax
    const n = 2 + Math.round(9 * Math.sqrt(share))
    for (let k = 0; k < n; k++) {
      const a = k * 2.4
      const rr = k === 0 ? 0 : step * 0.95 * Math.sqrt(k)
      const lat = city.lat + Math.sin(a) * rr
      const lon = city.lon + (Math.cos(a) * rr) / coslat
      const tall = (k === 0 ? 1.5 : 1.0) + 2.0 * Math.sqrt(share) * (1 - k / (n + 1)) + 0.4 * hash(lon, lat)
      plan.push({ lon, lat, code: c.code, d: Math.hypot(lat - clat, (lon - clon) * coslat), r: 1, blue: true, h: rad(step) * tall })
    }
  }
  const white = new THREE.InstancedMesh(box, whiteM, Math.max(1, plan.filter((x) => !x.blue).length))
  const blue = new THREE.InstancedMesh(box, blueM, Math.max(1, plan.filter((x) => x.blue).length))
  let wi = 0
  let bi = 0
  const items: { m: THREE.InstancedMesh; i: number; base: THREE.Matrix4; h: number; delay: number }[] = []
  const up = new THREE.Vector3()
  const east = new THREE.Vector3()
  const north = new THREE.Vector3()
  for (const b of plan) {
    dir(b.lon, b.lat, up)
    east.set(-Math.sin(rad(b.lon)), 0, -Math.cos(rad(b.lon))).normalize()
    // east × up = north: a right-handed frame, or every box turns inside out (back walls only, no roofs)
    north.crossVectors(east, up).normalize()
    const fw = rad(step) * (0.74 + 0.16 * hash(b.lon * 1.7, b.lat))
    const fd = rad(step) * (0.74 + 0.16 * hash(b.lat * 1.9, b.lon))
    const m = new THREE.Matrix4().makeBasis(east, up, north)
    m.setPosition(up.clone().multiplyScalar(0.9995))
    const base = m.clone().multiply(new THREE.Matrix4().makeScale(fw, b.h, fd))
    const mesh = b.blue ? blue : white
    const i = b.blue ? bi++ : wi++
    items.push({ m: mesh, i, base, h: b.h, delay: 250 + (b.d / radius) * 600 + hash(b.lat, b.lon * 4) * 120 })
  }
  white.count = wi
  blue.count = bi
  s.scene.add(white)
  s.scene.add(blue)
  s.white = white
  s.blue = blue
  if (reduced()) {
    for (const it of items) it.m.setMatrixAt(it.i, it.base)
    s.dirty = true
  } else {
    const flat = new THREE.Matrix4()
    for (const it of items) it.m.setMatrixAt(it.i, flat.copy(it.base).multiply(new THREE.Matrix4().makeScale(1, 0.0001, 1)))
    s.rise = { start: performance.now(), items }
  }
  white.instanceMatrix.needsUpdate = true
  blue.instanceMatrix.needsUpdate = true
}

