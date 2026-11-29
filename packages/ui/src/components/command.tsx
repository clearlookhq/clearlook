import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Search, CornerDownLeft } from 'lucide-react'
import { cn } from './cn'
import { Kbd } from './primitives'

/* ─────────────────────────────────────────────────────────
 * COMMAND MENU (Linear pattern)
 * ⌘K opens it from anywhere. Type to filter, arrows to move,
 * Enter to run. Groups keep their order; the highlight glides.
 * Opens with scale 0.98 → 1 and a short blur, closes faster.
 * ───────────────────────────────────────────────────────── */

export type Command = {
  /** other words people type for it ("install", "snippet"), lower case */
  keywords?: string[]
  id: string
  label: string
  group: string
  icon?: ReactNode
  shortcut?: string[]
  /** shown before the label, joined by chevrons: Dashboards › Product overview */
  crumbs?: string[]
  /** a quiet detail at the right (an email, a type) */
  hint?: string
  run: () => void
}

/** the typed letters, lit in blue wherever they appear */
function Lit({ text, q }: { text: string; q: string }) {
  const s = q.trim()
  const at = s ? text.toLowerCase().indexOf(s.toLowerCase()) : -1
  if (at < 0) return <>{text}</>
  return (
    <>
      {text.slice(0, at)}
      <mark className="rounded-[3px] bg-[color-mix(in_oklab,var(--accent)_12%,transparent)] text-accent-text">{text.slice(at, at + s.length)}</mark>
      {text.slice(at + s.length)}
    </>
  )
}

export function useHotkey(key: string, fn: () => void) {
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === key) {
        e.preventDefault()
        fn()
      }
    }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [key, fn])
}

export function CommandMenu({ open, onClose, commands, search }: { open: boolean; onClose: () => void; commands: Command[]; /** live results for what is typed (people, dashboards); shown first */ search?: (q: string) => Promise<Command[]> }) {
  const [q, setQ] = useState('')
  const [i, setI] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)

  const [found, setFound] = useState<Command[]>([])
  const [searching, setSearching] = useState(false)
  useEffect(() => {
    const s = q.trim()
    if (!search || s.length < 2) return setFound([])
    let alive = true
    setSearching(true)
    const t = setTimeout(() => {
      search(s)
        .then((r) => alive && setFound(r))
        .catch(() => alive && setFound([]))
        .finally(() => alive && setSearching(false))
    }, 160)
    return () => {
      alive = false
      clearTimeout(t)
    }
  }, [q, search])
  const results = useMemo(() => {
    const s = q.trim().toLowerCase()
    const local = s ? commands.filter((c) => c.label.toLowerCase().includes(s) || c.group.toLowerCase().includes(s) || c.crumbs?.some((x) => x.toLowerCase().includes(s)) || c.keywords?.some((x) => x.includes(s))) : commands
    return [...found, ...local]
  }, [q, commands, found])
  const groups = useMemo(() => {
    const m = new Map<string, Command[]>()
    results.forEach((c) => m.set(c.group, [...(m.get(c.group) ?? []), c]))
    return [...m]
  }, [results])

  useEffect(() => {
    if (open) {
      setQ('')
      setI(0)
      requestAnimationFrame(() => input.current?.focus())
    }
  }, [open])
  useEffect(() => setI(0), [q])
  useEffect(() => {
    list.current?.querySelector(`[data-i="${i}"]`)?.scrollIntoView({ block: 'nearest' })
  }, [i])

  const run = (c?: Command) => {
    if (!c) return
    onClose()
    c.run()
  }

  let n = -1
  return (
    <AnimatePresence>
      {open && (
        <div className="fixed inset-0 z-50 flex items-start justify-center px-4 pt-[14vh]">
          <motion.div
            className="absolute inset-0 bg-[oklch(from_var(--canvas)_l_c_h/0.55)] backdrop-blur-[2px]"
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0, transition: { duration: 0.12 } }}
            onClick={onClose}
          />
          <motion.div
            role="dialog"
            aria-label="Command menu"
            initial={{ opacity: 0, scale: 0.98, y: -4, filter: 'blur(4px)' }}
            animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)' }}
            exit={{ opacity: 0, scale: 0.985, transition: { duration: 0.12, ease: [0.4, 0, 1, 1] } }}
            transition={{ type: 'spring', duration: 0.28, bounce: 0 }}
            className="relative w-full max-w-[640px] overflow-hidden rounded-[16px] bg-raised shadow-[0_0_0_1px_var(--line),0_28px_64px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.32)]"
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown') (e.preventDefault(), setI((v) => Math.min(v + 1, results.length - 1)))
              if (e.key === 'ArrowUp') (e.preventDefault(), setI((v) => Math.max(v - 1, 0)))
              if (e.key === 'Enter') run(groups.flatMap(([, c]) => c)[i])
              if (e.key === 'Escape') onClose()
            }}
          >
            <div className="flex h-14 items-center gap-3 px-5 shadow-[0_1px_0_var(--line)]">
              <Search className="size-5 text-fg-2" strokeWidth={1.75} />
              <input
                ref={input}
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder="Search people, dashboards, insights and pages"
                className="flex-1 bg-transparent text-lg text-fg-1 outline-none placeholder:text-fg-4 [@media(pointer:coarse)]:text-[16px]"
              />
              {searching && <span className="size-3.5 animate-spin rounded-full border-[1.5px] border-[var(--neutral-6)] border-t-fg-2" aria-hidden />}
              <Kbd>esc</Kbd>
            </div>
            <div ref={list} className="max-h-[420px] overflow-y-auto pb-2">
              {groups.length === 0 && <div className="px-3 py-10 text-center text-md text-fg-3">{searching ? 'Searching' : `Nothing matches "${q}"`}</div>}
              {groups.map(([g, cs]) => (
                <div key={g} className="pt-2">
                  <div className="px-5 pt-2 pb-1.5 text-sm text-fg-3">{g}</div>
                  {cs.map((c) => {
                    n++
                    const k = n
                    const on = k === i
                    return (
                      <button
                        key={c.id}
                        data-i={k}
                        onMouseMove={() => setI(k)}
                        onClick={() => run(c)}
                        className={cn('relative flex h-11 w-full items-center gap-3 border-b border-[var(--neutral-4)] px-5 text-left text-md last:border-b-0', on ? 'text-fg-1' : 'text-fg-1')}
                      >
                        {on && <motion.span layoutId="cmd-hl" className="absolute inset-0 bg-[var(--neutral-2)]" transition={{ type: 'spring', duration: 0.2, bounce: 0 }} />}
                        {c.icon && <span className="relative flex text-fg-3 [&_svg]:size-4 [&_svg]:stroke-[1.75]">{c.icon}</span>}
                        <span className="relative flex min-w-0 flex-1 items-center gap-2">
                          {c.crumbs?.map((x) => (
                            <span key={x} className="flex shrink-0 items-center gap-2 text-fg-2">
                              <Lit text={x} q={q} />
                              <span className="text-fg-4" aria-hidden>
                                ›
                              </span>
                            </span>
                          ))}
                          <span className="truncate">
                            <Lit text={c.label} q={q} />
                          </span>
                        </span>
                        {c.hint && <span className="relative max-w-[40%] shrink-0 truncate text-sm text-fg-3">{c.hint}</span>}
                        {c.shortcut && (
                          <span className="relative flex gap-1">
                            {c.shortcut.map((s) => (
                              <Kbd key={s}>{s}</Kbd>
                            ))}
                          </span>
                        )}
                        {on && <CornerDownLeft className="relative size-3.5 text-fg-4" />}
                      </button>
                    )
                  })}
                </div>
              ))}
            </div>
          </motion.div>
        </div>
      )}
    </AnimatePresence>
  )
}
