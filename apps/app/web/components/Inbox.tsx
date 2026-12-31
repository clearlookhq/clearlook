import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Activity, Archive, ArchiveRestore, Bell, BellOff, Bug, Check, Download, Link2, Settings2, ShieldAlert, Sparkles, TrendingUp } from 'lucide-react'
import { api } from '../lib/api'
import { navigate } from '../lib/router'

/* ─────────────────────────────────────────────────────────
 * INBOX (the bell), after the reference and Linear's inbox
 *   bell     beside the theme switcher; a blue count for unread
 *            important things, a small dot when only small ones wait
 *   popover  "Notifications" and Mark all as read; tabs Inbox (n),
 *            General (n) | Archived, and a gear for alert settings
 *   Inbox    what matters: crashes, errors that came back or keep
 *            happening, sites down, big changes (these also email)
 *   General  the small things: new minor errors, test environments,
 *            info alerts (in-app only, never email)
 *   shell    our card: a grey band (title, gear; pill tabs with
 *            counts, Mark all as read) round a white list
 *   row      a soft round icon in the kind's colour with the unread
 *            dot on its shoulder; the subject as the title, the time
 *            at the right, one line of what happened, project; then
 *            quiet text actions (Open in blue · Archive)
 *   motion   opens from the bell (scale 0.97, 4px blur, 0.22s);
 *            rows leave by sliding right as they're archived
 * ───────────────────────────────────────────────────────── */

type Item = { id: string; project_id: number; project: string; source: string; severity: string; status: string; title: string; summary: string; link: string; count: number; at: string; unread: boolean; archived: boolean }
type Tab = 'inbox' | 'general' | 'archived'

const EASE = [0.32, 0.72, 0, 1] as const

// each kind of thing gets its own icon and tint
const KIND: Record<string, { icon: ReactNode; hue: number }> = {
  errors: { icon: <Bug />, hue: 25 },
  uptime: { icon: <Activity />, hue: 70 },
  analytics: { icon: <TrendingUp />, hue: 255 },
  rules: { icon: <Sparkles />, hue: 290 },
  security: { icon: <ShieldAlert />, hue: 50 },
  export: { icon: <Download />, hue: 200 },
  links: { icon: <Link2 />, hue: 160 },
}

export function InboxBell({ projectId }: { projectId: number }) {
  const [open, setOpen] = useState(false)
  const [tab, setTab] = useState<Tab>('inbox')
  const [items, setItems] = useState<Item[] | null>(null)
  const [unread, setUnread] = useState<{ inbox?: number; general?: number }>({})
  const bell = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const reduce = useReducedMotion()

  const load = useCallback(
    async (t: Tab = tab) => {
      try {
        const r = await api<{ items: Item[]; unread: { inbox?: number; general?: number } }>(`/api/inbox?tab=${t}`)
        setItems(r.items)
        setUnread(r.unread)
      } catch {
        setItems((x) => x ?? [])
      }
    },
    [tab],
  )

  // the count stays fresh: every minute, and when the tab comes back into view
  useEffect(() => {
    load('inbox')
    const t = setInterval(() => document.visibilityState === 'visible' && load(open ? tab : 'inbox'), 60_000)
    return () => clearInterval(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  useEffect(() => {
    if (open) load(tab)
  }, [open, tab, load])

  // close on Escape or a click outside
  useEffect(() => {
    if (!open) return
    const key = (e: KeyboardEvent) => e.key === 'Escape' && (setOpen(false), bell.current?.focus())
    const down = (e: PointerEvent) => {
      const t = e.target as Node
      if (!panel.current?.contains(t) && !bell.current?.contains(t)) setOpen(false)
    }
    addEventListener('keydown', key)
    addEventListener('pointerdown', down)
    return () => (removeEventListener('keydown', key), removeEventListener('pointerdown', down))
  }, [open])

  const readAll = async () => {
    setItems((xs) => xs?.map((x) => ({ ...x, unread: false })) ?? null)
    setUnread((u) => ({ ...u, [tab]: 0 }))
    await api('/api/inbox/read', { all: true, tab }).catch(() => {})
    load(tab)
  }
  const archive = async (it: Item, on: boolean) => {
    setItems((xs) => xs?.filter((x) => x.id !== it.id) ?? null)
    await api('/api/inbox/archive', { ids: [it.id], archived: on }).catch(() => {})
    load(tab)
  }
  const openItem = async (it: Item) => {
    setOpen(false)
    if (it.unread) api('/api/inbox/read', { ids: [it.id] }).then(() => load(tab)).catch(() => {})
    navigate(it.link || `/p/${it.project_id}/alerts`)
  }

  const big = unread.inbox ?? 0
  const small = unread.general ?? 0
  const rect = bell.current?.getBoundingClientRect()

  return (
    <>
      <button
        ref={bell}
        onClick={() => setOpen((v) => !v)}
        aria-label={big ? `Notifications, ${big} unread` : 'Notifications'}
        aria-expanded={open}
        aria-haspopup="dialog"
        className={`press relative flex size-9 items-center justify-center rounded-[10px] transition-colors duration-150 ${open ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1'}`}
      >
        <Bell className="size-[18px]" strokeWidth={1.5} />
        <AnimatePresence initial={false}>
          {big > 0 ? (
            <motion.span
              key="n"
              initial={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }}
              animate={{ scale: 1, opacity: 1, filter: 'blur(0px)' }}
              exit={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }}
              transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
              className="tabular absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-accent px-1 text-[10px] leading-none font-medium text-white shadow-[0_0_0_2px_var(--surface)]"
            >
              {big > 99 ? '99+' : big}
            </motion.span>
          ) : small > 0 ? (
            <motion.span key="dot" initial={{ scale: 0.25, opacity: 0 }} animate={{ scale: 1, opacity: 1 }} exit={{ scale: 0.25, opacity: 0 }} className="absolute top-1.5 right-1.5 size-2 rounded-full bg-[var(--neutral-9)] shadow-[0_0_0_2px_var(--surface)]" />
          ) : null}
        </AnimatePresence>
      </button>

      {createPortal(
        <AnimatePresence>
          {open && rect && (
            <motion.div
              ref={panel}
              role="dialog"
              aria-label="Notifications"
              initial={reduce ? { opacity: 0 } : { opacity: 0, scale: 0.97, y: -4, filter: 'blur(4px)' }}
              animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.22, ease: EASE } }}
              exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.12 } }}
              style={{ top: rect.bottom + 8, right: Math.max(12, innerWidth - rect.right - 8), transformOrigin: 'top right' }}
              className="fixed z-[80] flex max-h-[min(640px,calc(100dvh-80px))] w-[min(420px,calc(100vw-24px))] flex-col overflow-hidden rounded-[20px] bg-raised shadow-[0_0_0_1px_var(--line),0_20px_48px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.3),0_4px_12px_-4px_oklch(from_var(--shadow-ink)_l_c_h/0.08)]"
            >
              <header className="flex items-center gap-3 px-6 pt-5 pb-3">
                <h2 className="flex-1 text-[17px] font-semibold tracking-[-0.01em] text-fg-1">Notifications</h2>
                {tab !== 'archived' && (unread[tab] ?? 0) > 0 && (
                  <button onClick={readAll} className="press -mr-1.5 rounded-[7px] px-1.5 py-0.5 text-md text-fg-3 transition-colors hover-fine:text-fg-1">
                    Mark all as read
                  </button>
                )}
              </header>
              <nav className="flex items-center gap-6 px-6 shadow-[inset_0_-1px_0_var(--line)]" aria-label="Notification lists">
                {(
                  [
                    ['inbox', 'Inbox', big],
                    ['general', 'General', small],
                  ] as const
                ).map(([id, label, n]) => (
                  <TabButton key={id} on={tab === id} onClick={() => setTab(id)}>
                    {label}
                    {n > 0 && <span className={`tabular ml-1.5 inline-flex h-[18px] min-w-[18px] items-center justify-center rounded-full px-1.5 text-[11px] font-medium ${id === 'inbox' ? 'bg-[oklch(0.66_0.17_42)] text-white' : 'bg-[var(--neutral-4)] text-fg-2'}`}>{n}</span>}
                  </TabButton>
                ))}
                <span aria-hidden className="-mx-2 h-4 w-px bg-[var(--line-strong)]" />
                <TabButton on={tab === 'archived'} onClick={() => setTab('archived')}>
                  Archived
                </TabButton>
                <span className="flex-1" />
                <button
                  onClick={() => (setOpen(false), navigate(`/p/${projectId}/alerts`))}
                  aria-label="Alert settings"
                  title="Alert settings: who is emailed, and for what"
                  className="hit press -mr-1.5 flex size-7 items-center justify-center rounded-full text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1"
                >
                  <Settings2 className="size-[18px]" strokeWidth={1.6} />
                </button>
              </nav>

              <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain [scrollbar-width:thin]">
                {items === null ? (
                  <div className="flex flex-col gap-5 px-6 py-5">
                    {[0, 1, 2].map((i) => (
                      <div key={i} className="flex gap-3">
                        <span className="size-9 animate-pulse rounded-full bg-[var(--neutral-3)]" />
                        <span className="flex flex-1 flex-col gap-2 pt-1">
                          <span className="h-3 w-4/5 animate-pulse rounded-full bg-[var(--neutral-3)]" />
                          <span className="h-2.5 w-2/5 animate-pulse rounded-full bg-[var(--neutral-3)]" />
                        </span>
                      </div>
                    ))}
                  </div>
                ) : items.length === 0 ? (
                  <Empty tab={tab} />
                ) : (
                  <ul className="pb-1">
                    <AnimatePresence initial={false}>
                      {items.map((it) => (
                        <Row key={it.id} it={it} tab={tab} onOpen={() => openItem(it)} onArchive={() => archive(it, tab !== 'archived')} />
                      ))}
                    </AnimatePresence>
                  </ul>
                )}
              </div>
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
    </>
  )
}

function TabButton({ on, onClick, children }: { on: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button onClick={onClick} aria-pressed={on} className={`relative flex h-10 items-center text-md transition-colors duration-150 ${on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}>
      {children}
      {on && <motion.span layoutId="inbox-tab" transition={{ type: 'spring', duration: 0.3, bounce: 0 }} className="absolute inset-x-0 -bottom-px h-[2px] rounded-full bg-accent" />}
    </button>
  )
}

/** Today at 08:21 · Yesterday · 29 Nov at 14:02 · 29 Nov 2025 */
function when(iso: string) {
  const d = new Date(iso)
  const now = new Date()
  const time = d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
  if (d.toDateString() === now.toDateString()) return `Today at ${time}`
  if (d.toDateString() === new Date(now.getTime() - 864e5).toDateString()) return 'Yesterday'
  if (d.getFullYear() !== now.getFullYear()) return d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
  return `${d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })} at ${time}`
}

/** the sentence: the thing it is about in ink, what happened in grey (after the reference) */
function Sentence({ title }: { title: string }) {
  const ink = 'font-medium text-fg-1'
  const i = title.indexOf(': ')
  if (i > 0 && i <= 48) {
    return (
      <>
        <span className="text-fg-3">{title.slice(0, i)}</span> <span className={ink}>{title.slice(i + 2)}</span>
      </>
    )
  }
  const m = title.match(/^(\S+\.\S+)\s+(.*)$/) // "cf-art.example is down"
  if (m) {
    return (
      <>
        <span className={ink}>{m[1]}</span> <span className="text-fg-3">{m[2]}</span>
      </>
    )
  }
  return <span className={ink}>{title}</span>
}

// a steady colour per project, spread round the wheel
const projectHue = (id: number) => (id * 137.5) % 360

function Row({ it, tab, onOpen, onArchive }: { it: Item; tab: Tab; onOpen: () => void; onArchive: () => void }) {
  const k = KIND[it.source] ?? { icon: <Bell />, hue: 255 }
  const meta = [when(it.at), it.project, it.count > 1 ? `${it.count.toLocaleString()} times` : '', it.status === 'resolved' ? 'Fixed' : ''].filter(Boolean)
  return (
    <motion.li layout initial={false} exit={{ opacity: 0, x: 24, transition: { duration: 0.2, ease: EASE } }} className="group relative px-6">
      <button onClick={onOpen} className="flex w-full gap-3 py-4 pr-7 text-left shadow-[inset_0_-1px_0_var(--line)] group-last:shadow-none">
        {/* unread: a dot in the margin */}
        {it.unread && <span aria-label="Unread" className="absolute top-[30px] left-[11px] size-[7px] rounded-full bg-accent" />}
        {/* where it happened (the project, in its own colour), with what happened as the badge */}
        <span aria-hidden className="relative mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-full text-[15px] font-semibold" style={{ background: `oklch(0.94 0.04 ${projectHue(it.project_id)})`, color: `oklch(0.5 0.13 ${projectHue(it.project_id)})` }}>
          {(it.project.replace(/^www\./, '')[0] ?? '?').toUpperCase()}
          <span className="absolute -right-1 -bottom-1 flex size-[18px] items-center justify-center rounded-full text-white shadow-[0_0_0_2px_var(--raised)] [&>svg]:size-[10px] [&>svg]:stroke-[2.5]" style={{ background: it.status === 'resolved' ? 'var(--positive)' : `oklch(0.6 0.17 ${k.hue})` }}>
            {it.status === 'resolved' ? <Check /> : k.icon}
          </span>
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="line-clamp-2 text-md leading-[22px] text-pretty">
            <Sentence title={it.title} />
          </span>
          <span className="mt-1 truncate text-sm text-fg-3">{meta.join(' • ')}</span>
        </span>
      </button>
      <button
        onClick={onArchive}
        aria-label={tab === 'archived' ? 'Move back to the inbox' : 'Archive'}
        title={tab === 'archived' ? 'Move back' : 'Archive'}
        className="hit press absolute top-4 right-4 flex size-7 items-center justify-center rounded-[7px] text-fg-3 opacity-0 transition-[opacity,background-color,color] duration-150 group-hover:opacity-100 hover-fine:bg-hover hover-fine:text-fg-1 focus-visible:opacity-100"
      >
        {tab === 'archived' ? <ArchiveRestore className="size-4" strokeWidth={1.75} /> : <Archive className="size-4" strokeWidth={1.75} />}
      </button>
    </motion.li>
  )
}

function Empty({ tab }: { tab: Tab }) {
  const [title, body] =
    tab === 'inbox'
      ? ['You’re all caught up', 'Crashes, errors that come back or keep happening, and sites going down show here and in your email.']
      : tab === 'general'
        ? ['Nothing small waiting', 'New minor errors and other small alerts land here, without emailing you.']
        : ['Nothing archived', 'Archive a notification to put it away. It comes back if the problem returns.']
  return (
    <div className="flex flex-col items-center px-8 py-12 text-center">
      <span className="flex size-10 items-center justify-center rounded-full bg-[var(--neutral-3)] text-fg-3">
        <BellOff className="size-[18px]" strokeWidth={1.6} />
      </span>
      <p className="mt-3 text-md font-medium text-fg-1">{title}</p>
      <p className="mt-1 max-w-[280px] text-sm text-pretty text-fg-3">{body}</p>
    </div>
  )
}
