import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Activity, BarChart3, Bell, Bug, Filter, Globe2, LayoutGrid, Link2, Repeat, TrendingUp, Users, Wrench, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'

/* ─────────────────────────────────────────────────────────
 * TOUR: a short card on first arrival (and from the user menu)
 *   left    a small live copy of the app you can click: its tabs,
 *           its charts; the words on the right drive it too
 *   right   a label, a title, two lines where the key words are
 *           buttons (dotted underline) that switch the copy
 *   foot    dots for the pages, Back and Next
 *   motion  the card rises from 0.97 out of a blur, 0.3s; the copy
 *           changes with a 6px slide and a blur, 0.28s; dots widen
 *           for the current page
 * Shown once: localStorage "tour.done".
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const LAST = 4 // five pages: the project, Insights, Dashboards, People, Monitoring and Tools
type Place = 'web' | 'insights' | 'dashboards' | 'people'
type Spot = Place | 'tools' // the copy also shows Monitoring and Tools, which has no single page to open
type Kind = 'trends' | 'funnels' | 'retention'

export function useTour() {
  const [open, setOpen] = useState(false)
  useEffect(() => {
    try {
      if (localStorage.getItem('tour.pending') === '1') setOpen(true)
    } catch {
      /* private mode: no tour */
    }
    const show = () => setOpen(true)
    addEventListener('app:tour', show)
    return () => removeEventListener('app:tour', show)
  }, [])
  const close = () => {
    setOpen(false)
    try {
      localStorage.removeItem('tour.pending')
      localStorage.setItem('tour.done', '1')
    } catch {
      /* fine */
    }
  }
  return { open, close }
}

function Word({ on, onClick, children }: { on: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      onPointerEnter={onClick}
      className={`rounded-[4px] font-medium underline decoration-dotted underline-offset-4 transition-colors duration-150 ${on ? 'text-accent-text decoration-[color-mix(in_oklab,var(--accent)_60%,transparent)]' : 'text-fg-1 decoration-[var(--neutral-7)] hover-fine:text-accent-text'}`}
    >
      {children}
    </button>
  )
}

export function Tour({ open, onClose, onGo }: { open: boolean; onClose: () => void; onGo: (place: Place) => void }) {
  const [page, setPage] = useState(0)
  const [place, setPlace] = useState<Spot>('web')
  const [kind, setKind] = useState<Kind>('trends')
  useEffect(() => {
    if (open) (setPage(0), setPlace('web'), setKind('trends'))
  }, [open])
  useEffect(() => {
    if (!open) return
    const k = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      if (e.key === 'ArrowRight') setPage((p) => Math.min(LAST, p + 1))
      if (e.key === 'ArrowLeft') setPage((p) => Math.max(0, p - 1))
    }
    addEventListener('keydown', k)
    return () => removeEventListener('keydown', k)
  }, [open, onClose])
  useEffect(() => {
    setPlace((['web', 'insights', 'dashboards', 'people', 'tools'] as const)[page] ?? 'web')
  }, [page])

  const pages = [
    {
      label: 'Your project',
      title: 'Five steps around.',
      body: (
        <>
          <Word on={place === 'web'} onClick={() => setPlace('web')}>
            Web
          </Word>{' '}
          shows who visits and from where. Next come{' '}
          <Word on={place === 'insights'} onClick={() => setPlace('insights')}>
            Insights
          </Word>
          ,{' '}
          <Word on={place === 'dashboards'} onClick={() => setPlace('dashboards')}>
            Dashboards
          </Word>
          ,{' '}
          <Word on={place === 'people'} onClick={() => setPlace('people')}>
            People
          </Word>
          , and the{' '}
          <Word on={place === 'tools'} onClick={() => setPlace('tools')}>
            tools
          </Word>{' '}
          that watch your site.
        </>
      ),
    },
    {
      label: 'Insights',
      title: 'Ask in a sentence.',
      body: (
        <>
          A{' '}
          <Word on={kind === 'trends'} onClick={() => setKind('trends')}>
            trend
          </Word>{' '}
          counts something over time. A{' '}
          <Word on={kind === 'funnels'} onClick={() => setKind('funnels')}>
            funnel
          </Word>{' '}
          shows where people stop.{' '}
          <Word on={kind === 'retention'} onClick={() => setKind('retention')}>
            Retention
          </Word>{' '}
          shows who comes back. Save any of them to a dashboard.
        </>
      ),
    },
    {
      label: 'Dashboards',
      title: 'Start from a template.',
      body: <>Pick one, match its steps to your own events, and it builds itself. You can send any dashboard to email or Slack every week.</>,
    },
    {
      label: 'People',
      title: 'Every person and company.',
      body: <>See what each person did, in order, and which company they belong to. A visitor joins their profile when they sign in.</>,
    },
    {
      label: 'Monitoring and Tools',
      title: 'Know when something breaks.',
      body: <>Uptime checks your site around the clock. Errors shows what broke and for whom. Alerts tell you when a number moves. Links makes short links that count every click.</>,
    },
  ]
  const p = pages[page]
  return createPortal(
    <AnimatePresence>
      {open && (
        <>
          <motion.div key="scrim" className="fixed inset-0 z-[90] bg-[oklch(from_var(--shadow-ink)_l_c_h/0.2)]" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} onClick={onClose} />
          <div className="pointer-events-none fixed inset-0 z-[91] flex items-center justify-center p-4">
            <motion.div
              role="dialog"
              aria-modal="true"
              aria-label="A short tour"
              initial={{ opacity: 0, scale: 0.97, y: 8, filter: 'blur(4px)' }}
              animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.3, ease: EASE } }}
              exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.15 } }}
              className="pointer-events-auto w-[min(820px,100%)] rounded-[20px] bg-[color-mix(in_oklab,var(--raised)_55%,transparent)] p-1.5 shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_28px_64px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.32)] backdrop-blur-xl"
            >
              <div className="grid overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--line)] md:grid-cols-[1.05fr_1fr]">
                {/* the live copy */}
                <div className="relative hidden min-h-[380px] bg-[var(--neutral-2)] p-4 md:block">
                  <Mini place={place} kind={kind} onPlace={setPlace} onKind={setKind} />
                </div>
                {/* the words */}
                <div className="relative flex min-h-[380px] flex-col p-7">
                  <button onClick={onClose} aria-label="Close" className="hit press absolute top-3 right-3 flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
                    <X className="size-4" />
                  </button>
                  <div className="flex items-center gap-2 text-sm">
                    <span className="rounded-[5px] bg-accent-soft px-1.5 leading-5 text-accent-text">Welcome</span>
                    <span className="text-fg-3">{p.label}</span>
                  </div>
                  <AnimatePresence mode="wait" initial={false}>
                    <motion.div
                      key={page}
                      className="mt-auto"
                      initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
                      animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
                      exit={{ opacity: 0, y: -4, filter: 'blur(3px)' }}
                      transition={{ duration: 0.28, ease: EASE }}
                    >
                      <h2 className="text-2xl leading-8 font-medium tracking-[-0.015em] text-fg-1">{p.title}</h2>
                      <p className="mt-2 text-md leading-relaxed text-pretty text-fg-3">{p.body}</p>
                    </motion.div>
                  </AnimatePresence>
                  <div className="mt-8 flex items-center gap-2">
                    <div className="flex items-center gap-1.5" aria-label={`Page ${page + 1} of ${pages.length}`}>
                      {pages.map((_, i) => (
                        <motion.button
                          key={i}
                          aria-label={`Page ${i + 1}`}
                          onClick={() => setPage(i)}
                          className="h-1.5 rounded-full transition-opacity duration-[var(--dur-1)] hover-fine:opacity-70"
                          animate={{ width: i === page ? 18 : 6, backgroundColor: i === page ? 'var(--fg-1)' : 'var(--neutral-6)' }}
                          transition={{ duration: 0.3, ease: EASE }}
                        />
                      ))}
                    </div>
                    <span className="flex-1" />
                    {page > 0 && (
                      <Button variant="ghost" onClick={() => setPage(page - 1)}>
                        Back
                      </Button>
                    )}
                    {page < LAST ? (
                      <Button variant="primary" onClick={() => setPage(page + 1)}>
                        Next
                      </Button>
                    ) : (
                      <Button variant="primary" onClick={() => (onClose(), onGo('dashboards'))}>
                        Open Dashboards
                      </Button>
                    )}
                  </div>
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

/* the little app: real tabs you can click, simple drawings of each place */
function Mini({ place, kind, onPlace, onKind }: { place: Spot; kind: Kind; onPlace: (p: Spot) => void; onKind: (k: Kind) => void }) {
  const tabs: { id: Spot; icon: ReactNode; label: string }[] = [
    { id: 'web', icon: <Globe2 />, label: 'Web' },
    { id: 'insights', icon: <BarChart3 />, label: 'Insights' },
    { id: 'dashboards', icon: <LayoutGrid />, label: 'Dashboards' },
    { id: 'people', icon: <Users />, label: 'People' },
    { id: 'tools', icon: <Wrench />, label: 'Tools' },
  ]
  return (
    <div className="flex h-full flex-col overflow-hidden rounded-[12px] bg-panel shadow-[0_0_0_1px_var(--neutral-6),0_8px_24px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.2)]">
      <div className="flex h-10 items-center gap-1 border-b border-[var(--neutral-5)] px-2">
        {tabs.map((t) => (
          <button key={t.id} onClick={() => onPlace(t.id)} className={`relative flex h-7 items-center gap-1.5 rounded-[7px] px-1.5 text-[13px] [&_svg]:size-3.5 ${place === t.id ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}>
            {place === t.id && <motion.span layoutId="mini-tab" className="absolute inset-0 rounded-[7px] bg-[var(--neutral-3)]" transition={{ duration: 0.4, ease: EASE }} />}
            <span className="relative flex items-center gap-1.5">
              {t.icon}
              {t.label}
            </span>
          </button>
        ))}
      </div>
      <div className="relative flex-1 p-4">
        <AnimatePresence mode="wait" initial={false}>
          <motion.div
            key={place + (place === 'insights' ? kind : '')}
            className="h-full"
            initial={{ opacity: 0, x: 6, filter: 'blur(3px)' }}
            animate={{ opacity: 1, x: 0, filter: 'blur(0px)' }}
            exit={{ opacity: 0, x: -6, filter: 'blur(3px)' }}
            transition={{ duration: 0.28, ease: EASE }}
          >
            {place === 'web' && <MiniWeb />}
            {place === 'insights' && <MiniInsight kind={kind} onKind={onKind} />}
            {place === 'dashboards' && <MiniBoards />}
            {place === 'people' && <MiniPeople />}
            {place === 'tools' && <MiniTools />}
          </motion.div>
        </AnimatePresence>
      </div>
    </div>
  )
}

const LINE = 'M0 46 L25 40 L50 42 L75 30 L100 34 L125 22 L150 26 L175 14 L200 18'

function MiniWeb() {
  return (
    <div>
      <div className="grid grid-cols-3 gap-[3px] rounded-[10px] bg-[var(--neutral-3)] p-[3px]">
        {[
          ['Visitors', '5,262'],
          ['Visits', '5,313'],
          ['Bounce', '52%'],
        ].map(([k, v]) => (
          <div key={k} className="rounded-[7px] bg-panel px-2.5 py-2 shadow-[0_0_0_1px_var(--neutral-6)]">
            <div className="text-[10px] text-fg-3">{k}</div>
            <div className="tabular text-md text-fg-1">{v}</div>
          </div>
        ))}
      </div>
      <svg viewBox="0 0 200 60" className="mt-4 h-28 w-full" preserveAspectRatio="none">
        <motion.path d={LINE} fill="none" stroke="var(--accent)" strokeWidth="2" vectorEffect="non-scaling-stroke" initial={{ pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ duration: 0.8, ease: EASE }} />
      </svg>
      <div className="mt-3 flex flex-col gap-1.5">
        {[
          ['Direct', 62],
          ['Search', 24],
          ['Social', 14],
        ].map(([k, v]) => (
          <div key={k} className="flex items-center gap-2 text-[11px] text-fg-2">
            <span className="w-12">{k}</span>
            <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-[var(--neutral-3)]">
              <motion.span className="block h-full rounded-full bg-accent" initial={{ width: 0 }} animate={{ width: `${v}%` }} transition={{ duration: 0.6, ease: EASE }} />
            </span>
            <span className="tabular w-7 text-right text-fg-3">{v}%</span>
          </div>
        ))}
      </div>
    </div>
  )
}

function MiniInsight({ kind, onKind }: { kind: Kind; onKind: (k: Kind) => void }) {
  const kinds: { id: Kind; icon: ReactNode }[] = [
    { id: 'trends', icon: <TrendingUp /> },
    { id: 'funnels', icon: <Filter /> },
    { id: 'retention', icon: <Repeat /> },
  ]
  return (
    <div>
      <div className="flex w-fit items-center gap-0.5 rounded-[9px] bg-[var(--neutral-3)] p-[3px]">
        {kinds.map((k) => (
          <button
            key={k.id}
            onClick={() => onKind(k.id)}
            className={`relative flex h-6 items-center rounded-[6px] px-2 text-[11px] capitalize [&_svg]:size-3 transition-colors duration-[var(--dur-1)] ${kind === k.id ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}
          >
            {kind === k.id && <motion.span layoutId="mini-kind" className="absolute inset-0 rounded-[6px] bg-raised shadow-[0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.12)]" transition={{ duration: 0.4, ease: EASE }} />}
            <span className="relative flex items-center gap-1">
              {k.icon}
              {k.id}
            </span>
          </button>
        ))}
      </div>
      <p className="mt-3 text-[13px] text-fg-2">{kind === 'trends' ? '9,896 people visited in 30 days.' : kind === 'funnels' ? '5% of visitors went on to sign up.' : '56% came back in week 1.'}</p>
      {kind === 'trends' && (
        <svg viewBox="0 0 200 60" className="mt-3 h-36 w-full" preserveAspectRatio="none">
          <motion.path d={LINE} fill="none" stroke="var(--accent)" strokeWidth="2" vectorEffect="non-scaling-stroke" initial={{ pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ duration: 0.8, ease: EASE }} />
        </svg>
      )}
      {kind === 'funnels' && (
        <div className="mt-3 flex h-36 items-end gap-2">
          {[100, 34, 9].map((v, i) => (
            <motion.div key={i} className="flex-1 rounded-t-[6px] bg-accent" style={{ opacity: 1 - i * 0.2 }} initial={{ height: 0 }} animate={{ height: `${v}%` }} transition={{ duration: 0.5, ease: EASE, delay: i * 0.06 }} />
          ))}
        </div>
      )}
      {kind === 'retention' && (
        <div className="mt-3 grid grid-cols-6 gap-1">
          {Array.from({ length: 24 }, (_, i) => {
            const row = Math.floor(i / 6)
            const col = i % 6
            const v = col === 0 ? 100 : Math.max(8, 58 - col * 8 - row * 3)
            return (
              <motion.span
                key={i}
                className="h-7 rounded-[5px]"
                style={{ backgroundColor: `color-mix(in oklab, var(--accent) ${Math.round(8 + v * 0.78)}%, var(--panel))`, backgroundImage: 'repeating-linear-gradient(115deg, oklch(1 0 0 / 0.22) 0 1.5px, transparent 1.5px 7px)' }}
                initial={{ opacity: 0 }}
                animate={{ opacity: col > 5 - row ? 0.25 : 1 }}
                transition={{ duration: 0.3, delay: row * 0.04 }}
              />
            )
          })}
        </div>
      )}
    </div>
  )
}

function MiniBoards() {
  const t = ['Product overview', 'Activation', 'Retention', 'B2B account health']
  return (
    <div className="grid grid-cols-2 gap-2">
      {t.map((x, i) => (
        <motion.div key={x} className="rounded-[10px] p-3 shadow-[inset_0_0_0_1px_var(--neutral-6)]" initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.35, ease: EASE, delay: i * 0.05 }}>
          <div className="text-[12px] text-fg-1">{x}</div>
          <svg viewBox="0 0 100 30" className="mt-2 h-10 w-full" preserveAspectRatio="none">
            <path d={i % 2 ? 'M0 24 L25 20 L50 22 L75 12 L100 14' : 'M0 22 L25 18 L50 10 L75 14 L100 6'} fill="none" stroke="var(--accent)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
          </svg>
        </motion.div>
      ))}
    </div>
  )
}

function MiniTools() {
  const rows: [ReactNode, string, string, string][] = [
    [<Activity key="u" />, 'Uptime', 'All checks up', '99.98%'],
    [<Bug key="e" />, 'Errors', 'TypeError in checkout', '3 new'],
    [<Bell key="a" />, 'Alerts', 'Sign ups fell 30%', '1 open'],
    [<Link2 key="l" />, 'Links', 'Spring newsletter', '1,204'],
  ]
  return (
    <div className="overflow-hidden rounded-[10px] shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      {rows.map(([icon, k, note, v], i) => (
        <motion.div
          key={k}
          className="flex h-12 items-center gap-2.5 border-b border-[var(--neutral-5)] px-3 text-[12px] last:border-b-0"
          initial={{ opacity: 0, x: 6 }}
          animate={{ opacity: 1, x: 0 }}
          transition={{ duration: 0.3, ease: EASE, delay: i * 0.05 }}
        >
          <span className="flex size-6 items-center justify-center rounded-[7px] bg-[var(--neutral-3)] text-fg-2 [&_svg]:size-3.5">{icon}</span>
          <span className="min-w-0 flex-1">
            <span className="block text-fg-1">{k}</span>
            <span className="block truncate text-[11px] text-fg-3">{note}</span>
          </span>
          <span className="tabular text-fg-2">{v}</span>
        </motion.div>
      ))}
    </div>
  )
}

function MiniPeople() {
  const ppl = [
    ['Liam Kim', 'Kora Studio', '22 hours ago'],
    ['Ada Rossi', 'Juniper Labs', '1 day ago'],
    ['Lena Ndlovu', 'Savanna Health', '2 days ago'],
    ['Yuki Kim', 'Kora Studio', '3 days ago'],
  ]
  return (
    <div className="overflow-hidden rounded-[10px] shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      {ppl.map(([n, c, t], i) => (
        <motion.div
          key={n}
          className="flex h-10 items-center gap-2 border-b border-[var(--neutral-5)] px-3 text-[12px] last:border-b-0"
          initial={{ opacity: 0, x: 6 }}
          animate={{ opacity: 1, x: 0 }}
          transition={{ duration: 0.3, ease: EASE, delay: i * 0.05 }}
        >
          <span className="flex size-5 items-center justify-center rounded-full bg-[var(--neutral-3)] text-[8px] text-fg-2">
            {n
              .split(' ')
              .map((w) => w[0])
              .join('')}
          </span>
          <span className="text-fg-1">{n}</span>
          <span className="flex-1 truncate text-fg-3">{c}</span>
          <span className="text-fg-4">{t}</span>
        </motion.div>
      ))}
    </div>
  )
}
