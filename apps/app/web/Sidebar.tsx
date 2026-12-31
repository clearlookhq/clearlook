import { useEffect, useRef, useState, type ReactNode } from 'react'
import { AnimatePresence, LayoutGroup, motion } from 'motion/react'
import { PanelLeft, Settings, Sparkles } from 'lucide-react'
import type { Me, Project } from './lib/api'
import { navigate } from './lib/router'
import { Mark } from './Mark'
import { UserMenu } from './UserMenu'
import { ProjectMenu } from './ProjectMenu'

/* ─────────────────────────────────────────────────────────
 * SIDEBAR
 *
 *   64 px   project: mark, name, switcher; collapse toggle
 *   ─────   full-width hairline
 *   groups  the first group has no label (it is home); the rest
 *           have a quiet label with a small filled caret that
 *           folds them; 36 px rows 2 px apart, 18 px outline icons in a soft
 *           grey; the current page on a white pill (1 px ring,
 *           a whisper of shadow) that slides between rows
 *   - - -   fine dashed rules between groups (3 on, 4 off)
 *   bottom  a dashed rule; Settings, the tour; a hairline; your account
 *           (the list above fades where it scrolls under an edge)
 *
 *   Collapsed: a 64 px rail, labels as tooltips. Remembered.
 *   Phones: the same panel slides in over the page.
 * ───────────────────────────────────────────────────────── */

export type NavItem = { id: string; label: string; icon: ReactNode }
export type NavGroup = { id: string; label: string; items: string[] }

const EASE = [0.32, 0.72, 0, 1] as const
const PILL = { type: 'spring', duration: 0.32, bounce: 0 } as const
const HOVER = 'hover-fine:bg-hover'
const DASH = { backgroundImage: 'linear-gradient(to right, var(--line-strong) 3px, transparent 3px)', backgroundSize: '7px 1px' }

function useStored<T>(key: string, initial: T): [T, (v: T) => void] {
  const [v, setV] = useState<T>(() => {
    try {
      const raw = localStorage.getItem(key)
      return raw === null ? initial : (JSON.parse(raw) as T)
    } catch {
      return initial
    }
  })
  const set = (n: T) => {
    setV(n)
    try {
      localStorage.setItem(key, JSON.stringify(n))
    } catch {
      /* private mode: the choice lasts this visit */
    }
  }
  return [v, set]
}

export function useSidebarCollapsed() {
  return useStored('nav.collapsed', false)
}

type Props = {
  project: Project
  me: Me
  items: readonly NavItem[]
  groups: NavGroup[]
  section: string
  collapsed: boolean
  onCollapse: (v: boolean) => void
  onSignedOut: () => void
  onNavigate?: () => void
  /** pointed at: its code can come ahead of the click */
  onAhead?: (id: string) => void
  /** under the menu, above your account: the phone drawer puts light and dark here */
  footer?: ReactNode
}

export function Sidebar({ project, me, items, groups, section, collapsed, onCollapse, onSignedOut, onNavigate, onAhead, footer }: Props) {
  const [folded, setFolded] = useStored<string[]>('nav.folded', [])
  const navRef = useRef<HTMLElement>(null)
  const [edge, setEdge] = useState({ top: false, bottom: false })
  useEffect(() => {
    const el = navRef.current
    if (!el) return
    const measure = () => setEdge({ top: el.scrollTop > 1, bottom: el.scrollTop + el.clientHeight < el.scrollHeight - 1 })
    measure()
    el.addEventListener('scroll', measure, { passive: true })
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    for (const c of el.children) ro.observe(c)
    return () => (el.removeEventListener('scroll', measure), ro.disconnect())
  }, [collapsed, folded])
  // the list fades into the edge it runs under, so it reads as more to scroll, not as cut off
  const fade = `linear-gradient(to bottom, ${edge.top ? 'transparent' : '#000'}, #000 ${edge.top ? '24px' : '0px'}, #000 calc(100% - ${edge.bottom ? '32px' : '0px'}), ${edge.bottom ? 'transparent' : '#000'})`
  const byId = new Map(items.map((i) => [i.id, i]))
  const go = (id: string) => {
    navigate(`/p/${project.id}/${id}`)
    onNavigate?.()
  }
  return (
    <div className="flex h-full flex-col">
      {/* project */}
      <div className={`flex h-16 shrink-0 items-center border-b border-line ${collapsed ? 'justify-center' : 'gap-1 pr-3 pl-3'}`}>
        {collapsed ? (
          <button onClick={() => onCollapse(false)} aria-label="Expand the sidebar" title="Expand the sidebar" className={`press group relative flex size-10 items-center justify-center rounded-[10px] ${HOVER}`}>
            <span className="transition-opacity duration-150 group-hover:opacity-0">
              <Mark />
            </span>
            <PanelLeft className="absolute size-5 text-fg-3 opacity-0 transition-opacity duration-150 group-hover:opacity-100" strokeWidth={1.5} />
          </button>
        ) : (
          <>
            <ProjectMenu project={project} me={me} />
            <button
              onClick={() => onCollapse(true)}
              aria-label="Collapse the sidebar"
              title="Collapse the sidebar"
              className={`press flex size-9 shrink-0 items-center justify-center rounded-[10px] text-fg-4 hover-fine:text-fg-2 ${HOVER} max-md:hidden`}
            >
              <PanelLeft className="size-5" strokeWidth={1.5} />
            </button>
          </>
        )}
      </div>

      <LayoutGroup id="sidebar">
        {/* pages */}
        <nav ref={navRef} aria-label="Main" style={{ maskImage: fade, WebkitMaskImage: fade }} className={`min-h-0 flex-1 overflow-y-auto pt-3 pb-3 [scrollbar-width:none] ${collapsed ? 'px-3' : 'px-4'}`}>
          {groups.map((g, gi) => {
            const open = collapsed || gi === 0 || !folded.includes(g.id)
            return (
              <div key={g.id}>
                {gi > 0 && <div aria-hidden className="my-3 h-px" style={DASH} />}
                {!collapsed && gi > 0 && (
                  <button
                    onClick={() => setFolded(open ? [...folded, g.id] : folded.filter((x) => x !== g.id))}
                    aria-expanded={open}
                    className="press mb-1 flex h-6 items-center gap-1.5 rounded-[6px] px-3 text-[12.5px] text-fg-4 transition-colors hover-fine:text-fg-2"
                  >
                    {g.label}
                    <svg viewBox="0 0 6 6" className={`size-1.5 fill-current transition-transform duration-200 ${open ? 'rotate-90' : ''}`} aria-hidden>
                      <path d="M1 0.5 L5 3 L1 5.5 Z" />
                    </svg>
                  </button>
                )}
                <AnimatePresence initial={false}>
                  {open && (
                    <motion.ul
                      initial={{ height: 0, opacity: 0 }}
                      animate={{ height: 'auto', opacity: 1, transition: { duration: 0.24, ease: EASE } }}
                      exit={{ height: 0, opacity: 0, transition: { duration: 0.18, ease: EASE } }}
                      // room around the rows so the pill's ring and shadow are never cut off
                      className="-mx-1.5 -my-1 flex flex-col gap-0.5 overflow-hidden px-1.5 py-1"
                    >
                      {g.items.map((id) => {
                        const it = byId.get(id)
                        return it ? <Item key={id} item={it} active={section === id} collapsed={collapsed} onClick={() => go(id)} onAhead={() => onAhead?.(id)} /> : null
                      })}
                    </motion.ul>
                  )}
                </AnimatePresence>
              </div>
            )
          })}
        </nav>

        {/* bottom */}
        <div className={`shrink-0 ${collapsed ? 'px-3' : 'px-4'}`}>
          <div aria-hidden className="h-px" style={DASH} />
        </div>
        <ul className={`flex shrink-0 flex-col gap-0.5 pt-2 pb-2 ${collapsed ? 'px-3' : 'px-4'}`}>
          <Item item={{ id: 'settings', label: 'Settings', icon: <Settings /> }} active={section === 'settings'} collapsed={collapsed} onClick={() => go('settings')} onAhead={() => onAhead?.('settings')} />
          <Item item={{ id: 'tour', label: 'Take the tour', icon: <Sparkles /> }} active={false} collapsed={collapsed} onClick={() => (dispatchEvent(new Event('app:tour')), onNavigate?.())} />
        </ul>
        {/* public beta: a quiet tag, and where feedback goes */}
        {!collapsed && (
          <p className="flex shrink-0 items-center gap-2 px-7 pb-2 text-[12px] text-fg-4">
            <span className="inline-flex h-5 items-center rounded-[6px] bg-accent-soft px-1.5 text-[11px] leading-none font-medium text-accent-text">Beta</span>
            <a href="mailto:hello@clearlook.dev?subject=Clearlook%20beta%20feedback" className="hover-fine:text-fg-2">Send feedback</a>
          </p>
        )}
      </LayoutGroup>
      {footer && <div className="shrink-0 px-4 pb-2.5">{footer}</div>}
      <div className="shrink-0 border-t border-line px-3 py-2.5" style={{ paddingBottom: 'max(10px, env(safe-area-inset-bottom))' }}>
        <UserMenu me={me} projectId={project.id} onSignedOut={onSignedOut} variant="row" compact={collapsed} />
      </div>
    </div>
  )
}

function Item({ item, active, collapsed, onClick, onAhead }: { item: NavItem; active: boolean; collapsed: boolean; onClick: () => void; onAhead?: () => void }) {
  return (
    <li>
      <button
        onClick={onClick}
        onPointerEnter={onAhead}
        onFocus={onAhead}
        aria-current={active ? 'page' : undefined}
        aria-label={collapsed ? item.label : undefined}
        title={collapsed ? item.label : undefined}
        className={`press group relative flex h-9 w-full items-center rounded-[10px] text-[14px] transition-colors duration-150 ${collapsed ? 'justify-center' : 'gap-3 px-3'} ${
          active ? 'text-fg-1' : `text-fg-2 hover-fine:text-fg-1 ${HOVER}`
        }`}
      >
        {active && (
          <motion.span
            layoutId="nav-pill"
            transition={PILL}
            aria-hidden
            className="absolute inset-0 rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--line),0_1px_1px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_2px_4px_-1px_oklch(from_var(--shadow-ink)_l_c_h/0.05)]"
          />
        )}
        <span className={`relative flex size-5 shrink-0 items-center justify-center transition-colors duration-150 [&_svg]:size-[18px] [&_svg]:stroke-[1.6] ${active ? 'text-fg-1' : 'text-fg-4 group-hover:text-fg-3'}`}>{item.icon}</span>
        {!collapsed && <span className="relative truncate">{item.label}</span>}
      </button>
    </li>
  )
}
