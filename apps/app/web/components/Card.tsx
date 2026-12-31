import { createContext, useContext, type ReactNode } from 'react'
import { DockActions, DockTitle, useDockSlot } from './DockLayout'

/** a page whose cards all share one body height (Web): set it here; a maximised card grows freely */
export const CardHeight = createContext<number | null>(null)
import { AskAbout } from './AskCard'

/** The app's card (Web overview, Map): a soft band with the title and actions, then the content
 * on a raised inner panel. Inside a DockLayout its title is the drag handle. */
export function Card({ title, action, children, label }: { title: ReactNode; action?: ReactNode; children: ReactNode; label: string }) {
  const fixed = useContext(CardHeight)
  const slot = useDockSlot()
  const h = fixed && !slot?.maximised ? fixed : null
  return (
    // measured from the reference: band #f0f0f0, no stroke; inner card the page colour with a
    // #dfdfdf hairline, a white top highlight and a soft drop; inset 3px; radius 10 / 7
    <section aria-label={label} className="flex flex-col rounded-[10px] bg-[var(--neutral-3)] p-[3px] pt-0">
      <header className="flex min-h-11 flex-wrap items-center gap-x-4 gap-y-1 py-1 pr-[15px] pl-[12px]">
        <DockTitle fallback={title} />
        <span className="flex-1" />
        {action}
        <AskAbout label={label} />
        <DockActions />
      </header>
      <div
        style={h ? { height: h } : undefined}
        className={`flex flex-col rounded-[7px] ${h ? 'overflow-y-auto overflow-x-hidden [scrollbar-width:thin]' : 'min-h-[220px] flex-1 overflow-hidden'} bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]`}
      >
        {children}
      </div>
    </section>
  )
}
