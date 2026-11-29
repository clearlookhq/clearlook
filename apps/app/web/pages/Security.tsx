import { useEffect, useState } from 'react'
import { Check, ChevronDown, Lock, RefreshCw, ShieldCheck } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, useResource, type ApiError, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { ago } from '../lib/time'
import { ScriptInventory } from '../components/ScriptInventory'
import { Mono } from '../components/SettingsKit'

/* ─────────────────────────────────────────────────────────
 * SECURITY: "Am I safe?" (PRD 31, SEC-02/03/29)
 *   the grade      one letter, A to F, and a sentence: how many
 *                  things to fix, how many checks passed, when
 *   to fix         most serious first; each says what is wrong,
 *                  why it matters, how to fix it, and what we saw
 *   passed         folded away, one line each
 *   only passive checks: what any visitor or DNS lookup can see
 * ───────────────────────────────────────────────────────── */

type Finding = { id: string; area: string; severity: 'high' | 'medium' | 'low' | 'info' | 'pass'; title: string; why?: string; fix?: string; evidence?: string }
type Report = { url: string; host: string; at: string; score: number; grade: string; findings: Finding[]; error?: string; verified?: boolean; locked?: string[] }
type Verification = {
  host: string
  base: string
  locked: string[]
  verified?: { domain: string; method: 'dns' | 'file' | 'meta'; at: string; last_check: string }
  state?: 'pending' | 'lapsed'
  txt?: { name: string; alt_name: string; value: string }
  file?: { url: string; body: string }
  meta?: { tag: string }
  problem?: string
  last_check?: string
}
type Answer = { site: string; report?: Report; previous?: { grade: string; score: number; at: string } }

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const TONE: Record<string, string> = { A: 'var(--positive)', B: 'var(--positive)', C: 'var(--warning)', D: 'var(--negative)', F: 'var(--negative)' }
const SEV: Record<Finding['severity'], { label: string; tone: string }> = {
  high: { label: 'Fix now', tone: 'var(--negative)' },
  medium: { label: 'Worth fixing', tone: 'var(--warning)' },
  low: { label: 'Small', tone: 'var(--neutral-9)' },
  info: { label: 'Could not tell', tone: 'var(--neutral-9)' },
  pass: { label: 'Passed', tone: 'var(--positive)' },
}
const AREA: Record<string, string> = { https: 'HTTPS', headers: 'Headers', cookies: 'Cookies', software: 'Software', email: 'Email', dns: 'DNS', files: 'Files' }

export function SecurityPage({ project }: { project: Project }) {
  const r = useResource<Answer>(`/api/projects/${project.id}/security`)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [fresh, setFresh] = useState<Report | null>(null)
  const check = async () => {
    setBusy(true)
    setErr(null)
    try {
      const a = await api<{ report: Report }>(`/api/projects/${project.id}/security/check`, {})
      setFresh(a.report)
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const rep = fresh ?? r.data?.report
  const canCheck = project.role !== 'viewer'
  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Security</h1>
        {canCheck && r.data?.site && (
          <Button leading={<RefreshCw className={busy ? 'animate-spin motion-reduce:animate-none' : ''} />} onClick={check} disabled={busy}>
            {busy ? 'Checking' : 'Check again'}
          </Button>
        )}
      </header>
      <div className={`${COLUMN} pt-6`}>
        {r.error && <ErrorNote error={r.error} />}
        <FormError error={err} />
        {!r.data && !r.error && <Loading label="Loading the last check" />}
        {r.data && !r.data.site && (
          <EmptyState art="lock" title="Add your site first" body="We check your site's address. Add it under Connect your site.">
            <Button onClick={() => navigate(`/p/${project.id}/connect`)}>Connect your site</Button>
          </EmptyState>
        )}
        {r.data?.site && !rep && (
          <EmptyState art="radar" title="Not checked yet" body="The first check runs on its own within a day. It takes about 15 seconds.">
            {canCheck && (
              <Button variant="primary" onClick={check} disabled={busy}>
                {busy ? 'Checking' : 'Check now'}
              </Button>
            )}
          </EmptyState>
        )}
        {rep?.error && <p className="text-md text-fg-2">{rep.error}</p>}
        {r.data?.site && <Verify project={project} onVerified={() => (setFresh(null), r.reload())} />}
        {rep && !rep.error && <ReportView rep={rep} previous={fresh ? undefined : r.data?.previous} />}
        {r.data?.site && (
          <div className="mt-10">
            <ScriptInventory project={project} />
          </div>
        )}
      </div>
    </div>
  )
}

function ReportView({ rep, previous }: { rep: Report; previous?: Answer['previous'] }) {
  const todo = rep.findings.filter((f) => f.severity !== 'pass' && f.severity !== 'info')
  const passed = rep.findings.filter((f) => f.severity === 'pass')
  const unsure = rep.findings.filter((f) => f.severity === 'info')
  const [open, setOpen] = useState(false)
  const tone = TONE[rep.grade] ?? 'var(--neutral-9)'
  const moved = previous && previous.grade !== rep.grade ? (previous.grade > rep.grade ? `Up from ${previous.grade}.` : `Down from ${previous.grade}.`) : ''
  return (
    <div className="flex flex-col gap-8">
      <section className="flex items-center gap-5" aria-label="Grade">
        <span
          className="flex size-16 shrink-0 items-center justify-center rounded-[16px] text-[34px] leading-none font-semibold tracking-[-0.02em] tabular-nums"
          style={{ background: `color-mix(in oklab, ${tone} 14%, var(--raised))`, color: `color-mix(in oklab, ${tone} 80%, var(--fg-1))` }}
        >
          {rep.grade}
        </span>
        <div className="min-w-0">
          <p className="text-lg font-medium text-fg-1">
            {rep.host} gets {rep.grade === 'A' || rep.grade === 'F' ? 'an' : 'a'} {rep.grade}.
          </p>
          <p className="mt-0.5 text-md text-pretty text-fg-3">
            {todo.length ? `${todo.length} ${todo.length === 1 ? 'thing' : 'things'} to fix` : 'Nothing to fix'}, {passed.length} checks passed. {moved} Checked {ago(rep.at)}.
          </p>
        </div>
      </section>

      {todo.length > 0 && (
        <section aria-label="To fix" className="rounded-[14px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1">
          <div className="flex flex-col divide-y divide-[var(--neutral-4)] rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)]">
            {todo.map((f) => (
              <FindingCard key={f.id} f={f} />
            ))}
          </div>
        </section>
      )}

      {unsure.length > 0 && (
        <section aria-label="Could not tell" className="flex flex-col gap-2">
          {unsure.map((f) => (
            <p key={f.id} className="text-md text-pretty text-fg-2">
              <span className="font-medium text-fg-1">{f.title}.</span> {f.why} {f.fix}
            </p>
          ))}
        </section>
      )}

      <section aria-label="Passed">
        <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className="flex items-center gap-1.5 text-md text-fg-2 hover-fine:text-fg-1">
          <ChevronDown className={`size-4 transition-transform duration-200 ${open ? '' : '-rotate-90'}`} /> Passed ({passed.length})
        </button>
        {open && (
          <ul className="mt-3 flex flex-col">
            {passed.map((f) => (
              <li key={f.id} className="flex items-center gap-2.5 border-t border-line py-2.5 text-md text-fg-2">
                <Check className="size-4 shrink-0 text-positive-text" />
                <span className="min-w-0 flex-1">{f.title}</span>
                {f.evidence && <span className="hidden truncate text-sm text-fg-4 sm:block">{f.evidence}</span>}
                <span className="text-sm text-fg-4">{AREA[f.area]}</span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <p className="text-sm text-fg-4">
        {rep.verified ? 'We only look at what any visitor or DNS lookup can see.' : 'Until the site is proven yours, we only look at what any visitor sees on its home page.'} Nothing is probed or attacked.
      </p>
    </div>
  )
}

function FindingCard({ f }: { f: Finding }) {
  const s = SEV[f.severity]
  return (
    <article className="px-5 py-4">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <span className="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 font-medium" style={{ background: `color-mix(in oklab, ${s.tone} 12%, transparent)`, color: `color-mix(in oklab, ${s.tone} 75%, var(--fg-1))` }}>
          <span className="size-1.5 rounded-full" style={{ background: s.tone }} />
          {s.label}
        </span>
        <span className="text-fg-4">{AREA[f.area]}</span>
      </div>
      <h3 className="mt-2 text-md font-medium text-balance text-fg-1">{f.title}</h3>
      {f.why && <p className="mt-1 text-md text-pretty text-fg-2">{f.why}</p>}
      {f.fix && (
        <p className="mt-3 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2 text-md text-pretty text-fg-1">
          <span className="font-medium">How to fix: </span>
          {f.fix}
        </p>
      )}
      {f.evidence && <p className="mt-2 font-mono text-[12px] break-all text-fg-4">{f.evidence}</p>}
    </article>
  )
}

const METHOD = { dns: 'DNS record', file: 'File', meta: 'Meta tag' } as const

/** Prove the site is yours (PRD 31.5): one record, file or tag to copy, then "Check now". Once
 *  proven, one quiet line; the verified checks run at once and the report reloads. */
function Verify({ project, onVerified }: { project: Project; onVerified: () => void }) {
  const v = useResource<Verification>(`/api/projects/${project.id}/security/verification`)
  const [method, setMethod] = useState<'dns' | 'file' | 'meta'>('dns')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [waiting, setWaiting] = useState(false)
  const can = project.role !== 'viewer'

  // after a proof, the verified checks take a few seconds; reload the report until they are in
  useEffect(() => {
    if (!waiting) return
    let n = 0
    const t = setInterval(async () => {
      n++
      try {
        const a = await api<{ report?: Report }>(`/api/projects/${project.id}/security`)
        if (a.report?.verified || n > 15) (clearInterval(t), setWaiting(false), onVerified())
      } catch {
        /* keep trying */
      }
    }, 3000)
    return () => clearInterval(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [waiting])

  const d = v.data
  if (!d) return null
  if (d.verified) {
    return (
      <p className="mb-8 flex items-start gap-2 text-sm text-pretty text-fg-3">
        <ShieldCheck className="mt-px size-4 shrink-0 text-positive-text" />
        <span>
          {d.verified.domain} is verified with {{ dns: 'a DNS record', file: 'a file', meta: 'a meta tag' }[d.verified.method]}
          {d.verified.method === 'dns' && d.verified.domain !== d.host ? `, which covers ${d.host}` : ''}. Keep it in place: we look for it every day.
          {waiting && ' Running the email and DNS checks now.'}
        </span>
      </p>
    )
  }

  const check = async () => {
    setBusy(true)
    setErr(null)
    setProblem(null)
    try {
      const a = await api<{ verified: boolean; problem?: string }>(`/api/projects/${project.id}/security/verification/check`, { method })
      if (a.verified) (setWaiting(true), v.reload())
      else setProblem(a.problem ?? null)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const shown = problem ?? d.problem
  const rows: { label: string; value: string; copy?: boolean; note?: string }[] =
    method === 'dns' && d.txt
      ? [
          { label: 'Type', value: 'TXT', copy: false },
          { label: 'Name', value: d.txt.name, note: `Or ${d.txt.alt_name}. Some providers want @.` },
          { label: 'Value', value: d.txt.value },
        ]
      : method === 'file' && d.file
        ? [
            { label: 'Address', value: d.file.url, copy: false },
            { label: 'Contents', value: d.file.body },
          ]
        : method === 'meta' && d.meta
          ? [{ label: 'Tag', value: d.meta.tag }]
          : []
  const how = { dns: `Add it where you manage ${d.base}'s DNS. It covers every subdomain.`, file: `Put it at this address on ${d.host}.`, meta: `Paste it inside the <head> of ${d.host}'s home page.` }[method]
  return (
    <section aria-labelledby="verify-title" className="mb-8 rounded-[14px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1">
      <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3 px-4 pt-3 pb-3">
        <div className="flex min-w-0 items-start gap-2.5">
          <Lock className="mt-[3px] size-4 shrink-0 text-fg-3" />
          <div className="min-w-0">
            <h2 id="verify-title" className="text-md font-medium text-balance text-fg-1">
              {d.state === 'lapsed' ? `${d.base} is no longer verified` : `Prove ${d.host} is yours`}
            </h2>
            <p className="mt-0.5 text-sm text-pretty text-fg-3">Unlocks {d.locked.map((l) => l.split(' (')[0]).join(', ')}.</p>
          </div>
        </div>
        {can && (
          <div role="tablist" aria-label="How to prove it" className="-mr-1 flex gap-0.5">
            {(['dns', 'file', 'meta'] as const).map((id) => (
              <button
                key={id}
                role="tab"
                type="button"
                aria-selected={method === id}
                onClick={() => (setMethod(id), setProblem(null))}
                className={`press h-8 rounded-[8px] px-2.5 text-md whitespace-nowrap transition-colors duration-150 ${method === id ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--neutral-5)]' : 'text-fg-3 hover-fine:text-fg-1'}`}
              >
                {METHOD[id]}
              </button>
            ))}
          </div>
        )}
      </div>
      <div className="flex flex-col divide-y divide-[var(--neutral-4)] rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)]">
        {can ? (
          <>
            {rows.map((r) => (
              <div key={r.label} className="grid gap-1.5 px-5 py-3.5 sm:grid-cols-[96px_minmax(0,1fr)] sm:items-center sm:gap-6">
                <span className="text-md text-fg-3">{r.label}</span>
                <div className="min-w-0">
                  <Mono value={r.value} copy={r.copy !== false} className="w-full justify-between" />
                  {r.note && <p className="mt-1.5 text-sm text-fg-4">{r.note}</p>}
                </div>
              </div>
            ))}
            <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
              <p role="status" className="min-w-0 flex-1 text-sm text-pretty text-fg-3">
                {shown ?? how}
              </p>
              <Button variant="primary" onClick={check} disabled={busy}>
                {busy ? 'Looking' : { dns: 'Look for the record', file: 'Look for the file', meta: 'Look for the tag' }[method]}
              </Button>
            </div>
            {err && (
              <div className="px-5 py-3.5">
                <FormError error={err} />
              </div>
            )}
          </>
        ) : (
          <p className="px-5 py-4 text-md text-fg-3">Ask an editor of this project to prove the site is yours.</p>
        )}
      </div>
    </section>
  )
}

