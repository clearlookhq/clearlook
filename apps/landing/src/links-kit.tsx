import { useEffect, useState, type ReactNode } from 'react'
import { ChevronRight } from 'lucide-react'

/* ─────────────────────────────────────────────────────────
 * THE RAILED PAGE (after Laravel Cloud, MindCloud and ClickUp's pricing)
 *   rails     the page sits between two hairlines, full height
 *   rows      sections are split by hairlines into cells; a cell
 *             opens with a bold lead and a grey continuation, then
 *             a real piece of the product, clipped at the cell edge
 *   side      a sticky list of the page's sections, a bar on the
 *             one in view
 *   tabs      numbered mono tabs across a row of cells: 01 DEPLOY
 *   buttons   ink, square cornered, with a chevron; outlined second
 * ───────────────────────────────────────────────────────── */

export const LINE = 'border-[var(--neutral-4)]'

/** the frame: two rails, the hero across the top, then the side list and the rows */
export function Railed({ hero, top, side, children }: { hero: ReactNode; top?: ReactNode; side: [string, string][]; children: ReactNode }) {
  return (
    <div className="bg-[var(--neutral-1)] px-0 md:px-6 lg:px-10">
      <div className={`mx-auto max-w-[1280px] border-x ${LINE} bg-panel`}>
        {hero}
        {top}
        <div className={`grid border-t ${LINE} lg:grid-cols-[220px_1fr]`}>
          <Side items={side} />
          <div className={`min-w-0 lg:border-l ${LINE}`}>{children}</div>
        </div>
      </div>
    </div>
  )
}

function Side({ items }: { items: [string, string][] }) {
  const [on, setOn] = useState(items[0]?.[0])
  useEffect(() => {
    const io = new IntersectionObserver(
      (es) => {
        const seen = es.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0]
        if (seen) setOn(seen.target.id)
      },
      { rootMargin: '-30% 0px -60% 0px' },
    )
    items.forEach(([id]) => {
      const el = document.getElementById(id)
      if (el) io.observe(el)
    })
    return () => io.disconnect()
  }, [items])
  return (
    <nav aria-label="On this page" className="hidden lg:block">
      <ul className="sticky top-24 flex flex-col gap-1 py-10">
        {items.map(([id, label]) => (
          <li key={id}>
            <a
              href={`#${id}`}
              className={`relative block py-1.5 pl-8 text-[15px] transition-colors duration-150 ${on === id ? 'text-fg-1' : 'text-fg-3 hover:text-fg-1'}`}
            >
              <span aria-hidden className={`absolute top-0 bottom-0 left-0 w-[2px] transition-colors duration-200 ${on === id ? 'bg-fg-1' : 'bg-transparent'}`} />
              {label}
            </a>
          </li>
        ))}
      </ul>
    </nav>
  )
}

/** the hero: left aligned, a dark first sentence and a grey second */
export function Hero({ kicker, title, rest, children, aside }: { kicker: ReactNode; title: string; rest: string; children?: ReactNode; aside?: ReactNode }) {
  return (
    <header className="grid items-end gap-10 px-6 pt-36 pb-16 sm:px-10 sm:pt-44 lg:grid-cols-[1fr_auto]">
      <div>
        <p className="font-mono text-[12px] tracking-[0.1em] text-fg-3 uppercase">{kicker}</p>
        <h1 className="mt-6 max-w-[820px] text-[38px] leading-[1.08] font-medium tracking-[-0.035em] text-balance sm:text-[54px]">
          <span className="text-fg-1">{title}</span> <span className="text-fg-4">{rest}</span>
        </h1>
        {children && <div className="mt-10">{children}</div>}
      </div>
      {aside}
    </header>
  )
}

export function Btn({ href, children, kind = 'ink', onClick }: { href?: string; children: ReactNode; kind?: 'ink' | 'line' | 'white'; onClick?: () => void }) {
  const k = {
    ink: 'bg-[oklch(0.2_0.02_258)] text-white shadow-[inset_0_1px_0_oklch(1_0_0/0.12)] hover:bg-[oklch(0.27_0.025_258)]',
    line: 'bg-raised text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)] hover:bg-[var(--neutral-2)]',
    white: 'bg-white text-[oklch(0.2_0.02_258)] hover:bg-[oklch(0.95_0_0)]',
  }[kind]
  const cls = `inline-flex h-10 items-center gap-1.5 rounded-[6px] px-4 text-[14.5px] font-medium transition-[background-color,scale] duration-150 active:scale-[0.96] ${k}`
  const inner = (
    <>
      {children}
      {kind !== 'line' && <ChevronRight size={15} className="-mr-1 opacity-70" />}
    </>
  )
  return href ? (
    <a href={href} className={cls}>
      {inner}
    </a>
  ) : (
    <button onClick={onClick} className={cls}>
      {inner}
    </button>
  )
}

/** a section: an id for the side list, a heading row, then its cells */
export function Row({ id, title, rest, children }: { id: string; title: string; rest?: ReactNode; children: ReactNode }) {
  return (
    <section id={id} className={`scroll-mt-20 border-b ${LINE} last:border-b-0`}>
      <div className={`border-b ${LINE} px-6 pt-16 pb-10 sm:px-10`}>
        <h2 className="text-[26px] leading-[1.2] font-medium tracking-[-0.02em] text-fg-1">{title}</h2>
        {rest && <p className="mt-2 max-w-[720px] text-[17px] leading-[1.55] text-fg-3 [&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-6)] [&_a]:underline-offset-[3px]">{rest}</p>}
      </div>
      {children}
    </section>
  )
}

/** cells side by side, split by hairlines */
export function Cells({ cols = 2, children }: { cols?: 1 | 2 | 3 | 4; children: ReactNode }) {
  const c = { 1: '', 2: 'md:grid-cols-2', 3: 'md:grid-cols-3', 4: 'md:grid-cols-2 xl:grid-cols-4' }[cols]
  return <div className={`grid ${c} [&>*]:border-[var(--neutral-4)] max-md:[&>*+*]:border-t md:[&>*:not(:first-child)]:border-l`}>{children}</div>
}

/** one cell: a bold lead and a grey continuation, then whatever it shows */
export function Cell({ lead, rest, children, className = '', pad = true }: { lead?: string; rest?: ReactNode; children?: ReactNode; className?: string; pad?: boolean }) {
  return (
    <div className={`relative min-w-0 overflow-hidden ${pad ? 'px-6 py-10 sm:px-10' : ''} ${className}`}>
      {lead && (
        <p className="max-w-[520px] text-[17px] leading-[1.55] text-pretty">
          <span className="font-medium text-fg-1">{lead}</span> <span className="text-fg-3">{rest}</span>
        </p>
      )}
      {children}
    </div>
  )
}

/** numbered mono tabs across the full width, the chosen one underlined */
export function Tabs({ items, at, onPick }: { items: string[]; at: number; onPick: (i: number) => void }) {
  return (
    <div role="tablist" className={`grid border-t ${LINE}`} style={{ gridTemplateColumns: `repeat(${items.length}, minmax(0, 1fr))` }}>
      {items.map((t, i) => (
        <button
          key={t}
          role="tab"
          aria-selected={i === at}
          onClick={() => onPick(i)}
          className={`relative flex h-12 items-center gap-2 px-4 text-left font-mono text-[11.5px] tracking-[0.08em] uppercase transition-colors duration-150 sm:px-6 ${i > 0 ? `border-l ${LINE}` : ''} ${i === at ? 'text-fg-1' : 'text-fg-4 hover:text-fg-2'}`}
        >
          <span className={i === at ? 'text-[var(--accent)]' : ''}>{String(i + 1).padStart(2, '0')}</span>
          <span className="truncate max-sm:hidden">{t}</span>
          <span aria-hidden className={`absolute right-0 bottom-0 left-0 h-[2px] origin-left bg-[var(--accent)] transition-transform duration-300 ${i === at ? 'scale-x-100' : 'scale-x-0'}`} />
        </button>
      ))}
    </div>
  )
}

/** the dark band with a blueprint grid (MindCloud's full service section), for the close */
export function Dark({ children, id }: { children: ReactNode; id?: string }) {
  return (
    <section id={id} data-nav-dark className="relative isolate overflow-hidden bg-[oklch(0.19_0.02_258)] text-white">
      <div aria-hidden className="absolute inset-0 -z-10 bg-[linear-gradient(oklch(1_0_0/0.05)_1px,transparent_1px),linear-gradient(90deg,oklch(1_0_0/0.05)_1px,transparent_1px)] bg-[size:80px_80px] [mask:radial-gradient(ellipse_at_70%_50%,#000,transparent_75%)]" />
      {children}
    </section>
  )
}

/** a list of ticks, as a plan's features are listed */
export function Ticks({ items, tone = 'fg' }: { items: ReactNode[]; tone?: 'fg' | 'white' }) {
  return (
    <ul className="flex flex-col gap-2.5">
      {items.map((x, i) => (
        <li key={i} className={`flex gap-2.5 text-[14.5px] leading-[1.5] ${tone === 'white' ? 'text-[oklch(1_0_0/0.8)]' : 'text-fg-2'}`}>
          <svg viewBox="0 0 16 16" className={`mt-[3px] size-3.5 shrink-0 ${tone === 'white' ? 'text-white' : 'text-fg-1'}`} fill="none" stroke="currentColor" strokeWidth="2" aria-hidden>
            <path d="M3 8.5l3 3 7-7" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
          <span>{x}</span>
        </li>
      ))}
    </ul>
  )
}
