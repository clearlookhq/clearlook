import { AnimatePresence, motion } from 'motion/react'
import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'
import type { Project } from '../lib/api'
import { navigate } from '../lib/router'

/* ─────────────────────────────────────────────────────────
 * INNER PAGES: one shape for every page you open from a list
 * (a person, an account, a check, a status page, ...)
 *   Crumbs     the bar across the top: where you are on the left,
 *              the page's actions on the right
 *   READING    the centred column everything below sits in
 *   Title      a mark, the name, one line under it
 *   Chips      a joined row of facts under the title
 *   Section    hairline above, a heading that folds it, an action
 *              at its right
 *   List, Fact the rows and facts inside sections
 * Use these; do not make a page-shaped layout by hand.
 * ───────────────────────────────────────────────────────── */

export const READING = 'mx-auto w-full max-w-[760px] px-4 sm:px-8'
const EASE = [0.32, 0.72, 0, 1] as const
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

/** the page's head under the crumbs: a mark (avatar or icon), the name, one line of context */
export function Title({ mark, title, children }: { mark?: ReactNode; title: ReactNode; children?: ReactNode }) {
  return (
    <motion.div initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.34, ease: EASE }}>
      {mark}
      <h1 className={`${mark ? 'mt-4' : ''} text-2xl leading-8 font-medium tracking-[-0.015em] text-balance text-fg-1`}>{title}</h1>
      {children && <p className="mt-1 flex flex-wrap items-center gap-x-2 text-md text-fg-3">{children}</p>}
    </motion.div>
  )
}

/** a round mark for things that are not people: an icon in a soft disc, tinted when it matters */
export function Mark({ icon, tone }: { icon: ReactNode; tone?: string }) {
  return (
    <span className="flex size-12 items-center justify-center rounded-full bg-[var(--neutral-3)] shadow-[inset_0_0_0_1px_var(--neutral-5)] [&_svg]:size-5" style={{ color: tone ?? 'var(--fg-3)' }}>
      {icon}
    </span>
  )
}


/** the bar across the top: where you are, and the page's one action */
export function Crumbs({ project, trail, here, avatar, loading, children }: { project: Project; trail: { label: string; to: string }[]; here: string; avatar?: ReactNode; loading?: boolean; children?: ReactNode }) {
  // a new profile opens at its top, wherever the last page was scrolled to
  const top = useRef<HTMLDivElement>(null)
  useEffect(() => {
    top.current?.scrollIntoView({ block: 'end' })
  }, [])
  return (
    <div ref={top} className="flex min-h-12 flex-wrap items-center gap-x-1 gap-y-1.5 border-b border-[var(--neutral-5)] py-2 pr-3 pl-2.5 text-base sm:h-12 sm:flex-nowrap sm:py-0 sm:pr-5 sm:pl-4.5">
      <nav aria-label="Breadcrumb" className="flex min-w-0 flex-1 items-center gap-1">
        {trail.map((t) => (
          <Fragment key={t.to}>
            <button onClick={() => navigate(t.to)} className="press shrink-0 rounded-[6px] px-1.5 py-1 text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
              {t.label}
            </button>
            <span className="text-fg-4" aria-hidden>
              /
            </span>
          </Fragment>
        ))}
        <span className="flex min-w-0 items-center gap-1.5 px-1.5 text-fg-1" aria-current="page">
          {avatar}
          <span className="truncate">{here}</span>
        </span>
      </nav>
      {children}
      <span className="sr-only">{project.name}</span>
    </div>
  )
}

/** a joined row of facts, like a property bar: hairline outside, dividers between */
export function Chips({ children }: { children: ReactNode }) {
  // when the row is wider than the column it scrolls; the edge it runs past fades, so it never reads as cut off
  const box = useRef<HTMLDivElement>(null)
  const [edge, setEdge] = useState({ start: false, end: false })
  useEffect(() => {
    const el = box.current
    if (!el) return
    const read = () => setEdge({ start: el.scrollLeft > 1, end: el.scrollLeft + el.clientWidth < el.scrollWidth - 1 })
    read()
    const ro = new ResizeObserver(read)
    ro.observe(el)
    el.addEventListener('scroll', read, { passive: true })
    return () => (ro.disconnect(), el.removeEventListener('scroll', read))
  }, [])
  const mask = edge.start || edge.end ? `linear-gradient(to right, ${edge.start ? 'transparent 4px, black 36px' : 'black'}, ${edge.end ? 'black calc(100% - 36px), transparent calc(100% - 4px)' : 'black'})` : undefined
  return (
    <div className="-mx-1 mt-4 flex max-w-[calc(100%+8px)] p-1" style={{ maskImage: mask, WebkitMaskImage: mask }}>
      <div ref={box} className={`flex max-w-full items-center divide-x divide-[var(--neutral-5)] overflow-x-auto rounded-[9px] ${PANEL} [scrollbar-width:none]`}>{children}</div>
    </div>
  )
}

export function Chip({ icon, children, onClick }: { icon?: ReactNode; children: ReactNode; onClick?: () => void }) {
  const inner = (
    <>
      <span className="flex size-4 shrink-0 items-center justify-center text-fg-3 [&_svg]:size-3.5">{icon}</span>
      <span className="whitespace-nowrap">{children}</span>
    </>
  )
  const cls = 'flex h-8 shrink-0 items-center gap-1.5 px-2.5 text-sm text-fg-1'
  return onClick ? (
    <button onClick={onClick} className={`${cls} transition-colors duration-150 first:rounded-l-[9px] last:rounded-r-[9px] hover-fine:bg-hover`}>
      {inner}
    </button>
  ) : (
    <span className={cls}>{inner}</span>
  )
}

/** a section of the reading column: hairline above, heading that folds it */
export function Section({ title, count, closed = false, action, children }: { title: string; count?: number; closed?: boolean; /** sits at the right of the heading */ action?: ReactNode; children: ReactNode }) {
  const [open, setOpen] = useState(!closed)
  return (
    <section aria-label={title} className="mt-10 border-t border-[var(--neutral-5)] pt-8">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
      <h2 className="flex min-w-0 flex-auto">
        <button aria-expanded={open} onClick={() => setOpen(!open)} className="press -ml-1.5 flex h-8 max-w-full items-center gap-1.5 rounded-[7px] px-1.5 text-lg font-medium tracking-[-0.01em] text-fg-1 hover-fine:bg-hover">
          <span className="truncate">{title}</span>
          {count !== undefined && count > 0 && <span className="tabular shrink-0 text-base font-normal text-fg-4">{count.toLocaleString()}</span>}
          <ChevronDown className={`size-4 shrink-0 text-fg-4 transition-transform duration-300 ease-[cubic-bezier(0.32,0.72,0,1)] ${open ? '' : '-rotate-90'}`} />
        </button>
      </h2>
      {open && action}
      </div>
      <AnimatePresence initial={false}>
        {open && (
          // the clip box reaches 8px past the column so cards keep their hairline and shadow
          <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.32, ease: EASE }} className="-mx-2 overflow-hidden px-2">
            <div className="pt-4 pb-2">{children}</div>
          </motion.div>
        )}
      </AnimatePresence>
    </section>
  )
}

export function List({ children }: { children: ReactNode }) {
  return <ul className={`overflow-hidden rounded-[10px] ${PANEL}`}>{children}</ul>
}

export function ListRow({ children, onClick }: { children: ReactNode; onClick?: () => void }) {
  const cls = 'flex h-11 w-full items-center gap-2.5 px-3.5 text-left text-md'
  return (
    <li className="border-b border-[var(--neutral-5)] last:border-b-0">
      {onClick ? (
        <button onClick={onClick} className={`${cls} transition-colors duration-150 hover-fine:bg-hover`}>
          {children}
          <ChevronRight className="size-4 shrink-0 text-fg-4" />
        </button>
      ) : (
        <div className={cls}>{children}</div>
      )}
    </li>
  )
}

export function Fact({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-sm text-fg-4">{label}</dt>
      <dd className="tabular mt-0.5 truncate text-md text-fg-1">{value || <span className="text-fg-4">Not known</span>}</dd>
    </div>
  )
}


/** a settings card: the same frame Settings uses, rows inside separated by hairlines */
export function FormCard({ children }: { children: ReactNode }) {
  return (
    <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
      <div className={`flex flex-col divide-y divide-[var(--neutral-5)] rounded-[9px] ${PANEL} px-5 [&>*]:py-4`}>{children}</div>
    </div>
  )
}

/** one setting: what it is on the left, the control on the right (below on narrow screens) */
export function Row({ title, help, children, stack = false }: { title: ReactNode; help?: ReactNode; children?: ReactNode; /** control under the words, for wide controls */ stack?: boolean }) {
  return (
    <div className={stack ? 'flex flex-col gap-3' : 'flex flex-wrap items-center justify-between gap-3'}>
      <div className="min-w-0">
        <div className="text-md font-medium text-fg-1">{title}</div>
        {help && <div className="text-sm text-pretty text-fg-3">{help}</div>}
      </div>
      {children}
    </div>
  )
}
