import { useEffect, useState } from 'react'
import { ExternalLink, Link2, Plus, RefreshCw, X } from 'lucide-react'
import { Button, Spinner } from '@platform/ui/components/primitives'
import { CopyButton } from '@platform/ui/components/product'
import { Input } from '@platform/ui/components/controls'
import { api, del, useResource, type ApiError, type Project } from '../../lib/api'
import { ago } from '../../lib/time'
import { Block } from '../Block'
import { Dialog, Field } from '../Dialog'
import { FormError } from '../ErrorNote'
import { BAND, Dot, SURFACE } from './Verdict'

/* ─────────────────────────────────────────────────────────
 * SITES YOU LOOK AFTER
 *   One line for each: how it stands in a word, and a link to send.
 *   What the client opens carries your name, not ours.
 * ───────────────────────────────────────────────────────── */

type Site = { host: string; token: string; state: 'none' | 'checking' | 'ok' | 'refused'; title?: string; good?: boolean; fixes: number; ran_at?: string; why?: string }
type List = { on: boolean; by?: string; sites?: Site[]; left?: number; at_once?: number }

export function Clients({ project, canEdit }: { project: Project; canEdit: boolean }) {
  const r = useResource<List>(`/api/projects/${project.id}/diagnosis/clients`)
  const [add, setAdd] = useState(false)
  const [drop, setDrop] = useState<Site | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const d = r.data
  const sites = d?.sites ?? []
  const busy = sites.some((s) => s.state === 'checking')
  const { reload } = r
  useEffect(() => {
    if (!busy) return
    const t = setInterval(reload, 5000)
    return () => clearInterval(t)
  }, [busy, reload])
  if (!d?.on || (!sites.length && !canEdit)) return null
  const url = (s: Site) => `${location.origin}/client/${s.token}`
  const run = async (f: () => Promise<unknown>) => {
    setErr(null)
    try {
      await f()
      reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const again = (s: Site) =>
    run(async () => {
      const x = await api<{ sites: { state: string; why?: string }[] }>(`/api/projects/${project.id}/diagnosis/clients`, { sites: [s.host] })
      if (x.sites[0]?.state === 'refused') throw { code: 'refused', message: x.sites[0].why ?? 'Try again later.' }
    })
  const dialog = <AddSites open={add} onClose={() => setAdd(false)} project={project} by={d.by ?? ''} most={d.at_once ?? 25} onDone={reload} />
  if (!sites.length)
    return (
      <section aria-label="Sites you look after" className={`${BAND} mt-6`}>
        <div className={`${SURFACE} flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4`}>
          <span aria-hidden className="flex size-10 items-center justify-center rounded-[11px] bg-[var(--neutral-2)] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)] [&_svg]:size-5">
            <Link2 strokeWidth={1.75} />
          </span>
          <div className="min-w-0 flex-1 basis-[220px]">
            <h2 className="text-md font-medium text-fg-1">Do you build sites for others?</h2>
            <p className="text-sm text-pretty text-fg-3">Check them all here, and send each client a report with your name on it.</p>
          </div>
          <Button onClick={() => setAdd(true)}>Add sites</Button>
        </div>
        {dialog}
      </section>
    )
  return (
    <Block
      title="Sites you look after"
      help={`${d.by ? `Reports come from ${d.by}.` : 'Reports carry no name yet.'} What anyone can see from outside.`}
      action={
        canEdit && (
          <Button size="sm" onClick={() => setAdd(true)} leading={<Plus aria-hidden />}>
            Add sites
          </Button>
        )
      }
    >
      <ul className="divide-y divide-[var(--neutral-4)]">
        {sites.map((s) => (
          <li key={s.host} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-5 py-3">
            <div className="min-w-0 flex-1 basis-[240px]">
              <p className="text-md font-medium break-words text-fg-1">{s.host}</p>
              <p className="flex items-center gap-2 text-sm text-fg-3">
                {s.state === 'checking' ? (
                  <>
                    <Spinner size={12} /> Looking
                  </>
                ) : s.state === 'ok' ? (
                  <>
                    <Dot tone={s.good ? 'var(--positive)' : 'var(--warning)'} />
                    <span className="min-w-0 text-pretty">{s.title}</span>
                  </>
                ) : (
                  <span className="text-pretty">{s.why ?? 'No report yet. Check it again.'}</span>
                )}
              </p>
            </div>
            <span className="text-sm whitespace-nowrap text-fg-4 max-sm:hidden">{s.ran_at && s.state === 'ok' ? `${s.fixes ? `${s.fixes} to fix, ` : ''}${ago(s.ran_at)}` : ''}</span>
            <div className="flex items-center gap-1.5">
              {s.state === 'ok' && (
                <>
                  <CopyButton size="sm" text={() => url(s)} label="Copy link" />
                  <Button size="sm" variant="ghost" aria-label={`Open the report of ${s.host}`} title="Open the report" onClick={() => window.open(url(s), '_blank', 'noopener')} leading={<ExternalLink aria-hidden />} />
                </>
              )}
              {canEdit && s.state !== 'checking' && (
                <>
                  <Button size="sm" variant="ghost" aria-label={`Check ${s.host} again`} title="Check it again" onClick={() => again(s)} leading={<RefreshCw aria-hidden />} />
                  <Button size="sm" variant="ghost" aria-label={`Remove ${s.host}`} title="Remove it" onClick={() => setDrop(s)} leading={<X aria-hidden />} />
                </>
              )}
            </div>
          </li>
        ))}
      </ul>
      {err && (
        <div className="px-5 pb-4">
          <FormError error={err} />
        </div>
      )}
      {dialog}
      <Dialog
        open={!!drop}
        onClose={() => setDrop(null)}
        tone="danger"
        title={`Remove ${drop?.host ?? 'this site'}?`}
        note="The link you sent stops working."
        footer={
          <>
            <Button onClick={() => setDrop(null)}>Cancel</Button>
            <Button variant="danger" data-autofocus onClick={() => run(() => del(`/api/projects/${project.id}/diagnosis/clients/${drop!.host}`).then(() => setDrop(null)))}>
              Remove
            </Button>
          </>
        }
      />
    </Block>
  )
}

function AddSites({ open, onClose, project, by, most, onDone }: { open: boolean; onClose: () => void; project: Project; by: string; most: number; onDone: () => void }) {
  const [text, setText] = useState('')
  const [name, setName] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const sites = text.split(/[\s,]+/).filter(Boolean)
  const send = async () => {
    setBusy(true)
    setErr(null)
    try {
      const x = await api<{ sites: { host: string; state: string; why?: string }[] }>(`/api/projects/${project.id}/diagnosis/clients`, { sites, ...(name !== null && { by: name }) })
      onDone()
      const no = x.sites.filter((s) => s.state === 'refused')
      if (no.length) {
        setText(no.map((s) => s.host).join('\n'))
        setErr({ code: 'refused', message: `${no[0].host}: ${no[0].why}` } as ApiError)
      } else {
        setText('')
        onClose()
      }
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Add sites"
      help={`Up to ${most} at a time. Each takes about a minute.`}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={send} disabled={busy || (!sites.length && name === null) || sites.length > most}>
            {busy ? 'Adding' : sites.length ? `Check ${sites.length === 1 ? 'it' : `all ${sites.length}`}` : 'Save'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <Field label="Their addresses">
          <textarea value={text} onChange={(e) => setText(e.target.value)} rows={5} spellCheck={false} autoCapitalize="off" placeholder={'bakery.example\nstudio.example'} className="w-full resize-none rounded-[10px] bg-raised px-3 py-2 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] outline-none placeholder:text-fg-4 focus:shadow-[inset_0_0_0_1px_var(--accent)]" />
        </Field>
        <Field label="The name on the report">
          <Input value={name ?? by} onChange={(e) => setName(e.target.value)} maxLength={60} placeholder="Your studio" />
        </Field>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}
