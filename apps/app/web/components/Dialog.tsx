import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Info, X } from 'lucide-react'

/* ─────────────────────────────────────────────────────────
 * DIALOG (one style for every modal)
 *   frame    a frosted white rim, 6px, round the card; radius 20
 *            outside, 14 inside (concentric)
 *   head     title, a line of help under it, × at the right; a
 *            hairline appears under it once the body scrolls
 *   body     fields: label, a line of description, then the control
 *   note     a tinted callout inside the body: accent for
 *            information, danger for "cannot be undone"
 *   foot     the actions, right aligned; the main one is blue
 *   motion   rises 8px from 0.97 out of a 4px blur, 0.3s iOS
 *            curve; leaves faster; Esc and the scrim close it
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

export function Dialog({
  open,
  title,
  help,
  note,
  tone = 'info',
  footer,
  onClose,
  children,
  width = 480,
}: {
  open: boolean
  title: string
  help?: ReactNode
  note?: ReactNode
  tone?: 'info' | 'danger'
  footer: ReactNode
  onClose: () => void
  children?: ReactNode
  width?: number
}) {
  const box = useRef<HTMLDivElement>(null)
  const [scrolled, setScrolled] = useState(false)
  const phone = usePhone()
  // the latest onClose, so a parent's re-render never re-runs the open effect (it would steal focus)
  const close = useRef(onClose)
  close.current = onClose
  useEffect(() => {
    if (!open) return
    setScrolled(false)
    const prev = document.activeElement as HTMLElement | null
    requestAnimationFrame(() => (box.current?.querySelector<HTMLElement>('input,textarea,[data-autofocus]') ?? box.current)?.focus())
    const k = (e: KeyboardEvent) => e.key === 'Escape' && close.current()
    addEventListener('keydown', k)
    return () => {
      removeEventListener('keydown', k)
      prev?.focus?.()
    }
  }, [open])
  return createPortal(
    <AnimatePresence>
      {open && (
        <>
          <motion.div key="scrim" className="fixed inset-0 z-[90] bg-[oklch(from_var(--shadow-ink)_l_c_h/0.16)]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0, transition: { duration: 0.15 } }} onClick={onClose} />
          {/* phones: a sheet from the bottom edge, full width, clear of the home indicator */}
          <div className="pointer-events-none fixed inset-0 z-[91] flex items-start justify-center px-4 pt-[10vh] max-sm:items-end max-sm:px-0 max-sm:pt-0">
            <motion.div
              key="frame"
              initial={phone ? { y: '100%' } : { opacity: 0, scale: 0.97, y: 8, filter: 'blur(4px)' }}
              animate={phone ? { y: 0, transition: { duration: 0.36, ease: EASE } } : { opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.3, ease: EASE } }}
              exit={phone ? { y: '100%', transition: { duration: 0.22, ease: [0.4, 0, 1, 1] } } : { opacity: 0, scale: 0.98, y: 4, transition: { duration: 0.14, ease: [0.4, 0, 1, 1] } }}
              style={{ width: phone ? '100%' : `min(${width + 12}px, 100%)` }}
              className="pointer-events-auto rounded-[20px] bg-[color-mix(in_oklab,var(--raised)_55%,transparent)] p-1.5 max-sm:rounded-b-none max-sm:pb-0 shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_28px_64px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.32),0_6px_16px_-6px_oklch(from_var(--shadow-ink)_l_c_h/0.12)] backdrop-blur-xl"
            >
              <div
                ref={box}
                role="dialog"
                aria-modal="true"
                aria-label={title}
                tabIndex={-1}
                className="flex max-h-[calc(100dvh-10vh-48px)] flex-col overflow-hidden rounded-[14px] bg-raised max-sm:max-h-[calc(100dvh-48px)] max-sm:rounded-b-none shadow-[0_0_0_1px_var(--line),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)] outline-none"
              >
                <header className={`flex shrink-0 items-start gap-3 px-6 pt-5 pb-4 max-sm:px-5 transition-[box-shadow] duration-200 ${scrolled ? 'shadow-[0_1px_0_var(--line)]' : ''}`}>
                  <div className="min-w-0 flex-1">
                    <h2 className="text-lg leading-7 font-medium tracking-[-0.01em] text-fg-1">{title}</h2>
                    {help && <p className="mt-0.5 text-md text-pretty text-fg-3">{help}</p>}
                  </div>
                  <button onClick={onClose} aria-label="Close" className="hit press -mt-0.5 -mr-2 flex size-8 items-center justify-center rounded-[8px] max-sm:-mt-1.5 max-sm:size-10 text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                    <X className="size-4" />
                  </button>
                </header>
                <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-6 pb-2 max-sm:px-5" onScroll={(e) => setScrolled(e.currentTarget.scrollTop > 0)}>
                  {children}
                  {note && <Callout tone={tone}>{note}</Callout>}
                </div>
                <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 px-6 pt-3 pb-6 max-sm:px-5 max-sm:pb-[max(16px,env(safe-area-inset-bottom))]">{footer}</footer>
              </div>
            </motion.div>
          </div>
        </>
      )}
    </AnimatePresence>,
    document.body,
  )
}

/** a tinted box with an icon in a ring: information, or a warning that cannot be undone */
export function Callout({ tone = 'info', children }: { tone?: 'info' | 'danger'; children: ReactNode }) {
  const c = tone === 'danger' ? 'var(--danger)' : 'var(--accent)'
  return (
    <div
      className="mt-4 flex items-start gap-2.5 rounded-[10px] px-3.5 py-3 text-md text-pretty"
      style={{ background: `color-mix(in oklab, ${c} 6%, var(--raised))`, boxShadow: `inset 0 0 0 1px color-mix(in oklab, ${c} 16%, transparent)`, color: tone === 'danger' ? 'var(--danger-text)' : 'var(--accent-text)' }}
    >
      <span className="mt-0.5 flex size-[18px] shrink-0 items-center justify-center rounded-full" style={{ boxShadow: `inset 0 0 0 1.5px currentColor` }}>
        <Info className="size-3" strokeWidth={2.5} />
      </span>
      <span>{children}</span>
    </div>
  )
}

/** a labelled field: label, a line of description, then the control */
export function Field({ label, description, children, hint }: { label: string; description?: ReactNode; children: ReactNode; hint?: ReactNode }) {
  return (
    <label className="flex flex-col">
      <span className="text-md font-medium text-fg-1">{label}</span>
      {description && <span className="mt-0.5 text-sm text-pretty text-fg-3">{description}</span>}
      <span className="mt-2 flex flex-col">{children}</span>
      {hint && <span className="mt-1.5 text-sm text-fg-3">{hint}</span>}
    </label>
  )
}

/** a choice drawn as a card with a radio: title, a line under it, blue when picked */
/** icon: a logo in place of the radio dot, for pickers where a click moves on at once */
export function RadioCard({ on, title, detail, aside, icon, onClick, onDoubleClick }: { on: boolean; title: ReactNode; detail?: ReactNode; aside?: ReactNode; icon?: ReactNode; onClick: () => void; onDoubleClick?: () => void }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={on}
      onClick={onClick}
      onDoubleClick={onDoubleClick}
      className={`press flex w-full items-center gap-3 rounded-[10px] px-3.5 py-3 text-left transition-[box-shadow,background-color] duration-150 ${on ? 'bg-[color-mix(in_oklab,var(--accent)_5%,var(--raised))] shadow-[inset_0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.1)]' : 'bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)] hover-fine:shadow-[inset_0_0_0_1px_var(--neutral-7)]'}`}
    >
      {icon ? (
        <span className="flex size-8 shrink-0 items-center justify-center rounded-[8px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)]">{icon}</span>
      ) : (
        <span className={`flex size-4 shrink-0 items-center justify-center rounded-full transition-[background-color,box-shadow] duration-150 ${on ? 'bg-accent' : 'bg-raised shadow-[inset_0_0_0_1px_var(--neutral-7)]'}`}>
          {on && <span className="size-1.5 rounded-full bg-white" />}
        </span>
      )}
      <span className="min-w-0 flex-1">
        <span className="flex items-center justify-between gap-2 text-md text-fg-1">
          {title}
          {aside && <span className="shrink-0 text-sm text-fg-4">{aside}</span>}
        </span>
        {detail && <span className="mt-0.5 block text-sm text-pretty text-fg-3">{detail}</span>}
      </span>
    </button>
  )
}

/** below the sm breakpoint (640px): modals open as bottom sheets */
export function usePhone() {
  const q = '(max-width: 639.98px)'
  const [on, set] = useState(() => typeof matchMedia !== 'undefined' && matchMedia(q).matches)
  useEffect(() => {
    const m = matchMedia(q)
    const f = () => set(m.matches)
    m.addEventListener('change', f)
    return () => m.removeEventListener('change', f)
  }, [])
  return on
}
