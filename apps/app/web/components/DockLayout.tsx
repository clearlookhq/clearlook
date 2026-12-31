import { AnimatePresence, LayoutGroup, motion } from 'motion/react'
import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { EyeOff, Maximize2, X } from 'lucide-react'

/* ─────────────────────────────────────────────────────────
 * DOCK LAYOUT: cards people arrange themselves
 *   model    rows of up to three groups; a group holds one card or
 *            several stacked as tabs; each group has a width share
 *   drag     press a card's title and move: a chip follows the
 *            pointer ("Sources · Drop to rearrange"), the source
 *            dims, the zone under the pointer tints:
 *              left / right   beside that group (same row)
 *              top / bottom   a new row above or below
 *              middle         stacked into it as a tab
 *   resize   the gap between two groups drags their widths
 *   card     maximise (Esc closes) and hide; hidden cards come
 *            back from the Customise menu, which also resets
 *   saved    per project in this browser
 *   small    under 1024 px everything is one column, no dragging
 * ───────────────────────────────────────────────────────── */

export type DockCard = { id: string; title: string; render: () => ReactNode }
type Group = { id: string; tabs: string[]; active: string; flex: number }
type Row = { id: string; groups: Group[] }
export type Layout = { rows: Row[]; hidden: string[] }
type Zone = 'left' | 'right' | 'top' | 'bottom' | 'center'

const EASE = [0.32, 0.72, 0, 1] as const
const MAX_PER_ROW = 3
let seq = 0
const uid = (p: string) => `${p}${Date.now().toString(36)}${(seq++).toString(36)}`

export function layoutFrom(rows: string[][]): Layout {
  return { rows: rows.map((r) => ({ id: uid('r'), groups: r.map((id) => ({ id: uid('g'), tabs: [id], active: id, flex: 1 })) })), hidden: [] }
}

/** keep a saved layout honest: drop unknown cards, add new ones at the end */
function reconcile(l: Layout, ids: string[], fallback: Layout): Layout {
  const known = new Set(ids)
  const seen = new Set<string>()
  const rows = l.rows
    .map((r) => ({
      ...r,
      groups: r.groups
        .map((g) => {
          const tabs = g.tabs.filter((t) => known.has(t) && !seen.has(t) && (seen.add(t), true))
          return { ...g, tabs, active: tabs.includes(g.active) ? g.active : tabs[0] }
        })
        .filter((g) => g.tabs.length),
    }))
    .filter((r) => r.groups.length)
  const hidden = l.hidden.filter((h) => known.has(h) && !seen.has(h) && (seen.add(h), true))
  const missing = ids.filter((i) => !seen.has(i))
  if (!rows.length && !hidden.length) return fallback
  for (const m of missing) rows.push({ id: uid('r'), groups: [{ id: uid('g'), tabs: [m], active: m, flex: 1 }] })
  return { rows, hidden }
}

function read(key: string): Layout | null {
  try {
    const v = localStorage.getItem(key)
    return v ? (JSON.parse(v) as Layout) : null
  } catch {
    return null
  }
}
function write(key: string, l: Layout | null) {
  try {
    if (l) localStorage.setItem(key, JSON.stringify(l))
    else localStorage.removeItem(key)
  } catch {
    /* private window: the layout just isn't kept */
  }
}

/** take a card out of wherever it is; empty groups and rows go */
function without(l: Layout, card: string): Layout {
  return {
    hidden: l.hidden.filter((h) => h !== card),
    rows: l.rows
      .map((r) => ({
        ...r,
        groups: r.groups
          .map((g) => {
            const tabs = g.tabs.filter((t) => t !== card)
            return { ...g, tabs, active: g.active === card ? tabs[0] : g.active }
          })
          .filter((g) => g.tabs.length),
      }))
      .filter((r) => r.groups.length),
  }
}

function drop(l: Layout, card: string, target: string, zone: Zone): Layout {
  const src = l.rows.flatMap((r) => r.groups).find((g) => g.tabs.includes(card))
  if (src && src.id === target && (zone === 'center' || src.tabs.length === 1)) return l
  const next = without(l, card)
  const ri = next.rows.findIndex((r) => r.groups.some((g) => g.id === target))
  if (ri < 0) return l
  const row = next.rows[ri]
  const gi = row.groups.findIndex((g) => g.id === target)
  const fresh: Group = { id: uid('g'), tabs: [card], active: card, flex: 1 }
  if (zone === 'center' || ((zone === 'left' || zone === 'right') && row.groups.length >= MAX_PER_ROW)) {
    const g = row.groups[gi]
    row.groups[gi] = { ...g, tabs: [...g.tabs, card], active: card }
  } else if (zone === 'left' || zone === 'right') {
    const avg = row.groups.reduce((s, g) => s + g.flex, 0) / row.groups.length
    row.groups.splice(zone === 'left' ? gi : gi + 1, 0, { ...fresh, flex: avg })
  } else {
    next.rows.splice(zone === 'top' ? ri : ri + 1, 0, { id: uid('r'), groups: [fresh] })
  }
  return { ...next }
}

/* ── what a card sees ─────────────────────────────────── */

type Slot = {
  card: string
  tabs: { id: string; title: string }[]
  active: string
  pick: (id: string) => void
  grab: (id: string, e: React.PointerEvent) => void
  maximise: () => void
  hide: () => void
  maximised: boolean
  dragging: string | null
  editing: boolean // Customise is on: titles drag, gaps resize, maximise and hide show
}
const SlotContext = createContext<Slot | null>(null)
export const useDockSlot = () => useContext(SlotContext)

/** the title, or the stack's tabs, as drag handles; Card renders this in its header */
export function DockTitle({ fallback }: { fallback: ReactNode }) {
  const s = useDockSlot()
  if (!s || s.maximised || (!s.editing && s.tabs.length === 1)) return <h2 className="text-md text-fg-2">{fallback}</h2>
  // one card: its own title (which may carry numbers) is the handle
  if (s.tabs.length === 1)
    return (
      <h2 onPointerDown={(e) => s.grab(s.card, e)} title="Drag to move" className="cursor-grab touch-none text-md text-fg-2 select-none active:cursor-grabbing">
        {fallback}
      </h2>
    )
  return (
    <span className="-ml-1.5 flex min-w-0 items-center gap-0.5">
      {s.tabs.map((t) => {
        const on = t.id === s.active
        return (
          <button
            key={t.id}
            onPointerDown={s.editing ? (e) => s.grab(t.id, e) : undefined}
            onClick={() => s.pick(t.id)}
            aria-pressed={s.tabs.length > 1 ? on : undefined}
            title={s.editing ? 'Drag to move' : undefined}
            className={`rounded-[7px] px-1.5 py-0.5 text-md whitespace-nowrap transition-colors duration-150 select-none ${s.editing ? 'cursor-grab touch-none active:cursor-grabbing' : ''} ${on ? 'text-fg-1' : 'text-fg-4 hover-fine:text-fg-2'} ${s.tabs.length > 1 && on ? 'bg-panel shadow-[0_0_0_1px_var(--neutral-6)]' : ''}`}
          >
            {t.title}
          </button>
        )
      })}
    </span>
  )
}

/** maximise and hide, at the end of a card's header */
export function DockActions() {
  const s = useDockSlot()
  if (!s || s.maximised || !s.editing) return null
  return (
    <span className="-mr-[9px] flex items-center">
      <button onClick={s.maximise} aria-label="Maximise" title="Maximise" className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
        <Maximize2 className="size-3.5" strokeWidth={1.75} />
      </button>
      <button onClick={s.hide} aria-label="Hide this card" title="Hide" className="hit press flex size-7 items-center justify-center rounded-full text-fg-4 hover-fine:bg-hover hover-fine:text-fg-1">
        <EyeOff className="size-3.5" strokeWidth={1.75} />
      </button>
    </span>
  )
}

/* ── the layout ───────────────────────────────────────── */

export function useDockLayout(key: string, cards: DockCard[], initial: string[][]) {
  const ids = cards.map((c) => c.id)
  const fallback = useRef(layoutFrom(initial)).current
  const [layout, setLayout] = useState<Layout>(() => reconcile(read(key) ?? fallback, ids, fallback))
  const set = useCallback(
    (l: Layout) => {
      setLayout(l)
      write(key, l)
    },
    [key],
  )
  const reset = () => {
    write(key, null)
    setLayout(layoutFrom(initial))
  }
  return { layout, set, reset }
}

export function DockLayout({ cards, layout, onChange, editing = false }: { cards: DockCard[]; layout: Layout; onChange: (l: Layout) => void; editing?: boolean }) {
  const byId = new Map(cards.map((c) => [c.id, c]))
  const [drag, setDrag] = useState<{ card: string; x: number; y: number; target: string | null; zone: Zone | null } | null>(null)
  const [max, setMax] = useState<string | null>(null)
  const [wide, setWide] = useState(true)
  const root = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const mq = window.matchMedia('(min-width: 1024px)')
    const on = () => setWide(mq.matches)
    on()
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [])

  // pointer drag: starts after 5 px so a click still switches tabs
  const grab = (card: string, e: React.PointerEvent) => {
    if (!editing || !wide || e.button !== 0) return
    const sx = e.clientX
    const sy = e.clientY
    let started = false
    const move = (ev: PointerEvent) => {
      if (!started && Math.hypot(ev.clientX - sx, ev.clientY - sy) < 5) return
      started = true
      document.body.style.cursor = 'grabbing'
      const el = document.elementFromPoint(ev.clientX, ev.clientY)?.closest('[data-dock-group]') as HTMLElement | null
      let target: string | null = null
      let zone: Zone | null = null
      if (el) {
        target = el.dataset.dockGroup!
        const r = el.getBoundingClientRect()
        const fx = (ev.clientX - r.left) / r.width
        const fy = (ev.clientY - r.top) / r.height
        zone = fx < 0.22 ? 'left' : fx > 0.78 ? 'right' : fy < 0.25 ? 'top' : fy > 0.75 ? 'bottom' : 'center'
      }
      setDrag({ card, x: ev.clientX, y: ev.clientY, target, zone })
    }
    const up = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      window.removeEventListener('keydown', esc)
      document.body.style.cursor = ''
      setDrag((d) => {
        if (d?.target && d.zone) queueMicrotask(() => onChange(drop(layout, d.card, d.target!, d.zone!)))
        return null
      })
    }
    const esc = (ev: KeyboardEvent) => {
      if (ev.key !== 'Escape') return
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      window.removeEventListener('keydown', esc)
      document.body.style.cursor = ''
      setDrag(null)
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    window.addEventListener('keydown', esc)
  }

  // the gap between two groups drags their widths
  const resize = (row: Row, i: number, e: React.PointerEvent) => {
    const rowEl = (e.currentTarget as HTMLElement).parentElement!
    const total = rowEl.getBoundingClientRect().width
    const a = row.groups[i]
    const b = row.groups[i + 1]
    const sum = row.groups.reduce((s, g) => s + g.flex, 0)
    const pair = a.flex + b.flex
    const sx = e.clientX
    const move = (ev: PointerEvent) => {
      const d = ((ev.clientX - sx) / total) * sum
      const na = Math.max(pair * 0.2, Math.min(pair * 0.8, a.flex + d))
      onChange({ ...layout, rows: layout.rows.map((r) => (r.id !== row.id ? r : { ...r, groups: r.groups.map((g) => (g.id === a.id ? { ...g, flex: na } : g.id === b.id ? { ...g, flex: pair - na } : g)) })) })
    }
    const up = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      document.body.style.cursor = ''
    }
    document.body.style.cursor = 'col-resize'
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }

  const slot = (g: Group, card: string, maximised = false): Slot => ({
    card,
    tabs: g.tabs.map((t) => ({ id: t, title: byId.get(t)?.title ?? t })),
    active: g.active,
    pick: (id) => onChange({ ...layout, rows: layout.rows.map((r) => ({ ...r, groups: r.groups.map((x) => (x.id === g.id ? { ...x, active: id } : x)) })) }),
    grab,
    maximise: () => setMax(card),
    hide: () => {
      const l = without(layout, card)
      onChange({ ...l, hidden: [...l.hidden, card] })
    },
    maximised,
    dragging: drag?.card ?? null,
    editing,
  })

  useEffect(() => {
    if (!max) return
    const k = (e: KeyboardEvent) => e.key === 'Escape' && setMax(null)
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [max])

  const zoneBox = (z: Zone) =>
    z === 'left' ? 'inset-y-0 left-0 w-1/2' : z === 'right' ? 'inset-y-0 right-0 w-1/2' : z === 'top' ? 'inset-x-0 top-0 h-1/2' : z === 'bottom' ? 'inset-x-0 bottom-0 h-1/2' : 'inset-0'

  return (
    <div ref={root} className="flex flex-col gap-4">
      <LayoutGroup>
        {layout.rows.map((row) => (
          <motion.div layout="position" transition={{ duration: 0.35, ease: EASE }} key={row.id} className="flex flex-col gap-4 lg:flex-row lg:gap-0">
            {row.groups.map((g, i) => {
              const card = byId.get(g.active)
              const hot = drag?.target === g.id
              const moving = drag && g.tabs.length === 1 && g.tabs[0] === drag.card
              return [
                i > 0 && !editing && <div key={`gap-${g.id}`} aria-hidden className="hidden w-4 shrink-0 lg:block" />,
                i > 0 && editing && (
                  <div
                    key={`gap-${g.id}`}
                    onPointerDown={(e) => resize(row, i - 1, e)}
                    role="separator"
                    aria-orientation="vertical"
                    aria-label="Drag to resize"
                    className="group hidden w-4 shrink-0 cursor-col-resize touch-none items-center justify-center lg:flex"
                  >
                    <span className="h-10 w-[3px] rounded-full bg-transparent transition-colors duration-150 group-hover:bg-[var(--neutral-7)]" />
                  </div>
                ),
                <motion.div
                  layout
                  transition={{ duration: 0.35, ease: EASE }}
                  key={g.id}
                  data-dock-group={g.id}
                  className="relative flex min-w-0 flex-col"
                  style={{ flex: wide ? `${g.flex} 1 0%` : undefined }}
                  animate={{ opacity: moving ? 0.4 : 1 }}
                >
                  <SlotContext.Provider value={slot(g, g.active)}>{card?.render()}</SlotContext.Provider>
                  <AnimatePresence>
                    {hot && drag?.zone && (
                      <motion.span
                        key={drag.zone}
                        initial={{ opacity: 0 }}
                        animate={{ opacity: 1 }}
                        exit={{ opacity: 0 }}
                        transition={{ duration: 0.12 }}
                        className={`pointer-events-none absolute z-10 rounded-[10px] bg-[oklch(from_var(--accent)_l_c_h/0.1)] shadow-[inset_0_0_0_1.5px_oklch(from_var(--accent)_l_c_h/0.55)] ${zoneBox(drag.zone)}`}
                      />
                    )}
                  </AnimatePresence>
                </motion.div>,
              ]
            })}
          </motion.div>
        ))}
      </LayoutGroup>

      {drag &&
        createPortal(
          <div className="pointer-events-none fixed z-[80] -translate-x-3 -translate-y-3 rounded-[10px] bg-panel px-3 py-2 shadow-[0_0_0_1px_var(--neutral-6),0_8px_24px_-6px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]" style={{ left: drag.x + 14, top: drag.y + 10 }}>
            <p className="text-md text-fg-1">{byId.get(drag.card)?.title}</p>
            <p className="text-xs text-fg-4">{drag.zone === 'center' ? 'Drop to stack as a tab' : drag.zone ? 'Drop to rearrange' : 'Move over a card'}</p>
          </div>,
          document.body,
        )}

      {createPortal(
        <AnimatePresence>
          {max && byId.get(max) && (
            <motion.div key="max" className="fixed inset-0 z-[70] flex items-stretch justify-center bg-[oklch(from_var(--shadow-ink)_l_c_h/0.32)] p-4 sm:p-8" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.18 }} onClick={() => setMax(null)}>
              <motion.div
                role="dialog"
                aria-modal="true"
                aria-label={byId.get(max)!.title}
                className="relative flex w-full max-w-[1280px] flex-col overflow-auto rounded-[14px] bg-raised p-3 [&>section]:flex-1 [&>section>div]:min-h-[60vh]"
                initial={{ y: 12, scale: 0.98 }}
                animate={{ y: 0, scale: 1 }}
                exit={{ y: 8, scale: 0.99 }}
                transition={{ duration: 0.25, ease: EASE }}
                onClick={(e) => e.stopPropagation()}
              >
                <button onClick={() => setMax(null)} aria-label="Close" className="hit press absolute top-3 right-3 z-10 flex size-8 items-center justify-center rounded-full text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                  <X className="size-4" />
                </button>
                <SlotContext.Provider value={{ ...slot({ id: 'max', tabs: [max], active: max, flex: 1 }, max, true) }}>{byId.get(max)!.render()}</SlotContext.Provider>
              </motion.div>
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </div>
  )
}

/** take a card off the page (it waits in hidden) */
export function hideCard(l: Layout, card: string): Layout {
  const r = without(l, card)
  return { ...r, hidden: [...r.hidden, card] }
}

/** add a hidden card back (to its own row at the end) */
export function showCard(l: Layout, card: string): Layout {
  return { hidden: l.hidden.filter((h) => h !== card), rows: [...l.rows, { id: uid('r'), groups: [{ id: uid('g'), tabs: [card], active: card, flex: 1 }] }] }
}
