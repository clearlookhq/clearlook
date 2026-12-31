import { useState } from 'react'
import { ChevronDown } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { CopyMark, useCopy } from '@platform/ui/components/product'
import { Checkbox, Input } from '@platform/ui/components/controls'
import { api, del, patch, useResource, type ApiError, type Project } from '../lib/api'
import { Dialog, Field } from '../components/Dialog'
import { FormError } from '../components/ErrorNote'
import { ago, span } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * LINK WEBHOOKS (Deep Links PRD DL-22)
 *   list      each webhook: where it sends, its events, how the
 *             last delivery went; Send test answers in place
 *   form      one dialog for add and edit: the address and the
 *             events, each with one line on when it fires; after
 *             adding, the signing secret, shown once
 *   log       the last 100 deliveries under the webhook, each
 *             with its tries and the receiver's answer; a failed
 *             one can be sent again
 * ───────────────────────────────────────────────────────── */

type Hook = { id: string; url: string; events: string[]; created_at: string; last_status: '' | 'delivered' | 'failed'; last_at: string }
type Delivery = { id: string; event: string; status: 'pending' | 'delivered' | 'failed'; attempts: number; last_code: number; last_error: string; created_at: string; delivered_at: string; next_try_at?: string; body: unknown }

const EVENTS: { id: string; title: string; when: string }[] = [
  { id: 'link.click', title: 'Tap', when: 'Someone taps a link. Previews and bots are left out.' },
  { id: 'link.install', title: 'Install', when: 'The store credits an install to a link.' },
  { id: 'link.first_open', title: 'First open', when: 'The app opens for the first time from a link.' },
  { id: 'link.conversion', title: 'Conversion', when: 'Someone from a link signs in for the first time or pays, within 30 days.' },
  { id: 'referral.qualified', title: 'Invite counted', when: 'A friend someone invited does the rewarded thing.' },
  { id: 'link.health_failed', title: 'Link broken', when: 'A link’s daily check fails.' },
]
const TITLE = Object.fromEntries(EVENTS.map((e) => [e.id, e.title]))

const RIM = 'rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]'

export function Webhooks({ project }: { project: Project }) {
  const base = `/api/projects/${project.id}/link-webhooks`
  const r = useResource<{ webhooks: Hook[] }>(base)
  const [editing, setEditing] = useState<Hook | 'new' | null>(null)
  const admin = project.role === 'admin'
  if (!r.data) return null
  const list = r.data.webhooks
  return (
    <section aria-label="Webhooks" className={`${RIM} p-5`}>
      <div className="flex items-start gap-4">
        <div className="min-w-0 flex-1">
          <div className="text-md font-medium text-fg-1">Webhooks</div>
          <p className="mt-0.5 text-sm text-pretty text-fg-3">Tell your server when people tap, install, open or pay from a link. Signed, and tried again for about 9 hours if your server is down.</p>
        </div>
        {admin && list.length > 0 && list.length < 10 && (
          <Button size="sm" onClick={() => setEditing('new')}>
            Add webhook
          </Button>
        )}
      </div>
      {list.length === 0 ? (
        <div className="mt-4 flex flex-wrap items-center gap-3">
          {admin && (
            <Button size="sm" variant="primary" onClick={() => setEditing('new')}>
              Add webhook
            </Button>
          )}
          <a href="https://docs.clearlook.dev/app-links/webhooks" target="_blank" rel="noreferrer" className="text-sm text-fg-3 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:text-fg-1">
            What each event sends
          </a>
        </div>
      ) : (
        <ul className="mt-4 divide-y divide-[var(--neutral-4)]">
          {list.map((h) => (
            <Row key={h.id} base={base} hook={h} admin={admin} onEdit={() => setEditing(h)} onChanged={r.reload} />
          ))}
        </ul>
      )}
      <HookForm base={base} hook={editing === 'new' ? null : editing} open={editing !== null} onClose={() => setEditing(null)} onSaved={r.reload} />
    </section>
  )
}

function Last({ h }: { h: Hook }) {
  if (!h.last_status) return <span className="text-fg-4">Not used yet</span>
  const ok = h.last_status === 'delivered'
  return (
    <span className="inline-flex items-center gap-1.5">
      <span aria-hidden className={`size-1.5 rounded-full ${ok ? 'bg-success-solid' : 'bg-danger-solid'}`} />
      <span className={ok ? 'text-fg-3' : 'text-danger-text'}>
        {ok ? 'Delivered' : 'Failed'} {ago(h.last_at)}
      </span>
    </span>
  )
}

function Row({ base, hook, admin, onEdit, onChanged }: { base: string; hook: Hook; admin: boolean; onEdit: () => void; onChanged: () => void }) {
  const [open, setOpen] = useState(false)
  const [testing, setTesting] = useState(false)
  const [said, setSaid] = useState<{ ok: boolean; text: string } | null>(null)
  const [stamp, setStamp] = useState(0)
  const test = async () => {
    setTesting(true)
    setSaid(null)
    try {
      const d = await api<Delivery>(`${base}/${hook.id}/test`, {})
      setSaid(d.status === 'delivered' ? { ok: true, text: `Test delivered. Your server answered ${d.last_code}.` } : { ok: false, text: `Test not delivered. ${d.last_error || 'Your server did not answer.'}` })
      setStamp((n) => n + 1)
      onChanged()
    } catch (e) {
      setSaid({ ok: false, text: (e as ApiError).message })
    } finally {
      setTesting(false)
    }
  }
  return (
    <li className="py-3">
      <div className="flex items-center gap-3">
        <button type="button" onClick={() => setOpen((v) => !v)} aria-expanded={open} className="flex min-w-0 flex-1 items-center gap-2 text-left">
          <ChevronDown className={`size-4 shrink-0 text-fg-4 transition-transform duration-200 ${open ? '' : '-rotate-90'}`} />
          <span className="min-w-0 flex-1">
            <span className="block truncate font-mono text-[13px] text-fg-1">{hook.url}</span>
            <span className="mt-0.5 block text-sm text-fg-3">
              {hook.events.map((e) => TITLE[e] ?? e).join(', ')} · <Last h={hook} />
            </span>
          </span>
        </button>
        {admin && (
          <div className="flex shrink-0 gap-1.5">
            <Button size="sm" variant="ghost" onClick={onEdit}>
              Edit
            </Button>
            <Button size="sm" disabled={testing} onClick={test}>
              {testing ? 'Sending…' : 'Send test'}
            </Button>
          </div>
        )}
      </div>
      {said && <p className={`mt-2 pl-6 text-sm ${said.ok ? 'text-fg-2' : 'text-danger-text'}`}>{said.text}</p>}
      {open && <Log key={stamp} base={base} hook={hook} admin={admin} onChanged={onChanged} />}
    </li>
  )
}

function Log({ base, hook, admin, onChanged }: { base: string; hook: Hook; admin: boolean; onChanged: () => void }) {
  const r = useResource<{ deliveries: Delivery[] }>(`${base}/${hook.id}/deliveries`)
  const [shown, setShown] = useState<string | null>(null)
  const [busy, setBusy] = useState<string | null>(null)
  const again = async (d: Delivery) => {
    setBusy(d.id)
    try {
      await api(`${base}/${hook.id}/deliveries/${d.id}/retry`, {})
    } finally {
      setBusy(null)
      r.reload()
      onChanged()
    }
  }
  if (!r.data) return <p className="mt-3 pl-6 text-sm text-fg-4">Loading deliveries…</p>
  const list = r.data.deliveries
  if (!list.length) return <p className="mt-3 pl-6 text-sm text-fg-4">Nothing sent yet. Send test to try it.</p>
  return (
    <ul className="mt-3 ml-6 rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)]">
      {list.map((d) => (
        <li key={d.id} className="border-b border-[var(--neutral-4)] px-3 py-2 last:border-b-0">
          <div className="flex items-center gap-3 text-sm">
            <button type="button" onClick={() => setShown((v) => (v === d.id ? null : d.id))} aria-expanded={shown === d.id} className="flex min-w-0 flex-1 items-center gap-2 text-left">
              <span aria-hidden className={`size-1.5 shrink-0 rounded-full ${d.status === 'delivered' ? 'bg-success-solid' : d.status === 'failed' ? 'bg-danger-solid' : 'bg-warning-solid'}`} />
              <span className="shrink-0 text-fg-1">
                {TITLE[d.event] ?? d.event}
                {d.id.startsWith('msg_test_') && <span className="ml-1.5 rounded-[4px] bg-[var(--neutral-4)] px-1 py-px text-[11px] text-fg-3">test</span>}
              </span>
              <span className="min-w-0 truncate text-fg-3">
                {d.status === 'delivered'
                  ? `delivered${d.attempts > 1 ? ` on try ${d.attempts}` : ''}, ${d.last_code}`
                  : d.status === 'failed'
                    ? `failed after ${d.attempts} ${d.attempts === 1 ? 'try' : 'tries'}: ${d.last_error}`
                    : d.attempts
                      ? `tried ${d.attempts} ${d.attempts === 1 ? 'time' : 'times'}, again in ${span(Date.parse(d.next_try_at ?? '') - Date.now())}: ${d.last_error}`
                      : 'waiting to send'}
              </span>
            </button>
            <span className="tabular hidden shrink-0 text-fg-4 sm:block">{ago(d.created_at)}</span>
            {admin && d.status === 'failed' && (
              <Button size="sm" variant="ghost" disabled={busy === d.id} onClick={() => again(d)}>
                Send again
              </Button>
            )}
          </div>
          {shown === d.id && (
            <pre className="mt-2 max-h-64 overflow-auto rounded-[8px] bg-raised p-3 font-mono text-[12px] leading-5 whitespace-pre-wrap text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
              {JSON.stringify(d.body, null, 2)}
            </pre>
          )}
        </li>
      ))}
    </ul>
  )
}

function HookForm({ base, hook, open, onClose, onSaved }: { base: string; hook: Hook | null; open: boolean; onClose: () => void; onSaved: () => void }) {
  const [url, setUrl] = useState('')
  const [events, setEvents] = useState<string[]>([])
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [secret, setSecret] = useState<string | null>(null)
  const { done: copied, copy: copyText } = useCopy()
  const [removing, setRemoving] = useState(false)
  const [seen, setSeen] = useState<string | null>(null)
  // a fresh form each time the dialog opens, for the webhook it opens on
  const key = open ? (hook?.id ?? 'new') : null
  if (key !== seen) {
    setSeen(key)
    setErr(null)
    setSecret(null)
    setRemoving(false)
    setUrl(hook?.url ?? '')
    setEvents(hook?.events ?? ['link.click', 'link.install', 'link.first_open', 'link.conversion'])
  }
  const bad = (field: string) => (err?.field === field ? err.message : null)
  const toggle = (id: string) => setEvents((xs) => (xs.includes(id) ? xs.filter((x) => x !== id) : [...xs, id]))
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      if (hook) {
        await patch(`${base}/${hook.id}`, { url, events })
        onSaved()
        onClose()
      } else {
        const r = await api<{ secret: string }>(base, { url, events })
        onSaved()
        setSecret(r.secret)
      }
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const remove = async () => {
    if (!hook) return
    setBusy(true)
    try {
      await del(`${base}/${hook.id}`)
      onSaved()
      onClose()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const copy = async () => {
    if (!secret) return
    await copyText(secret)
  }
  return (
    <Dialog
      open={open}
      width={520}
      tone={removing ? 'danger' : 'info'}
      title={secret ? 'Copy your signing secret' : removing ? 'Remove this webhook?' : hook ? 'Edit webhook' : 'Add a webhook'}
      help={secret ? 'Shown only this once. Use it to check each request’s webhook-signature header.' : removing ? 'Your server stops getting these events. Deliveries still waiting are not sent.' : undefined}
      onClose={onClose}
      footer={
        secret ? (
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        ) : removing ? (
          <>
            <Button onClick={() => setRemoving(false)}>Keep it</Button>
            <Button variant="danger" disabled={busy} onClick={remove}>
              Remove
            </Button>
          </>
        ) : (
          <>
            {hook && (
              <Button variant="ghost" className="mr-auto" onClick={() => setRemoving(true)}>
                Remove
              </Button>
            )}
            <Button onClick={onClose}>Cancel</Button>
            <Button variant="primary" disabled={busy || !url.trim() || !events.length} onClick={save}>
              {busy ? 'Saving…' : hook ? 'Save' : 'Add webhook'}
            </Button>
          </>
        )
      }
    >
      {secret ? (
        <button type="button" onClick={copy} className="flex w-full items-center gap-2 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 text-left font-mono text-sm break-all text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          <span className="min-w-0 flex-1">{secret}</span>
          <span className={`flex shrink-0 items-center gap-1 font-sans text-sm transition-colors ${copied ? 'text-positive-text' : 'text-fg-3'}`} aria-live="polite">
            <CopyMark done={copied} className="size-3.5" /> {copied ? 'Copied' : 'Copy'}
          </span>
        </button>
      ) : removing ? null : (
        <form className="flex flex-col gap-5" onSubmit={(e) => (e.preventDefault(), save())}>
          <Field label="Address" description="An https address on your server that accepts POST." hint={bad('url')}>
            <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://api.yourapp.com/clearlook" className="font-mono" aria-invalid={!!bad('url')} autoFocus />
          </Field>
          <fieldset className="flex flex-col gap-3">
            <legend className="text-md font-medium text-fg-1">Events</legend>
            <div className="mt-1 flex flex-col gap-3">
              {EVENTS.map((e) => (
                <Checkbox key={e.id} checked={events.includes(e.id)} onChange={() => toggle(e.id)} label={e.title} hint={e.when} />
              ))}
            </div>
            {bad('events') && <span className="text-sm text-danger-text">{bad('events')}</span>}
          </fieldset>
          {err && !err.field && <FormError error={err} />}
          <button type="submit" hidden />
        </form>
      )}
    </Dialog>
  )
}
