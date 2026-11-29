import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { ChevronLeft, ChevronRight, Maximize2, X } from 'lucide-react'
import { Avatar } from '@platform/ui/components/primitives'
import { useQuery } from '../lib/api'
import { navigate } from '../lib/router'
import { countryName, flag } from '../lib/geo'
import { ErrorNote } from './ErrorNote'
import { Timeline } from '../pages/People'

/* ─────────────────────────────────────────────────────────
 * PERSON PANEL (PRD 10.9, quick look)
 * Opened from any list of people. A detail panel:
 *   bar      the list it came from › who, then open full profile, ×
 *   head     avatar, name with a status badge, chips (company,
 *            country, channel)
 *   tabs     Details (each fact with a line saying what it is)
 *            and Activity (the same log as the profile)
 *   foot     Previous and Next through the list it came from
 *
 *   open    slides 24px in from the right with the iOS curve, 0.34s
 *   close   Esc, the ×, or a click outside; faster, ease in
 *   ←  →    move through the list
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

type Summary = { first_seen: string; last_seen: string; events: number; visits: number; uid: string; country: string; city_now: string; device: string; browser_now: string; os_now: string; first_channel: string; referrer: string; first_page: string }
type Ev = { timestamp: string; event: string; pathname: string; session_id: string; device_id: string; user_id: string; props: string }
type Prop = { user_id: string; key: string; value: string }
type Acct = { type: string; id: string; name: string }

export function PersonPanel({ projectId, id, unit = 'person', tz, onClose, ids = [], onMove, from = 'People' }: {
  projectId: number
  id: string
  unit?: 'person' | 'session'
  tz: string
  onClose: () => void
  /** the list it was opened from, for Previous and Next */
  ids?: string[]
  onMove?: (id: string) => void
  from?: string
}) {
  const [tab, setTab] = useState<'details' | 'activity'>('details')
  const q = useQuery<[Summary[], Ev[], Prop[], unknown[], Acct[]]>(projectId, { kind: 'person', id, unit })
  const box = useRef<HTMLDivElement>(null)
  const s = q.data?.[0]?.[0]
  const props = Object.fromEntries((q.data?.[2] ?? []).filter((p) => p.user_id === id).map((p) => [p.key, safe(p.value)]))
  const name = String(props.name ?? props.email ?? '') || (s?.uid ? s.uid : unit === 'session' ? 'A visit' : 'Anonymous visitor')
  const accounts = q.data?.[4] ?? []
  const at = ids.indexOf(id)
  const prev = at > 0 ? ids[at - 1] : null
  const next = at >= 0 && at < ids.length - 1 ? ids[at + 1] : null

  useEffect(() => {
    box.current?.focus()
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      if ((e.target as HTMLElement).closest('input,textarea')) return
      if (e.key === 'ArrowLeft' && prev) onMove?.(prev)
      if (e.key === 'ArrowRight' && next) onMove?.(next)
    }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [onClose, prev, next, onMove])

  const when = (iso?: string) => (iso ? new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: tz }).format(new Date(iso)) : '')
  const country = s?.country && s.country.charCodeAt(0) ? s.country : ''
  const facts: [string, string, ReactNode][] = s
    ? [
        ['Email', 'What they signed in with.', String(props.email ?? '')],
        ['User id', 'The id your site gives this person when they sign in.', s.uid ? <span className="font-mono text-base">{s.uid}</span> : ''],
        ['First seen', 'Their first event, anonymous ones included.', when(s.first_seen)],
        ['Last seen', 'Their most recent event.', when(s.last_seen)],
        ['Visits and events', 'Everything they did, in this project.', `${Number(s.visits).toLocaleString()} visits, ${Number(s.events).toLocaleString()} events`],
        ['Came from', 'The channel and site of their first visit.', [s.first_channel, s.referrer].filter(Boolean).join(', ')],
        ['First page', 'Where they landed the first time.', s.first_page],
        ['Device', 'What they use now.', [s.device, s.browser_now, s.os_now].filter(Boolean).join(', ')],
      ]
    : []

  // on the top layer: an animated (transformed) parent would trap a fixed panel inside it
  return createPortal(
    <>
      <motion.div className="fixed inset-0 z-40 bg-[oklch(from_var(--shadow-ink)_l_c_h/0.1)]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0, transition: { duration: 0.16 } }} onClick={onClose} />
      <motion.aside
        ref={box}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={name}
        initial={{ x: 24, opacity: 0 }}
        animate={{ x: 0, opacity: 1, transition: { duration: 0.34, ease: EASE } }}
        exit={{ x: 16, opacity: 0, transition: { duration: 0.18, ease: [0.4, 0, 1, 1] } }}
        className="fixed top-2 right-2 bottom-2 z-50 flex w-[min(560px,calc(100vw-16px))] flex-col overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--line),0_24px_56px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.3)] outline-none"
      >
        {/* bar */}
        <header className="flex h-12 shrink-0 items-center gap-1 border-b border-line pr-2 pl-4 text-base">
          <span className="text-fg-3">{from}</span>
          <span className="px-1 text-fg-4" aria-hidden>
            /
          </span>
          <span className="min-w-0 flex-1 truncate text-fg-1">{name}</span>
          {unit === 'person' && (
            <button onClick={() => (onClose(), navigate(`${location.pathname.replace(/\/(insights|dashboards|web).*$/, '')}/people/person/${encodeURIComponent(id)}`))} aria-label="Open the full profile" title="Open the full profile" className="hit press flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
              <Maximize2 className="size-4" />
            </button>
          )}
          <button onClick={onClose} aria-label="Close" className="hit press flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
            <X className="size-4" />
          </button>
        </header>

        <div className="min-h-0 flex-1 overflow-y-auto">
          <AnimatePresence mode="wait" initial={false}>
            <motion.div key={id} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0 }} transition={{ duration: 0.2, ease: EASE }}>
              {/* head */}
              <div className="px-6 pt-6">
                <Avatar name={name} size="xl" />
                <div className="mt-3 flex flex-wrap items-center gap-2">
                  <h2 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">{name}</h2>
                  {s && (
                    <span className={`rounded-[6px] px-1.5 text-sm leading-6 ${s.uid ? 'bg-accent-soft text-accent-text' : 'bg-[color-mix(in_oklab,var(--warning)_14%,var(--raised))] text-warning-text'}`}>{s.uid ? 'Identified' : 'Anonymous'}</span>
                  )}
                </div>
                <div className="mt-3 flex flex-wrap gap-1.5">
                  {accounts.slice(0, 2).map((a) => (
                    <Chip key={a.type + a.id} icon={<Avatar name={a.name || a.id} size="xs" square />}>
                      {a.name || a.id}
                    </Chip>
                  ))}
                  {country && <Chip icon={<span className="text-[12px] leading-none">{flag(country)}</span>}>{[s?.city_now, countryName(country)].filter(Boolean).join(', ')}</Chip>}
                  {s?.first_channel && <Chip>{s.first_channel}</Chip>}
                </div>
              </div>

              {/* tabs */}
              <div role="tablist" aria-label="Person" className="mt-5 flex gap-5 border-b border-line px-6 text-md">
                {(
                  [
                    ['details', 'Details'],
                    ['activity', 'Activity'],
                  ] as const
                ).map(([k, l]) => (
                  <button key={k} role="tab" aria-selected={tab === k} onClick={() => setTab(k)} className={`relative -mb-px pb-2.5 ${tab === k ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}>
                    {l}
                    {tab === k && <motion.span layoutId="panel-tab" className="absolute inset-x-0 -bottom-px h-0.5 rounded-full bg-fg-1" transition={{ duration: 0.3, ease: EASE }} />}
                  </button>
                ))}
              </div>

              <div className="px-6 py-5">
                {q.error && <ErrorNote error={q.error} />}
                {tab === 'details' ? (
                  <div className="flex flex-col gap-4 rounded-[12px] p-4 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
                    {facts.map(([label, help, v]) => (
                      <div key={label}>
                        <div className="text-md font-medium text-fg-1">{label}</div>
                        <div className="text-sm text-fg-3">{help}</div>
                        <div className="tabular mt-2 flex min-h-10 items-center rounded-[8px] bg-[var(--neutral-2)] px-3 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
                          {v || <span className="text-fg-4">Not known</span>}
                        </div>
                      </div>
                    ))}
                  </div>
                ) : (
                  <Timeline events={(q.data?.[1] ?? []).slice(0, 200)} tz={tz} more={false} onMore={() => {}} />
                )}
              </div>
            </motion.div>
          </AnimatePresence>
        </div>

        {/* foot */}
        {ids.length > 1 && (
          <footer className="shrink-0 p-3">
            <div className="flex h-11 items-center justify-between rounded-[10px] px-1.5 shadow-[inset_0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)]">
              <button disabled={!prev} onClick={() => prev && onMove?.(prev)} className="press flex h-8 items-center gap-1.5 rounded-[7px] px-2 text-md text-fg-2 enabled:hover-fine:bg-hover enabled:hover-fine:text-fg-1 disabled:opacity-40">
                <ChevronLeft className="size-4" /> Previous
              </button>
              <span className="tabular text-sm text-fg-4">
                {at + 1} of {ids.length}
              </span>
              <button disabled={!next} onClick={() => next && onMove?.(next)} className="press flex h-8 items-center gap-1.5 rounded-[7px] px-2 text-md text-fg-1 enabled:hover-fine:bg-hover disabled:opacity-40">
                Next <ChevronRight className="size-4" />
              </button>
            </div>
          </footer>
        )}
      </motion.aside>
    </>,
    document.body,
  )
}

function Chip({ icon, children }: { icon?: ReactNode; children: ReactNode }) {
  return (
    <span className="inline-flex h-7 items-center gap-1.5 rounded-[8px] bg-raised px-2 text-sm text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)]">
      {icon}
      {children}
    </span>
  )
}

function safe(v: string): unknown {
  try {
    return JSON.parse(v)
  } catch {
    return v
  }
}
