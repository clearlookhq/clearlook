import { useEffect, useState } from 'react'
import { MousePointerClick, PanelTop, Banknote } from 'lucide-react'
import type { GoalDef } from '@platform/query'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { api, del, patch, type ApiError } from '../lib/api'
import { Dialog, Field, RadioCard } from './Dialog'

/* ─────────────────────────────────────────────────────────
 * ADD OR EDIT A GOAL (PRD 9.11)
 *   kind      a page someone reaches, or an event your site sends
 *   page      a path; * matches anything (/blog/*)
 *   event     its name; optionally only when one property has one
 *             value; optionally a property holding an amount, summed
 *             as revenue
 *   saving    applies to all past data at once
 * ───────────────────────────────────────────────────────── */

export function GoalDialog({ open, projectId, goal, onClose, onSaved }: { open: boolean; projectId: number; goal: GoalDef | null; onClose: () => void; onSaved: () => void }) {
  const blank = { name: '', kind: 'path' as 'path' | 'event' | 'payment', match: '', prop_key: '', prop_value: '', revenue_prop: '', currency: '' }
  const [f, setF] = useState(blank)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (open) setF(goal ? { ...blank, ...goal, kind: goal.match === '$payment' ? 'payment' : goal.kind, prop_key: goal.prop_key ?? '', prop_value: goal.prop_value ?? '', revenue_prop: goal.revenue_prop ?? '', currency: goal.currency ?? '' } : blank)
    setErr(null)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, goal])
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }))
  const base = `/api/projects/${projectId}/goals`
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true)
    setErr(null)
    try {
      await fn()
      onSaved()
      onClose()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const save = () => run(() => (goal ? patch(`${base}/${goal.id}`, f) : api(base, f)))
  return (
    <Dialog
      open={open}
      width={520}
      title={goal ? 'Edit goal' : 'Add a goal'}
      help="It counts past visits too."
      onClose={onClose}
      footer={
        <>
          {goal && (
            <Button variant="ghost" className="mr-auto text-danger-text" disabled={busy} onClick={() => run(() => del(`${base}/${goal.id}`))}>
              Delete
            </Button>
          )}
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={busy || (f.kind !== 'payment' && !f.match.trim())} onClick={save}>
            {busy ? 'Saving' : goal ? 'Save' : 'Add goal'}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-4" onSubmit={(e) => (e.preventDefault(), (f.kind === 'payment' || f.match.trim()) && save())}>
        <div className="grid grid-cols-3 gap-2" role="radiogroup" aria-label="What counts">
          <RadioCard on={f.kind === 'path'} icon={<PanelTop className="size-5 text-fg-2" strokeWidth={1.75} />} title="A page" detail="Someone opens it" onClick={() => setF((x) => ({ ...x, kind: 'path' }))} />
          <RadioCard on={f.kind === 'event'} icon={<MousePointerClick className="size-5 text-fg-2" strokeWidth={1.75} />} title="An event" detail="Your site sends it" onClick={() => setF((x) => ({ ...x, kind: 'event' }))} />
          <RadioCard on={f.kind === 'payment'} icon={<Banknote className="size-5 text-fg-2" strokeWidth={1.75} />} title="A payment" detail="Confirmed by your provider" onClick={() => setF((x) => ({ ...x, kind: 'payment', match: '$payment' }))} />
        </div>
        {f.kind === 'payment' ? (
          <p className="text-sm text-pretty text-fg-3">Counts a visitor once a payment from them is confirmed by Paystack, Stripe or another connected provider, with its amount as revenue. Put it last in a funnel to see who paid.</p>
        ) : f.kind === 'path' ? (
          <Field label="Page" description="Use * for any part, like /blog/*.">
            <Input value={f.match} onChange={set('match')} placeholder="/thank-you" spellCheck={false} autoComplete="off" autoFocus aria-invalid={err?.field === 'match'} />
          </Field>
        ) : (
          <>
            <Field label="Event name">
              <Input value={f.match} onChange={set('match')} placeholder="signup" spellCheck={false} autoComplete="off" autoFocus aria-invalid={err?.field === 'match'} />
            </Field>
            <Field label="Only when" description="Optional. A property and the value it must have.">
              <div className="grid grid-cols-2 gap-2">
                <Input value={f.prop_key} onChange={set('prop_key')} placeholder="plan" spellCheck={false} autoComplete="off" aria-label="Property" aria-invalid={err?.field === 'prop_key'} />
                <Input value={f.prop_value} onChange={set('prop_value')} placeholder="pro" spellCheck={false} autoComplete="off" aria-label="Value" disabled={!f.prop_key.trim()} />
              </div>
            </Field>
            <Field label="Revenue" description="Optional. The property that holds the amount, and its currency.">
              <div className="grid grid-cols-[1fr_96px] gap-2">
                <Input value={f.revenue_prop} onChange={set('revenue_prop')} placeholder="amount" spellCheck={false} autoComplete="off" aria-label="Revenue property" aria-invalid={err?.field === 'revenue_prop'} />
                <Input value={f.currency} onChange={(e) => setF((x) => ({ ...x, currency: e.target.value.toUpperCase().slice(0, 3) }))} placeholder="USD" aria-label="Currency" aria-invalid={err?.field === 'currency'} />
              </div>
            </Field>
          </>
        )}
        <Field label="Name" description="Optional. Shown on the card.">
          <Input value={f.name} onChange={set('name')} placeholder={f.kind === 'payment' ? 'Paid' : f.match || (f.kind === 'path' ? 'Thank-you page' : 'Sign-ups')} autoComplete="off" />
        </Field>
        {err && (
          <p className="text-md text-danger-text" role="alert">
            {err.message}
          </p>
        )}
        <button type="submit" hidden />
      </form>
    </Dialog>
  )
}
