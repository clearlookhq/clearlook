import { useEffect, useRef, useState } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { Check, EyeOff, Globe, RefreshCw } from 'lucide-react'
import { Button, Spinner } from '@platform/ui/components/primitives'
import { DotArt, useArt } from '@platform/ui/kit/DotArt'
import { api, useResource, type ApiError, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { ago } from '../lib/time'
import { Block } from '../components/Block'
import { Dialog } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { Mark } from '../Mark'
import { CopyField } from '../components/CopyField'
import { SendToAgent } from '../components/SendToAgent'
import { BAND, EASE, Journey, SURFACE, VerdictPanel } from '../components/diagnosis/Verdict'
import { BrandMark, PLAIN, Poster } from '../components/diagnosis/Poster'
import { Proofs } from '../components/diagnosis/Proof'
import { MARK_RING, TimeChart } from '../components/TimeChart'
import { Cards, FixCard, FixDialog } from '../components/diagnosis/Fixes'
import { First, KindLine } from '../components/diagnosis/Goal'
import { Areas, CopyAll, Small, WhatWeRead, type Spot } from '../components/diagnosis/Deep'
import { Insights } from '../components/diagnosis/Insights'
import { OnThePage } from '../components/diagnosis/Marked'
import { Weekly } from '../components/diagnosis/Weekly'
import { WebKnows } from '../components/diagnosis/Around'
import { Clients } from '../components/diagnosis/Clients'
import { Beside, EveryPage } from '../components/diagnosis/Site'
import { AIAccess, BotsSee, Channels, CheckBoard, CheckRows } from '../components/diagnosis/Evidence'
import { day, host, small, SOURCE, type Answer, type Issue, type Report, type StageId } from '../components/diagnosis/types'

/* ─────────────────────────────────────────────────────────
 * DIAGNOSIS: "Why aren't people coming?" (Diagnosis PRD, phase 1)
 *   Pictures first: a person should get the story without reading.
 *   kind       what the site is for; the owner can put it right
 *   verdict    the problem drawn, a few words, one next step
 *   journey    four posters that count: found · clicked · stayed ·
 *              converted
 *   road       for a new site: how far Google has got
 *   fixes      picture cards, most important first; steps open in a
 *              dialog; ones we doubt under "Possible reasons"
 *   first      what a visitor learns in the first few seconds
 *   beside     the homepage next to sites the owner named
 *   every page how much of the site has been read, and what is wrong
 *   your fixes  fixed → Google saw it → enough visits → what it did
 *   parts      nine parts of the site, each in a word; small things
 *   traffic    three months of people, with Google's updates, outages,
 *              changes and fixes marked where they happened
 *   evidence   what bots read · who gets in · what changed · where
 *              visits come from · the board of checks
 *   first run  the checks tick off as the server does them
 * ───────────────────────────────────────────────────────── */

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'

export function DiagnosisPage({ project }: { project: Project }) {
  const r = useResource<Answer>(`/api/projects/${project.id}/diagnosis`)
  const [err, setErr] = useState<ApiError | null>(null)
  const [asked, setAsked] = useState(false)
  const d = r.data
  const running = !!d?.running || asked
  const canEdit = project.role !== 'viewer'

  // while a check runs, look again every second and a half
  const reload = useRef(r.reload)
  reload.current = r.reload
  useEffect(() => {
    if (!running) return
    const t = setInterval(() => reload.current(), 1500)
    return () => clearInterval(t)
  }, [running])
  useEffect(() => {
    if (asked && d?.running) setAsked(false)
  }, [asked, d?.running])

  const check = async () => {
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/diagnosis/check`, {})
      setAsked(true)
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const rep = d?.report
  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-end justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Diagnosis</h1>
          <p className="mt-0.5 text-md text-fg-3">
            {rep ? (
              <>
                {host(rep.site)}, checked {ago(rep.ran_at)}
              </>
            ) : (
              "Why people aren't coming, and what to fix first."
            )}
          </p>
        </div>
        {canEdit && rep && !d?.sample && (
          <Button onClick={check} disabled={running || !d?.checks_left} title={d?.checks_left ? `${d.checks_left} left today` : 'The next check runs by itself tonight'} leading={<RefreshCw className={running ? 'animate-spin motion-reduce:animate-none' : ''} aria-hidden />}>
            {running ? 'Checking' : 'Check again'}
          </Button>
        )}
      </header>
      <div className={`${COLUMN} pt-6`}>
        <FormError error={err} className="mb-4" />
        {r.error && !d && <ErrorNote error={r.error} onRetry={r.reload} />}
        {!d && !r.error && <Loading label="Reading the last check" />}
        {d?.state === 'no_site' && (
          <EmptyState art="radar" title="Add your site first" body="We look at your site the way Google and AI assistants do. All we need is its address.">
            <Button variant="primary" onClick={() => navigate(`/p/${project.id}/connect`)}>
              Connect your site
            </Button>
          </EmptyState>
        )}
        {d?.state === 'app' && <EmptyState art="chart" title="Diagnosis is for websites" body="This project is an app, so there are no pages for Google to read." />}
        {d?.state === 'checking' && <FirstRun site={d.site} steps={d.running?.steps ?? []} />}
        {d && rep && <ReportView key={rep.ran_at} d={d} rep={rep} project={project} canEdit={canEdit} onChanged={r.reload} onCheck={check} />}
      </div>
    </div>
  )
}

/** the first look: what the server is doing, line by line, as it does it */
function FirstRun({ site, steps }: { site: string; steps: string[] }) {
  const ill = useArt('radar')
  return (
    <div className="flex flex-col items-center py-12 text-center" role="status" aria-live="polite">
      <div aria-hidden className="h-[150px] w-[190px]">
        {ill && <DotArt ill={ill} maxPitch={3.2} />}
      </div>
      <h2 className="mt-8 text-lg font-medium tracking-[-0.01em] text-fg-1">Checking {host(site)}</h2>
      <p className="mt-1 text-md text-fg-3">This takes about a minute.</p>
      <ul className="mt-6 flex w-full max-w-[300px] flex-col gap-2.5 text-left">
        <AnimatePresence initial={false}>
          {steps.map((s, i) => (
            <motion.li key={s} className="flex items-center gap-2.5 text-md" initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.35, ease: EASE }}>
              {i < steps.length - 1 ? <Check className="size-4 shrink-0 text-positive-text" aria-hidden /> : <Spinner size={16} />}
              <span className={i < steps.length - 1 ? 'text-fg-3' : 'text-fg-1'}>{s}</span>
            </motion.li>
          ))}
        </AnimatePresence>
      </ul>
    </div>
  )
}

const GOOGLE: Record<string, { text: string; label: string; tab: string }> = {
  none: { text: 'Connect Search Console to see what Google does with your pages.', label: 'Connect', tab: 'search' },
  pick_site: { text: 'Search Console is connected. Choose which site to read.', label: 'Choose', tab: 'search' },
  wrong_site: { text: 'The Search Console site you picked is for another address, so we left its numbers out.', label: 'Change it', tab: 'search' },
  reconnect: { text: 'Reconnect Search Console to keep checking Google.', label: 'Reconnect', tab: 'search' },
}

function ReportView({ d, rep, project, canEdit, onChanged, onCheck }: { d: Answer; rep: Report; project: Project; canEdit: boolean; onChanged: () => void; onCheck: () => void }) {
  const sample = d.sample
  const open = rep.issues.filter((i) => !i.hidden && !small(i))
  const little = [...rep.issues, ...rep.possible].filter((i) => !i.hidden && small(i))
  const aside = [...rep.issues, ...rep.possible].filter((i) => i.hidden)
  const possible = rep.possible.filter((i) => !i.hidden && !small(i))
  // fixed before we kept proofs: one line each
  const old = d.fixed.filter((f) => !(d.proofs ?? []).some((p) => p.id === f.id))
  const [stage, setStage] = useState<StageId | null>(null)
  const [all, setAll] = useState(false)
  // an alert link opens its own problem
  const [at, setAt] = useState<string | null>(() => new URLSearchParams(location.search).get('issue'))
  const [wrong, setWrong] = useState(false)
  const [crawl, setCrawl] = useState(false)
  const [spot, setSpot] = useState<Spot | null>(null)
  const go = (p: string) => navigate(`/p/${project.id}/${p}`)
  const shown = all ? open : open.slice(0, 3)
  // the ones we doubt fill the same row when there is room, so one fix never stands alone
  const maybes = open.length > 0 && open.length + possible.length <= 3 ? possible : []

  const next = () => {
    const x = rep.verdict.next
    if (!x) return
    if (x.kind === 'fix') setAt(x.issue ?? rep.verdict.cause ?? open[0]?.id ?? null)
    else if (x.kind === 'install') go('connect')
    else if (x.kind === 'search_console') go('search')
    else if (x.kind === 'goals') go('web')
    else if (x.kind === 'web') go('web')
    else if (x.kind === 'uptime') go('uptime')
    else if (x.kind === 'retry') onCheck()
    else document.getElementById('channels')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }
  const card = (i: Issue, rank?: number, wide = false) => <FixCard key={i.id} wide={wide} issue={i} rep={rep} projectId={project.id} rank={rank} onOpen={() => setAt(i.id)} />
  // the verdict already offers Search Console when that is the next step
  const google = rep.verdict.next?.kind === 'search_console' ? undefined : GOOGLE[rep.google_state]
  const connect: Partial<Record<StageId, { label: string; run: () => void }>> = {
    ...(rep.google_state !== 'ok' && rep.google_state !== 'stale' && rep.google_state !== 'waiting' && { clicked: { label: `${google?.label ?? 'Connect'}${google?.label === 'Connect' || !google ? ' Search Console' : ''}`, run: () => go('search') } }),
    ...(!rep.installed && { stayed: { label: rep.script ? 'Check the script' : 'Install Clearlook', run: () => go('connect') } }),
    ...(rep.installed && rep.stages.some((s) => s.id === 'converted' && s.status === 'not_set_up') && { converted: { label: 'Set a goal', run: () => go('web') } }),
  }
  const [saving, setSaving] = useState(false)
  const [kindErr, setKindErr] = useState<ApiError | null>(null)
  const isA = async (kind: string) => {
    setSaving(true)
    setKindErr(null)
    try {
      await api(`/api/projects/${project.id}/diagnosis/site`, { kind })
      onChanged()
    } catch (e) {
      setKindErr(e as ApiError)
    } finally {
      setSaving(false)
    }
  }
  const wants = async (goal: string) => {
    try {
      await api(`/api/projects/${project.id}/diagnosis/site`, { goal })
      onChanged()
    } catch (e) {
      return (e as ApiError).message
    }
  }
  const told = rep.goal && d.kind && d.kind !== rep.goal.kind ? rep.goal.kinds.find((k) => k.id === d.kind) : undefined
  const kind = rep.goal?.sure ? rep.goal.kind : ''
  const picked = rep.stages.find((s) => s.id === stage)
  return (
    <div className="flex flex-col">
      {d.failed_at && (
        <p className="mb-4 text-md text-pretty text-fg-2" role="status">
          The last try didn&apos;t finish {ago(d.failed_at)}. This is from {ago(rep.ran_at)}.
        </p>
      )}
      {rep.goal && <KindLine goal={rep.goal} kind={kind} onKind={canEdit && !sample ? isA : undefined} onWants={wants} busy={saving ? 'Saving' : told ? (d.running ? `Looking again, as ${told.name}.` : `You told us this is ${told.name}. The next check looks at it that way.`) : undefined} />}
      <FormError error={kindErr} className="mb-3" />
      <VerdictPanel rep={rep} projectId={project.id} onNext={next} onWrong={() => setWrong(true)} canEdit={canEdit && !sample} />

      <div className={`${BAND} mt-4`}>
        <Journey rep={rep} why={Object.fromEntries(open.map((i) => [i.stage, i.title]).reverse())} open={stage} connect={canEdit && !sample ? connect : {}} onOpen={(s) => {
          setStage(s)
          // on a phone the stages are stacked, so bring what opened into view
          if (s && innerWidth < 640) setTimeout(() => document.getElementById('stage-checks')?.scrollIntoView({ block: 'center', behavior: 'smooth' }), 320)
        }} />
        <AnimatePresence initial={false}>
          {picked && (
            <motion.div key="stage" className="overflow-hidden" initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.3, ease: EASE }}>
              <div id="stage-checks" className="p-px pt-1">
                <div className={`${SURFACE} overflow-hidden`}>
                  <CheckRows checks={rep.checks.filter((c) => c.stage === picked.id)} />
                </div>
              </div>
            </motion.div>
          )}
        </AnimatePresence>
        {((google && rep.google_state !== 'none') || rep.google_state === 'stale') && (
          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5">
            <p className="min-w-0 text-sm text-pretty text-fg-3">{google ? google.text : `Google's data didn't load today. These figures are from ${rep.google_at ? day(rep.google_at) : 'before'}.`}</p>
            {google && canEdit && !sample && (
              <Button size="sm" onClick={() => go(google.tab)}>
                {google.label}
              </Button>
            )}
          </div>
        )}
      </div>

      {rep.tracker && rep.tracker.length > 0 && <Tracker steps={rep.tracker} />}

      {open.length > 0 && (
        <Cards
          title="Fix these first"
          help={open.length > 3 && !all ? `The three that matter most of ${open.length}.` : undefined}
          action={
            <span className="flex flex-wrap items-center gap-2">
              <CopyAll rep={rep} issues={open} />
              {open.length > 3 && (
                <Button size="sm" onClick={() => setAll(!all)}>
                  {all ? 'Show three' : `Show all ${open.length}`}
                </Button>
              )}
            </span>
          }
        >
          {shown.map((i, k) => card(i, k + 1, shown.length + maybes.length === 1))}
          {maybes.map((i) => card(i))}
        </Cards>
      )}
      {possible.length > maybes.length && (
        <Cards title="Possible reasons" help="We saw these, but can't say they cost you visitors.">
          {possible.map((i) => card(i, undefined, possible.length === 1))}
        </Cards>
      )}
      <OnThePage issues={[...open, ...possible, ...little]} rep={rep} projectId={project.id} onOpen={setAt} />
      <Insights list={rep.insights} projectId={project.id} canOpen={(id) => [...rep.issues, ...rep.possible].some((i) => i.id === id && !i.hidden)} onOpen={setAt} />
      {rep.goal && <First goal={rep.goal} kind={kind} />}
      <Areas areas={rep.areas?.[kind] ?? rep.areas?.['']} issues={[...open, ...possible, ...little]} onOpen={setAt} />
      <Small issues={little} onOpen={setAt} />
      <Proofs proofs={d.proofs ?? []} />
      {(old.length > 0 || aside.length > 0) && <Done fixed={old} aside={aside} project={project} canEdit={canEdit && !sample} onChanged={onChanged} />}

      {rep.traffic && <Traffic t={rep.traffic} tz={project.timezone} />}
      <Weekly weeks={rep.weeks} />
      <EveryPage walk={rep.walk} site={rep.site} />
      <Beside compared={rep.compared} peers={d.peers ?? []} projectId={project.id} canEdit={canEdit && !sample} onChanged={onChanged} />
      <BotsSee rep={rep} projectId={project.id} />
      <AIAccess rep={rep} onConnect={() => setCrawl(true)} />
      {d.changes.length > 0 && <Changes d={d} project={project} canEdit={canEdit && !sample} onChanged={onChanged} />}
      <Channels rep={rep} />
      <WebKnows web={rep.web} />
      <WhatWeRead rep={rep} issues={[...rep.issues, ...rep.possible]} spot={spot} />
      <Block title="Every check" help="Press a square to see what we saw.">
        <CheckBoard checks={rep.checks} />
        {(rep.notes ?? []).length > 0 && <p className="text-sm text-pretty text-fg-3">{rep.notes!.join(' ')}</p>}
      </Block>
      {canEdit && !sample && <IndexNow project={project} />}
      {canEdit && !sample && <PublicReport project={project} />}
      {!sample && <Clients project={project} canEdit={canEdit} />}

      <WrongDialog open={wrong} onClose={() => setWrong(false)} rep={rep} project={project} onChanged={onChanged} />
      <FixDialog issue={[...rep.issues, ...rep.possible].find((i) => i.id === at) ?? null} possible={possible.some((i) => i.id === at)} rep={rep} projectId={project.id} onClose={() => setAt(null)} onChanged={onChanged} canEdit={canEdit && !sample} onSpot={setSpot} drafts={d.drafts} />
      <CrawlDialog open={crawl} onClose={() => setCrawl(false)} rep={rep} projectId={project.id} />
    </div>
  )
}

const MARK = { google: 'google', outage: 'outage', site: 'incident', fixed: 'campaign' } as const

/** people day by day, and what happened on the way */
function Traffic({ t, tz }: { t: NonNullable<Report['traffic']>; tz: string }) {
  const range = { from: `${t.days[0].d}T00:00:00Z`, to: `${t.days[t.days.length - 1].d}T23:59:59Z` }
  // an update that was over before the first day isn't on the chart, so it isn't below it either
  const marks = t.marks.filter((m) => m.at.slice(0, 10) >= t.days[0].d)
  return (
    <Block title="Day by day" help={`${t.unit[0].toUpperCase()}${t.unit.slice(1)}. ${SOURCE[t.source]}.`}>
      <div>
        <TimeChart series={[{ id: 'n', label: t.unit, tone: 'accent', points: t.days.map((d) => ({ t: `${d.d}T12:00:00Z`, value: d.n })) }]} range={range} interval="day" tz={tz} height={220} format={(v) => Math.round(v).toLocaleString()} marks={marks.map((m) => ({ t: m.at, label: m.text, kind: MARK[m.kind], href: m.url, detail: m.end ? `${day(m.at)} to ${day(m.end)}` : m.kind === 'google' ? `From ${day(m.at)}, still going` : day(m.at) }))} />
        {marks.length > 0 && (
          <ul className="mt-3 flex flex-wrap gap-x-6 gap-y-2 text-sm text-fg-2">
            {marks.slice(-6).map((m) => (
              <li key={m.at + m.text} className="flex items-center gap-2">
                <span aria-hidden className="size-2.5 shrink-0 rounded-full bg-panel" style={{ boxShadow: `inset 0 0 0 1.75px ${MARK_RING[MARK[m.kind]]}` }} />
                <span className="text-fg-3 tabular-nums">{day(m.at)}</span>
                {m.url ? (
                  <a href={m.url} target="_blank" rel="noreferrer" className="underline decoration-[var(--neutral-7)] underline-offset-2 hover:decoration-current">
                    Google&apos;s {m.text}
                  </a>
                ) : (
                  m.text
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </Block>
  )
}

/** the road a new site travels with Google: where it is, and only that stop's words */
function Tracker({ steps }: { steps: NonNullable<Report['tracker']> }) {
  const done = steps.filter((s) => s.state === 'done').length
  const now = steps.find((s) => s.state === 'now')
  const here = now ? steps.indexOf(now) : done - 1
  return (
    <section aria-label="How far Google has got" className={`${BAND} mt-4`}>
      <div className={`${SURFACE} overflow-hidden`}>
        <div className="px-5 pt-5 pb-6 sm:px-7">
          <div className="flex flex-wrap items-end justify-between gap-x-8 gap-y-2">
            <p className="flex items-baseline gap-3">
              <span className="text-[40px] leading-[44px] font-semibold tracking-[-0.04em] tabular-nums">
                {done} of {steps.length}
              </span>
              <span className="text-md">steps done with Google</span>
            </p>
            {now && <p className="max-w-[420px] text-md text-pretty">{now.text}</p>}
          </div>
          <ol className="mt-7 grid grid-cols-6">
            {steps.map((s, i) => (
              <li key={s.id} className="relative flex flex-col items-center text-center">
                {i > 0 && <span aria-hidden className={`absolute top-[17px] right-1/2 left-[-50%] border-t-2 ${i <= here ? 'border-[var(--fg-1)]' : 'border-dashed border-[var(--neutral-7)]'}`} />}
                <span className={`relative z-10 flex size-9 items-center justify-center rounded-full text-md font-semibold tabular-nums ${s.state === 'waiting' ? 'bg-raised text-fg-3 shadow-[inset_0_0_0_1.5px_var(--neutral-7)]' : 'bg-fg-1 text-panel'} ${s.state === 'now' ? 'shadow-[0_0_0_5px_var(--neutral-4)]' : ''}`}>{s.state === 'done' ? <Check className="size-[18px]" strokeWidth={2.75} /> : i + 1}</span>
                <span className={`mt-3 px-1.5 text-[13px] leading-[17px] text-balance max-sm:sr-only ${s.state === 'now' ? 'font-semibold' : ''}`}>
                  {s.title}
                  <span className="sr-only">{{ done: ', done', now: ', happening now', waiting: ', not yet' }[s.state]}</span>
                </span>
              </li>
            ))}
          </ol>
          {now && <p className="mt-4 text-center text-md font-semibold sm:hidden">{now.title}</p>}
        </div>
      </div>
    </section>
  )
}

/** bots come to the site, the site's server tells Clearlook: the one part a person can't see */
function CrawlDialog({ open, onClose, rep, projectId }: { open: boolean; onClose: () => void; rep: Report; projectId: number }) {
  return (
    <Dialog open={open} onClose={onClose} width={560} title="See when AI reads your site" help="Your server tells us each time one comes." footer={<Button onClick={onClose}>Close</Button>}>
      <Poster {...PLAIN} className="flex h-[212px] items-center justify-center rounded-[12px] px-6">
        <div aria-hidden className="flex w-full max-w-[440px] items-center">
          <div className="grid grid-cols-2 gap-2">
            {['Google', 'OpenAI', 'Anthropic', 'Perplexity'].map((o) => (
              <span key={o} className="flex size-11 items-center justify-center rounded-[12px] bg-raised shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.08)]">
                <BrandMark operator={o} />
              </span>
            ))}
          </div>
          <Arrow />
          <div className="w-[136px] shrink-0 overflow-hidden rounded-[12px] bg-raised shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]">
            <p className="truncate px-3 py-1.5 text-[11px] text-fg-3 shadow-[0_1px_0_var(--neutral-4)]">{host(rep.site)}</p>
            <p className="line-clamp-3 h-[72px] px-3 pt-2.5 text-[13px] leading-[17px] font-semibold text-fg-1">{rep.bots?.[0]?.page?.title || host(rep.site)}</p>
          </div>
          <Arrow />
          <span className="flex shrink-0 [&>span]:!rounded-[17px]">
            <Mark size={64} />
          </span>
        </div>
      </Poster>
      <div className="pt-5">
        <SendToAgent projectId={projectId} feature="crawlers" tiles />
      </div>
    </Dialog>
  )
}
function Arrow() {
  return (
    <svg viewBox="0 0 48 12" className="h-3 min-w-6 flex-1" fill="none" stroke="var(--p-mark)" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <path d="M4 6h36" strokeDasharray="1 6" />
      <path d="m37 1.5 5 4.5-5 4.5" />
    </svg>
  )
}

const HIDDEN = { ignored: 'Ignored', cant_change: "Can't be changed", wrong: 'You said this is wrong' }

/** what was fixed in the last 30 days, and what was put aside */
function Done({ fixed, aside, project, canEdit, onChanged }: { fixed: Answer['fixed']; aside: Issue[]; project: Project; canEdit: boolean; onChanged: () => void }) {
  const [err, setErr] = useState<ApiError | null>(null)
  const show = async (id: string) => {
    try {
      await api(`/api/projects/${project.id}/diagnosis/issues/${id}`, { action: 'show' })
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Block title={fixed.length ? 'Fixed' : 'Put aside'}>
      <ul className="divide-y divide-[var(--neutral-4)]">
        {fixed.map((f) => (
          <li key={f.id} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1 px-5 py-3 text-md">
            <span className="flex min-w-0 items-center gap-2.5 text-fg-1">
              <Check className="size-4 shrink-0 text-positive-text" aria-hidden /> {f.title}
            </span>
            <span className="text-sm text-fg-3">Gone since {day(f.fixed_at)}</span>
          </li>
        ))}
        {aside.map((i) => (
          <li key={i.id} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1 px-5 py-2.5 text-md">
            <span className="min-w-0 text-fg-3">{i.title}</span>
            <span className="flex items-center gap-3 text-sm text-fg-4">
              {HIDDEN[i.hidden!]}
              {canEdit && (
                <Button size="sm" variant="ghost" className="-mr-2.5" onClick={() => show(i.id)}>
                  Bring back
                </Button>
              )}
            </span>
          </li>
        ))}
        {err && (
          <li className="px-5 py-3">
            <FormError error={err} />
          </li>
        )}
      </ul>
    </Block>
  )
}

function Changes({ d, project, canEdit, onChanged }: { d: Answer; project: Project; canEdit: boolean; onChanged: () => void }) {
  const [err, setErr] = useState<ApiError | null>(null)
  const mark = async (key: string, intended: boolean) => {
    try {
      await api(`/api/projects/${project.id}/diagnosis/intended`, { key, intended })
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Block title="What changed on your site" help="We look every 6 hours. Mark a change as meant and we stop telling you about it.">
      <ul className="divide-y divide-[var(--neutral-4)]">
        {d.changes.map((c) => (
          <li key={c.key} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-1.5 px-5 py-3 text-md">
            <span className="min-w-0">
              <span className={`block text-pretty ${c.intended ? 'text-fg-3' : 'text-fg-1'}`}>{c.title}</span>
              <span className="block text-sm text-fg-4">
                {ago(c.at)}
                {c.intended ? ', meant' : ''}
              </span>
            </span>
            {canEdit && (
              <Button size="sm" onClick={() => mark(c.key, !c.intended)}>
                {c.intended ? 'Tell me again' : 'I meant this'}
              </Button>
            )}
          </li>
        ))}
        {err && (
          <li className="px-5 py-3">
            <FormError error={err} />
          </li>
        )}
      </ul>
    </Block>
  )
}

/** IndexNow: Bing and the search engines that share with it hear about pages straight away */
function IndexNow({ project }: { project: Project }) {
  const [a, setA] = useState<{ key: string; file: string; url: string; sent: boolean; pages?: number } | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const ask = async (send: boolean) => {
    setBusy(true)
    setErr(null)
    try {
      setA(await api(`/api/projects/${project.id}/diagnosis/indexnow`, { send }))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  if (!a)
    return (
      <section aria-label="Tell Bing about your pages" className={`${BAND} mt-6`}>
        <div className={`${SURFACE} flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4`}>
          <BrandMark operator="Microsoft" className="size-10 rounded-[11px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)] [&_svg]:!size-5" />
          <div className="min-w-0 flex-1">
            <h2 className="text-md font-medium text-fg-1">Tell Bing about your pages today</h2>
            <p className="text-sm text-fg-3">One small file, then one press.</p>
          </div>
          <Button onClick={() => ask(false)} disabled={busy}>
            Set up
          </Button>
          <FormError error={err} className="w-full" />
        </div>
      </section>
    )
  return (
    <Block title="Tell Bing about your pages" help="Google doesn't take part in this.">
        <div className="flex flex-col gap-4">
          <CopyField label="1. Put a file at this address" text={a.url} />
          <CopyField label="2. With this as its only line" text={a.key} />
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-sm text-fg-3" role="status">
              {a.sent ? `Sent ${a.pages ?? 0} ${a.pages === 1 ? 'page' : 'pages'}.` : 'We check the file is there before we send anything.'}
            </p>
            <Button variant="primary" onClick={() => ask(true)} disabled={busy}>
              {busy ? 'Sending' : a.sent ? 'Send again' : 'Send my pages'}
            </Button>
          </div>
        </div>
      {err && <FormError error={err} />}
    </Block>
  )
}

/** clearlook.dev/check shows anyone a report of any site; the owner of this one can keep it private */
function PublicReport({ project }: { project: Project }) {
  const r = useResource<{ on: boolean; host?: string; hidden?: boolean; claim?: { host: string; key: string } }>(`/api/projects/${project.id}/diagnosis/public`)
  const [busy, setBusy] = useState(false)
  const [again, setAgain] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const d = r.data
  if (d?.claim) return <Claim project={project} host={d.claim.host} code={d.claim.key} onDone={r.reload} />
  if (!d?.on) return null
  const set = async (body: { hidden: boolean } | { refresh: true }) => {
    setBusy(true)
    setErr(null)
    try {
      const x = await api<{ refreshing?: boolean }>(`/api/projects/${project.id}/diagnosis/public`, body)
      if (x.refreshing) setAgain(true)
      else r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section aria-label="Public report" className={`${BAND} mt-6`}>
      <div className={`${SURFACE} flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4`}>
        <span aria-hidden className="flex size-10 items-center justify-center rounded-[11px] bg-[var(--neutral-2)] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)] [&_svg]:size-5">{d.hidden ? <EyeOff strokeWidth={1.75} /> : <Globe strokeWidth={1.75} />}</span>
        <div className="min-w-0 flex-1 basis-[200px]">
          <h2 className="text-md font-medium text-fg-1">{d.hidden ? 'Your public report is hidden' : `Anyone can check ${d.host}`}</h2>
          <p className="text-sm text-pretty text-fg-3">{d.hidden ? 'Nobody can check your site at clearlook.dev/check.' : again ? 'Looking again. The public report changes in about a minute.' : 'They see it from outside at clearlook.dev/check. Never your visitors.'}</p>
        </div>
        <div className="flex items-center gap-2 max-sm:w-full max-sm:justify-end">
          {!d.hidden && (
            <Button variant="ghost" onClick={() => set({ refresh: true })} disabled={busy || again}>
              Check it again
            </Button>
          )}
          <Button onClick={() => set({ hidden: !d.hidden })} disabled={busy}>
            {d.hidden ? 'Show it' : 'Hide it'}
          </Button>
        </div>
        <FormError error={err} className="w-full" />
      </div>
    </section>
  )
}

/** no script on the homepage yet: three other ways to say the site is yours, so its public report is too */
function Claim({ project, host: site, code, onDone }: { project: Project; host: string; code: string; onDone: () => void }) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const look = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/diagnosis/claim`, {})
      setOpen(false)
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section aria-label="Public report" className={`${BAND} mt-6`}>
      <div className={`${SURFACE} flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4`}>
        <span aria-hidden className="flex size-10 items-center justify-center rounded-[11px] bg-[var(--neutral-2)] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)] [&_svg]:size-5">
          <Globe strokeWidth={1.75} />
        </span>
        <div className="min-w-0 flex-1 basis-[200px]">
          <h2 className="text-md font-medium text-fg-1">Anyone can check {site}</h2>
          <p className="text-sm text-pretty text-fg-3">Show us it is yours, and you decide who sees the report.</p>
        </div>
        <Button onClick={() => setOpen(true)}>It is mine</Button>
      </div>
      <Dialog
        open={open}
        onClose={() => setOpen(false)}
        width={560}
        title={`Show us ${site} is yours`}
        help="Do one of these three. Then press the button."
        footer={
          <>
            <Button onClick={() => setOpen(false)}>Cancel</Button>
            <Button variant="primary" onClick={look} disabled={busy}>
              {busy ? 'Looking' : 'I did one'}
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <CopyField label="A TXT record in your domain's DNS" text={`clearlook-site=${code}`} />
          <CopyField label="Or this in the head of your homepage" text={`<meta name="clearlook-site" content="${code}">`} />
          <CopyField label={`Or a file at ${site}/clearlook-site.txt, with this in it`} text={code} />
          <FormError error={err} />
        </div>
      </Dialog>
    </section>
  )
}

function WrongDialog({ open, onClose, rep, project, onChanged }: { open: boolean; onClose: () => void; rep: Report; project: Project; onChanged: () => void }) {
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const send = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/diagnosis/wrong`, { cause: rep.verdict.cause ?? '', state: rep.verdict.state, note })
      setSent(true)
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const close = () => (onClose(), setTimeout(() => (setSent(false), setNote('')), 200))
  return (
    <Dialog
      open={open}
      onClose={close}
      title={sent ? 'Thanks' : "This isn't why"}
      help={sent ? (rep.verdict.cause ? "We'll stop showing this reason for this site." : "We've noted it. It helps us judge better.") : rep.verdict.title}
      footer={
        sent ? (
          <Button variant="primary" onClick={close}>
            Done
          </Button>
        ) : (
          <>
            <Button onClick={close}>Cancel</Button>
            <Button variant="primary" onClick={send} disabled={busy}>
              {busy ? 'Sending' : 'Send'}
            </Button>
          </>
        )
      }
    >
      {!sent && (
        <label className="flex flex-col gap-1.5">
          <span className="text-sm font-medium text-fg-2">What do you think it is? Optional</span>
          <textarea value={note} onChange={(e) => setNote(e.target.value)} maxLength={1000} rows={3} className="w-full resize-none rounded-[10px] bg-raised px-3 py-2 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] outline-none placeholder:text-fg-4 focus:shadow-[inset_0_0_0_1px_var(--accent)]" placeholder="We closed the shop for two weeks" />
          <FormError error={err} />
        </label>
      )}
    </Dialog>
  )
}
