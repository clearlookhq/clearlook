import { Editor as CohortEditor } from './Cohorts'
import { Button } from '@platform/ui/components/primitives'
import { navigate } from '../lib/router'
import { peopleOptions, useCohorts } from '../lib/cohorts'
import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Layers, X } from 'lucide-react'
import { pathsSpec, PATHS_DEFAULT, topRoute, type PathsDef } from '@platform/query'
import { PillSelect } from '@platform/ui/components/product'
import { useQuery, type Project } from '../lib/api'
import { PRESETS, rangeFor, type Preset } from '../lib/dates'
import { DateRange } from '../components/DateRange'
import { eventLabel } from '../lib/eventNames'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote } from '../components/ErrorNote'
import { DataTable } from '../components/DataTable'
import { PersonPanel } from '../components/PersonPanel'
import { AddRow, Group, Row, RowIcon } from '../components/Panel'
import { Loading } from '../components/Loading'

/* ─────────────────────────────────────────────────────────
 * PATHS (PRD 10, user paths)
 *   the question  on the right: made of pages or pages and
 *                 events, how many steps, a start or an end,
 *                 and steps to leave out
 *   the answer    one sentence (the most travelled route),
 *                 then the flow: a column per step, a bar per
 *                 page sized by visits, ribbons to where they
 *                 went next; the part of a bar that ended the
 *                 visit there is hatched
 *   people        click a bar: who was there at that step, in
 *                 a list under the chart (never a modal)
 *   motion        ribbons fade in 0.4s; hovering a bar lifts
 *                 its ribbons and quiets the rest, 0.15s
 * ───────────────────────────────────────────────────────── */

type Edge = { step: number; node: string; next: string; visits: number }
type Picked = { step: number; node: string }

const OTHER = '__other__'
const TOP = 6 // bars per column; the rest is "Other"
const NODE_W = 10
const H = 400
const GAP = 12
const EASE = [0.32, 0.72, 0, 1] as const

const nodeName = (n: string) => (n === OTHER ? 'Other' : n === '' ? 'Left' : n.startsWith('/') ? n : eventLabel(n))
const fmt = (n: number) => Math.round(n).toLocaleString()

export function PathsView({ project, switcher, saved, onDef }: { project: Project; switcher: ReactNode; saved?: Partial<PathsDef>; onDef?: (d: PathsDef) => void }) {
  const init = { ...PATHS_DEFAULT, ...saved }
  const [preset, setPreset] = useState<Preset>(init.preset)
  const [unit, setUnit] = useState<PathsDef['unit']>(init.unit)
  const [length, setLength] = useState(init.length)
  const [startAt, setStartAt] = useState(init.startAt)
  const [endAt, setEndAt] = useState(init.endAt)
  const [exclude, setExclude] = useState<string[]>(init.exclude)
  const [people, setPeople] = useState(init.people ?? '')
  const cohortList = useCohorts(project).data?.cohorts ?? []
  const [picked, setPicked] = useState<Picked | null>(null)
  const [person, setPerson] = useState<string | null>(null)
  const [peers, setPeers] = useState<string[]>([])

  const def: PathsDef = { preset, unit, length, startAt, endAt, exclude, people }
  const defKey = JSON.stringify(def)
  useEffect(() => onDef?.(def), [defKey])
  const range = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const { kind: _k, ...spec } = pathsSpec(def, range)
  const q = useQuery<Edge[][]>(project.id, { kind: 'paths', ...spec } as never)
  const edges = useMemo(() => (q.data?.[0] ?? []).map((e) => ({ ...e, step: Number(e.step), visits: Number(e.visits) })), [q.data])
  const flow = useMemo(() => layoutFlow(edges), [edges])
  const route = useMemo(() => topRoute(edges), [edges])

  // every page or event the answer saw, for the start, end and leave-out pickers
  const seen = useMemo(() => {
    const m = new Map<string, number>()
    for (const e of edges) m.set(e.node, (m.get(e.node) ?? 0) + e.visits)
    return [...m.entries()].sort((a, b) => b[1] - a[1]).map(([n]) => n)
  }, [edges])
  const nodeOptions = (extra: string) => [...new Set([extra, ...seen].filter(Boolean))].slice(0, 60).map((n) => ({ id: n, label: nodeName(n) }))

  const total = flow.columns[0]?.reduce((a, n) => a + n.visits, 0) ?? 0
  const sentence = !q.data
    ? ''
    : !edges.length
      ? 'No visits took a route in this range.'
      : endAt
        ? `Most visits that reached ${nodeName(endAt)} came through ${route.nodes.slice(0, -1).map(nodeName).join(', then ') || 'it directly'}.`
        : `Most visits ${startAt ? `from ${nodeName(startAt)}` : `start on ${nodeName(route.nodes[0])} and`} go on to ${route.nodes.slice(startAt ? 1 : 1).map(nodeName).join(', then ') || 'nowhere else'}.`
  const reset = () => setPicked(null)

  return (
    <div className="mx-auto grid w-full max-w-[1120px] gap-6 px-4 pt-8 pb-16 sm:px-8 lg:grid-cols-[minmax(0,1fr)_320px]">
      {/* the question */}
      <aside aria-label="Question" className="flex flex-col gap-3 lg:order-2 lg:sticky lg:top-4 lg:self-start">
        {switcher}
        <Group title="Path">
          <Row label="Made of">
            <PillSelect size="sm" align="end" label="Steps are made of" value={unit} onChange={(v) => (setUnit(v as PathsDef['unit']), reset())} options={[{ id: 'page', label: 'Pages' }, { id: 'event', label: 'Pages and events' }]} />
          </Row>
          <Row label="Steps">
            <PillSelect size="sm" align="end" label="Steps shown" value={length} onChange={(v) => (setLength(v), reset())} options={['3', '4', '5', '6', '7', '8', '10'].map((n) => ({ id: n, label: `${n} steps` }))} />
          </Row>
          <Row label="Start at">
            <PillSelect size="sm" align="end" label="Start at" value={startAt || 'visit'} onChange={(v) => (setStartAt(v === 'visit' ? '' : v), v !== 'visit' && setEndAt(''), reset())} options={[{ id: 'visit', label: 'Start of the visit' }, ...nodeOptions(startAt)]} />
          </Row>
          <Row label="People">
            <PillSelect size="sm" align="end" label="Only these people" value={people} onChange={(v) => (setPeople(v), reset())} options={peopleOptions(cohortList)} />
          </Row>
          <Row label="End at">
            <PillSelect size="sm" align="end" label="End at" value={endAt || 'any'} onChange={(v) => (setEndAt(v === 'any' ? '' : v), v !== 'any' && setStartAt(''), reset())} options={[{ id: 'any', label: 'Anywhere' }, ...nodeOptions(endAt)]} />
          </Row>
        </Group>
        <Group title="Leave out">
          {exclude.map((x, i) => (
            <div key={x} className="flex min-h-10 items-center gap-2 border-b border-[var(--neutral-5)] py-1.5 pr-1.5 pl-3 last:border-b-0">
              <PillSelect size="sm" label={`Left out ${i + 1}`} value={x} onChange={(v) => (setExclude(exclude.map((y, j) => (j === i ? v : y))), reset())} options={nodeOptions(x)} />
              <span className="flex-1" />
              <RowIcon label={`Stop leaving out ${nodeName(x)}`} onClick={() => (setExclude(exclude.filter((_, j) => j !== i)), reset())}>
                <X />
              </RowIcon>
            </div>
          ))}
          {exclude.length < 20 && seen.some((n) => !exclude.includes(n)) && (
            <AddRow onClick={() => (setExclude([...exclude, seen.find((n) => !exclude.includes(n) && n !== startAt && n !== endAt)!]), reset())}>Leave out a step</AddRow>
          )}
        </Group>
      </aside>

      {/* the answer */}
      <section className="min-w-0">
        <div className="flex min-h-9 flex-wrap items-center gap-2">
          <DateRange tz={project.timezone} value={preset} onChange={(v) => (setPreset(v), reset())} options={PRESETS.filter((p) => p.id !== '30m')} />
        </div>
        <p className="mt-6 text-xl text-pretty text-fg-1" aria-live="polite">
          {sentence || ' '}
        </p>
        <p className="mt-1 text-sm text-fg-4">
          {total ? `${fmt(total)} visits. ` : ''}Each visit counts once per step; a page reloaded in a row is one step. Click a bar to see who was there.
        </p>
        {q.error && <ErrorNote error={q.error} />}
        {q.loading && !q.data && <Loading label="Following visits" />}
        {q.data && !edges.length && (
          <div className="mt-8">
            <EmptyState art="funnel" title="No routes yet" body={startAt || endAt ? 'No visit reached that step in this range. Try a longer range or another step.' : 'Routes appear once visits have a few pages.'} />
          </div>
        )}
        {edges.length > 0 && <Flow flow={flow} anchoredEnd={!!endAt} picked={picked} onPick={(p) => setPicked((c) => (c && c.step === p.step && c.node === p.node ? null : p))} />}

        <AnimatePresence initial={false}>
          {picked && picked.node !== OTHER && (
            <Who key={`${picked.step}-${picked.node}`} project={project} spec={spec} picked={picked} onClose={reset} onOpen={(id, ids) => (setPerson(id), setPeers(ids))} />
          )}
        </AnimatePresence>
        <AnimatePresence>{person && <PersonPanel projectId={project.id} id={person} ids={peers} onMove={setPerson} tz={project.timezone} onClose={() => setPerson(null)} from="Paths" />}</AnimatePresence>
      </section>
    </div>
  )
}

/* ── the flow ─────────────────────────────────────────── */

type FlowNode = { step: number; node: string; visits: number; ended: number; y: number; h: number }
type FlowLink = { step: number; from: string; to: string; visits: number }
type FlowData = { columns: FlowNode[][]; links: FlowLink[] }

function layoutFlow(edges: Edge[]): FlowData {
  const steps = Math.max(0, ...edges.map((e) => e.step))
  const keep: Set<string>[] = []
  const columns: FlowNode[][] = []
  for (let s = 1; s <= steps; s++) {
    const m = new Map<string, number>()
    for (const e of edges) if (e.step === s) m.set(e.node, (m.get(e.node) ?? 0) + e.visits)
    const sorted = [...m.entries()].sort((a, b) => b[1] - a[1])
    keep[s] = new Set(sorted.slice(0, TOP).map(([n]) => n))
    const nodes: FlowNode[] = sorted.slice(0, TOP).map(([node, visits]) => ({ step: s, node, visits, ended: 0, y: 0, h: 0 }))
    const rest = sorted.slice(TOP).reduce((a, [, v]) => a + v, 0)
    if (rest > 0) nodes.push({ step: s, node: OTHER, visits: rest, ended: 0, y: 0, h: 0 })
    columns.push(nodes)
  }
  const bucket = (s: number, n: string) => (keep[s]?.has(n) ? n : OTHER)
  const lm = new Map<string, FlowLink>()
  for (const e of edges) {
    const from = bucket(e.step, e.node)
    const col = columns[e.step - 1]
    const fromNode = col?.find((x) => x.node === from)
    if (!e.next) {
      if (fromNode) fromNode.ended += e.visits
      continue
    }
    const to = bucket(e.step + 1, e.next)
    const k = `${e.step}|${from}|${to}`
    const l = lm.get(k) ?? { step: e.step, from, to, visits: 0 }
    l.visits += e.visits
    lm.set(k, l)
  }
  // heights: the fullest column fills the chart
  const max = Math.max(1, ...columns.map((c) => c.reduce((a, n) => a + n.visits, 0) + (c.length - 1) * 0))
  const most = Math.max(1, ...columns.map((c) => c.length))
  const scale = (H - (most - 1) * GAP) / max
  for (const c of columns) {
    let y = 0
    for (const n of c) {
      n.h = Math.max(3, n.visits * scale)
      n.y = y
      y += n.h + GAP
    }
  }
  return { columns, links: [...lm.values()].sort((a, b) => b.visits - a.visits) }
}

function Flow({ flow, anchoredEnd, picked, onPick }: { flow: FlowData; anchoredEnd: boolean; picked: Picked | null; onPick: (p: Picked) => void }) {
  const box = useRef<HTMLDivElement>(null)
  const [w, setW] = useState(0)
  const [hover, setHover] = useState<Picked | null>(null)
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setW(e.contentRect.width))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const cols = flow.columns.length
  const labelSpace = 150
  const x = (i: number) => (cols <= 1 ? 0 : (i * (w - NODE_W - labelSpace)) / (cols - 1))
  const height = Math.max(...flow.columns.map((c) => (c.length ? c[c.length - 1].y + c[c.length - 1].h : 0)), 40)
  const focus = hover ?? picked
  const nodeAt = (s: number, n: string) => flow.columns[s - 1]?.find((x) => x.node === n)

  // where each ribbon leaves and arrives: stacked down each bar, in the order of the other end
  const ribbons = useMemo(() => {
    const out: { l: FlowLink; y0: number; y1: number; t: number }[] = []
    const outOff = new Map<string, number>()
    const inOff = new Map<string, number>()
    const scale = (n: FlowNode) => (n.visits ? n.h / n.visits : 0)
    const ordered = [...flow.links].sort((a, b) => a.step - b.step || (nodeAt(a.step, a.from)?.y ?? 0) - (nodeAt(b.step, b.from)?.y ?? 0) || (nodeAt(a.step + 1, a.to)?.y ?? 0) - (nodeAt(b.step + 1, b.to)?.y ?? 0))
    for (const l of ordered) {
      const a = nodeAt(l.step, l.from)
      const b = nodeAt(l.step + 1, l.to)
      if (!a || !b) continue
      const t = l.visits * scale(a)
      const ka = `${l.step}|${l.from}`
      const kb = `${l.step + 1}|${l.to}`
      const y0 = a.y + (outOff.get(ka) ?? 0)
      const y1 = b.y + (inOff.get(kb) ?? 0)
      outOff.set(ka, (outOff.get(ka) ?? 0) + t)
      inOff.set(kb, (inOff.get(kb) ?? 0) + t)
      out.push({ l, y0, y1, t })
    }
    return out
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [flow])

  const lit = (l: FlowLink) => !focus || (l.step === focus.step && l.from === focus.node) || (l.step + 1 === focus.step && l.to === focus.node)

  return (
    <div ref={box} className="relative mt-8" onPointerLeave={() => setHover(null)}>
      {w > 0 && (
        <>
          <div className="relative mb-2 h-4 text-xs text-fg-4">
            {flow.columns.map((_, i) => (
              <span key={i} className="absolute" style={{ left: x(i) }}>
                {anchoredEnd ? (i === cols - 1 ? 'The end step' : `${cols - 1 - i} before`) : `Step ${i + 1}`}
              </span>
            ))}
          </div>
          <svg width={w} height={height} role="img" aria-label="Where visits went, step by step" className="overflow-visible">
            <defs>
              <pattern id="paths-hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
                <rect width="6" height="6" fill="var(--neutral-3)" />
                <line x1="0" y1="0" x2="0" y2="6" stroke="var(--neutral-6)" strokeWidth="2" />
              </pattern>
            </defs>
            <motion.g initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.4, ease: EASE }}>
              {ribbons.map(({ l, y0, y1, t }) => {
                const x0 = x(l.step - 1) + NODE_W
                const x1 = x(l.step)
                const m = (x0 + x1) / 2
                const d = `M${x0},${y0} C${m},${y0} ${m},${y1} ${x1},${y1} L${x1},${y1 + t} C${m},${y1 + t} ${m},${y0 + t} ${x0},${y0 + t} Z`
                return (
                  <path key={`${l.step}|${l.from}|${l.to}`} d={d} fill="var(--fg-1)" style={{ opacity: lit(l) ? (focus ? 0.2 : 0.08) : 0.03, transition: 'opacity 150ms ease' }}>
                    <title>{`${nodeName(l.from)} → ${nodeName(l.to)}: ${fmt(l.visits)} visits`}</title>
                  </path>
                )
              })}
            </motion.g>
            {flow.columns.map((c, i) =>
              c.map((n) => {
                const on = focus && focus.step === n.step && focus.node === n.node
                const endH = n.visits ? (n.ended / n.visits) * n.h : 0
                return (
                  <g
                    key={`${n.step}|${n.node}`}
                    onPointerEnter={() => setHover({ step: n.step, node: n.node })}
                    onClick={() => onPick({ step: n.step, node: n.node })}
                    className={n.node === OTHER ? '' : 'cursor-pointer'}
                    role={n.node === OTHER ? undefined : 'button'}
                    aria-label={`${nodeName(n.node)}, step ${n.step}: ${fmt(n.visits)} visits, ${fmt(n.ended)} left here`}
                  >
                    {/* the bar can be a few px tall: the press area covers the bar and its label, at least 24px high */}
                    <rect x={x(i) - 4} y={Math.min(n.y, n.y + Math.min(n.h / 2, 12) - 12)} width={NODE_W + 10 + Math.min(labelSpace, 170)} height={Math.max(n.h, Math.min(n.h / 2, 12) + 12 - Math.min(0, Math.min(n.h / 2, 12) - 12))} fill="transparent" />
                    <rect x={x(i)} y={n.y} width={NODE_W} height={Math.max(0, n.h - endH)} rx={3} fill={n.node === OTHER ? 'var(--neutral-7)' : 'var(--fg-2)'} />
                    {endH > 0.5 && <rect x={x(i)} y={n.y + n.h - endH} width={NODE_W} height={endH} rx={3} fill="url(#paths-hatch)" stroke="var(--neutral-6)" strokeWidth={0.5} />}
                    {on && <rect x={x(i) - 3} y={n.y - 3} width={NODE_W + 6} height={n.h + 6} rx={5} fill="none" stroke="var(--fg-1)" strokeWidth={1.5} />}
                    {n.h >= 9 && (
                      <text x={x(i) + NODE_W + 6} y={n.y + Math.min(n.h / 2, 12) + 4} className="fill-[var(--fg-1)] text-[12px]" style={{ paintOrder: 'stroke', stroke: 'var(--bg, var(--raised))', strokeWidth: 3 }}>
                        {truncate(nodeName(n.node), 22)} <tspan className="fill-[var(--fg-4)]">{fmt(n.visits)}</tspan>
                      </text>
                    )}
                  </g>
                )
              }),
            )}
          </svg>
          <div className="mt-3 flex items-center gap-4 text-xs text-fg-4">
            <span className="flex items-center gap-1.5">
              <span className="h-2.5 w-2.5 rounded-[2px] bg-[var(--fg-2)]" /> went on
            </span>
            <span className="flex items-center gap-1.5">
              <svg width="10" height="10" aria-hidden>
                <rect width="10" height="10" rx="2" fill="url(#paths-hatch)" stroke="var(--neutral-6)" />
              </svg>
              left the site here
            </span>
          </div>
        </>
      )}
    </div>
  )
}

const truncate = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + '…' : s)

/* ── who was there ────────────────────────────────────── */

function Who({ project, spec, picked, onClose, onOpen }: { project: Project; spec: Record<string, unknown>; picked: Picked; onClose: () => void; onOpen: (id: string, ids: string[]) => void }) {
  const q = useQuery<{ person: string; visits: number }[][]>(project.id, { kind: 'paths', ...spec, drillStep: picked.step, drillNode: picked.node } as never)
  const rows = q.data?.[0] ?? []
  const [saving, setSaving] = useState(false)
  const title = `Who was on ${nodeName(picked.node)} at step ${picked.step}`
  return (
    <motion.section
      aria-label={title}
      initial={{ opacity: 0, y: 8, filter: 'blur(4px)' }}
      animate={{ opacity: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.32, ease: EASE } }}
      exit={{ opacity: 0, y: 4, transition: { duration: 0.16, ease: [0.4, 0, 1, 1] } }}
      className="mt-8"
    >
      <div className="mb-2 flex items-center gap-2">
        <h2 className="flex-1 truncate text-md text-fg-1">{title}</h2>
        {project.role !== 'viewer' && rows.length > 0 && (
          <Button size="sm" leading={<Layers />} onClick={() => setSaving(true)}>
            Save as cohort
          </Button>
        )}
        <button onClick={onClose} aria-label="Close the list" className="hit press flex size-7 items-center justify-center rounded-[6px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
          <X className="size-4" />
        </button>
      </div>
      {q.error && <ErrorNote error={q.error} />}
      {q.loading && !q.data && <Loading label="Finding them" size="inline" />}
      {q.data && !rows.length && <EmptyState size="inline" art="search" title="Nobody here" body="No one was at this step." />}
      {rows.length > 0 && (
        <DataTable
          caption={title}
          maxHeight={420}
          rows={rows}
          rowKey={(r) => r.person}
          onRowClick={(r) => onOpen(r.person, rows.map((x) => x.person))}
          rowLabel={(r) => `Open ${r.person}`}
          columns={[
            { key: 'p', label: 'Person', width: '2fr', cell: (r) => <span className="truncate font-mono text-base text-fg-1">{r.person.length > 28 ? r.person.slice(0, 28) + '…' : r.person}</span> },
            { key: 'v', label: 'Visits there', cell: (r) => <span className="tabular-nums">{Number(r.visits).toLocaleString()}</span> },
          ]}
        />
      )}
      <CohortEditor open={saving} project={project} members={rows.map((r) => r.person)} onClose={() => setSaving(false)} onSaved={(c) => navigate(`/p/${project.id}/people?tab=cohorts&cohort=${c.id}`)} />
    </motion.section>
  )
}
