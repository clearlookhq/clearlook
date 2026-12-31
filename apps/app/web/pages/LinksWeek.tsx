import { useState } from 'react'
import { motion } from 'motion/react'
import { AppWindow, ArrowUpRight, Download, MousePointerClick, Smartphone, TriangleAlert, Wrench } from 'lucide-react'
import { Switch } from '@platform/ui/components/controls'
import { put, useResource, type ApiError, type Project } from '../lib/api'
import { navigate, setParams } from '../lib/router'
import { DayBars, DayLine, MetricCard, changeOf } from '../components/MetricCards'
import { List, ListRow } from '../components/Profile'
import { Loading } from '../components/Loading'
import { FormError } from '../components/ErrorNote'

/* ─────────────────────────────────────────────────────────
 * THIS WEEK (Deep Links PRD A8, DL-43)
 *   The watcher's week: the same numbers the Monday summary
 *   sends to the project's Places, against the week before.
 *   cards     taps, opened the app, installs, app opens
 *   lists     most tapped links, where taps came from
 *   waiting   open link alerts (drops, failed checks), fixes
 *   message   Monday's summary as it will read, with its switch
 * ───────────────────────────────────────────────────────── */

type WeekDay = { date: string; taps: number; app: number; landing: number; opens: number; installs: number }
type Week = {
  from: string
  to: string
  taps: number
  taps_before: number
  open_rate?: number
  open_rate_before?: number
  installs: number
  first_opens: number
  reopens: number
  opens_before: number
  installs_before: number
  days: WeekDay[]
  top_links: { name: string; taps: number; before: number }[]
  top_sources: { name: string; taps: number }[]
  alerts: string[]
  fixes: number
  text: string
}

const RIM = 'rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]'
const EASE = [0.22, 1, 0.36, 1] as const
const pct = (v: number) => `${Math.round(v * 100)}%`
const vs = (before: number | null | undefined, f: (v: number) => string = (v) => v.toLocaleString()) => (before ? `${f(before)} the week before` : undefined)

export function ThisWeek({ project }: { project: Project }) {
  const r = useResource<{ week: Week; weekly: boolean }>(`/api/projects/${project.id}/links/week`)
  const [err, setErr] = useState<ApiError | null>(null)
  const [weekly, setWeekly] = useState<boolean | null>(null)
  if (r.error) return <FormError error={r.error} />
  if (!r.data) return <Loading />
  const w = r.data.week
  const on = weekly ?? r.data.weekly
  const opens = w.first_opens + w.reopens
  const save = async (v: boolean) => {
    setWeekly(v)
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/links/week`, { weekly: v })
    } catch (e) {
      setWeekly(!v)
      setErr(e as ApiError)
    }
  }
  const cards = [
    <MetricCard key="t" icon={<MousePointerClick />} label="Taps" value={w.taps.toLocaleString()} change={changeOf(w.taps, w.taps_before)} vs={vs(w.taps_before)} chart={<DayBars label="Taps" days={w.days.map((d) => ({ date: d.date, value: d.taps }))} />} />,
    <MetricCard
      key="o"
      icon={<Smartphone />}
      label="Taps sent to the app"
      value={w.open_rate == null ? (w.taps ? 'No app link taps' : 'No taps yet') : pct(w.open_rate)}
      change={w.open_rate == null || w.open_rate_before == null ? null : changeOf(w.open_rate, w.open_rate_before)}
      vs={w.open_rate_before == null ? undefined : vs(w.open_rate_before, pct)}
      chart={w.open_rate == null ? null : <DayLine label="Taps sent to the app" format={pct} days={w.days.map((d) => ({ date: d.date, value: d.app + d.landing ? d.app / (d.app + d.landing) : 0 }))} />}
    />,
    <MetricCard key="i" icon={<Download />} label="Installs" value={w.installs.toLocaleString()} change={changeOf(w.installs, w.installs_before)} vs={vs(w.installs_before)} chart={<DayBars label="Installs" days={w.days.map((d) => ({ date: d.date, value: d.installs }))} />} />,
    <MetricCard key="a" icon={<AppWindow />} label="Opened from a link" value={opens.toLocaleString()} change={changeOf(opens, w.opens_before)} vs={vs(w.opens_before)} chart={<DayBars label="Opened from a link" days={w.days.map((d) => ({ date: d.date, value: d.opens }))} />} />,
  ]
  return (
    <section aria-label="This week" className="flex flex-col gap-6">
      <div className="min-w-0">
        <div className="text-md font-medium text-fg-1">This week</div>
        <p className="mt-0.5 text-sm text-pretty text-fg-3">The last 7 days against the 7 before. If one drops, you hear by email or chat within 15 minutes.</p>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {cards.map((c, i) => (
          <motion.div key={i} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: i * 0.05 }}>
            {c}
          </motion.div>
        ))}
      </div>

      {(w.alerts.length > 0 || w.fixes > 0) && (
        <div className="flex flex-col gap-2">
          <h3 className="text-sm font-medium text-fg-2">Waiting for you</h3>
          <List>
            {w.alerts.map((a) => (
              <ListRow key={a} onClick={() => navigate(`/p/${project.id}/alerts`)}>
                <TriangleAlert className="size-4 shrink-0 text-[oklch(0.7_0.15_70)]" aria-hidden />
                <span className="min-w-0 flex-1 text-pretty">{a}</span>
              </ListRow>
            ))}
            {w.fixes > 0 && (
              <ListRow onClick={() => setParams({ view: 'fixes' })}>
                <Wrench className="size-4 shrink-0 text-fg-3" aria-hidden />
                <span className="min-w-0 flex-1">
                  {w.fixes} {w.fixes === 1 ? 'fix waits' : 'fixes wait'} under Fixes
                </span>
              </ListRow>
            )}
          </List>
        </div>
      )}

      {w.taps > 0 && (
        <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
          <div className="flex min-w-0 flex-col gap-2">
            <h3 className="text-sm font-medium text-fg-2">Most tapped</h3>
            <List>
              {w.top_links.map((l) => (
                <ListRow key={l.name}>
                  <span className="min-w-0 flex-1 font-mono text-sm break-all text-fg-1">{l.name}</span>
                  <span className="tabular shrink-0 text-sm text-fg-2">{l.taps.toLocaleString()}</span>
                  <Change now={l.taps} before={l.before} />
                </ListRow>
              ))}
            </List>
          </div>
          <div className="flex min-w-0 flex-col gap-2">
            <h3 className="text-sm font-medium text-fg-2">Where taps came from</h3>
            <List>
              {w.top_sources.map((s) => (
                <ListRow key={s.name}>
                  <span className="min-w-0 flex-1 break-words">{s.name === 'direct' ? 'Direct or unknown' : s.name}</span>
                  <span className="tabular shrink-0 text-sm text-fg-2">{s.taps.toLocaleString()}</span>
                  <span className="tabular w-10 shrink-0 text-right text-sm text-fg-4">{pct(s.taps / w.taps)}</span>
                </ListRow>
              ))}
            </List>
          </div>
        </div>
      )}

      <div className={`${RIM} p-5`}>
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0">
            <div className="text-md font-medium text-fg-1">Monday summary</div>
            <p className="mt-0.5 text-sm text-pretty text-fg-3">{on ? 'Sent by email or chat every Monday morning.' : 'Off. Drop alerts still come when they happen.'}{' '}<a href={`/p/${project.id}/alerts?tab=places`} className="text-fg-2 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:text-fg-1">Choose where</a></p>
          </div>
          <Switch size="sm" checked={on} disabled={project.role !== 'admin'} onChange={(e) => save(e.target.checked)} aria-label="Send the links summary every Monday" />
        </div>
        {on && (
          <blockquote className="mt-4 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3 text-sm text-pretty break-words text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
            {w.taps || w.taps_before ? w.text : 'Nothing to sum up yet: the summary starts once your links are tapped.'}
          </blockquote>
        )}
        {err && (
          <div className="mt-2">
            <FormError error={err} />
          </div>
        )}
      </div>
    </section>
  )
}

function Change({ now, before }: { now: number; before: number }) {
  const c = changeOf(now, before) // a percentage
  if (!before) return <span className="w-14 shrink-0 text-right text-sm text-fg-4">new</span>
  if (c == null || Math.abs(c) < 5) return <span className="w-14 shrink-0 text-right text-sm text-fg-4">same</span>
  return (
    <span className={`tabular flex w-14 shrink-0 items-center justify-end gap-0.5 text-sm ${c > 0 ? 'text-[oklch(0.55_0.14_155)]' : 'text-[oklch(0.58_0.19_25)]'}`}>
      <ArrowUpRight className={`size-3.5 ${c < 0 ? 'rotate-90' : ''}`} aria-hidden />
      {Math.round(Math.abs(c))}%
    </span>
  )
}
