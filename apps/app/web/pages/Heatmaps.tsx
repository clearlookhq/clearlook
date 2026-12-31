import { useEffect, useMemo, useRef, useState } from 'react'
import { SendToAgent } from '../components/SendToAgent'
import { motion } from 'motion/react'
import { ArrowDownToLine, Flame, Monitor, MousePointerClick, Pin, Smartphone, Tablet, Users } from 'lucide-react'
import { Replayer } from '@rrweb/replay'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, patch, useResource, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote } from '../components/ErrorNote'
import { Loading } from '../components/Loading'

/* ─────────────────────────────────────────────────────────
 * HEATMAPS (PRD 11.10)
 *
 *   one card   title and view switch; four numbers with icons; the
 *              field on the left, what is selected and the hotspots
 *              on the right
 *   backdrop   the page as a recording saw it, masked, frozen at its
 *              first full picture and opened to its full height; no
 *              recording yet: a quiet grid, and a note
 *   clicks     heat on a canvas, deep blue through green and yellow
 *              to red, over a dimmed page; hover draws a crosshair
 *              and fills the side panel, a click pins it
 *   elements   the most clicked elements outlined on the page, ranked
 *   scroll     bands down the page: the share of views that read
 *              that far, and lines at 75, 50 and 25 percent
 *   week       a day by hour grid of when people clicked, in the
 *              project's time zone
 *   filters    page, desktop / tablet / mobile, range, and a dialog
 *              layer when clicks happened inside one
 * ───────────────────────────────────────────────────────── */

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const EASE = [0.32, 0.72, 0, 1] as const

type Heat = {
  enabled: boolean
  pages: { path: string; clicks: number; views: number }[]
  path: string
  bucket: string
  points?: { x: number; y: number; n: number }[]
  elements?: Element_[]
  layers?: { selector: string; n: number }[]
  reach?: number[]
  /** seconds each twentieth of the page was on screen, on average (script 0.4.1) */
  attention?: number[]
  attention_views?: number
  views?: number
  clicks?: number
  doc_height?: number
  backdrop?: { session_id: string; file: string } | null
  /** without a recording: the page as boxes (no words or pictures), sent by script 0.3.3 */
  layout?: { width: number; height: number; boxes: { k: string; x: number; y: number; w: number; h: number }[] }
  when?: number[][]
  timezone?: string
}

/** a clicked element: its selector, clicks, the words it showed, and where its clicks landed
 *  (x0..x1 as shares of the page width, y0..y1 in page px; the middle 80% of them) */
type Element_ = { selector: string; n: number; text?: string; x0?: number; x1?: number; y0?: number; y1?: number }

const human = (s: string) => {
  const t = s
    .replace(/([a-z])([A-Z])/g, '$1 $2')
    .replace(/[-_]+/g, ' ')
    .trim()
    .toLowerCase()
  return t ? t[0].toUpperCase() + t.slice(1) : ''
}
const PLACES: Record<string, string> = { nav: 'nav', header: 'header', footer: 'footer', aside: 'sidebar', form: 'form', dialog: 'dialog' }

/** a selector in plain words: "a[href='/pricing']" is "Link to /pricing", ".plan:nth-child(2) .btn" is "Button in plan 2" */
function friendly(selector: string): string {
  const s = selector.trim()
  const tid = s.match(/\[data-testid=["']?([^"'\]]+)/)
  if (tid) return human(tid[1])
  const href = s.match(/href=["']?([^"'\]]+)/)
  if (href) return `Link to ${href[1]}`
  const steps = s.split(/\s*>\s*|\s+/).filter(Boolean)
  const read = (step: string) => {
    const id = step.match(/#([\w-]+)/)?.[1]
    const tag = step.match(/^[a-z][a-z0-9]*/i)?.[0].toLowerCase() ?? ''
    const cls = [...step.matchAll(/\.([\w-]+)/g)].map((m) => m[1])
    const nth = step.match(/:nth-(?:child|of-type)\((\d+)\)/)?.[1]
    return { id, tag, cls, nth }
  }
  const last = read(steps[steps.length - 1] ?? '')
  if (last.id) return human(last.id)
  let name: string
  if (last.tag === 'button' || last.cls.some((c) => /btn|button|cta/i.test(c))) {
    const tone = last.cls.find((c) => /^(primary|secondary)$/i.test(c))
    name = tone ? `${human(tone)} button` : 'Button'
  } else if (last.tag === 'a') name = 'Link'
  else if (last.tag === 'img' || last.tag === 'svg' || last.tag === 'picture') name = 'Image'
  else if (last.tag === 'main' || last.tag === 'body' || last.tag === 'html') name = 'The page itself'
  else if (PLACES[last.tag]) name = human(PLACES[last.tag])
  else if (last.cls[0]) name = human(last.cls[0]) + (last.nth ? ` ${last.nth}` : '')
  else if (/^(h[1-6]|p|span|li|label)$/.test(last.tag)) name = 'Text'
  else name = 'Element'
  // where it sits: the nearest named place above it
  for (let i = steps.length - 2; i >= 0; i--) {
    const up = read(steps[i])
    if (PLACES[up.tag]) return `${name} in ${PLACES[up.tag]}`
    if (up.cls[0] && !/^(container|wrapper|inner|row|col)/i.test(up.cls[0])) return `${name} in ${human(up.cls[0]).toLowerCase()}${up.nth ? ` ${up.nth}` : ''}`
  }
  return name
}

/** what to call an element: the words it showed, else its selector in plain words. Two elements
 *  with the same words ("Start free" in the header and in the hero) also say where each one is. */
function nameOf(e: Element_, all: Element_[] = []): string {
  const text = e.text?.trim()
  if (!text) return friendly(e.selector)
  const same = all.filter((x) => x.text?.trim() === text)
  if (same.length < 2) return text
  const f = friendly(e.selector)
  const at = f.indexOf(' in ')
  if (at > 0) return `${text} (${f.slice(at + 4)})`
  // no place above it: its kind ("primary button") tells it apart when the others differ
  if (same.filter((x) => friendly(x.selector) === f).length === 1 && !/^(Element|Text)$/.test(f)) return `${text} (${f.toLowerCase()})`
  const k = same.findIndex((x) => x.selector === e.selector)
  return `${text} (${['first', 'second', 'third', 'fourth', 'fifth'][k] ?? `number ${k + 1}`})`
}

/** "Africa/Lagos" reads "Lagos time" */
const zoneName = (tz?: string) => (!tz || tz === 'UTC' || tz === 'Etc/UTC' ? 'UTC' : `${(tz.split('/').pop() ?? tz).replace(/_/g, ' ')} time`)

const RANGES = [
  { id: '7', label: 'Last 7 days' },
  { id: '30', label: 'Last 30 days' },
  { id: '90', label: 'Last 90 days' },
]
const WIDTH: Record<string, number> = { desktop: 1440, tablet: 1024, mobile: 390 }

export function HeatmapsPage({ project }: { project: Project }) {
  // ?view=, ?bucket= and ?path= open a heatmap as it was shared
  const init = new URLSearchParams(location.search)
  const [view, setView] = useState<View>((['clicks', 'elements', 'scroll', 'attention'].includes(init.get('view') ?? '') ? init.get('view') : 'clicks') as 'clicks')
  const [bucket, setBucket] = useState(['desktop', 'tablet', 'mobile'].includes(init.get('bucket') ?? '') ? init.get('bucket')! : 'desktop')
  const [days, setDays] = useState('30')
  const [path, setPath] = useState(init.get('path') ?? '')
  const [layer, setLayer] = useState('')
  const from = useMemo(() => new Date(Date.now() - Number(days) * 86_400_000).toISOString().replace(/\.\d+Z$/, 'Z'), [days])
  const qs = new URLSearchParams({ bucket, from })
  if (path) qs.set('path', path)
  if (layer) qs.set('layer', layer)
  const r = useResource<Heat>(`/api/projects/${project.id}/heatmaps?${qs}`)
  const h = r.data
  const admin = project.role === 'admin'

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Heatmaps</h1>
          <p className="mt-0.5 text-md text-fg-3">Where people click and how far they read. Nothing here says who.</p>
        </div>
      </header>

      {h && !h.enabled ? (
        <div className={`${COLUMN} pt-4`}>
          <EmptyState art="radar" title="Heatmaps are off" body="Turn them on to see where people click and how far they read. Clicks are kept with no name, id or address.">
            {admin ? (
              <Button variant="primary" onClick={async () => (await patch(`/api/projects/${project.id}/replay-settings`, { heatmaps: true }), r.reload())}>
                Turn on heatmaps
              </Button>
            ) : (
              <span className="text-sm text-fg-3">Ask an admin to turn them on.</span>
            )}
          </EmptyState>
        </div>
      ) : (
        <>
          <div className={`${COLUMN} flex flex-wrap items-center gap-2 pt-6`}>
            {!!h?.pages.length && (
              <PillSelect
                label="Page"
                icon={<span className="text-sm font-normal">Page</span>}
                value={h.path}
                onChange={(v) => (setPath(v), setLayer(''))}
                options={(h.pages.some((p) => p.path === h.path) ? h.pages : [{ path: h.path, clicks: 0, views: 0 }, ...h.pages]).map((p) => ({
                  id: p.path,
                  label: p.path,
                  hint: `${p.clicks.toLocaleString()} ${p.clicks === 1 ? 'click' : 'clicks'}`,
                }))}
              />
            )}
            <div className="flex rounded-[8px] bg-[var(--neutral-3)] p-0.5" role="group" aria-label="Screen size">
              {(
                [
                  ['desktop', Monitor, 'Desktop'],
                  ['tablet', Tablet, 'Tablet'],
                  ['mobile', Smartphone, 'Mobile'],
                ] as const
              ).map(([id, Icon, label]) => (
                <button key={id} onClick={() => (setBucket(id), setLayer(''))} aria-pressed={bucket === id} title={label} className={`flex h-7 items-center gap-1.5 rounded-[6px] px-2.5 text-sm transition-colors ${bucket === id ? 'bg-raised text-fg-1 shadow-xs' : 'text-fg-3 hover-fine:text-fg-1'}`}>
                  <Icon className="size-3.5" />
                  <span className="hidden sm:inline">{label}</span>
                </button>
              ))}
            </div>
            <PillSelect label="Range" value={days} onChange={setDays} options={RANGES} />
            {!!h?.layers?.length && (
              <PillSelect label="Layer" value={layer} onChange={setLayer} options={[{ id: '', label: 'The page' }, ...h.layers.map((l) => ({ id: l.selector, label: `Dialog: ${friendly(l.selector)}`, hint: `${l.n.toLocaleString()}` }))]} />
            )}
          </div>

          <div className={`${COLUMN} pt-4`}>
            {r.error && <ErrorNote error={r.error} onRetry={r.reload} />}
            {!h && !r.error && <Loading label="Loading heatmaps" />}
            {h && !h.pages.length && (
              <EmptyState art="activity" title="No pages yet" body="Pages show up here once people visit them with the script on. Then pick one to see its heat." footer={project.role !== 'viewer' && <SendToAgent projectId={project.id} feature="heatmaps" />} />
            )}
            {h && h.pages.length > 0 && h.points && <Board project={project} h={h} view={view} onView={setView} bucket={bucket} />}
          </div>
        </>
      )}
    </div>
  )
}

/* ── the board: one card, like a field instrument ───────── */

type View = 'clicks' | 'elements' | 'scroll' | 'attention'
/** scroll and attention are bands down the page, not points */
const bands = (v: View) => v === 'scroll' || v === 'attention'
type Spot = { x: number; y: number } // x 0..1 of the page width, y in page px
type Box = Element_ & { x: number; y: number; w: number; h: number }

const FAINT = 0.3 // heat below this is not drawn
const ORANGE = 'oklch(0.72 0.16 50)'

// deep blue, teal, green, yellow, orange, red: the field reads like a thermal image
const STOPS: [number, [number, number, number]][] = [
  [0, [38, 56, 140]],
  [0.25, [28, 146, 172]],
  [0.45, [64, 180, 96]],
  [0.65, [240, 202, 64]],
  [0.82, [246, 132, 44]],
  [1, [224, 52, 52]],
]
const ramp = (t: number): [number, number, number] => {
  const v = Math.max(0, Math.min(1, t))
  for (let i = 1; i < STOPS.length; i++) {
    if (v <= STOPS[i][0]) {
      const [a, ca] = STOPS[i - 1]
      const [b, cb] = STOPS[i]
      const f = (v - a) / (b - a)
      return [0, 1, 2].map((k) => Math.round(ca[k] + (cb[k] - ca[k]) * f)) as [number, number, number]
    }
  }
  return STOPS[STOPS.length - 1][1]
}
const rampCss = (dir: string) => `linear-gradient(${dir}, ${STOPS.map(([t, c]) => `rgb(${c.join(' ')}) ${t * 100}%`).join(', ')})`
const pct = (v: number) => `${Math.round(v * 100)}%`

function Board({ project, h, view, onView, bucket }: { project: Project; h: Heat; view: View; onView: (v: View) => void; bucket: string }) {
  const reach = h.reach ?? []
  const points = h.points ?? []
  const clicks = h.clicks ?? 0
  const views = h.views ?? 0
  const max = Math.max(1, ...points.map((p) => p.n))
  // the share the most clicked elements take, counted the same way as the list below (by element,
  // not by grid cell: a button spans many cells, so cells made the top element look bigger than all)
  const topN = Math.min(5, (h.elements ?? []).length)
  const hotShare = clicks ? (h.elements ?? []).slice(0, topN).reduce((a, e) => a + e.n, 0) / clicks : 0
  const [hover, setHover] = useState<Spot | null>(null)
  const [pinned, setPinned] = useState<Spot | null>(null)
  const [boxes, setBoxes] = useState<Box[]>([])
  const [pageSize, setPageSize] = useState({ w: WIDTH[bucket], h: Math.max(1200, h.doc_height ?? 0) })
  const [doc, setDoc] = useState<Document | null>(null)
  const jump = useRef<(y: number) => void>(() => {})
  useEffect(() => setPinned(null), [h.path, bucket, view])

  // nothing pointed at: the hottest spot speaks for the page
  const top = points[0]
  const spot = pinned ?? hover ?? (top ? { x: top.x, y: top.y + 4 } : null)

  const stats: [typeof Flame, string, string, string][] = [
    [MousePointerClick, 'Clicks', clicks.toLocaleString(), `from ${views.toLocaleString()} page views`],
    [Users, 'Per visit', views ? (clicks / views).toFixed(1) : '0', 'clicks in an average view'],
    [Flame, topN === 1 ? 'Top element' : `Top ${topN || 5} elements`, pct(hotShare), 'of clicks land on them'],
    [ArrowDownToLine, 'Read to the end', pct(reach[20] ?? 0), `${pct(reach[10] ?? 0)} read half`],
  ]

  return (
    <div className="flex flex-col gap-4">
      <section className={`overflow-hidden rounded-[16px] ${PANEL}`}>
        <header className="flex flex-wrap items-start justify-between gap-3 px-5 pt-4 pb-4">
          <div className="min-w-0">
            <h2 className="text-lg font-medium tracking-[-0.01em] text-fg-1">{view === 'clicks' ? 'Click heat' : view === 'elements' ? 'Most clicked' : view === 'scroll' ? 'Scroll depth' : 'Attention'}</h2>
            <p className="mt-0.5 flex min-w-0 items-center gap-1.5 text-sm text-fg-3">
              <span className="truncate font-mono text-[12px] text-fg-2">{h.path}</span>
              <span aria-hidden>·</span>
              {h.backdrop ? (
                <button onClick={() => navigate(`/p/${project.id}/replays/${h.backdrop!.session_id}`)} className="shrink-0 hover-fine:text-fg-1 hover-fine:underline">
                  Drawn on a recording
                </button>
              ) : (
                <span className="shrink-0">No recording yet, shown on a grid</span>
              )}
            </p>
          </div>
          <IconToggle<View>
            value={view}
            onChange={onView}
            items={[
              { id: 'clicks', label: 'Clicks' },
              { id: 'elements', label: 'Elements' },
              { id: 'scroll', label: 'Scroll' },
              { id: 'attention', label: 'Attention' },
            ]}
          />
        </header>

        <dl className="grid grid-cols-2 border-y border-[var(--neutral-5)] sm:grid-cols-4">
          {stats.map(([Icon, k, v, note], i) => (
            <div key={k} className={`px-5 py-4 ${i % 2 ? 'border-l border-[var(--neutral-5)]' : ''} ${i === 2 ? 'max-sm:border-t sm:border-l sm:border-[var(--neutral-5)]' : ''} ${i === 3 ? 'max-sm:border-t' : ''}`}>
              <dt className="flex items-center gap-1.5 text-sm text-fg-3">
                <Icon className="size-3.5 text-fg-4" strokeWidth={1.75} />
                {k}
              </dt>
              <dd className="tabular mt-1.5 text-[28px] leading-8 font-medium tracking-[-0.02em] text-fg-1">{v}</dd>
              <dd className="mt-1 text-xs text-fg-4">{note}</dd>
            </div>
          ))}
        </dl>

        <div className="grid lg:grid-cols-[minmax(0,1fr)_300px]">
          <div className="min-w-0 px-5 pt-4 pb-5">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <p className="text-sm text-fg-3">{view === 'scroll' ? 'Hover to see how many got this far' : view === 'attention' ? (h.attention ? 'Hover to see how long people looked here' : 'Sites on script 0.4.1 or later send attention') : 'Hover to inspect, click to pin'}</p>
              <span className="flex items-center gap-2 text-xs text-fg-4">
                {view === 'scroll' ? 'Few' : view === 'attention' ? 'Glanced' : 'Cool'}
                <span aria-hidden className="h-1.5 w-28 rounded-full" style={{ background: rampCss('90deg') }} />
                {view === 'scroll' ? 'Everyone' : view === 'attention' ? 'Read' : 'Hot'}
              </span>
            </div>
            <Field
              project={project}
              h={h}
              view={view}
              bucket={bucket}
              max={max}
              spot={spot}
              live={!!(pinned ?? hover)}
              pinned={pinned}
              onHover={setHover}
              onPin={(s) => setPinned((p) => (p && s && Math.abs(p.y - s.y) < 4 && Math.abs(p.x - s.x) < 0.005 ? null : s))}
              onBoxes={setBoxes}
              onPage={setPageSize}
              onDoc={setDoc}
              jumpRef={jump}
            />
          </div>
          <Side
            h={h}
            view={view}
            spot={spot}
            pinned={!!pinned}
            max={max}
            page={pageSize}
            doc={doc}
            boxes={boxes}
            onPick={(b) => {
              const s = { x: (b.x + b.w / 2) / pageSize.w, y: b.y + b.h / 2 }
              setPinned(s)
              jump.current(s.y)
            }}
            onUnpin={() => setPinned(null)}
          />
        </div>
      </section>
      {!bands(view) && <Week when={h.when} timezone={h.timezone} />}
    </div>
  )
}

/* ── the field: the page, the heat, the crosshair ───────── */

function Field({
  project,
  h,
  view,
  bucket,
  max,
  spot,
  live,
  pinned,
  onHover,
  onPin,
  onBoxes,
  onPage,
  onDoc,
  jumpRef,
}: {
  project: Project
  h: Heat
  view: View
  bucket: string
  max: number
  spot: Spot | null
  live: boolean
  pinned: Spot | null
  onHover: (s: Spot | null) => void
  onPin: (s: Spot | null) => void
  onBoxes: (b: Box[]) => void
  onPage: (p: { w: number; h: number }) => void
  onDoc: (d: Document | null) => void
  jumpRef: { current: (y: number) => void }
}) {
  const box = useRef<HTMLDivElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  const host = useRef<HTMLDivElement>(null)
  const heat = useRef<HTMLCanvasElement>(null)
  const [width, setWidth] = useState(800)
  const [page, setPage] = useState<{ w: number; h: number } | null>(null)
  const [backdrop, setBackdrop] = useState<'none' | 'loading' | 'ready'>(h.backdrop ? 'loading' : 'none')
  const [boxes, setBoxes] = useState<Box[]>([])
  const rep = useRef<Replayer | null>(null)

  // the stage follows the column's width
  useEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(() => setWidth(el.clientWidth))
    ro.observe(el)
    setWidth(el.clientWidth)
    return () => ro.disconnect()
  }, [])

  // the backdrop: a recording's first full picture of this page, opened to its full height
  useEffect(() => {
    const b = h.backdrop
    if (!b || !host.current) {
      setBackdrop('none')
      setPage(null)
      onDoc(null)
      return
    }
    let alive = true
    setBackdrop('loading')
    host.current.innerHTML = ''
    api<{ type: number; timestamp: number; data: any }[]>(`/api/projects/${project.id}/replays/${b.session_id}/chunks/${b.file}`)
      .then((events) => {
        if (!alive || !host.current) return
        const sorted = events.sort((a, c) => a.timestamp - c.timestamp)
        const snap = sorted.findIndex((e) => e.type === 2)
        if (snap < 0) return setBackdrop('none')
        const p = new Replayer(sorted.slice(0, snap + 1) as never, { root: host.current, showWarning: false, UNSAFE_replayCanvas: false, mouseTail: false })
        rep.current = p
        p.pause(sorted[snap].timestamp - sorted[0].timestamp + 1)
        // give the frame a moment to lay out, then open it to the page's full height
        setTimeout(() => {
          if (!alive) return
          const doc = p.iframe.contentDocument
          const w = Number(p.iframe.getAttribute('width')) || WIDTH[bucket]
          const full = Math.max(doc?.documentElement.scrollHeight ?? 0, doc?.body?.scrollHeight ?? 0, Number(p.iframe.getAttribute('height')) || 800)
          p.iframe.style.height = `${full}px`
          p.iframe.setAttribute('height', String(full))
          p.wrapper.style.pointerEvents = 'none'
          setPage({ w, h: full })
          onDoc(doc)
          setBackdrop('ready')
        }, 350)
      })
      .catch(() => alive && setBackdrop('none'))
    return () => {
      alive = false
      rep.current?.destroy()
      rep.current = null
    }
  }, [h.backdrop?.session_id, h.backdrop?.file, project.id, bucket])

  const pageW = page?.w ?? WIDTH[bucket]
  const pageH = page?.h ?? Math.max(1200, h.doc_height ?? 0)
  const scale = width / pageW
  const H = pageH * scale
  useEffect(() => onPage({ w: pageW, h: pageH }), [pageW, pageH])

  // scroll the field so a pinned spot is in view
  jumpRef.current = (y: number) => {
    const el = box.current
    if (el) el.scrollTo({ top: Math.max(0, y * scale - el.clientHeight / 2), behavior: 'smooth' })
  }

  // the most clicked elements, measured inside the backdrop; without one (or when the page has
  // changed since), drawn around where their clicks landed
  useEffect(() => {
    if (backdrop === 'loading') return
    const doc = backdrop === 'ready' ? rep.current?.iframe.contentDocument : null
    const out: Box[] = []
    for (const e of (h.elements ?? []).slice(0, 12)) {
      let b: Box | null = null
      try {
        const el = doc?.querySelector(e.selector)
        const r = el?.getBoundingClientRect()
        if (r && r.width && r.height) b = { ...e, x: r.left, y: r.top + (doc!.documentElement.scrollTop || 0), w: r.width, h: r.height }
      } catch {
        /* a selector this browser cannot read */
      }
      b ??= clickBox(e, pageW)
      if (b) out.push(b)
    }
    setBoxes(out)
    onBoxes(out)
  }, [backdrop, h.elements, pageW])

  // the heat: intensity in alpha first, then coloured through the ramp
  useEffect(() => {
    const c = heat.current
    if (!c) return
    const dpr = Math.min(2, devicePixelRatio || 1)
    c.width = Math.round(width * dpr)
    c.height = Math.round(H * dpr)
    const ctx = c.getContext('2d')!
    ctx.clearRect(0, 0, c.width, c.height)
    if (view !== 'clicks') return
    const pts = h.points ?? []
    if (!pts.length) return
    const r = Math.max(30, 64 * scale) * dpr
    for (const p of pts) {
      const x = p.x * width * dpr
      const y = (p.y + 4) * scale * dpr
      const g = ctx.createRadialGradient(x, y, 0, x, y, r)
      const a = Math.min(1, 0.18 + (0.82 * p.n) / max)
      g.addColorStop(0, `rgba(0,0,0,${a})`)
      g.addColorStop(0.35, `rgba(0,0,0,${a * 0.6})`)
      g.addColorStop(0.7, `rgba(0,0,0,${a * 0.18})`)
      g.addColorStop(1, 'rgba(0,0,0,0)')
      ctx.fillStyle = g
      ctx.fillRect(x - r, y - r, r * 2, r * 2)
    }
    const img = ctx.getImageData(0, 0, c.width, c.height)
    const d = img.data
    for (let i = 3; i < d.length; i += 4) {
      const a = d[i] / 255
      // the faint fringe is dropped so only real hot spots show
      if (a < FAINT) {
        d[i] = 0
        continue
      }
      const [R, G, B] = ramp(a)
      d[i - 3] = R
      d[i - 2] = G
      d[i - 1] = B
      // a short soft edge just above the cut, so spots never end in a hard ring
      const f = Math.min(1, (a - FAINT) / 0.12)
      d[i] = Math.round(f * f * (3 - 2 * f) * 220)
    }
    ctx.putImageData(img, 0, 0)
  }, [h.points, width, H, scale, view, max])

  const at = (e: { clientX: number; clientY: number }): Spot | null => {
    const r = inner.current?.getBoundingClientRect()
    if (!r) return null
    const x = (e.clientX - r.left) / r.width
    const y = (e.clientY - r.top) / scale
    return x >= 0 && x <= 1 && y >= 0 && y <= pageH ? { x, y } : null
  }

  const reach = h.reach ?? []
  const sx = spot ? spot.x * width : 0
  const sy = spot ? spot.y * scale : 0
  return (
    <div className="flex gap-2.5">
      <div ref={box} className="relative max-h-[68vh] min-w-0 flex-1 overflow-x-hidden overflow-y-auto rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)] [scrollbar-width:thin]">
        <div
          ref={inner}
          className={`relative ${bands(view) ? 'cursor-row-resize' : 'cursor-crosshair'}`}
          style={{ height: H }}
          onPointerMove={(e) => onHover(at(e))}
          onPointerLeave={() => onHover(null)}
          onClick={(e) => onPin(at(e))}
        >
          {/* the page, or a quiet grid */}
          {backdrop === 'none' && !h.layout && <div aria-hidden className="absolute inset-0 [background-image:linear-gradient(var(--neutral-4)_1px,transparent_1px),linear-gradient(90deg,var(--neutral-4)_1px,transparent_1px)] [background-size:40px_40px]" />}
          {backdrop === 'none' && h.layout && <Wireframe layout={h.layout} scale={width / Math.max(1, h.layout.width || pageW)} />}
          <div className="pointer-events-none absolute top-0 left-0 origin-top-left" style={{ width: pageW, height: pageH, transform: `scale(${scale})`, opacity: backdrop === 'ready' ? 1 : 0, transition: 'opacity 300ms ease' }}>
            <div ref={host} className="heat-host" />
          </div>
          {backdrop === 'ready' && view === 'clicks' && <div aria-hidden className="pointer-events-none absolute inset-0 bg-[oklch(0.16_0.02_260/0.42)]" />}
          {backdrop === 'ready' && view === 'elements' && <div aria-hidden className="pointer-events-none absolute inset-0 bg-[oklch(0.16_0.02_260/0.18)]" />}
          <canvas ref={heat} aria-hidden className="pointer-events-none absolute top-0 left-0" style={{ width, height: H }} />

          {view === 'elements' &&
            boxes.map((b, i) => (
              <motion.div
                key={b.selector}
                initial={{ opacity: 0, scale: 0.98 }}
                animate={{ opacity: 1, scale: 1 }}
                transition={{ duration: 0.3, ease: EASE, delay: i * 0.04 }}
                className="pointer-events-none absolute rounded-[6px] border-2"
                style={{ left: b.x * scale, top: b.y * scale, width: b.w * scale, height: b.h * scale, borderColor: `rgb(${ramp(b.n / boxes[0].n).join(' ')})`, backgroundColor: `rgb(${ramp(b.n / boxes[0].n).join(' ')} / 0.14)` }}
              >
                <span className="tabular absolute -top-2.5 -left-2.5 flex size-5 items-center justify-center rounded-full text-[11px] font-medium text-white shadow" style={{ backgroundColor: `rgb(${ramp(b.n / boxes[0].n).join(' ')})` }}>
                  {i + 1}
                </span>
              </motion.div>
            ))}

          {view === 'attention' && h.attention && (
            <div aria-hidden className="pointer-events-none absolute inset-0">
              {h.attention.map((sec, i) => {
                const v = sec / Math.max(1, ...h.attention!)
                return <div key={i} className="absolute inset-x-0" style={{ top: (i / 20) * H, height: H / 20 + 1, backgroundColor: `rgb(${ramp(v).join(' ')} / ${0.12 + v * 0.34})` }} />
              })}
            </div>
          )}
          {view === 'scroll' && (
            <div aria-hidden className="pointer-events-none absolute inset-0">
              {reach.slice(0, 20).map((v, i) => (
                <div key={i} className="absolute inset-x-0" style={{ top: (i / 20) * H, height: H / 20 + 1, backgroundColor: `rgb(${ramp(v).join(' ')} / ${0.16 + v * 0.26})` }} />
              ))}
              {[0.75, 0.5, 0.25].map((t) => {
                const i = reach.findIndex((v) => v < t)
                if (i < 0) return null
                return (
                  <div key={t} className="absolute inset-x-0 border-t border-dashed border-white/80" style={{ top: (i / 20) * H }}>
                    <span className="tabular absolute top-1.5 left-3 rounded-full bg-[oklch(0.2_0.01_260/0.85)] px-2 py-0.5 text-xs text-white shadow backdrop-blur-sm">{Math.round(t * 100)}% read this far</span>
                  </div>
                )
              })}
            </div>
          )}

          {/* the crosshair, and the pin */}
          {spot && live && (
            <div aria-hidden className="pointer-events-none absolute inset-0">
              <div className="absolute inset-x-0 h-px bg-white shadow-[0_0_0_0.5px_oklch(0_0_0/0.25)]" style={{ top: sy }} />
              {!bands(view) && <div className="absolute inset-y-0 w-px bg-white shadow-[0_0_0_0.5px_oklch(0_0_0/0.25)]" style={{ left: sx }} />}
              {!bands(view) && <span className="absolute size-3 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-white bg-[var(--neutral-12)] shadow" style={{ left: sx, top: sy }} />}
            </div>
          )}
          {pinned && (
            <span aria-hidden className="pointer-events-none absolute flex size-6 -translate-x-1/2 -translate-y-[calc(100%+6px)] items-center justify-center rounded-full bg-[var(--neutral-12)] text-[var(--neutral-1)] shadow-md" style={{ left: pinned.x * width, top: pinned.y * scale }}>
              <Pin className="size-3" />
            </span>
          )}

          {backdrop === 'loading' && (
            <div className="absolute inset-x-0 top-10 flex">
              <Loading size="inline" label="Drawing the page" />
            </div>
          )}
        </div>
      </div>
      {/* the scale, beside the field */}
      <span aria-hidden className="w-2 shrink-0 rounded-full" style={{ background: rampCss('0deg') }} />
    </div>
  )
}

/* ── the side panel: what is selected, then the hotspots ── */

/** a box around where an element's clicks landed, padded so a button-sized target reads as one */
function clickBox(e: Element_, pageW: number): Box | null {
  if (e.x0 == null || e.x1 == null || e.y0 == null || e.y1 == null) return null
  const pad = 10
  const x = e.x0 * pageW - pad
  const y = e.y0 - pad
  const w = Math.max(32, (e.x1 - e.x0) * pageW + pad * 2)
  const hh = Math.max(24, e.y1 - e.y0 + pad * 2)
  return { ...e, x, y, w, h: hh }
}

/** the element at a spot, with the same click counts the hotspots list shows. The recording is
 *  asked first; when it has no match (or there is no recording) the element whose clicks landed
 *  there answers, so "on this element" never reads 0 beside a hot spot. */
function describe(spot: Spot, doc: Document | null, h: Heat, pageW: number): (Element_ & { name: string }) | null {
  const list = h.elements ?? []
  let dom: Element | null = null
  try {
    dom = doc?.elementFromPoint(spot.x * pageW, spot.y) ?? null
  } catch {
    dom = null
  }
  if (dom) {
    for (const e of list) {
      try {
        if (dom.closest(e.selector)) return { ...e, name: nameOf(e, list) }
      } catch {
        /* a selector this browser cannot read */
      }
    }
  }
  const px = spot.x * pageW
  let best: { e: Element_; area: number } | null = null
  let nearest: { e: Element_; d: number } | null = null
  for (const e of list) {
    const b = clickBox(e, pageW)
    if (!b) continue
    if (px >= b.x && px <= b.x + b.w && spot.y >= b.y && spot.y <= b.y + b.h) {
      const area = b.w * b.h
      if (!best || area < best.area) best = { e, area }
    }
    const d = Math.hypot(px - (b.x + b.w / 2), spot.y - (b.y + b.h / 2))
    if (d <= 48 && (!nearest || d < nearest.d)) nearest = { e, d }
  }
  const hit = best?.e ?? nearest?.e
  if (hit) return { ...hit, name: nameOf(hit, list) }
  if (!dom) return null
  const tag = dom.tagName.toLowerCase()
  const cls = typeof dom.className === 'string' && dom.className.trim() ? `.${dom.className.trim().split(/\s+/)[0]}` : ''
  return { selector: `${tag}${cls}`, n: 0, name: friendly(`${tag}${cls}`) }
}

function Side({
  h,
  view,
  spot,
  pinned,
  max,
  page,
  doc,
  boxes,
  onPick,
  onUnpin,
}: {
  h: Heat
  view: View
  spot: Spot | null
  pinned: boolean
  max: number
  page: { w: number; h: number }
  doc: Document | null
  boxes: Box[]
  onPick: (b: Box) => void
  onUnpin: () => void
}) {
  const reach = h.reach ?? []
  const clicks = Math.max(1, h.clicks ?? 0)
  const pts = h.points ?? []
  // clicks within 24 px of the spot, in page pixels
  const near = spot ? pts.reduce((a, p) => (Math.hypot((p.x - spot.x) * page.w, p.y + 4 - spot.y) <= 24 ? a + p.n : a), 0) : 0
  const intensity = Math.min(1, near / max)
  const depth = spot ? Math.max(0, Math.min(1, spot.y / page.h)) : 0
  const reached = reach[Math.min(20, Math.floor(depth * 20))] ?? 0
  const looked = h.attention?.[Math.min(19, Math.floor(depth * 20))] ?? 0
  const el = useMemo(() => (spot ? describe(spot, doc, h, page.w) : null), [spot?.x, spot?.y, doc, page.w, h])
  const list = h.elements ?? []
  const lead = list[0]?.n ?? 1

  return (
    <aside className="flex min-w-0 flex-col border-t border-[var(--neutral-5)] bg-[color-mix(in_oklab,var(--neutral-2)_60%,var(--panel))] lg:border-t-0 lg:border-l">
      <div className="px-5 pt-4 pb-4">
        <div className="flex items-center justify-between">
          <p className="text-sm text-fg-3">{pinned ? 'Pinned' : 'Selected'}</p>
          {pinned && (
            <button onClick={onUnpin} className="text-xs text-fg-3 hover-fine:text-fg-1">
              Unpin
            </button>
          )}
        </div>
        <p className="mt-0.5 truncate text-md font-medium text-fg-1">{spot ? (bands(view) ? `${pct(depth)} down the page` : el?.name ?? `${Math.round(spot.y)} px down`) : 'Nothing yet'}</p>

        {view === 'attention' ? (
          <>
            <div className="mt-4 flex items-center justify-between text-sm text-fg-3">
              Time on screen here
              <span className="tabular text-fg-1">{looked.toFixed(looked < 10 ? 1 : 0)} s</span>
            </div>
            <Meter v={looked / Math.max(1, ...(h.attention ?? [1]))} />
            <p className="mt-2 text-xs text-fg-4">On average, over {(h.attention_views ?? 0).toLocaleString()} {h.attention_views === 1 ? 'view' : 'views'}.</p>
          </>
        ) : view === 'scroll' ? (
          <>
            <div className="mt-4 flex items-center justify-between text-sm text-fg-3">
              Reached here
              <span className="tabular text-fg-1">{pct(reached)}</span>
            </div>
            <Meter v={reached} />
          </>
        ) : (
          <>
            <div className="mt-4 flex items-center justify-between text-sm text-fg-3">
              Intensity
              <span className="tabular text-fg-1">{pct(intensity)}</span>
            </div>
            <Meter v={intensity} />
          </>
        )}

        <div className="mt-4 grid grid-cols-2 gap-2">
          {(view === 'scroll'
            ? [
                ['Views', (h.views ?? 0).toLocaleString()],
                ['Got here', Math.round(reached * (h.views ?? 0)).toLocaleString()],
                ['Depth', pct(depth)],
                ['Left before', pct(1 - reached)],
              ]
            : [
                ['Clicks here', near.toLocaleString()],
                ['Of all clicks', pct(near / clicks)],
                ['On this element', (el?.n ?? 0).toLocaleString()],
                ['Read this far', pct(reached)],
              ]
          ).map(([k, v]) => (
            <div key={k} className="rounded-[10px] bg-panel px-3 py-2.5 shadow-[0_0_0_1px_var(--neutral-5)]">
              <p className="text-xs text-fg-4">{k}</p>
              <p className="tabular mt-0.5 text-md font-medium text-fg-1">{v}</p>
            </div>
          ))}
        </div>
      </div>

      <div className="mx-5 h-px bg-[var(--neutral-5)]" />
      <div className="flex min-h-0 flex-1 flex-col px-2 pt-3 pb-3">
        <p className="px-3 pb-1.5 text-sm text-fg-3">{view === 'scroll' ? 'Milestones' : 'Hotspots'}</p>
        {view === 'scroll' ? (
          <ol>
            {[0.25, 0.5, 0.75, 1].map((d) => {
              const v = reach[Math.round(d * 20)] ?? 0
              return (
                <li key={d} className="flex items-center gap-3 rounded-[8px] px-3 py-2 text-sm">
                  <span className="size-2.5 shrink-0 rounded-[3px]" style={{ backgroundColor: `rgb(${ramp(v).join(' ')})` }} />
                  <span className="flex-1 text-fg-2">{d === 1 ? 'The end' : `${d * 100}% down`}</span>
                  <span className="tabular text-fg-1">{pct(v)}</span>
                </li>
              )
            })}
          </ol>
        ) : list.length ? (
          <ol className="min-h-0 flex-1 overflow-y-auto">
            {list.slice(0, view === 'elements' ? 12 : 6).map((e, i) => {
              const b = boxes.find((x) => x.selector === e.selector)
              return (
                <li key={e.selector}>
                  <button
                    disabled={!b}
                    onClick={() => b && onPick(b)}
                    className="flex w-full items-center gap-3 rounded-[8px] px-3 py-2 text-left text-sm transition-colors enabled:hover-fine:bg-hover"
                  >
                    <span className="tabular w-3 shrink-0 text-xs text-fg-4">{i + 1}</span>
                    <span className="size-2.5 shrink-0 rounded-[3px]" style={{ backgroundColor: `rgb(${ramp(e.n / lead).join(' ')})` }} />
                    <span className="min-w-0 flex-1 truncate text-fg-1" title={e.selector}>
                      {nameOf(e, list)}
                    </span>
                    <span className="tabular text-fg-2">{pct(e.n / clicks)}</span>
                  </button>
                </li>
              )
            })}
          </ol>
        ) : (
          <EmptyState size="inline" art="search" title="No elements yet" body="Clicked buttons and links rank here." />
        )}
      </div>
    </aside>
  )
}

function Meter({ v }: { v: number }) {
  return (
    <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-[var(--neutral-4)]">
      <div className="h-full rounded-full transition-[width] duration-300 ease-out" style={{ width: pct(v), backgroundColor: `rgb(${ramp(v).join(' ')})` }} />
    </div>
  )
}

/* ── the week: when people clicked, day by hour ─────────── */

const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun']

function Week({ when, timezone }: { when?: number[][]; timezone?: string }) {
  const grid = when?.length === 7 ? when : DAYS.map(() => new Array(24).fill(0))
  const all = grid.flat()
  const top = Math.max(0, ...all)
  const total = all.reduce((a, n) => a + n, 0)
  let best = { d: 0, hr: 0, n: 0 }
  grid.forEach((row, d) => row.forEach((n, hr) => n > best.n && (best = { d, hr, n })))
  const byDay = grid.map((row) => row.reduce((a, n) => a + n, 0))
  const step = (n: number) => (n === 0 ? 0 : Math.min(4, 1 + Math.floor((n / Math.max(1, top)) * 3.999)))
  const tone = ['var(--neutral-3)', `color-mix(in oklab, ${ORANGE} 28%, var(--neutral-3))`, `color-mix(in oklab, ${ORANGE} 52%, var(--neutral-3))`, `color-mix(in oklab, ${ORANGE} 78%, var(--neutral-3))`, ORANGE]
  return (
    <section className={`overflow-hidden rounded-[16px] ${PANEL}`}>
      <header className="flex flex-wrap items-center justify-between gap-3 px-5 pt-4">
        <div>
          <h2 className="text-md font-medium text-fg-1">When people click</h2>
          <p className="mt-0.5 text-sm text-fg-3">Every click on this page by day and hour, in {zoneName(timezone)}</p>
        </div>
        <span className="flex items-center gap-1.5 text-xs text-fg-4">
          Less
          {tone.map((c, i) => (
            <span key={i} className="size-2.5 rounded-[3px]" style={{ backgroundColor: c }} />
          ))}
          More
        </span>
      </header>
      <div className="overflow-x-auto px-5 pt-4 pb-4 [scrollbar-width:thin]">
        <div className="grid min-w-[560px] grid-cols-[32px_repeat(24,minmax(0,1fr))] gap-[3px]">
          <span />
          {Array.from({ length: 24 }, (_, hr) => (
            <span key={hr} className="tabular text-[10px] leading-4 text-fg-4">
              {hr % 3 === 0 ? String(hr).padStart(2, '0') : ''}
            </span>
          ))}
          {grid.map((row, d) => (
            <div key={d} className="contents">
              <span className="flex h-[18px] items-center text-[11px] text-fg-4">{DAYS[d]}</span>
              {row.map((n, hr) => (
                <motion.span
                  key={hr}
                  title={`${DAYS[d]} ${String(hr).padStart(2, '0')}:00 · ${n.toLocaleString()} ${n === 1 ? 'click' : 'clicks'}`}
                  initial={{ opacity: 0, scale: 0.6 }}
                  animate={{ opacity: 1, scale: 1 }}
                  transition={{ duration: 0.3, ease: EASE, delay: (hr + d) * 0.008 }}
                  className="h-[18px] rounded-[4px]"
                  style={{ backgroundColor: tone[step(n)] }}
                />
              ))}
            </div>
          ))}
        </div>
      </div>
      <footer className="flex flex-wrap items-center gap-x-5 gap-y-1 border-t border-[var(--neutral-5)] px-5 py-3 text-sm text-fg-3">
        <span>
          <span className="tabular text-fg-1">{total.toLocaleString()}</span> clicks
        </span>
        {best.n > 0 && (
          <span>
            Busiest <span className="text-fg-1">{DAYS[best.d]} {String(best.hr).padStart(2, '0')}:00</span>
          </span>
        )}
        {total > 0 && (
          <span>
            Active on <span className="tabular text-fg-1">{byDay.filter(Boolean).length} of 7</span> days
          </span>
        )}
      </footer>
    </section>
  )
}

/** the page as the script saw it, as boxes only: headings and text as bars, buttons and fields as
 *  outlines, images as soft blocks. Enough to see what was clicked, with no content at all. */
function Wireframe({ layout, scale }: { layout: NonNullable<Heat['layout']>; scale: number }) {
  const look: Record<string, string> = {
    heading: 'bg-[var(--neutral-6)] rounded-[3px]',
    text: 'bg-[var(--neutral-4)] rounded-[3px]',
    link: 'bg-[var(--neutral-5)] rounded-[3px]',
    button: 'rounded-[6px] shadow-[inset_0_0_0_1.5px_var(--neutral-7)]',
    field: 'rounded-[6px] shadow-[inset_0_0_0_1px_var(--neutral-6)]',
    image: 'bg-[var(--neutral-3)] rounded-[6px]',
    block: 'shadow-[inset_0_0_0_1px_var(--neutral-4)] rounded-[8px]',
  }
  return (
    <div aria-hidden className="pointer-events-none absolute top-0 left-0 origin-top-left" style={{ width: layout.width, height: layout.height, transform: `scale(${scale})` }}>
      {layout.boxes.map((b, i) => (
        <div key={i} className={`absolute ${look[b.k] ?? look.block}`} style={{ left: b.x, top: b.y, width: b.w, height: b.k === 'text' || b.k === 'heading' ? Math.max(4, Math.min(b.h, b.k === 'heading' ? b.h * 0.7 : b.h)) : b.h }} />
      ))}
    </div>
  )
}
