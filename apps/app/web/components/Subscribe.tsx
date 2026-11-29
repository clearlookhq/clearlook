import { useEffect, useState } from 'react'
import { Loading } from './Loading'
import { Bell, Clock, Hash, Mail, Send, Trash2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { PillSelect } from '@platform/ui/components/product'
import { api, del, useResource, type ApiError, type Project } from '../lib/api'
import { Callout, Dialog, Field, RadioCard } from './Dialog'
import { ErrorNote } from './ErrorNote'

/* ─────────────────────────────────────────────────────────
 * SUBSCRIBE (PRD 10.11)
 * Send a dashboard or an insight on a schedule. The dialog lists
 * what is already set up (when it next goes, whether the last one
 * failed, send a test, remove), then a form for a new one, with a
 * preview of the snapshot that will be sent.
 * ───────────────────────────────────────────────────────── */

type Sub = {
  id: number
  frequency: 'daily' | 'weekly' | 'monthly'
  hour: number
  weekday: number
  day_of_month: number
  channel: 'email' | 'slack'
  recipients: string[]
  webhook_url: string | null
  next_run_at: string
  last_sent_at: string | null
  last_error: string | null
}

const DAYS = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday']
const hourLabel = (h: number) => `${String(h).padStart(2, '0')}:00`
const say = (s: Pick<Sub, 'frequency' | 'hour' | 'weekday' | 'day_of_month'>) =>
  s.frequency === 'daily' ? `Every day at ${hourLabel(s.hour)}` : s.frequency === 'weekly' ? `Every ${DAYS[s.weekday - 1]} at ${hourLabel(s.hour)}` : `On day ${s.day_of_month} of each month at ${hourLabel(s.hour)}`

export function SubscribeButton({ project, type, id, name }: { project: Project; type: 'dashboard' | 'insight'; id: number; name: string }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button size="sm" variant="ghost" leading={<Bell />} onClick={() => setOpen(true)}>
        Subscribe
      </Button>
      <SubscribeDialog project={project} type={type} id={id} name={name} open={open} onClose={() => setOpen(false)} />
    </>
  )
}

function SubscribeDialog({ project, type, id, name, open, onClose }: { project: Project; type: 'dashboard' | 'insight'; id: number; name: string; open: boolean; onClose: () => void }) {
  const list = useResource<{ subscriptions: Sub[]; email_ready: boolean }>(open ? `/api/projects/${project.id}/subscriptions?target_type=${type}&target_id=${id}` : null)
  const [channel, setChannel] = useState<'email' | 'slack'>('email')
  const [frequency, setFrequency] = useState<Sub['frequency']>('weekly')
  const [weekday, setWeekday] = useState('1')
  const [dom, setDom] = useState('1')
  const [hour, setHour] = useState('9')
  const [to, setTo] = useState('')
  const [hook, setHook] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState<{ id: number; text: string; bad?: boolean } | null>(null)
  const [preview, setPreview] = useState(0)
  useEffect(() => {
    if (open) (setErr(null), setNote(null), setTo(''), setHook(''), setPreview(Date.now()))
  }, [open])
  const subs = list.data?.subscriptions ?? []
  const add = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/subscriptions`, {
        target_type: type,
        target_id: id,
        frequency,
        hour: Number(hour),
        weekday: Number(weekday),
        day_of_month: Number(dom),
        channel,
        recipients: to.split(/[,\s]+/).filter(Boolean),
        webhook_url: hook,
      })
      setTo('')
      setHook('')
      list.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const test = async (s: Sub) => {
    setNote({ id: s.id, text: 'Sending' })
    try {
      await api(`/api/projects/${project.id}/subscriptions/${s.id}/test`, {})
      setNote({ id: s.id, text: 'Sent' })
      list.reload()
    } catch (e) {
      setNote({ id: s.id, text: (e as ApiError).message, bad: true })
    }
  }
  return (
    <Dialog
      open={open}
      title={`Subscribe to ${name}`}
      help={`A snapshot with the numbers written out and a link back, on a schedule in ${project.timezone} time.`}
      onClose={onClose}
      width={520}
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          <Button variant="primary" leading={<Bell />} disabled={busy || (channel === 'email' ? !to.trim() : !hook.trim())} onClick={add}>
            {busy ? 'Adding' : 'Add subscription'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        {subs.length > 0 && (
          <div className="flex flex-col">
            <span className="text-md font-medium text-fg-1">Already sending</span>
            <ul className="mt-2 overflow-hidden rounded-[10px] shadow-[inset_0_0_0_1px_var(--neutral-6)]">
              {subs.map((s) => (
                <li key={s.id} className="border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-b-0">
                  <div className="flex items-center gap-2.5 text-md">
                    {s.channel === 'email' ? <Mail className="size-4 shrink-0 text-fg-3" /> : <Hash className="size-4 shrink-0 text-fg-3" />}
                    <span className="min-w-0 flex-1 truncate text-fg-1">{s.channel === 'email' ? s.recipients.join(', ') : 'Slack channel'}</span>
                    <button onClick={() => test(s)} className="press flex h-7 items-center gap-1 rounded-[7px] px-2 text-sm text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1">
                      <Send className="size-3.5" /> Send now
                    </button>
                    <button
                      aria-label="Remove subscription"
                      onClick={async () => (await del(`/api/projects/${project.id}/subscriptions/${s.id}`), list.reload())}
                      className="hit press flex size-7 items-center justify-center rounded-[7px] text-fg-4 hover-fine:bg-hover hover-fine:text-danger-text"
                    >
                      <Trash2 className="size-3.5" />
                    </button>
                  </div>
                  <p className="mt-0.5 pl-[26px] text-sm text-fg-3">
                    {say(s)}. Next {new Date(s.next_run_at).toLocaleString('en-GB', { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', timeZone: project.timezone })}.
                  </p>
                  {(s.last_error || note?.id === s.id) && (
                    <p className={`mt-1 pl-[26px] text-sm ${note?.id === s.id ? (note.bad ? 'text-danger-text' : 'text-positive-text') : 'text-danger-text'}`}>{note?.id === s.id ? note.text : `Last send failed: ${s.last_error}`}</p>
                  )}
                </li>
              ))}
            </ul>
          </div>
        )}

        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">Send to</span>
          <div role="radiogroup" aria-label="Send to" className="mt-2 grid grid-cols-2 gap-2">
            <RadioCard on={channel === 'email'} title="Email" detail="One or more addresses" onClick={() => setChannel('email')} />
            <RadioCard on={channel === 'slack'} title="Slack" detail="An incoming webhook" onClick={() => setChannel('slack')} />
          </div>
        </div>
        {channel === 'email' ? (
          <Field label="Email addresses" description="Separate addresses with commas.">
            <Input inputSize="lg" leading={<Mail />} value={to} onChange={(e) => setTo(e.target.value)} placeholder="team@example.com, ceo@example.com" />
          </Field>
        ) : (
          <Field label="Slack webhook" description="In Slack, add the Incoming Webhooks app to a channel and paste its address here.">
            <Input inputSize="lg" leading={<Hash />} value={hook} onChange={(e) => setHook(e.target.value)} placeholder="https://hooks.slack.com/services/…" />
          </Field>
        )}
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">When</span>
          <div className="mt-2 grid grid-cols-1 gap-2 sm:grid-cols-3">
            <PillSelect variant="field" label="How often" value={frequency} onChange={setFrequency} options={[{ id: 'daily', label: 'Daily' }, { id: 'weekly', label: 'Weekly' }, { id: 'monthly', label: 'Monthly' }]} />
            {frequency === 'weekly' && <PillSelect variant="field" label="Day" value={weekday} onChange={setWeekday} options={DAYS.map((d, i) => ({ id: String(i + 1), label: d }))} />}
            {frequency === 'monthly' && <PillSelect variant="field" label="Day of the month" value={dom} onChange={setDom} options={Array.from({ length: 28 }, (_, i) => ({ id: String(i + 1), label: `Day ${i + 1}` }))} />}
            <PillSelect variant="field" label="Hour" icon={<Clock />} value={hour} onChange={setHour} options={Array.from({ length: 24 }, (_, h) => ({ id: String(h), label: hourLabel(h) }))} />
          </div>
        </div>
        {channel === 'email' && list.data && !list.data.email_ready && (
          <Callout tone="danger">Email is not set up on this server yet, so email reports will fail. Set SMTP_URL and SMTP_FROM, then restart.</Callout>
        )}
        {err && <ErrorNote error={err} />}
        <div className="flex flex-col">
          <span className="text-md font-medium text-fg-1">Preview</span>
          <div className="mt-2 overflow-hidden rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-6)]">
            {preview ? (
              <img src={`/api/projects/${project.id}/report-preview?target_type=${type}&target_id=${id}&t=${preview}`} alt={`Snapshot of ${name}`} className="block w-full" loading="lazy" />
            ) : (
              <div className="flex h-40 items-center justify-center">
                <Loading size="inline" label="Drawing the preview" />
              </div>
            )}
          </div>
        </div>
      </div>
    </Dialog>
  )
}
