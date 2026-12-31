import { useState } from 'react'
import { motion } from 'motion/react'
import { Check, ChevronDown, Wrench, X } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, useResource, type ApiError, type Project } from '../lib/api'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'
import { ago } from '../lib/time'
import { Arrow, Rise, Stage, TILE } from '../components/LinkStage'

/* ─────────────────────────────────────────────────────────
 * FIXES (Deep Links PRD A6, DL-42)
 *   When the daily check fails, Clearlook finds the cause and
 *   proposes one fix. Nothing changes until someone applies it.
 *   card      what broke (the link or app), why, what was looked
 *             at (receipts, as in the doctor), then the fix with
 *             Apply and Dismiss; an applied one keeps Undo, and
 *             offers Switch back once the old page answers again
 *   filter    Open · Applied · Closed
 * ───────────────────────────────────────────────────────── */

type Evidence = { what: string; saw: string; ok: boolean }
type Fix = { kind: 'switch_page' | 'switch_route' | 'add_fallbacks' | 'recheck' | 'manual'; title: string; detail: string; applies: boolean; from?: string; to?: string; links?: number }
type Repair = {
  id: string
  subject: string
  link_id?: string
  app_id?: string
  name: string
  check: string
  cause: string
  state: 'proposed' | 'applied' | 'dismissed' | 'undone' | 'resolved'
  title: string
  diagnosis: string
  evidence: Evidence[]
  fix: Fix
  back?: boolean
  created_at: string
  updated_at: string
  decided_at?: string
}

const RIM = 'rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]'
const EASE = [0.22, 1, 0.36, 1] as const
const CLOSED: Record<string, string> = { dismissed: 'Dismissed', undone: 'Undone', resolved: 'Fixed on its own' }

export function Fixes({ project }: { project: Project }) {
  const [state, setState] = useState<'open' | 'applied' | 'closed'>('open')
  const r = useResource<{ repairs: Repair[] }>(`/api/projects/${project.id}/link-repairs?state=${state}`)
  const list = r.data?.repairs ?? []
  const [said, setSaid] = useState('')
  return (
    <section aria-label="Fixes" className="flex flex-col gap-4">
      <Stage
        hue={25}
        texture="cross"
        scene={
          <div aria-hidden className="flex flex-col items-center justify-center gap-4 sm:flex-row sm:gap-3">
            <Rise i={0} className={`${TILE} flex items-center gap-2 px-3 py-2.5 text-[13px] text-fg-1`}>
              <span className="flex size-5 items-center justify-center rounded-full bg-[oklch(0.58_0.21_25)] text-white">
                <X className="size-3" strokeWidth={3} />
              </span>
              Store page not found
            </Rise>
            <Rise i={1}>
              <Arrow dashed />
            </Rise>
            <Rise i={2} className={`${TILE} flex size-12 items-center justify-center text-[oklch(0.55_0.15_25)]`}>
              <Wrench className="size-5" />
            </Rise>
            <Rise i={3}>
              <Arrow />
            </Rise>
            <Rise i={4} className={`${TILE} flex items-center gap-2 px-3 py-2.5 text-[13px] text-fg-1`}>
              <span className="flex size-5 items-center justify-center rounded-full bg-[oklch(0.6_0.15_155)] text-white">
                <Check className="size-3" strokeWidth={3} />
              </span>
              Fixed, with Undo
            </Rise>
          </div>
        }
        title={state === 'open' && list.length ? `${list.length} ${list.length === 1 ? 'fix waits' : 'fixes wait'} for you` : 'Fixes'}
        line="The daily check finds what broke and suggests one fix. Nothing changes until you apply it."
        action={
          <span className="flex rounded-[9px] bg-[var(--neutral-3)] p-0.5">
            {(['open', 'applied', 'closed'] as const).map((s) => (
              <button
                key={s}
                type="button"
                onClick={() => (setState(s), setSaid(''))}
                aria-pressed={state === s}
                className={`rounded-[7px] px-2.5 py-1 text-sm ${state === s ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(0_0_0/0.06)]' : 'text-fg-3 hover-fine:text-fg-1'}`}
              >
                {{ open: 'Open', applied: 'Applied', closed: 'Closed' }[s]}
              </button>
            ))}
          </span>
        }
      />
      {r.error && <FormError error={r.error} />}
      {said && (
        <p role="status" className="flex items-center gap-2 text-sm text-fg-2">
          <Check className="size-4 text-[oklch(0.6_0.15_155)]" aria-hidden /> {said}
        </p>
      )}
      {r.data && !list.length && (
        <div className={`${RIM} py-6`}>
          <EmptyState
            size="inline"
            art="report"
            title={state === 'open' ? 'Nothing to fix' : 'Nothing here'}
            body={state === 'open' ? 'Every link and app passed its last daily check.' : state === 'applied' ? 'Fixes you apply show here, each with Undo.' : 'Dismissed fixes, and ones that fixed themselves, show here.'}
          />
        </div>
      )}
      {list.map((x, i) => (
        <motion.div key={x.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.35, ease: EASE, delay: Math.min(i, 6) * 0.04 }}>
          <Card project={project} repair={x} canEdit={project.role !== 'viewer'} onDone={(m) => (setSaid(m), r.reload())} />
        </motion.div>
      ))}
    </section>
  )
}

function Card({ project, repair: x, canEdit, onDone }: { project: Project; repair: Repair; canEdit: boolean; onDone: (message: string) => void }) {
  const [busy, setBusy] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const act = async (action: 'apply' | 'dismiss' | 'undo') => {
    setBusy(action)
    setErr(null)
    try {
      const res = await api<{ message: string }>(`/api/projects/${project.id}/link-repairs/${x.id}`, { action })
      onDone(res.message)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy('')
    }
  }
  const open = x.state === 'proposed'
  const [why, setWhy] = useState(false)
  return (
    <article className={`${RIM} p-5`}>
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <span className="text-sm text-fg-3">
          <span className="font-mono text-fg-2">{x.name}</span> · {open ? `found ${ago(x.created_at)}` : x.state === 'applied' ? `applied ${ago(x.decided_at || x.updated_at)}` : `${CLOSED[x.state]} ${ago(x.decided_at || x.updated_at)}`}
        </span>
      </div>
      <h3 className="mt-1 text-md font-medium text-pretty text-fg-1">{x.title}</h3>
      {x.evidence.length > 0 && (
        <ul className="mt-3 flex flex-wrap gap-1.5">
          {x.evidence.map((e, i) => (
            <li key={i} title={e.saw} className={`flex max-w-full items-center gap-1.5 rounded-full py-1 pr-2.5 pl-1.5 text-sm ${e.ok ? 'bg-[var(--neutral-3)] text-fg-2' : 'bg-danger-soft text-danger-text'}`}>
              {e.ok ? <Check className="size-3.5 shrink-0" strokeWidth={2.5} aria-label="fine" /> : <X className="size-3.5 shrink-0" strokeWidth={2.5} aria-label="a problem" />}
              <span className="min-w-0 break-words">{e.what}</span>
            </li>
          ))}
        </ul>
      )}
      <div className="mt-4 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
        <div className="flex items-start justify-between gap-3">
          <div className="text-sm font-medium text-pretty text-fg-1">{x.back ? 'The old page answers again' : x.fix.title}</div>
          {!x.back && (
            <button type="button" aria-expanded={why} onClick={() => setWhy(!why)} className="flex shrink-0 items-center gap-1 text-sm text-fg-3 hover-fine:text-fg-1">
              Why
              <ChevronDown className={`size-3.5 transition-transform duration-200 ${why ? 'rotate-180' : ''}`} />
            </button>
          )}
        </div>
        {x.back && <p className="mt-0.5 text-sm text-pretty break-words text-fg-2">{x.fix.from} opens again. Switch back to send taps there.</p>}
        {why && !x.back && (
          <motion.div initial={{ opacity: 0, y: -2 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.2, ease: EASE }} className="mt-1.5 flex flex-col gap-1.5 text-sm text-pretty break-words text-fg-2">
            <p>{x.diagnosis}</p>
            <p>{x.fix.detail}</p>
            {x.evidence.map((e, i) => (
              <p key={i} className="text-fg-3">
                {e.what}: <span className="text-fg-2">{e.saw}</span>
              </p>
            ))}
          </motion.div>
        )}
        {canEdit && (open || x.state === 'applied') && (
          <div className="mt-3 flex flex-wrap items-center gap-2">
            {open && x.fix.applies && (
              <Button size="sm" variant="primary" disabled={!!busy} onClick={() => act('apply')}>
                {busy === 'apply' ? 'Applying…' : x.fix.kind === 'recheck' ? 'Check again' : 'Apply'}
              </Button>
            )}
            {open && (
              <Button size="sm" disabled={!!busy} onClick={() => act('dismiss')}>
                {x.fix.applies ? 'Dismiss' : 'Done, dismiss'}
              </Button>
            )}
            {x.state === 'applied' && (x.fix.kind === 'switch_page' || x.fix.kind === 'switch_route' || x.fix.kind === 'add_fallbacks') && (
              <Button size="sm" variant={x.back ? 'primary' : undefined} disabled={!!busy} onClick={() => act('undo')}>
                {x.back ? 'Switch back' : 'Undo'}
              </Button>
            )}
          </div>
        )}
      </div>
      {err && (
        <div className="mt-2">
          <FormError error={err} />
        </div>
      )}
    </article>
  )
}
