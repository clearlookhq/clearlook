import { useState } from 'react'
import { BadgeCheck, Download, Plus, RefreshCw, ShieldAlert, Trash2, X } from 'lucide-react'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { ActionMenu } from '@platform/ui/components/product'
import { api, patch, put, useResource, type ApiError, type Project } from '../lib/api'
import { Dialog, Field } from './Dialog'
import { FormError } from './ErrorNote'

/* ─────────────────────────────────────────────────────────
 * SCRIPTS ON YOUR PAGES (PRD 31.6.7)
 *   switch    turns the browser module on; the first day learns
 *   alerts    open change alerts, newest first, each resolved with
 *             a word on what it was
 *   groups    page patterns like /checkout/*; "payment page" pages
 *             someone when a script there changes
 *   list      every script, frame and destination per group, with
 *             its approval; Approve needs a reason (10+ characters)
 *   export    CSV evidence for an assessor
 * ───────────────────────────────────────────────────────── */

type Group = { name: string; pattern: string; payment: boolean }
type Script = {
  id: number
  group: string
  kind: 'script' | 'inline' | 'frame' | 'connect'
  url: string
  origin: string
  integrity: boolean
  sha256?: string
  first_seen: string
  last_seen: string
  pages: string[]
  approved: boolean
  justification?: string
  approved_by?: string
  approved_at?: string
  versioned: boolean
}
type Alert = { id: number; group: string; payment: boolean; kind: string; title: string; detail: string; at: string }
type Answer = { on: boolean; since?: string; learning_until?: string; groups: Group[]; scripts: Script[]; alerts: Alert[] }

const day = (iso: string) => new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })
const KIND = { script: 'Script', inline: 'Inline script', frame: 'Frame', connect: 'Destination for data' } as const
const short = (s: Script) => (s.kind === 'inline' ? `Inline, sha256 ${s.url.slice(7, 19)}` : s.url.replace(/^https:\/\//, ''))

export function ScriptInventory({ project }: { project: Project }) {
  const r = useResource<Answer>(`/api/projects/${project.id}/security/scripts`)
  const [err, setErr] = useState<ApiError | null>(null)
  const [approving, setApproving] = useState<Script | null>(null)
  const [editing, setEditing] = useState(false)
  const can = project.role !== 'viewer'
  const base = `/api/projects/${project.id}/security/scripts`
  const act = async (fn: () => Promise<unknown>) => {
    setErr(null)
    try {
      await fn()
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const d = r.data
  if (!d) return null
  const groups = [...d.groups.map((g) => g.name), 'All pages']
  const byGroup = groups.map((g) => ({ name: g, payment: d.groups.find((x) => x.name === g)?.payment ?? false, items: d.scripts.filter((s) => s.group === g) })).filter((g) => g.items.length || g.name !== 'All pages' || d.scripts.length === 0)

  return (
    <section aria-labelledby="scripts-title" className="flex flex-col gap-5 border-t border-[var(--neutral-5)] pt-8">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 id="scripts-title" className="text-lg font-medium tracking-[-0.01em] text-fg-1">Scripts on your pages</h2>
          <p className="mt-0.5 max-w-[620px] text-md text-pretty text-fg-3">
            What your visitors' browsers actually load, page by page, and a warning when it changes. Nothing is stored on their device.
          </p>
        </div>
        <Switch checked={d.on} disabled={!can} onChange={(e) => act(() => patch(base, { on: e.target.checked }))} aria-label="Script inventory" />
      </div>
      <FormError error={err} />

      {d.on && d.learning_until && (
        <p className="text-sm text-pretty text-fg-3">Learning your scripts until {new Date(d.learning_until).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}. Changes after that raise an alert.</p>
      )}
      {d.on && !d.scripts.length && <p className="text-md text-fg-2">Waiting for the first visit. Your script already sends the list; nothing to install.</p>}

      {d.alerts.length > 0 && (
        <ul className="flex flex-col gap-2" aria-label="Changes to check">
          {d.alerts.map((a) => (
            <li key={a.id} className="flex items-start gap-3 rounded-[12px] bg-raised p-3.5 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
              <ShieldAlert className={`mt-0.5 size-4 shrink-0 ${a.payment ? 'text-negative-text' : 'text-fg-3'}`} />
              <div className="min-w-0 flex-1">
                <p className="text-md font-medium text-fg-1">
                  {a.title} <span className="font-normal text-fg-3">on {a.group}, {day(a.at)}</span>
                </p>
                <p className="mt-0.5 text-sm break-words text-fg-2">{a.detail}</p>
              </div>
              {can && (
                <Button size="sm" onClick={() => act(() => api(`${base}/alerts/${a.id}/resolve`, { resolution: 'Expected' }))}>
                  It's expected
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}

      {(d.on || d.scripts.length > 0) && (
        <div className="flex flex-wrap items-center gap-2">
          {can && (
            <Button size="sm" onClick={() => setEditing(true)}>
              Page groups
            </Button>
          )}
          <a href={`${base}/export.csv`} className={buttonClass({ size: 'sm', leading: true })}>
            <Download /> Export evidence
          </a>
          <Button size="sm" variant="ghost" leading={<RefreshCw />} onClick={() => r.reload()}>
            Refresh
          </Button>
        </div>
      )}

      {d.scripts.length > 0 &&
        byGroup.map((g) => (
          <div key={g.name} className="flex flex-col gap-2">
            <h3 className="text-md font-medium text-fg-1">
              {g.name} {g.payment && <span className="ml-1 rounded-full bg-[var(--neutral-3)] px-2 py-0.5 text-sm font-normal text-fg-2">Payment page</span>}
            </h3>
            {!g.items.length ? (
              <p className="text-sm text-fg-3">Nothing seen on these pages yet.</p>
            ) : (
              <ul className="overflow-hidden rounded-[10px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)]">
                {g.items.map((s) => (
                  <li key={s.id} className="flex items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-b-0">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate font-mono text-[12px] text-fg-1" title={s.url}>{short(s)}</span>
                        {s.integrity && <span className="shrink-0 text-sm text-fg-4" title="The page asks the browser to check this file (SRI)">SRI</span>}
                        {s.versioned && <span className="shrink-0 text-sm text-fg-4">Changes often</span>}
                      </div>
                      <p className="mt-0.5 truncate text-sm text-fg-3">
                        {KIND[s.kind]}, first seen {day(s.first_seen)}
                        {s.approved ? `. Approved by ${s.approved_by || 'someone'}: ${s.justification}` : '. Not approved yet'}
                      </p>
                    </div>
                    {s.approved ? <BadgeCheck className="size-4 shrink-0 text-positive-text" aria-label="Approved" /> : null}
                    {can && (
                      <ActionMenu
                        label={`${short(s)} actions`}
                        actions={[
                          s.approved
                            ? { id: 'un', label: 'Remove approval', icon: <X />, run: () => act(() => api(`${base}/${s.id}/unapprove`, {})) }
                            : { id: 'ok', label: 'Approve', icon: <BadgeCheck />, run: async () => setApproving(s) },
                          ...(s.kind === 'script' && s.origin
                            ? [{ id: 'v', label: s.versioned ? 'Alert on every change' : 'Changes often: alert on new places only', icon: <RefreshCw />, run: () => act(() => api(`${base}/origins`, { origin: s.origin, versioned: !s.versioned })) }]
                            : []),
                        ]}
                      />
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
        ))}

      <ApproveDialog script={approving} onClose={() => setApproving(null)} onDone={() => (setApproving(null), r.reload())} base={base} />
      <GroupsDialog open={editing} groups={d.groups} base={base} onClose={() => setEditing(false)} onDone={() => (setEditing(false), r.reload())} />
    </section>
  )
}

function ApproveDialog({ script, base, onClose, onDone }: { script: Script | null; base: string; onClose: () => void; onDone: () => void }) {
  const [why, setWhy] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`${base}/${script!.id}/approve`, { justification: why })
      setWhy('')
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open={!!script} title="Approve this script" onClose={onClose}
      help={script ? <span className="font-mono text-[12px] break-all">{script.url}</span> : null}
      footer={<><Button variant="ghost" onClick={onClose}>Cancel</Button><Button variant="primary" onClick={save} disabled={busy || why.trim().length < 10}>Approve</Button></>}>
      <Field label="Why is it needed?" hint="Kept with the approval and in the evidence export.">
        <Input value={why} onChange={(e) => setWhy(e.target.value)} placeholder="Stripe's checkout, needed to take payments" />
      </Field>
      <FormError error={err} />
    </Dialog>
  )
}

function GroupsDialog({ open, groups, base, onClose, onDone }: { open: boolean; groups: Group[]; base: string; onClose: () => void; onDone: () => void }) {
  const [rows, setRows] = useState<Group[]>(groups)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [was, setWas] = useState(open)
  if (open !== was) (setWas(open), open && setRows(groups.length ? groups : [{ name: 'Checkout', pattern: '/checkout/*', payment: true }]))
  const set = (i: number, p: Partial<Group>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r)))
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await put(`${base}/groups`, rows.filter((r) => r.name.trim() || r.pattern.trim()))
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open={open} title="Page groups" onClose={onClose} width={560}
      help="Matched in order. Payment pages alert at once."
      footer={<><Button variant="ghost" onClick={onClose}>Cancel</Button><Button variant="primary" onClick={save} disabled={busy}>Save</Button></>}>
      <div className="flex flex-col gap-2">
        {rows.map((g, i) => (
          <div key={i} className="flex flex-wrap items-center gap-2">
            <Input className="w-[140px]" value={g.name} onChange={(e) => set(i, { name: e.target.value })} placeholder="Checkout" aria-label="Group name" />
            <Input className="min-w-[160px] flex-1" value={g.pattern} onChange={(e) => set(i, { pattern: e.target.value })} placeholder="/checkout/*" spellCheck={false} aria-label="Pages" />
            <label className="flex items-center gap-1.5 text-sm text-fg-2">
              <input type="checkbox" checked={g.payment} onChange={(e) => set(i, { payment: e.target.checked })} /> Payment page
            </label>
            <button type="button" aria-label="Remove group" onClick={() => setRows(rows.filter((_, j) => j !== i))} className="press flex size-8 items-center justify-center rounded-full text-fg-3 hover-fine:bg-pressed">
              <Trash2 className="size-4" />
            </button>
          </div>
        ))}
        <div>
          <Button size="sm" variant="ghost" leading={<Plus />} onClick={() => setRows([...rows, { name: '', pattern: '/', payment: false }])}>
            Add a group
          </Button>
        </div>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}
