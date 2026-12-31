import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Check, LayoutGrid, Plus, RotateCcw, Search, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { rowIcon } from './SourceIcon'

/* ─────────────────────────────────────────────────────────
 * CARD GALLERY (Web › Customise): every card the page can show
 *
 *   rail     search, then the groups with how many of each are on
 *            the page; the picked group wears the sidebar's white
 *            pill (same spring), reset at the foot
 *   main     All cards opens with a short "how it works" panel in our
 *            call to action style (Kit dot art), then each group's
 *            tiles: a colour band with the group's name, a white body
 *            with a dashed box (name, line, live preview), a pill and
 *            the toggle
 *   toggle   on the page: blue check; off: plus. Click anywhere on
 *            the tile. The page behind updates as you go
 *   foot     a hint (drag titles, pull edges) and Done
 *   frame    Dialog's frosted rim, 20 outside / 14 inside
 *   motion   opens like Dialog (rise 8px from 0.97 out of a 4px
 *            blur, 0.3s); tiles rise in on a 30ms stagger the first
 *            time only; the toggle icon swaps with scale 0.25 → 1,
 *            opacity and blur, spring 0.3, no bounce
 * ───────────────────────────────────────────────────────── */

/** hue: the card's colour (an OKLCH hue); its stage is painted in it and the preview's marks use it as --tint */
export type GalleryCard = { id: string; title: string; group: string; blurb: string; keywords?: string; hue: number; preview: ReactNode }

/* a card's colours from its hue: the band (two stops, lit from the top), the tint its preview
 * marks use, and a soft wash for its pill. Yellows sit lighter so they read as yellow */
const tone = (h: number) => {
  const warm = h > 60 && h < 110
  const [l1, l2] = warm ? [0.84, 0.78] : [0.7, 0.62]
  const band = `oklch(${l2} 0.17 ${h})`
  return {
    band,
    top: `oklch(${l1} 0.16 ${h})`,
    tint: `oklch(${warm ? 0.64 : 0.58} 0.17 ${h})`,
    text: `oklch(${warm ? 0.5 : 0.5} 0.15 ${h})`,
    soft: `color-mix(in oklab, ${band} 14%, var(--raised))`,
  }
}
export type GalleryGroup = { id: string; label: string; icon: ReactNode; hue?: number }

const EASE = [0.32, 0.72, 0, 1] as const
const PILL = { type: 'spring', duration: 0.32, bounce: 0 } as const
const SWAP = { type: 'spring', duration: 0.3, bounce: 0 } as const
const STAGGER = 0.03

export function CardGallery({ open, cards, groups, hidden, onToggle, onReset, onClose }: {
  open: boolean
  cards: GalleryCard[]
  groups: GalleryGroup[]
  hidden: string[]
  onToggle: (id: string, show: boolean) => void
  onReset: () => void
  onClose: () => void
}) {
  const [group, setGroup] = useState('all')
  const [q, setQ] = useState('')
  const search = useRef<HTMLInputElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const close = useRef(onClose)
  close.current = onClose
  // tiles stagger in once per open, not on every group switch
  const [entered, setEntered] = useState(false)

  useEffect(() => {
    if (!open) return
    setQ('')
    setEntered(false)
    const prev = document.activeElement as HTMLElement | null
    requestAnimationFrame(() => search.current?.focus())
    const t = setTimeout(() => setEntered(true), 600)
    const k = (e: KeyboardEvent) => e.key === 'Escape' && close.current()
    addEventListener('keydown', k)
    return () => {
      clearTimeout(t)
      removeEventListener('keydown', k)
      prev?.focus?.()
    }
  }, [open])

  useEffect(() => {
    body.current?.scrollTo({ top: 0 })
  }, [group])

  const off = new Set(hidden)
  const needle = q.trim().toLowerCase()
  const shown = useMemo(
    () => cards.filter((c) => (needle ? `${c.title} ${c.blurb} ${c.keywords ?? ''}`.toLowerCase().includes(needle) : group === 'all' || c.group === group)),
    [cards, needle, group],
  )
  // one grid, in group order: each tile's band names its group, so no headings are needed
  const order = new Map(groups.map((g, i) => [g.id, i]))
  const sections = [{ id: 'x', label: '', cards: [...shown].sort((a, b) => (order.get(a.group) ?? 0) - (order.get(b.group) ?? 0)) }]
  const heading = needle ? 'Results' : group === 'all' ? 'All cards' : groups.find((g) => g.id === group)?.label
  const onPage = cards.length - cards.filter((c) => off.has(c.id)).length
  let n = 0

  return createPortal(
    <AnimatePresence>
      {open && (
        <>
          <motion.div key="scrim" className="fixed inset-0 z-[90] bg-[oklch(from_var(--shadow-ink)_l_c_h/0.16)]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0, transition: { duration: 0.15 } }} onClick={onClose} />
          <div className="pointer-events-none fixed inset-0 z-[91] flex items-center justify-center p-4">
            <motion.div
              key="frame"
              initial={{ opacity: 0, scale: 0.97, y: 8, filter: 'blur(4px)' }}
              animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.3, ease: EASE } }}
              exit={{ opacity: 0, scale: 0.98, y: 4, transition: { duration: 0.14, ease: [0.4, 0, 1, 1] } }}
              className="pointer-events-auto h-[min(720px,calc(100dvh-32px))] w-[min(1080px,100%)] rounded-[20px] bg-[color-mix(in_oklab,var(--raised)_55%,transparent)] p-1.5 shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_28px_64px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.32),0_6px_16px_-6px_oklch(from_var(--shadow-ink)_l_c_h/0.12)] backdrop-blur-xl"
            >
              <div role="dialog" aria-modal="true" aria-label="Web cards" className="flex h-full overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--line),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
                {/* rail: the sidebar's look */}
                <aside className="hidden w-[248px] shrink-0 flex-col bg-surface shadow-[1px_0_0_var(--line)] md:flex">
                  <div className="flex items-center gap-2.5 px-5 pt-5 pb-4">
                    <span className="flex size-7 items-center justify-center rounded-[8px] bg-raised text-fg-2 shadow-[0_0_0_1px_var(--line),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)] [&_svg]:size-4">
                      <LayoutGrid strokeWidth={1.75} />
                    </span>
                    <h2 className="text-lg font-medium tracking-[-0.01em] text-fg-1">Cards</h2>
                  </div>
                  <div className="px-4 pb-3">
                    <Input ref={search} value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search cards" aria-label="Search cards" leading={<Search />} />
                  </div>
                  <nav aria-label="Card groups" className="min-h-0 flex-1 overflow-y-auto px-4 pb-3 [scrollbar-width:none]">
                    <ul className="flex flex-col gap-0.5">
                      {[{ id: 'all', label: 'All cards', icon: <LayoutGrid />, hue: 262 } as GalleryGroup, ...groups].map((g) => {
                        const active = !needle && group === g.id
                        const inGroup = cards.filter((c) => g.id === 'all' || c.group === g.id)
                        const on = inGroup.filter((c) => !off.has(c.id)).length
                        return (
                          <li key={g.id}>
                            <button
                              onClick={() => (setQ(''), setGroup(g.id))}
                              aria-current={active ? 'true' : undefined}
                              className={`press group relative flex h-9 w-full items-center gap-2.5 rounded-[10px] px-2 text-[14px] transition-colors duration-150 ${active ? 'text-fg-1' : 'text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1'}`}
                            >
                              {active && (
                                <motion.span
                                  layoutId="gallery-pill"
                                  transition={PILL}
                                  aria-hidden
                                  className="absolute inset-0 rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--line),0_1px_1px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_2px_4px_-1px_oklch(from_var(--shadow-ink)_l_c_h/0.05)]"
                                />
                              )}
                              {/* each group's icon in its colour, on a soft tile of the same hue */}
                              <span
                                style={{ color: `oklch(0.58 0.17 ${g.hue ?? 262})`, background: `color-mix(in oklab, oklch(0.62 0.17 ${g.hue ?? 262}) ${active ? 16 : 11}%, transparent)` }}
                                className="relative flex size-6 shrink-0 items-center justify-center rounded-[7px] transition-[background-color] duration-150 [&_svg]:size-[15px] [&_svg]:stroke-[1.8]"
                              >
                                {g.icon}
                              </span>
                              <span className="relative flex-1 truncate text-left">{g.label}</span>
                              <span className="tabular relative text-sm text-fg-4">
                                {on}/{inGroup.length}
                              </span>
                            </button>
                          </li>
                        )
                      })}
                    </ul>
                  </nav>
                  <div className="px-4 pt-2 pb-4 shadow-[0_-1px_0_var(--line)]">
                    <button onClick={onReset} className="press group flex h-9 w-full items-center gap-3 rounded-[10px] px-3 text-[14px] text-fg-2 transition-colors duration-150 hover-fine:bg-hover hover-fine:text-fg-1">
                      <RotateCcw className="size-[18px] text-fg-4 group-hover:text-fg-3" strokeWidth={1.6} />
                      Reset the layout
                    </button>
                  </div>
                </aside>

                {/* main */}
                <div className="flex min-w-0 flex-1 flex-col">
                  <header className="flex h-14 shrink-0 items-center gap-3 px-6 shadow-[0_1px_0_var(--line)]">
                    <h3 className="min-w-0 flex-1 truncate text-md font-medium text-fg-1">{heading}</h3>
                    <span className="tabular hidden text-sm text-fg-4 sm:inline">
                      {onPage} of {cards.length} on the page
                    </span>
                    <button onClick={onClose} aria-label="Close" className="hit press -mr-2 flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                      <X className="size-4" />
                    </button>
                  </header>

                  <div ref={body} className="min-h-0 flex-1 overflow-y-auto px-6 pt-5 pb-8">
                    {/* small screens: search sits on top */}
                    <div className="mb-4 md:hidden">
                      <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search cards" aria-label="Search cards" leading={<Search />} />
                    </div>

                    {!needle && group === 'all' && <Banner />}

                    {shown.length === 0 && <p className="py-16 text-center text-md text-fg-3">No card matches “{q.trim()}”.</p>}

                    {sections.map((s) => (
                      <section key={s.id} className="mt-6 first:mt-0">
                        {s.label && <h4 className="mb-3 text-sm font-medium text-fg-3">{s.label}</h4>}
                        <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
                          {s.cards.map((c) => (
                            <Tile key={c.id} card={c} group={groups.find((g) => g.id === c.group)?.label ?? ''} on={!off.has(c.id)} onToggle={() => onToggle(c.id, off.has(c.id))} delay={entered ? 0 : n++ * STAGGER} animate={!entered} />
                          ))}
                        </ul>
                      </section>
                    ))}
                  </div>

                  <footer className="flex h-16 shrink-0 items-center gap-3 px-6 shadow-[0_-1px_0_var(--line)]">
                    <p className="hidden min-w-0 flex-1 truncate text-md text-fg-3 lg:block">Drag a card by its title to move it. Pull the gap between cards to resize them.</p>
                    <span className="flex-1 lg:hidden" />
                    <Button variant="primary" onClick={onClose}>
                      Done
                    </Button>
                  </footer>
                </div>
              </div>
            </motion.div>
          </div>
        </>
      )}
    </AnimatePresence>,
    document.body,
  )
}

/* ── one card in the gallery ───────────────────────────
 *   band     the group's name on the card's colour; the colour runs
 *            down both edges and fades out by the middle
 *   body     white, radius 13 inside the band's 16 (3px rim): a dashed
 *            box holds the name, one line and a live preview
 *   foot     a pill (in colour when it's on the page, grey when not)
 *            and the round add / added toggle
 * ───────────────────────────────────────────────────────── */
function Tile({ card, group, on, onToggle, delay, animate }: { card: GalleryCard; group: string; on: boolean; onToggle: () => void; delay: number; animate: boolean }) {
  const reduce = useReducedMotion()
  const t = tone(card.hue)
  return (
    <motion.li initial={animate && !reduce ? { opacity: 0, y: 6 } : false} animate={{ opacity: 1, y: 0, transition: { duration: 0.35, ease: EASE, delay } }}>
      <button
        onClick={onToggle}
        aria-pressed={on}
        aria-label={`${card.title}: ${on ? 'on the page, remove it' : 'add it to the page'}`}
        style={{ ['--tint' as string]: t.tint, background: `linear-gradient(180deg, ${t.top} 0px, ${t.band} 30px, color-mix(in oklab, ${t.band} 45%, transparent) 46%, transparent 78%)` }}
        className="group flex w-full flex-col rounded-[16px] px-[3px] pb-[3px] text-left shadow-[0_0_0_1px_var(--line),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)] transition-[box-shadow,scale,translate] duration-200 ease-[cubic-bezier(0.32,0.72,0,1)] hover-fine:-translate-y-0.5 hover-fine:shadow-[0_0_0_1px_var(--line),0_12px_28px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.35)] active:scale-[0.98]"
      >
        <span className="flex h-[30px] items-center justify-center text-[11px] font-medium tracking-[0.08em] text-white uppercase [text-shadow:0_1px_1px_oklch(0_0_0/0.12)]">{group}</span>
        <span className="flex flex-col rounded-[13px] bg-raised p-2.5 shadow-[0_-1px_2px_oklch(0_0_0/0.06)]">
          <span className="flex flex-col rounded-[10px] border border-dashed border-[var(--line-strong)] p-3">
            <span className="truncate text-md font-medium text-fg-1">{card.title}</span>
            <span className="mt-0.5 line-clamp-2 h-10 overflow-hidden text-[13px] leading-5 text-fg-3">{card.blurb}</span>
            {/* the card itself, small, cut at the bottom */}
            <span aria-hidden className="pointer-events-none relative mt-3 block h-[104px] overflow-hidden rounded-[8px] bg-raised shadow-[0_0_0_1px_var(--line),0_4px_12px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]">
              {card.preview}
              <span className="absolute inset-x-0 bottom-0 h-6 bg-gradient-to-t from-[var(--raised)] to-transparent" />
            </span>
          </span>
          <span className="flex items-center gap-2 px-1 pt-2.5">
            <span
              style={on ? { background: t.soft, color: t.text } : undefined}
              className={`rounded-[7px] px-2 py-0.5 text-sm transition-[background-color,color] duration-200 ${on ? '' : 'bg-[var(--neutral-3)] text-fg-3'}`}
            >
              {on ? 'On the page' : 'Not on the page'}
            </span>
            <span className="flex-1" />
            <span
              className={`flex size-7 shrink-0 items-center justify-center rounded-full transition-[background-color,box-shadow,color] duration-200 ${
                on ? 'bg-accent text-white shadow-[0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.2)]' : 'bg-raised text-fg-2 shadow-[0_0_0_1px_var(--line-strong),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.08)] group-hover:text-fg-1'
              }`}
            >
              <AnimatePresence initial={false} mode="popLayout">
                <motion.span
                  key={on ? 'on' : 'off'}
                  initial={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }}
                  animate={{ scale: 1, opacity: 1, filter: 'blur(0px)' }}
                  exit={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }}
                  transition={SWAP}
                  className="flex"
                >
                  {on ? <Check className="size-3.5" strokeWidth={2.5} /> : <Plus className="size-3.5" strokeWidth={2.25} />}
                </motion.span>
              </AnimatePresence>
            </span>
          </span>
        </span>
      </button>
    </motion.li>
  )
}

/* ── All cards opens with how it works ─────────────────────
 *   frame    a grey rim round a white card with a soft shadow
 *   picture  real Web pieces in miniature, never placeholder bars:
 *            the visitors chart, a Sources card with its brand icons
 *            and numbers, and a Devices card the pointer carries into
 *            its slot (once, 0.9s in; still when motion is reduced)
 * ───────────────────────────────────────────────────────── */
function Banner() {
  return (
    <div className="mb-6 rounded-[18px] bg-[linear-gradient(180deg,var(--neutral-3),var(--neutral-5))] p-[5px] shadow-[inset_0_0_0_1px_var(--line)]">
      <div className="flex min-h-[188px] items-stretch gap-6 overflow-hidden rounded-[13px] bg-raised pl-6 shadow-[0_0_0_1px_var(--line),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_6px_16px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.16)]">
        <div className="flex min-w-0 flex-1 flex-col justify-center py-6">
          <h4 className="text-lg font-medium tracking-[-0.01em] text-balance text-fg-1">Make Web yours</h4>
          <p className="mt-1 max-w-[44ch] text-md text-pretty text-fg-3">Pick the cards you want on the page. Drag them into the order you like, put two side by side, or stack cards as tabs. Every project keeps its own layout.</p>
        </div>
        <MiniPage />
      </div>
    </div>
  )
}

/** a Web card in miniature, as the page draws it: header, then rows with share bars */
function MiniCard({ title, tab, rows }: { title: string; tab: string; rows: [ReactNode, string, string, number][] }) {
  return (
    <div className="overflow-hidden rounded-[8px] bg-raised shadow-[0_0_0_1px_var(--line)]">
      <div className="flex h-6 items-center gap-1 px-2 shadow-[0_1px_0_var(--line)]">
        <span className="flex-1 truncate text-[9.5px] font-medium text-fg-1">{title}</span>
        <span className="text-[8.5px] text-fg-3">{tab}</span>
      </div>
      <ul className="flex flex-col gap-[3px] p-1.5">
        {rows.map(([icon, label, value, share]) => (
          <li key={label} className="relative flex h-[17px] items-center gap-1 px-1 text-[9px]">
            <span className="absolute inset-y-0 left-0 rounded-[4px] bg-[var(--neutral-3)]" style={{ width: `${share}%` }} />
            <span className="relative flex [&>*]:!size-2.5 [&_svg]:!size-2.5">{icon}</span>
            <span className="relative flex-1 truncate text-fg-2">{label}</span>
            <span className="tabular relative text-fg-2">{value}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function MiniPage() {
  const reduce = useReducedMotion()
  return (
    <div aria-hidden className="relative hidden w-[320px] shrink-0 self-stretch sm:block">
      <div className="absolute top-5 left-0 h-[200px] w-[350px] rounded-tl-[10px] bg-[var(--neutral-2)] p-2.5 shadow-[0_0_0_1px_var(--line)]">
        {/* the visitors chart, with its numbers */}
        <div className="mb-2 rounded-[8px] bg-raised px-2.5 pt-2 shadow-[0_0_0_1px_var(--line)]">
          <div className="flex items-baseline gap-3 text-[9px] text-fg-3">
            <span>
              Visitors <span className="tabular ml-0.5 text-[11px] font-medium text-fg-1">4,691</span> <span className="text-[oklch(0.6_0.15_155)]">+118%</span>
            </span>
            <span>
              Pageviews <span className="tabular ml-0.5 text-[11px] font-medium text-fg-1">22,217</span>
            </span>
          </div>
          <svg viewBox="0 0 200 30" className="mt-1 h-[30px] w-full" preserveAspectRatio="none">
            <path d="M0 24 C 14 22, 22 26, 36 19 S 58 14, 72 17 S 96 8, 112 12 S 140 6, 156 9 S 186 2, 200 3" fill="none" stroke="var(--accent)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
            <path d="M0 24 C 14 22, 22 26, 36 19 S 58 14, 72 17 S 96 8, 112 12 S 140 6, 156 9 S 186 2, 200 3 V30 H0Z" fill="var(--accent)" opacity="0.07" />
          </svg>
        </div>
        <div className="grid grid-cols-2 gap-2">
          <MiniCard title="Sources" tab="Sources" rows={[[rowIcon('source', 'Direct'), 'Direct', '3,654', 92], [rowIcon('source', 'Google'), 'Google', '1,365', 46], [rowIcon('source', 'X'), 'X', '245', 22], [rowIcon('source', 'Instagram'), 'Instagram', '210', 18]]} />
          {/* the slot, and the Devices card the pointer carries into it */}
          <div className="relative rounded-[8px] border border-dashed border-[var(--line-strong)] bg-[color-mix(in_oklab,var(--neutral-4)_40%,transparent)]">
            <motion.div
              className="absolute -inset-px"
              initial={reduce ? false : { x: -46, y: -38, rotate: -3, scale: 1.05 }}
              animate={{ x: 0, y: 0, rotate: 0, scale: 1 }}
              transition={{ duration: 0.9, delay: 0.9, ease: EASE }}
            >
              <div className="rounded-[8px] shadow-[0_14px_28px_-10px_oklch(from_var(--shadow-ink)_l_c_h/0.4)]">
                <MiniCard title="Devices" tab="Browser" rows={[[rowIcon('browser', 'Chrome'), 'Chrome', '2,521', 86], [rowIcon('browser', 'Mobile Safari'), 'Mobile Safari', '1,451', 54], [rowIcon('browser', 'Instagram app'), 'Instagram app', '391', 22], [rowIcon('browser', 'Firefox'), 'Firefox', '333', 18]]} />
              </div>
              <svg viewBox="0 0 16 16" className="absolute top-[3px] left-[38%] size-4 drop-shadow-[0_1px_1px_oklch(0_0_0/0.3)]">
                <path d="M2 1 L13 8 L8 9 L6 14 Z" fill="var(--fg-1)" stroke="white" strokeWidth="1.2" strokeLinejoin="round" />
              </svg>
            </motion.div>
          </div>
        </div>
      </div>
    </div>
  )
}

/* ── preview pieces the Web page builds its tiles from ── */

/** a card's header in miniature: its name and a couple of tab words */
export function PreviewHead({ title, tabs = [] }: { title: string; tabs?: string[] }) {
  return (
    <div className="flex h-7 items-center gap-2 px-3 shadow-[0_1px_0_var(--line)]">
      <span className="flex-1 truncate text-[11px] font-medium text-fg-1">{title}</span>
      {tabs.map((t, i) => (
        <span key={t} className={`text-[10px] ${i === 0 ? 'text-fg-1' : 'text-fg-4'}`}>
          {t}
        </span>
      ))}
    </div>
  )
}

/** breakdown rows in miniature: icon, name, a share bar behind, a number */
export function PreviewRows({ rows }: { rows: { icon?: ReactNode; label: string; value: string; share: number }[] }) {
  return (
    <ul className="flex flex-col gap-1 px-2 pt-2">
      {rows.map((r) => (
        <li key={r.label} className="relative flex h-[22px] items-center gap-1.5 px-1.5 text-[11px]">
          <span className="absolute inset-y-0 left-0 rounded-[5px]" style={{ width: `${r.share}%`, background: 'color-mix(in oklab, var(--tint, var(--neutral-5)) 16%, var(--raised))' }} />
          {r.icon && <span className="relative flex [&>*]:!size-3 [&_svg]:!size-3">{r.icon}</span>}
          <span className="relative flex-1 truncate text-fg-2">{r.label}</span>
          <span className="tabular relative text-fg-2">{r.value}</span>
        </li>
      ))}
    </ul>
  )
}
