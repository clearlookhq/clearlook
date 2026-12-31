import { useEffect, useState } from 'react'
import { motion } from 'motion/react'
import { Check, Globe } from 'lucide-react'
import { siAndroid, siGoogleplay, type SimpleIcon } from 'simple-icons'
import { rowIcon } from '../components/SourceIcon'
import { Rise, Stage, TILE } from '../components/LinkStage'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect } from '@platform/ui/components/product'
import { api, useResource, type ApiError, type Project } from '../lib/api'
import { FormError } from '../components/ErrorNote'
import { ago } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * TESTS (Deep Links PRD A9, DL-44)
 *   A suggestion to send one place's taps another way (the
 *   landing page first, or straight to the app or store) runs
 *   as an A/B test with stop rules, on Android.
 *   card      what's tested and why (with the numbers), then the
 *             two ways side by side: people, installs, a bar
 *   actions   Start · Stop · Apply · Undo · Dismiss, by state
 *   ask       pick a source to test the other way for
 * ───────────────────────────────────────────────────────── */

type Arm = { path: 'landing' | 'store'; people: number; installs: number; rate: number }
type Result = { control: Arm; variant: Arm; lift: number; range: [number, number]; chance: number; days: number; note: string }
type Test = {
  id: string
  app_id: string
  app_name: string
  source: string
  source_name: string
  control: 'landing' | 'store'
  variant: 'landing' | 'store'
  state: 'suggested' | 'running' | 'won' | 'no_difference' | 'split_off' | 'stopped' | 'applied' | 'undone' | 'dismissed'
  reason: string
  winner?: string
  result?: Result
  title: string
  summary: string
  created_at: string
  started_at?: string
  ended_at?: string
  decided_at?: string
}
type Source = { app_id: string; source: string; name: string; path: 'landing' | 'store'; people: number; rate: number }

const RIM = 'rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]'
const EASE = [0.22, 1, 0.36, 1] as const
const PATH: Record<string, string> = { landing: 'Landing page first', store: 'Straight to the app or store' }
const STATE: Record<Test['state'], string> = {
  suggested: 'Suggested',
  running: 'Running',
  won: 'Finished',
  no_difference: 'No difference',
  split_off: 'Stopped: split off',
  stopped: 'Stopped',
  applied: 'Applied',
  undone: 'Undone',
  dismissed: 'Dismissed',
}
const pct = (v: number) => (v > 0 && v < 0.1 ? `${(v * 100).toFixed(1).replace(/\.0$/, '')}%` : `${Math.round(v * 100)}%`)

export function Tests({ project, apps }: { project: Project; apps: { id: string; name: string }[] }) {
  const r = useResource<{ tests: Test[]; sources: Source[]; note: string }>(`/api/projects/${project.id}/link-tests`)
  const [said, setSaid] = useState('')
  const canEdit = project.role !== 'viewer'
  const live = (r.data?.tests ?? []).filter((t) => !['dismissed', 'undone', 'stopped'].includes(t.state))
  const past = (r.data?.tests ?? []).filter((t) => ['dismissed', 'undone', 'stopped'].includes(t.state))
  const done = (m: string) => (setSaid(m), r.reload())
  const [source, setSource] = useState('Instagram')
  const askable = r.data && canEdit && apps.length > 0
  return (
    <section aria-label="Tests" className="flex flex-col gap-4">
      {r.error && <FormError error={r.error} />}
      {r.data && !live.length && (
        <Stage
          hue={58}
          scene={<Split source={source} />}
          title="No tests yet"
          line="Half the taps try the other way. You keep the winner."
          action={askable ? <Ask project={project} apps={apps} sources={r.data.sources} taken={[]} onDone={done} onSource={setSource} inline /> : undefined}
        />
      )}
      {live.length > 0 && (
        <div className="min-w-0 px-1">
          <h2 className="text-lg font-medium tracking-[-0.01em] text-fg-1">Tests</h2>
          <p className="mt-0.5 text-md text-pretty text-fg-3">Half the taps try the other way first. You apply the winner.</p>
        </div>
      )}
      {said && (
        <p role="status" className="flex items-center gap-2 text-sm text-fg-2">
          <Check className="size-4 text-[oklch(0.6_0.15_155)]" aria-hidden /> {said}
        </p>
      )}
      {live.map((t, i) => (
        <motion.div key={t.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.35, ease: EASE, delay: Math.min(i, 6) * 0.04 }}>
          <Card project={project} test={t} canEdit={canEdit} onDone={done} />
        </motion.div>
      ))}
      {askable && live.length > 0 && <Ask project={project} apps={apps} sources={r.data!.sources} taken={live.map((t) => `${t.app_id}|${t.source}`)} onDone={done} />}
      {past.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <h3 className="text-sm font-medium text-fg-2">Earlier</h3>
          <ul className="flex flex-col gap-1">
            {past.map((t) => (
              <li key={t.id} className="text-sm text-pretty text-fg-3">
                <span className="text-fg-2">{t.title}</span> · {STATE[t.state]} {ago(t.decided_at || t.ended_at || t.created_at)}
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}

function Card({ project, test: t, canEdit, onDone }: { project: Project; test: Test; canEdit: boolean; onDone: (m: string) => void }) {
  const [busy, setBusy] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const act = async (action: 'start' | 'stop' | 'apply' | 'undo' | 'dismiss') => {
    setBusy(action)
    setErr(null)
    try {
      const res = await api<{ message: string }>(`/api/projects/${project.id}/link-tests/${t.id}`, { action })
      onDone(res.message)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy('')
    }
  }
  const res = t.result
  const top = res ? Math.max(res.control.rate, res.variant.rate, 0.0001) : 1
  const variantWon = t.state === 'won' && t.winner === t.variant
  const when =
    t.state === 'suggested' ? `suggested ${ago(t.created_at)}` : t.state === 'running' && t.started_at ? `started ${ago(t.started_at)}` : `${STATE[t.state].toLowerCase()} ${ago(t.decided_at || t.ended_at || t.created_at)}`
  return (
    <article className={`${RIM} p-5`}>
      <div className="text-sm text-fg-3">
        <span className="text-fg-2">{t.app_name || 'App'}</span> · {STATE[t.state]} · {when}
      </div>
      <h3 className="mt-1 text-md font-medium text-pretty text-fg-1">{t.title}</h3>
      <p className="mt-1 text-sm text-pretty text-fg-2">{t.reason}</p>
      {res && (res.control.people > 0 || res.variant.people > 0) && (
        <div className="mt-4 flex flex-col gap-3">
          {[
            { a: res.variant, label: `${PATH[t.variant]} (tried)`, win: t.winner === t.variant },
            { a: res.control, label: `${PATH[t.control]} (today)`, win: t.winner === t.control },
          ].map(({ a, label, win }) => (
            <div key={label} className="min-w-0">
              <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-sm">
                <span className={win ? 'font-medium text-fg-1' : 'text-fg-2'}>{label}</span>
                <span className="tabular text-fg-3">
                  <span className="text-fg-1">{pct(a.rate)}</span> installed · {a.installs.toLocaleString()} of {a.people.toLocaleString()} people
                </span>
              </div>
              <div className="mt-1.5 h-1.5 rounded-full bg-[var(--neutral-3)]">
                <motion.div
                  className={`h-full rounded-full ${win ? 'bg-[oklch(0.6_0.15_155)]' : 'bg-[var(--neutral-8)]'}`}
                  initial={{ width: 0 }}
                  animate={{ width: `${Math.max(2, (a.rate / top) * 100)}%` }}
                  transition={{ duration: 0.6, ease: EASE }}
                />
              </div>
            </div>
          ))}
        </div>
      )}
      {t.summary && t.state !== 'suggested' && <p className="mt-3 text-sm text-pretty break-words text-fg-2">{t.summary}</p>}
      {canEdit && (
        <div className="mt-4 flex flex-wrap items-center gap-2">
          {t.state === 'suggested' && (
            <Button size="sm" variant="primary" disabled={!!busy} onClick={() => act('start')}>
              {busy === 'start' ? 'Starting…' : 'Start the test'}
            </Button>
          )}
          {t.state === 'running' && (
            <Button size="sm" disabled={!!busy} onClick={() => act('stop')}>
              Stop
            </Button>
          )}
          {variantWon && (
            <Button size="sm" variant="primary" disabled={!!busy} onClick={() => act('apply')}>
              {busy === 'apply' ? 'Applying…' : `Send all of ${t.source_name} this way`}
            </Button>
          )}
          {t.state === 'applied' && (
            <Button size="sm" disabled={!!busy} onClick={() => act('undo')}>
              Undo
            </Button>
          )}
          {['suggested', 'won', 'no_difference', 'split_off'].includes(t.state) && (
            <Button size="sm" disabled={!!busy} onClick={() => act('dismiss')}>
              {t.state === 'suggested' || variantWon ? 'Dismiss' : 'Done'}
            </Button>
          )}
        </div>
      )}
      {err && (
        <div className="mt-2">
          <FormError error={err} />
        </div>
      )}
    </article>
  )
}

const ASKABLE = [
  { id: 'instagram', label: 'Instagram' },
  { id: 'tiktok', label: 'TikTok' },
  { id: 'facebook', label: 'Facebook' },
  { id: 'threads', label: 'Threads' },
  { id: 'gmail', label: 'Gmail' },
  { id: 'chrome', label: 'Chrome' },
  { id: 'samsung_internet', label: 'Samsung Internet' },
]

function Ask({ project, apps, sources, taken, onDone, onSource, inline = false }: { project: Project; apps: { id: string; name: string }[]; sources: Source[]; taken: string[]; onDone: (m: string) => void; onSource?: (name: string) => void; inline?: boolean }) {
  const [app, setApp] = useState(apps[0].id)
  const seen = sources.filter((s) => s.app_id === app).map((s) => ({ id: s.source, label: `${s.name} · ${s.people.toLocaleString()} people` }))
  const options = [...seen, ...ASKABLE.filter((a) => !seen.some((s) => s.id === a.id))].filter((o) => !taken.includes(`${app}|${o.id}`))
  const [source, setSource] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const chosen = options.some((o) => o.id === source) ? source : (options[0]?.id ?? '')
  const chosenName = (ASKABLE.find((a) => a.id === chosen)?.label ?? sources.find((s) => s.source === chosen)?.name ?? chosen).split(' · ')[0]
  useEffect(() => onSource?.(chosenName), [chosenName, onSource])
  const ask = async () => {
    setBusy(true)
    setErr(null)
    try {
      const t = await api<Test>(`/api/projects/${project.id}/link-tests`, { app_id: app, source: chosen })
      onDone(`Suggested: ${t.title}. Start it when you're ready.`)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  if (!options.length) return null
  return (
    <div className={`flex flex-col gap-2 ${inline ? '' : 'rounded-[12px] px-1 py-1'}`}>
      <div className="flex flex-wrap items-center gap-2 text-sm text-fg-2">
        <span>{inline ? 'Test' : 'Test the other way for'}</span>
        <PillSelect label="Source" value={chosen} options={options} onChange={setSource} />
        {apps.length > 1 && (
          <>
            <span>in</span>
            <PillSelect label="App" value={app} options={apps.map((a) => ({ id: a.id, label: a.name }))} onChange={setApp} />
          </>
        )}
        <Button size="sm" disabled={busy || !chosen} onClick={ask}>
          {busy ? 'Adding' : inline ? 'Suggest a test' : 'Suggest'}
        </Button>
      </div>
      {err && <FormError error={err} />}
    </div>
  )
}

/* ── the empty stage: one place's taps split two ways ──
 *   source tile → two lines → the landing page / the store,
 *   50% each; taps flow down both lines (dashes moving)
 */
function Split({ source }: { source: string }) {
  const mark = rowIcon('browser', source) ?? rowIcon('source', source)
  const ways = [
    { key: 'landing', label: 'Landing page first', icon: <Globe className="size-4 text-fg-2" strokeWidth={1.75} /> },
    { key: 'store', label: 'Straight to the store', icon: <Mark icon={siGoogleplay} /> },
  ]
  return (
    <div aria-hidden className="relative flex items-center justify-center">
      <span className="absolute -top-4 -left-1 flex items-center gap-1 rounded-full bg-[oklch(from_var(--shadow-ink)_l_c_h/0.06)] px-2 py-0.5 text-[11px] text-[var(--p-ink)]">
        <Mark icon={siAndroid} size={11} />
        Android
      </span>
      <Rise i={0} className={`${TILE} flex size-14 items-center justify-center [&_svg]:!size-6`}>
        {mark}
      </Rise>
      <Rise i={1}>
        <svg width="76" height="100" viewBox="0 0 76 100" className="block text-[var(--p-rest)]">
          {/* the two tiles are 44 tall, 12 apart: their middles sit at 22 and 78 */}
          {['M0 50 C38 50 38 22 76 22', 'M0 50 C38 50 38 78 76 78'].map((d, i) => (
            <g key={d}>
              <path d={d} fill="none" stroke="currentColor" strokeWidth="1.5" />
              <path d={d} fill="none" stroke="var(--p-mark)" strokeWidth="1.5" strokeDasharray="3 9" className="motion-safe:animate-[tap-flow_1.2s_linear_infinite]" style={{ animationDelay: `${i * 0.6}s` }} />
            </g>
          ))}
        </svg>
      </Rise>
      <div className="flex flex-col gap-3">
        {ways.map((w, i) => (
          <Rise key={w.key} i={2 + i} className={`${TILE} flex h-11 w-[200px] items-center gap-2.5 px-3`}>
            {w.icon}
            <span className="min-w-0 flex-1 text-[13px] text-fg-1">{w.label}</span>
            <span className="tabular text-[12px] text-[var(--p-ink)]">50%</span>
          </Rise>
        ))}
      </div>
      <style>{`@keyframes tap-flow { to { stroke-dashoffset: -24 } }`}</style>
    </div>
  )
}

function Mark({ icon, size = 16 }: { icon: SimpleIcon; size?: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} className="shrink-0" style={{ color: `#${icon.hex}` }}>
      <path d={icon.path} fill="currentColor" />
    </svg>
  )
}
