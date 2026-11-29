import { useEffect, useState } from 'react'
import { Plus, X } from 'lucide-react'
import type { GoalDef } from '@platform/query'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { PillSelect } from '@platform/ui/components/product'
import { api, del, patch, type ApiError } from '../lib/api'
import { Dialog, Field } from './Dialog'

/* ─────────────────────────────────────────────────────────
 * A FUNNEL ON THE WEB PAGE (PRD 9.11, WA-22)
 *   steps    2 to 10 of your goals, in order; counted within one
 *            visit, each step at or after the one before
 *   name     optional; made from the first and last step otherwise
 * ───────────────────────────────────────────────────────── */

export type WebFunnel = { id: string; name: string; goal_ids: string[] }

export function WebFunnelDialog({ open, projectId, goals, funnel, onClose, onSaved }: { open: boolean; projectId: number; goals: GoalDef[]; funnel: WebFunnel | null; onClose: () => void; onSaved: (id?: string) => void }) {
  const [name, setName] = useState('')
  const [steps, setSteps] = useState<string[]>([])
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!open) return
    setName(funnel?.name ?? '')
    setSteps(funnel?.goal_ids ?? goals.slice(0, 2).map((g) => g.id))
    setErr(null)
  }, [open, funnel, goals])
  const base = `/api/projects/${projectId}/web-funnels`
  const options = goals.map((g) => ({ id: g.id, label: g.name, hint: g.kind === 'path' ? 'page' : g.match === '$payment' ? 'payment' : 'event' }))
  const run = async (fn: () => Promise<{ id?: string } | unknown>) => {
    setBusy(true)
    setErr(null)
    try {
      const r = (await fn()) as { id?: string }
      onSaved(r?.id)
      onClose()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const body = { name, goal_ids: steps }
  return (
    <Dialog
      open={open}
      width={480}
      title={funnel ? 'Edit funnel' : 'Add a funnel'}
      help="Steps in order, within one visit."
      onClose={onClose}
      footer={
        <>
          {funnel && (
            <Button variant="ghost" className="mr-auto text-danger-text" disabled={busy} onClick={() => run(() => del(`${base}/${funnel.id}`))}>
              Delete
            </Button>
          )}
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={busy || steps.length < 2} onClick={() => run(() => (funnel ? patch(`${base}/${funnel.id}`, body) : api(base, body)))}>
            {busy ? 'Saving' : funnel ? 'Save' : 'Add funnel'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Steps" description="Each step is one of your goals.">
          <ol className="flex flex-col gap-2">
            {steps.map((id, i) => (
              <li key={i} className="flex items-center gap-2">
                <span className="tabular w-5 shrink-0 text-right text-sm text-fg-4">{i + 1}</span>
                <div className="min-w-0 flex-1">
                  <PillSelect variant="field" label={`Step ${i + 1}`} value={id} onChange={(v) => setSteps((s) => s.map((x, j) => (j === i ? v : x)))} options={options} />
                </div>
                <button
                  type="button"
                  aria-label={`Remove step ${i + 1}`}
                  disabled={steps.length <= 2}
                  onClick={() => setSteps((s) => s.filter((_, j) => j !== i))}
                  className="press flex size-8 shrink-0 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-[var(--neutral-3)] hover-fine:text-fg-1 disabled:opacity-30"
                >
                  <X className="size-4" />
                </button>
              </li>
            ))}
          </ol>
          {steps.length < 10 && (
            <button type="button" onClick={() => setSteps((s) => [...s, goals[0]?.id ?? ''])} className="press mt-2 ml-7 inline-flex h-8 items-center gap-1.5 rounded-[8px] px-2 text-md text-accent-text hover-fine:bg-accent-soft">
              <Plus className="size-4" /> Add a step
            </button>
          )}
        </Field>
        <Field label="Name" description="Optional.">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Pricing to sign-up" autoComplete="off" />
        </Field>
        {err && (
          <p className="text-md text-danger-text" role="alert">
            {err.message}
          </p>
        )}
      </div>
    </Dialog>
  )
}
