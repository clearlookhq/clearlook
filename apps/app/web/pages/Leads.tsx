import { useState } from 'react'
import { MessageCircle, MousePointerClick, FileText, Send, UserX } from 'lucide-react'
import { Avatar, Button } from '@platform/ui/components/primitives'
import { CopyMark, useCopy } from '@platform/ui/components/product'
import { Input } from '@platform/ui/components/controls'
import { api, del, useResource, type ApiError, type Project } from '../lib/api'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { rowIcon } from '../components/SourceIcon'
import { ago } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * LEADS (see who visits, phase 3)
 *   list     everyone who sent a form you marked with
 *            data-clearlook-lead: who, what they asked, where
 *            they came from, how many pages they read
 *   open     their answers, then their visit page by page
 *            (how far they read, how long), ending at the form
 *   delete   one lead, or every lead from one email when a
 *            person asks to be removed
 * Only what the visitor typed and chose to send. Passwords, card
 * numbers and hidden fields never leave their browser.
 * ───────────────────────────────────────────────────────── */

const PANEL = 'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const BAND = 'rounded-[10px] bg-[var(--neutral-3)] p-[3px]'

type FieldT = { name: string; value: string }
type Lead = { id: string; name: string; email: string; form: string; page: string; fields: FieldT[]; created_at: string; source: string; pages: number; linked: boolean }
type Step = { kind: 'page' | 'contact' | 'link' | 'lead'; path: string; at: string; depth?: number; seconds?: number; detail?: string }

/** the answer worth a glance in the list: the first that isn't the name or the email */
const gist = (l: Lead) => l.fields.find((f) => f.value !== l.name && f.value.toLowerCase() !== l.email)?.value ?? ''
const title = (l: Lead) => l.name || l.email || l.fields[0]?.value || 'Someone'

const SNIPPET = `<form data-clearlook-lead="Contact">`

export function LeadsTab({ project }: { project: Project }) {
  const base = `/api/projects/${project.id}/leads`
  const canRead = project.role !== 'viewer'
  const r = useResource<{ leads: Lead[]; total: number }>(canRead ? base : null)
  const [open, setOpen] = useState<Lead | null>(null)
  const [forgetting, setForgetting] = useState(false)
  const [note, setNote] = useState('')

  if (!canRead) return <EmptyState art="lock" title="Leads are for editors" body="They hold what people typed to you. Ask an admin for editor access to see them." />
  if (r.error && !r.data) return <ErrorNote error={r.error} onRetry={r.reload} />
  if (!r.data) return <Loading label="Loading leads" />
  const leads = r.data.leads

  return (
    <div className="flex flex-col gap-4">
      {leads.length === 0 ? (
        <div className={BAND}>
          <div className={`flex flex-col items-center rounded-[7px] pb-6 ${PANEL}`}>
            <EmptyState art="envelope" size="inline" title="No leads yet" body="Mark a form on your site and everyone who sends it shows up here, with where they came from and the pages they read." />
            <SnippetBox />
          </div>
          <p className="px-3 pt-2 pb-1.5 text-xs text-fg-4">Only what people type and send. Passwords, card numbers and hidden fields never leave their browser.</p>
        </div>
      ) : (
        <section aria-label="Leads" className={`${BAND} pt-0`}>
          <header className="flex min-h-11 items-center gap-3 pr-2 pl-[12px]">
            <h2 className="text-sm font-medium text-fg-2">
              Leads <span className="tabular text-fg-4">{r.data.total.toLocaleString()}</span>
            </h2>
            <span className="flex-1" />
            <Button size="sm" variant="ghost" leading={<UserX />} onClick={() => setForgetting(true)}>
              Remove a person
            </Button>
          </header>
          <div className={`overflow-hidden rounded-[7px] ${PANEL}`}>
            <div className="hidden h-9 items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 text-xs text-fg-4 md:flex">
              <span className="w-[240px]">Who</span>
              <span className="flex-1">What they sent</span>
              <span className="w-[150px]">Came from</span>
              <span className="w-[52px] text-right">Pages</span>
              <span className="w-[112px] text-right">When</span>
            </div>
            <ul>
              {leads.map((l) => (
                <li key={l.id} className="border-b border-[var(--neutral-5)] last:border-0">
                  <button
                    type="button"
                    onClick={() => setOpen(l)}
                    className="flex w-full flex-wrap items-center gap-x-3 gap-y-1 px-3.5 py-2.5 text-left transition-colors duration-150 hover-fine:bg-[var(--neutral-2)] md:h-[56px] md:flex-nowrap md:py-0"
                  >
                    <span className="flex w-full min-w-0 items-center gap-2.5 md:w-[240px]">
                      <Avatar name={title(l)} size="xs" />
                      <span className="min-w-0">
                        <span className="block truncate text-md text-fg-1">{title(l)}</span>
                        {l.name && l.email && <span className="block truncate text-xs text-fg-3">{l.email}</span>}
                      </span>
                    </span>
                    <span className="min-w-0 basis-full truncate text-md text-fg-2 md:flex-1 md:basis-0">{gist(l) || <span className="text-fg-4">{l.form}</span>}</span>
                    <span className="flex min-w-0 items-center gap-1.5 text-md text-fg-2 md:w-[150px]">
                      {l.linked ? (
                        <>
                          <span aria-hidden className="flex size-4 shrink-0 items-center justify-center [&_svg]:size-4">
                            {rowIcon('source', l.source)}
                          </span>
                          <span className="truncate">{l.source}</span>
                        </>
                      ) : (
                        <span className="text-fg-4">Not known</span>
                      )}
                    </span>
                    <span className="tabular text-md text-fg-2 md:w-[52px] md:text-right">
                      {l.linked && (
                        <>
                          {l.pages.toLocaleString()}
                          <span className="text-fg-4 md:hidden">{l.pages === 1 ? ' page' : ' pages'}</span>
                        </>
                      )}
                    </span>
                    <span className="tabular ml-auto text-sm text-fg-3 md:ml-0 md:w-[112px] md:text-right whitespace-nowrap">{ago(l.created_at)}</span>
                  </button>
                </li>
              ))}
            </ul>
          </div>
        </section>
      )}
      {leads.length > 0 && (
        <details className="group px-1 text-sm text-fg-3">
          <summary className="cursor-pointer list-none hover-fine:text-fg-1">Add another form</summary>
          <div className="pt-3">
            <SnippetBox />
          </div>
        </details>
      )}
      {note && <p className="px-1 text-sm text-fg-3">{note}</p>}

      <LeadDialog
        project={project}
        lead={open}
        onClose={() => setOpen(null)}
        onDeleted={() => {
          setOpen(null)
          r.reload()
        }}
      />
      <ForgetDialog
        open={forgetting}
        onClose={() => setForgetting(false)}
        onForget={async (email) => {
          const out = await api<{ deleted: number }>(`${base}/forget`, { email })
          setForgetting(false)
          setNote(out.deleted ? `Deleted ${out.deleted === 1 ? 'one lead' : `${out.deleted} leads`} from ${email}.` : `No leads from ${email}.`)
          r.reload()
        }}
      />
    </div>
  )
}

function SnippetBox() {
  const { done: copied, copy } = useCopy()
  return (
    <div className="flex w-full max-w-[460px] flex-col gap-2 px-4">
      <p className="text-sm text-fg-3">Add this to the form, with the tracking script on the page:</p>
      <button
        type="button"
        onClick={() => void copy('data-clearlook-lead="Contact"')}
        className="group flex items-center gap-2 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 text-left font-mono text-xs text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]"
        title="Copy"
      >
        <span className="flex-1 truncate">{SNIPPET}</span>
        <CopyMark done={copied} className={`text-fg-3 ${copied ? '' : 'opacity-60 group-hover:opacity-100'}`} />
      </button>
      <p className="text-xs text-fg-4">The name in quotes is how the form shows here. Add data-clearlook-skip to any box you never want sent.</p>
    </div>
  )
}

const CHANNEL: Record<string, string> = { whatsapp: 'WhatsApp', phone: 'Call', sms: 'Text message', email: 'Email', telegram: 'Telegram', messenger: 'Messenger', instagram: 'Instagram DM' }

const STEP_ICON = { page: FileText, contact: MessageCircle, link: MousePointerClick, lead: Send }

function stepText(s: Step) {
  if (s.kind === 'lead') return 'Sent the form'
  if (s.kind === 'contact') return s.detail === 'form' ? 'Sent a contact form' : `Tapped ${CHANNEL[s.detail ?? ''] ?? 'a contact link'}`
  if (s.kind === 'link') return `Opened a short link`
  return s.path || '/'
}
function stepMeta(s: Step) {
  if (s.kind !== 'page') return ''
  const parts = []
  if (s.seconds) parts.push(s.seconds >= 60 ? `${Math.round(s.seconds / 60)} min` : `${s.seconds}s`)
  if (s.depth) parts.push(`${s.depth}% read`)
  return parts.join(', ')
}

function LeadDialog({ project, lead, onClose, onDeleted }: { project: Project; lead: Lead | null; onClose: () => void; onDeleted: () => void }) {
  const r = useResource<{ lead: Lead; steps: Step[] }>(lead ? `/api/projects/${project.id}/leads/${lead.id}` : null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [sure, setSure] = useState(false)
  const l = r.data?.lead ?? lead
  const steps = r.data?.steps ?? []
  const close = () => {
    setSure(false)
    setErr(null)
    onClose()
  }
  const remove = async () => {
    try {
      await del(`/api/projects/${project.id}/leads/${lead!.id}`)
      setSure(false)
      onDeleted()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Dialog
      open={!!lead}
      title={l ? title(l) : ''}
      help={l ? `${l.form} · ${new Date(l.created_at).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}` : undefined}
      width={560}
      onClose={close}
      tone={sure ? 'danger' : 'info'}
      footer={
        sure ? (
          <>
            <Button variant="secondary" onClick={() => setSure(false)}>
              Keep it
            </Button>
            <Button variant="danger" onClick={remove}>
              Delete for good
            </Button>
          </>
        ) : (
          <>
            <Button variant="secondary" onClick={() => setSure(true)}>
              Delete
            </Button>
            <Button variant="primary" onClick={close}>
              Done
            </Button>
          </>
        )
      }
    >
      {l && (
        <div className="flex flex-col gap-5">
          <dl className={`${BAND}`}>
            <div className={`rounded-[7px] ${PANEL}`}>
              {l.fields.map((f) => (
                <div key={f.name} className="flex flex-col gap-0.5 border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-0 sm:flex-row sm:gap-4">
                  <dt className="shrink-0 text-sm text-fg-3 sm:w-[130px]">{f.name}</dt>
                  <dd className="min-w-0 text-md whitespace-pre-wrap text-fg-1 [overflow-wrap:anywhere]">{f.value}</dd>
                </div>
              ))}
            </div>
          </dl>
          <div>
            <h3 className="pb-2 text-sm font-medium text-fg-2">Their visit</h3>
            {!l.linked ? (
              <p className="text-sm text-fg-3">The visit wasn't found. The tracking script may be blocked on that page, or the form was sent from somewhere else.</p>
            ) : !r.data ? (
              <Loading label="Loading the visit" />
            ) : (
              <>
                <p className="pb-3 text-sm text-fg-3">
                  Came from <span className="text-fg-1">{l.source}</span>, read {l.pages === 1 ? 'one page' : `${l.pages} pages`}.
                </p>
                <ol className="relative flex flex-col">
                  {steps.map((s, i) => {
                    const Icon = STEP_ICON[s.kind]
                    return (
                      <li key={i} className="relative flex items-start gap-3 pb-3 last:pb-0">
                        {i < steps.length - 1 && <span aria-hidden className="absolute top-6 bottom-0 left-[11px] w-px bg-[var(--neutral-6)]" />}
                        <span className={`relative flex size-6 shrink-0 items-center justify-center rounded-full ${s.kind === 'lead' ? 'bg-[var(--accent)] text-white' : 'bg-[var(--neutral-3)] text-fg-3'}`}>
                          <Icon className="size-3.5" />
                        </span>
                        <span className="flex min-w-0 flex-1 items-baseline gap-2 pt-0.5">
                          <span className={`truncate text-md ${s.kind === 'page' ? 'font-mono text-[13px] text-fg-1' : 'text-fg-1'}`}>{stepText(s)}</span>
                          <span className="tabular shrink-0 text-xs text-fg-4">{stepMeta(s)}</span>
                        </span>
                      </li>
                    )
                  })}
                </ol>
              </>
            )}
          </div>
          {sure && <p className="text-sm text-fg-2">This deletes what they sent. Their visit stays in your stats without it.</p>}
          <FormError error={err} />
        </div>
      )}
    </Dialog>
  )
}

function ForgetDialog({ open, onClose, onForget }: { open: boolean; onClose: () => void; onForget: (email: string) => Promise<void> }) {
  const [email, setEmail] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const go = async () => {
    setBusy(true)
    setErr(null)
    try {
      await onForget(email.trim())
      setEmail('')
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      title="Remove a person"
      help="When someone asks you to delete what they sent, enter their email. Every lead that has it is deleted."
      tone="danger"
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="danger" disabled={!email.includes('@') || busy} onClick={go}>
            Delete their leads
          </Button>
        </>
      }
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (email.includes('@')) go()
        }}
      >
        <Field label="Their email">
          <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@example.com" />
        </Field>
      </form>
      <FormError error={err} />
    </Dialog>
  )
}
