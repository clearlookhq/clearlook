import { useEffect, useState } from 'react'
import { Banknote, Globe, LayoutGrid, Search, Users } from 'lucide-react'
import { navigate } from '../lib/router'

/* ─────────────────────────────────────────────────────────
 * MOBILE BAR: phones only (below md), Linear's bottom bar in our style
 *   left    a floating pill: Web, People, Revenue, then More (the whole menu, as the drawer)
 *   right   a round search button: the command palette
 *   place   12px above the bottom edge and the home indicator (safe area), in thumb reach
 *   scroll  tucks away while you scroll down a page, comes back as soon as you scroll up,
 *           so it never covers what you are reading for long
 * Pages leave room for it with pb-[var(--mobile-bar)] (app.css sets it below md, 0 above).
 * ───────────────────────────────────────────────────────── */

const TABS = [
  { id: 'web', label: 'Web', icon: <Globe /> },
  { id: 'people', label: 'People', icon: <Users /> },
  { id: 'revenue', label: 'Revenue', icon: <Banknote /> },
]

const btn = 'press relative flex size-11 items-center justify-center rounded-full transition-colors duration-150 [&_svg]:size-[20px] [&_svg]:stroke-[1.6]'

export function MobileBar({ projectId, section, onMore, onSearch, moreOpen }: { projectId: number; section: string; onMore: () => void; onSearch: () => void; moreOpen: boolean }) {
  const hidden = useTucked()
  // floating docks (the Web page's date bar) sit above the bar, and follow it down when it tucks away
  useEffect(() => {
    document.documentElement.classList.toggle('bar-tucked', hidden)
    return () => document.documentElement.classList.remove('bar-tucked')
  }, [hidden])
  const inTabs = TABS.some((t) => t.id === section)
  return (
    <nav
      aria-label="Main"
      className={`fixed inset-x-0 z-30 flex items-center justify-center gap-2 px-4 transition-transform duration-300 ease-[cubic-bezier(0.32,0.72,0,1)] md:hidden ${hidden ? 'translate-y-[calc(100%+24px)]' : ''}`}
      style={{ bottom: 'calc(12px + env(safe-area-inset-bottom))' }}
    >
      <div className="flex items-center gap-0.5 rounded-full bg-raised p-1 shadow-[0_0_0_1px_var(--neutral-5),0_12px_32px_-10px_oklch(from_var(--shadow-ink)_l_c_h/0.28),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.12)]">
        {TABS.map((t) => {
          const on = section === t.id
          return (
            <button key={t.id} onClick={() => navigate(`/p/${projectId}/${t.id}`)} aria-label={t.label} aria-current={on ? 'page' : undefined} className={`${btn} w-14 ${on ? 'bg-pressed text-fg-1' : 'text-fg-3'}`}>
              {t.icon}
            </button>
          )
        })}
        <button onClick={onMore} aria-label="Everything else" aria-expanded={moreOpen} className={`${btn} w-14 ${!inTabs || moreOpen ? 'bg-pressed text-fg-1' : 'text-fg-3'}`}>
          <LayoutGrid />
        </button>
      </div>
      <button
        onClick={onSearch}
        aria-label="Search and commands"
        className={`${btn} size-[52px] bg-raised text-fg-2 shadow-[0_0_0_1px_var(--neutral-5),0_12px_32px_-10px_oklch(from_var(--shadow-ink)_l_c_h/0.28),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.12)]`}
      >
        <Search />
      </button>
    </nav>
  )
}

/** true while the page is being scrolled down (past the first screenful's top), false on any scroll up */
function useTucked() {
  const [tucked, set] = useState(false)
  useEffect(() => {
    let last = scrollY
    let raf = 0
    const on = () => {
      cancelAnimationFrame(raf)
      raf = requestAnimationFrame(() => {
        const y = scrollY
        const d = y - last
        // near the bottom it stays: the end of a page is where its actions are
        const end = y + innerHeight >= document.documentElement.scrollHeight - 80
        if (y < 80 || d < -6 || end) set(false)
        else if (d > 6) set(true)
        last = y
      })
    }
    addEventListener('scroll', on, { passive: true })
    return () => (removeEventListener('scroll', on), cancelAnimationFrame(raf))
  }, [])
  return tucked
}
