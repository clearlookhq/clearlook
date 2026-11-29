import { AnimatePresence, motion } from 'motion/react'
import { useMemo, useState, type ReactNode } from 'react'
import { ArrowLeft, ArrowRight, ChevronRight, ChevronsUpDown, Clock, Eye, Filter, MousePointerClick, Smartphone, Tent } from 'lucide-react'
import { BottomNav, PillSelect, RoundButton, TextTabs, InlineStat, FillRow, EventRow, Orb, SourceChip, ScoreRing, DotLegend, Term, DotGrid, CopyButton, Pulse, Globe } from '@platform/ui/components/product'
import { Switch, Input, Slider } from '@platform/ui/components/controls'
import { Avatar, Button, Divider } from '@platform/ui/components/primitives'
import { cn } from '@platform/ui/components/cn'
import { Mark } from './Mark'
import { navItems, liveItem, people, hours, lastHalfHour, activity, livePoints, slackIcon, faces } from './sample'

export type View = 'overview' | 'people' | 'person' | 'performance' | 'live' | 'settings'

/* ─────────────────────────────────────────────────────────
 * PRODUCT (Visitors structure, our materials)
 *   top bar      mark · project switcher · avatar
 *   column       960 wide, centred, no sidebar
 *   dock         icon nav, fixed at the bottom
 * View changes cross-fade with a 6px lift; no slide.
 * ───────────────────────────────────────────────────────── */

export function ProductPage({ view, setView }: { view: View; setView: (v: View) => void }) {
  const [person, setPerson] = useState(people[0])
  const [empty, setEmpty] = useState(false)
  return (
    <div className="relative min-h-[calc(100dvh-88px)] pb-28">
      <div className="mx-auto max-w-[1000px] px-4 sm:px-8">
        <TopBar />
      </div>
      <AnimatePresence mode="wait" initial={false}>
        <motion.div
          key={view + (empty ? '-e' : '')}
          initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
          animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
          exit={{ opacity: 0, y: -3, transition: { duration: 0.1 } }}
          transition={{ type: 'spring', duration: 0.35, bounce: 0 }}
        >
          {view === 'overview' && <Overview />}
          {view === 'people' && <People onOpen={(p) => (setPerson(p), setView('person'))} />}
          {view === 'person' && <Person p={person} onBack={() => setView('people')} />}
          {view === 'performance' && <Performance />}
          {view === 'live' && <Live empty={empty} setEmpty={setEmpty} />}
          {view === 'settings' && <SettingsView />}
        </motion.div>
      </AnimatePresence>
      <div className="pointer-events-none sticky bottom-5 mt-10 flex justify-center">
        <BottomNav className="pointer-events-auto" items={navItems} value={view === 'person' ? 'people' : view} onChange={(v) => setView(v as View)} live={liveItem(empty ? 0 : 3)} />
      </div>
    </div>
  )
}

function TopBar() {
  return (
    <div className="flex h-16 items-center gap-3">
      <Mark />
      <button className="press flex h-8 items-center gap-2 rounded-full pr-2 pl-1 text-md text-fg-1 hover-fine:bg-hover">
        <span className="flex size-6 items-center justify-center rounded-full bg-raised shadow-xs">
          <span className="size-2.5 rounded-[3px] bg-accent" />
        </span>
        acme.dev
        <ChevronsUpDown className="size-3.5 text-fg-3" />
      </button>
      <div className="flex-1" />
      <Avatar name="John" size="lg" />
    </div>
  )
}

function Column({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn('mx-auto max-w-[1000px] px-4 sm:px-8', className)}>{children}</div>
}

function Tile({ title, action, children, className }: { title: ReactNode; action?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={cn('flex flex-col rounded-2xl bg-raised p-1.5 shadow-sm', className)}>
      <header className="flex min-h-11 items-center gap-3 px-3.5 pt-1.5">
        <h3 className="min-w-0 flex-1 truncate text-lg text-fg-1">{title}</h3>
        {action}
      </header>
      <div className="flex flex-1 flex-col px-1.5 pt-2 pb-1.5">{children}</div>
    </section>
  )
}

function LinkPill({ children }: { children: ReactNode }) {
  return (
    <button className="press inline-flex h-7 items-center gap-1 rounded-full bg-surface pr-2 pl-3 text-sm text-fg-2 shadow-xs hover-fine:text-fg-1">
      {children}
      <ChevronRight className="size-3.5" />
    </button>
  )
}

/* ── Overview ───────────────────────────────────────────── */

function Overview() {
  const [range, setRange] = useState<'today' | '7d' | '30d'>('today')
  const [seriesOn, setSeriesOn] = useState<'people' | 'views'>('people')
  const [pages, setPages] = useState('top')
  const [src, setSrc] = useState('ref')
  return (
    <>
      <Column>
        <div className="flex items-center justify-between pt-4">
          <PillSelect label="Range" value={range} onChange={setRange} options={[{ id: 'today', label: 'Today' }, { id: '7d', label: '7 days' }, { id: '30d', label: '30 days' }]} />
          <RoundButton label="Filter"><Filter /></RoundButton>
        </div>
        <div className="mt-6 flex flex-wrap gap-x-10 gap-y-4">
          <InlineStat label="People" value="1,284" series="var(--accent)" active={seriesOn === 'people'} onClick={() => setSeriesOn('people')} change={{ text: '+12%', tone: 'up' }} />
          <InlineStat label="Views" value="3,402" series="var(--fg-4)" active={seriesOn === 'views'} onClick={() => setSeriesOn('views')} change={{ text: '+8%', tone: 'up' }} />
          <InlineStat label="Bounced" value="38.0%" change={{ text: '0%', tone: 'flat' }} />
          <InlineStat label="Duration" value="2m 14s" change={{ text: '+4%', tone: 'up' }} />
        </div>
      </Column>
      <DualChart focus={seriesOn} />
      <Column className="mt-8 grid gap-4 md:grid-cols-2">
        <Tile title={<><span>38 people</span> <span className="text-fg-3">in the last 30m</span></>} action={<LinkPill>Realtime</LinkPill>}>
          <Realtime />
        </Tile>
        <Tile title="Experience score" action={<LinkPill>Performance</LinkPill>}>
          <div className="flex items-center gap-5 px-2 pb-2">
            <ScoreRing score={67} size={76} />
            <div>
              <div className="text-lg text-fg-1">Needs work</div>
              <p className="text-md text-fg-3">About half your visitors had a good experience. Slow first paint is the main cause.</p>
            </div>
          </div>
        </Tile>
        <Tile title="Pages" action={<TextTabs value={pages} onChange={setPages} items={[{ id: 'top', label: 'Top' }, { id: 'in', label: 'Entered' }, { id: 'out', label: 'Exited' }]} />}>
          <div className="flex flex-col gap-1">
            {[['/', 842], ['/pricing', 391], ['/docs/self-host', 277], ['/auth/sign-up', 120]].map(([k, v]) => (
              <FillRow key={k} label={k} value={v} share={(v as number) / 842} />
            ))}
          </div>
        </Tile>
        <Tile title="Sources" action={<TextTabs value={src} onChange={setSrc} items={[{ id: 'ref', label: 'Referrer' }, { id: 'links', label: 'Links' }, { id: 'camp', label: 'Campaign', menu: true }]} />}>
          <div className="flex flex-col gap-1">
            <FillRow icon={slackIcon} label="Slack" value={412} share={1} />
            <FillRow icon={<ArrowRight />} label="Direct" value={318} share={318 / 412} />
            <FillRow label="github.com" value={201} share={201 / 412} />
            <FillRow label="news.ycombinator.com" value={88} share={88 / 412} />
          </div>
        </Tile>
      </Column>
    </>
  )
}

/** People and views across the day; scrub to read an hour. */
function DualChart({ focus }: { focus: 'people' | 'views' }) {
  const [hover, setHover] = useState<number | null>(null)
  const W = 1000
  const H = 300
  const max = Math.max(...hours.map((h) => h.views)) * 1.1
  const path = (key: 'people' | 'views') => {
    const pts = hours.map((h, i) => [(i / 23) * W, H - (h[key] / max) * (H - 20)] as const)
    let d = `M${pts[0][0]},${pts[0][1]}`
    for (let i = 0; i < pts.length - 1; i++) {
      const [x0, y0] = pts[i - 1] ?? pts[i]
      const [x1, y1] = pts[i]
      const [x2, y2] = pts[i + 1]
      const [x3, y3] = pts[i + 2] ?? pts[i + 1]
      d += ` C${x1 + (x2 - x0) / 6},${y1 + (y2 - y0) / 6} ${x2 - (x3 - x1) / 6},${y2 - (y3 - y1) / 6} ${x2},${y2}`
    }
    return d
  }
  const pPath = useMemo(() => path('people'), [])
  const vPath = useMemo(() => path('views'), [])
  const hx = hover !== null ? (hover / 23) * 100 : null
  return (
    <div className="relative mt-8">
      <svg
        viewBox={`0 0 ${W} ${H}`}
        preserveAspectRatio="none"
        className="block h-[240px] w-full sm:h-[300px]"
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect()
          setHover(Math.round(((e.clientX - r.left) / r.width) * 23))
        }}
        onPointerLeave={() => setHover(null)}
        role="img"
        aria-label="People and views by hour today"
      >
        <defs>
          <linearGradient id="pfill" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--accent)" stopOpacity="0.12" />
            <stop offset="1" stopColor="var(--accent)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <motion.path d={vPath} fill="none" stroke="var(--fg-4)" strokeOpacity={focus === 'views' ? 0.9 : 0.35} strokeWidth="1.75" vectorEffect="non-scaling-stroke"
          initial={{ pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ duration: 1, ease: [0.2, 0, 0, 1] }} />
        <path d={`${pPath} L${W},${H} L0,${H} Z`} fill="url(#pfill)" opacity={focus === 'people' ? 1 : 0.3} className="transition-opacity" />
        <motion.path d={pPath} fill="none" stroke="var(--accent)" strokeOpacity={focus === 'people' ? 1 : 0.4} strokeWidth="2" vectorEffect="non-scaling-stroke"
          initial={{ pathLength: 0 }} animate={{ pathLength: 1 }} transition={{ duration: 1, ease: [0.2, 0, 0, 1], delay: 0.1 }} />
      </svg>
      {hover !== null && hx !== null && (
        <>
          <span className="pointer-events-none absolute top-0 bottom-6 w-px bg-line-strong" style={{ left: `${hx}%` }} />
          <span className="tabular pointer-events-none absolute top-2 -translate-x-1/2 rounded-lg bg-inverse px-2.5 py-1.5 text-sm whitespace-nowrap text-inverse-fg shadow-md" style={{ left: `clamp(60px, ${hx}%, calc(100% - 60px))` }}>
            <span className="text-inverse-accent">{hours[hover].people}</span> people · {hours[hover].views} views
          </span>
        </>
      )}
      <div className="tabular relative mt-2 flex h-6 items-center justify-between px-4 text-xs text-fg-4 sm:px-8">
        <span>00:00</span>
        {hover !== null && hx !== null ? (
          <span className="absolute -translate-x-1/2 rounded-full bg-surface px-2 py-0.5 text-fg-2 shadow-xs" style={{ left: `clamp(32px, ${hx}%, calc(100% - 32px))` }}>
            {String(hover).padStart(2, '0')}:00
          </span>
        ) : null}
        <span>23:00</span>
      </div>
    </div>
  )
}

function Realtime() {
  const max = Math.max(...lastHalfHour)
  return (
    <div className="flex h-24 items-end gap-[3px] px-2 pb-2">
      {lastHalfHour.map((v, i) => (
        <motion.span
          key={i}
          className={cn('flex-1 origin-bottom rounded-full', v ? 'bg-accent' : 'bg-accent-soft-2')}
          style={{ height: v ? `${(v / max) * 100}%` : 6, opacity: v ? 0.55 + (v / max) * 0.45 : 1 }}
          initial={{ scaleY: 0 }}
          animate={{ scaleY: 1 }}
          transition={{ type: 'spring', duration: 0.5, bounce: 0, delay: i * 0.012 }}
        />
      ))}
    </div>
  )
}

/* ── People ─────────────────────────────────────────────── */

function People({ onOpen }: { onOpen: (p: (typeof people)[number]) => void }) {
  const [range, setRange] = useState<'week' | 'month'>('week')
  const [sort, setSort] = useState<'recent' | 'active'>('recent')
  return (
    <Column>
      <div className="pt-8 pb-10 text-center">
        <h1 className="text-2xl text-fg-1">People</h1>
        <p className="mt-1 text-md text-fg-3">{people.length} people this week</p>
      </div>
      <div className="flex items-center gap-2">
        <PillSelect label="Range" value={range} onChange={setRange} options={[{ id: 'week', label: 'This week' }, { id: 'month', label: 'This month' }]} />
        <div className="flex-1" />
        <PillSelect label="Sort" icon={<Clock />} value={sort} onChange={setSort} options={[{ id: 'recent', label: 'Recent' }, { id: 'active', label: 'Most active' }]} />
        <RoundButton label="Filter"><Filter /></RoundButton>
      </div>
      <ul className="mt-6 flex flex-col">
        {people.map((p, i) => (
          <motion.li key={p.id} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} transition={{ delay: i * 0.03, type: 'spring', duration: 0.3, bounce: 0 }}>
            <button
              onClick={() => onOpen(p)}
              className="group -mx-3 grid h-12 w-[calc(100%+24px)] grid-cols-[16px_20px_1fr_auto_56px] items-center gap-3 rounded-lg px-3 text-left hover-fine:bg-hover sm:grid-cols-[16px_20px_1fr_28px_150px_56px]"
            >
              <span className={cn('size-2.5 rounded-full', p.online ? 'bg-positive shadow-[0_0_0_3px_var(--positive-soft)]' : 'shadow-[inset_0_0_0_1px_var(--line-strong)]')} aria-label={p.online ? 'Online' : 'Offline'} />
              <Orb seed={p.id} />
              <span className="truncate text-md text-fg-1">{p.name}</span>
              <span className="hidden text-lg leading-none sm:inline">{p.flag}</span>
              <span className="justify-self-start">
                <SourceChip icon={p.source === 'Slack' ? slackIcon : p.source === 'Direct' ? <ArrowRight /> : undefined} label={p.source} muted={p.source === 'Direct'} />
              </span>
              <span className="tabular text-right text-md text-fg-4">{p.ago}</span>
            </button>
          </motion.li>
        ))}
      </ul>
    </Column>
  )
}

/* ── Person: split, journey on the right ────────────────── */

function Person({ p, onBack }: { p: (typeof people)[number]; onBack: () => void }) {
  return (
    <div className="grid min-h-[620px] md:grid-cols-2">
      <div className="px-4 pt-6 sm:px-8 md:pl-[max(32px,calc(100%-468px))]">
        <button onClick={onBack} className="press -ml-2 mb-6 flex w-fit h-8 items-center gap-1.5 rounded-full px-2 text-base text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
          <ArrowLeft className="size-4" /> People
        </button>
        <Orb seed={p.id} size={80} />
        <h1 className="mt-4 text-xl text-fg-1">{p.name}</h1>
        <div className="mt-1 flex items-center gap-1.5 text-base text-fg-4">
          <span className={cn('size-2 rounded-full', p.online ? 'bg-positive' : 'shadow-[inset_0_0_0_1px_var(--line-strong)]')} /> {p.ago}
        </div>
        <div className="mt-6 flex items-center gap-2">
          <span>{p.flag}</span>
          <SourceChip icon={p.source === 'Slack' ? slackIcon : <ArrowRight />} label={p.source} />
        </div>
        <dl className="mt-8 grid max-w-[340px] grid-cols-2 gap-4">
          <div><dt className="text-md text-fg-1">First seen</dt><dd className="text-md text-fg-3">Nov 12, 2026</dd></div>
          <div><dt className="text-md text-fg-1">Sessions</dt><dd className="tabular text-md text-fg-3">4</dd></div>
        </dl>
        <h2 className="mt-10 text-md text-fg-1">Activity</h2>
        <p className="mb-3 text-sm text-fg-3"><span className="text-fg-2">23 events</span> in the last 6 months</p>
        <div className="overflow-x-auto pb-2"><DotGrid days={activity} /></div>
      </div>
      <div className="bg-surface px-4 pt-6 pb-10 sm:px-8 md:rounded-br-[16px] md:pr-[max(32px,calc(100%-468px))]">
        <div className="mx-auto flex max-w-[440px] flex-col items-center">
          <span className="rounded-full bg-pressed px-3 py-1 text-sm text-fg-3">Today</span>
          <span className="h-4 w-px bg-line-strong" />
          <div className="w-full rounded-2xl bg-raised p-1.5 shadow-sm">
            <div className="px-2.5 pt-1.5 pb-2 text-sm text-fg-3">Session lasted for <span className="text-fg-1">26m</span></div>
            <div className="flex flex-col gap-1">
              <EventRow icon={<Eye />} label="/" value="1m 8s" />
              <EventRow icon={<Eye />} label="/auth/sign-up" value="7s" />
              <EventRow icon={<MousePointerClick />} label="Signup" details={[['source', 'navigation'], ['plan', 'self host']]} />
              <EventRow icon={<Eye />} label="/docs/self-host" value="18m" />
              <EventRow icon={<MousePointerClick />} label="Copied install command" details={[['command', 'docker compose up']]} />
            </div>
            <div className="flex items-center gap-2 px-2.5 pt-2.5 pb-1.5 text-sm text-fg-3">
              {slackIcon} Slack
              <span className="flex-1" />
              <Smartphone className="size-4" strokeWidth={1.5} /> <span className="tabular">10:05 AM</span>
            </div>
          </div>
          <span className="mt-10 flex size-10 items-center justify-center rounded-full bg-pressed text-fg-3"><Tent className="size-5" strokeWidth={1.5} /></span>
          <p className="mt-3 text-center text-md text-fg-3">This is where their<br />journey begins</p>
        </div>
      </div>
    </div>
  )
}

/* ── Performance ────────────────────────────────────────── */

function Performance() {
  const [k, setK] = useState<'es' | 'lcp'>('es')
  const [days, setDays] = useState<'7' | '30'>('7')
  const metrics: [string, string, string, string][] = [
    ['CLS', 'Cumulative layout shift. How much the page jumps while loading.', '0.000', 'var(--positive)'],
    ['TTFB', 'Time to first byte from the server.', '0.56s', 'var(--positive)'],
    ['FCP', 'First contentful paint. When anything first appears.', '3.32s', 'var(--danger)'],
    ['LCP', 'Largest contentful paint. When the main content appears.', '3.44s', 'var(--forecast)'],
    ['INP', 'Interaction to next paint. How fast taps respond.', '248ms', 'var(--forecast)'],
  ]
  return (
    <Column>
      <div className="flex items-center gap-2 pt-4">
        <PillSelect label="Metric" value={k} onChange={setK} options={[{ id: 'es', label: 'ES' }, { id: 'lcp', label: 'LCP' }]} />
        <div className="flex-1" />
        <PillSelect label="Days" value={days} onChange={setDays} options={[{ id: '7', label: '7 days' }, { id: '30', label: '30 days' }]} />
        <RoundButton label="Filter"><Filter /></RoundButton>
      </div>
      <div className="mt-10 grid gap-10 md:grid-cols-2">
        <div>
          <ScoreRing score={67} />
          <h1 className="mt-5 text-xl text-fg-1">Needs work</h1>
          <p className="mt-1 max-w-[380px] text-md text-fg-2">About half of your visitors had a satisfying experience, but you can do better.</p>
          <div className="mt-4"><DotLegend items={[{ color: 'var(--danger)', label: '0 to 49' }, { color: 'var(--forecast)', label: '50 to 89' }, { color: 'var(--positive)', label: '90+' }]} /></div>
        </div>
        <div>
          <p className="text-md text-fg-2">Your experience score comes from five performance markers. It shows the average performance of your site for each visitor.</p>
          <dl className="mt-6 grid grid-cols-2 gap-x-6 gap-y-5">
            {metrics.map(([n, d, v, c]) => (
              <div key={n}>
                <dt><Term title={d}>{n}</Term></dt>
                <dd className="tabular mt-0.5 flex items-center gap-1.5 text-md text-fg-1">{v}<span className="size-2 rounded-full" style={{ background: c }} /></dd>
              </div>
            ))}
          </dl>
        </div>
      </div>
      <div className="mt-12 grid gap-4 md:grid-cols-2">
        <Tile title="Great" action={<span className="tabular text-md text-fg-3">48%</span>}><p className="px-2 pb-2 text-md text-fg-3">ES above 90</p></Tile>
        <Tile title="Needs work" action={<span className="tabular text-md text-fg-3">52%</span>}><p className="px-2 pb-2 text-md text-fg-3">ES below 90</p></Tile>
      </div>
    </Column>
  )
}

/* ── Live: globe, with the waiting state ────────────────── */

function Live({ empty, setEmpty }: { empty: boolean; setEmpty: (b: boolean) => void }) {
  return (
    <Column className="flex flex-col items-center">
      <div className="mt-2 flex w-full justify-end">
        <Switch label="Show empty state" checked={empty} onChange={(e) => setEmpty(e.target.checked)} />
      </div>
      <div className="relative mt-4 w-full max-w-[600px]">
        <Globe points={empty ? [] : livePoints} />
        {empty && (
          <motion.div
            initial={{ opacity: 0, y: 8, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            transition={{ type: 'spring', duration: 0.4, bounce: 0 }}
            className="absolute top-1/2 left-1/2 flex w-[min(92%,400px)] -translate-x-1/2 -translate-y-1/2 flex-col items-center rounded-3xl bg-raised px-8 py-8 text-center shadow-lg"
          >
            <Pulse />
            <h2 className="mt-5 text-xl text-fg-1">Waiting for events</h2>
            <p className="mt-2 text-md text-fg-2">Paste the tracking code into the <code className="font-mono text-fg-1">&lt;head&gt;</code> of your site.</p>
            <div className="mt-5"><CopyButton text={`<script defer src="https://your-server/s.js"></script>`} /></div>
            <p className="mt-5 text-md text-fg-3">Once it is live, open your site, click around, then come back here.</p>
            <a href="#live" className="mt-4 text-md text-fg-1 underline decoration-fg-4 underline-offset-4 hover-fine:decoration-fg-1">See installation docs</a>
          </motion.div>
        )}
      </div>
    </Column>
  )
}

/* ── Settings ───────────────────────────────────────────── */

function SettingsView() {
  const [sample, setSample] = useState(100)
  const [retention, setRetention] = useState(30)
  return (
    <Column className="max-w-[640px]">
      <h1 className="pt-8 text-2xl text-fg-1">Settings</h1>
      <p className="mt-1 text-md text-fg-3">acme.dev · self hosted</p>
      <div className="mt-8 flex flex-col gap-5">
        <label className="flex flex-col gap-1.5">
          <span className="text-base text-fg-2">Site name</span>
          <Input defaultValue="acme.dev" />
        </label>
        <Divider />
        <Switch label="Session replay" hint="Records sessions with every input masked." defaultChecked />
        <Switch label="Respect Do Not Track" hint="Skip visitors who ask not to be tracked." defaultChecked />
        <Switch label="Public dashboard" hint="Anyone with the link can see this overview." />
        <Divider />
        <div className="flex flex-col gap-2">
          <Slider label="Replay sample rate" value={sample} onChange={setSample} step={5} />
          <Slider label="Keep raw events" value={retention} min={7} max={90} step={1} dots={6} onChange={setRetention} format={(n) => `${n} days`} />
        </div>
        <Divider />
        <div className="flex items-center gap-3">
          <div className="flex -space-x-1.5 [--stack-ring:var(--panel)]">
            {faces.slice(0, 3).map((f, i) => <Avatar key={f} name={`Member ${i}`} src={f} className="ring-2 ring-panel" />)}
          </div>
          <span className="flex-1 text-md text-fg-2">3 members</span>
          <Button size="sm">Invite</Button>
        </div>
        <div className="flex justify-end gap-2 pt-4">
          <Button variant="ghost">Cancel</Button>
          <Button variant="primary">Save changes</Button>
        </div>
      </div>
    </Column>
  )
}
