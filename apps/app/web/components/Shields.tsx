import { useEffect, useRef, useState, type ReactNode } from 'react'
import { FileUp, Globe2, Link2, MapPin, Network, Pencil, Plus, Trash2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu } from '@platform/ui/components/product'
import { api, del, put, useResource, type ApiError, type Project } from '../lib/api'
import { Dialog, Field } from './Dialog'
import { Connection, Mono, Panel, Pill, Setting } from './SettingsKit'
import { FormError } from './ErrorNote'

/* ─────────────────────────────────────────────────────────
 * EXCLUDED TRAFFIC (PRD 9.3 Screen G, 9.9 layer 5, WA-14)
 *   your visits   your address as this server sees it, one button
 *                 to leave it out (a rule called "My visits")
 *   rules         one row per list: what it holds, how many hits it
 *                 left out in 30 days, a menu to edit or delete
 *   a rule        one kind (addresses, countries, pages, hostnames),
 *                 a name, lines pasted or read from a file
 *   left out      matched on arrival, never stored or billed; new
 *                 visits only, what is already counted stays
 * ───────────────────────────────────────────────────────── */

type Kind = 'ip' | 'country' | 'path' | 'host'
type Rule = { id: number; kind: Kind; name: string; items: string; count: number; hits_30d: number }
type Answer = { rules: Rule[]; your_ip: string }

const KIND: Record<Kind, { label: string; noun: [string, string]; icon: ReactNode; hint: string; example: string }> = {
  ip: { label: 'Addresses', noun: ['address', 'addresses'], icon: <Network />, hint: 'IP addresses or ranges like 203.0.113.0/24.', example: '203.0.113.7\n198.51.100.0/24' },
  country: { label: 'Countries', noun: ['country', 'countries'], icon: <MapPin />, hint: 'Two-letter codes like GB or US.', example: 'GB\nUS' },
  path: { label: 'Pages', noun: ['page', 'pages'], icon: <Link2 />, hint: 'Paths like /admin. Use * for any ending, /admin/*.', example: '/admin/*\n/checkout/test' },
  host: { label: 'Hostnames', noun: ['hostname', 'hostnames'], icon: <Globe2 />, hint: 'Like staging.example.com or *.vercel.app.', example: 'staging.example.com\n*.vercel.app' },
}

const n = (x: number) => x.toLocaleString()

export function Shields({ project }: { project: Project }) {
  const r = useResource<Answer>(`/api/projects/${project.id}/shields`)
  const [edit, setEdit] = useState<Rule | 'new' | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const can = project.role === 'admin'
  const d = r.data
  if (!d) return null

  const mine = d.rules.find((x) => x.kind === 'ip' && x.name === 'My visits')
  const covered = d.rules.some((x) => x.kind === 'ip' && x.items.split('\n').includes(d.your_ip))
  const leaveMine = async () => {
    setBusy(true)
    setErr(null)
    try {
      if (mine) await put(`/api/projects/${project.id}/shields/${mine.id}`, { kind: 'ip', name: mine.name, items: `${mine.items}\n${d.your_ip}` })
      else await api(`/api/projects/${project.id}/shields`, { kind: 'ip', name: 'My visits', items: d.your_ip })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Panel title="Your visits">
        <Setting title="Your address" help={covered ? 'Visits from here are left out.' : 'Leave it out so your own visits do not count.'}>
          <div className="flex flex-wrap items-center gap-2 sm:justify-end">
            {d.your_ip && <Mono value={d.your_ip} copy={false} />}
            {covered ? (
              <Pill tone="ok">Left out</Pill>
            ) : (
              can && d.your_ip && (
                <Button onClick={leaveMine} disabled={busy}>
                  {busy ? 'Saving' : 'Leave it out'}
                </Button>
              )
            )}
          </div>
        </Setting>
        {err && (
          <div className="px-5 py-3.5">
            <FormError error={err} />
          </div>
        )}
      </Panel>

      <Panel title="Rules" help="Matching visits are not counted or billed. What is already counted stays.">
        {d.rules.map((x) => (
          <Connection
            key={x.id}
            logo={<span className="text-fg-2">{KIND[x.kind].icon}</span>}
            name={x.name || KIND[x.kind].label}
            meta={
              <>
                {n(x.count)} {KIND[x.kind].noun[x.count === 1 ? 0 : 1]} · <span className="tabular-nums">{n(x.hits_30d)}</span> left out in 30 days
              </>
            }
            menu={
              can && (
                <ActionMenu
                  label={`${x.name || KIND[x.kind].label} actions`}
                  actions={[
                    { id: 'edit', label: 'Edit', icon: <Pencil />, run: async () => setEdit(x) },
                    { id: 'del', label: 'Delete', icon: <Trash2 />, danger: true, run: async () => (await del(`/api/projects/${project.id}/shields/${x.id}`), r.reload()) },
                  ]}
                />
              )
            }
          />
        ))}
        <div className="flex items-center justify-between gap-3 px-5 py-3.5">
          <p className="text-sm text-fg-3">{d.rules.length ? `${d.rules.length} of 50 rules` : 'No rules yet.'}</p>
          {can && (
            <Button leading={<Plus />} onClick={() => setEdit('new')}>
              Add a rule
            </Button>
          )}
        </div>
      </Panel>

      <RuleDialog project={project} rule={edit} onClose={() => setEdit(null)} onDone={() => (setEdit(null), r.reload())} />
    </>
  )
}

function RuleDialog({ project, rule, onClose, onDone }: { project: Project; rule: Rule | 'new' | null; onClose: () => void; onDone: () => void }) {
  const [kind, setKind] = useState<Kind>('ip')
  const [name, setName] = useState('')
  const [items, setItems] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const file = useRef<HTMLInputElement>(null)
  const existing = rule && rule !== 'new' ? rule : null
  useEffect(() => {
    if (!rule) return
    setKind(existing?.kind ?? 'ip')
    setName(existing?.name ?? '')
    setItems(existing?.items ?? '')
    setErr(null)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rule])
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      const body = { kind, name, items }
      if (existing) await put(`/api/projects/${project.id}/shields/${existing.id}`, body)
      else await api(`/api/projects/${project.id}/shields`, body)
      onDone()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const read = async (f?: File) => {
    if (!f) return
    const text = await f.text()
    setItems((cur) => (cur.trim() ? `${cur.trim()}\n${text}` : text))
  }
  const lines = items.split(/[\n,]/).filter((l) => l.replace(/#.*/, '').trim()).length
  return (
    <Dialog open={!!rule} title={existing ? 'Edit rule' : 'Add a rule'} onClose={onClose} width={520}
      footer={<><Button variant="ghost" onClick={onClose}>Cancel</Button><Button variant="primary" onClick={save} disabled={busy || !lines}>{busy ? 'Saving' : existing ? 'Save' : 'Add rule'}</Button></>}>
      <div className="flex flex-col gap-4">
        <div role="tablist" aria-label="What to leave out" className="-mx-1 flex flex-wrap gap-0.5">
          {(Object.keys(KIND) as Kind[]).map((k) => (
            <button key={k} role="tab" type="button" aria-selected={kind === k} onClick={() => setKind(k)}
              className={`press h-8 rounded-[8px] px-2.5 text-md whitespace-nowrap transition-colors duration-150 ${kind === k ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}>
              {KIND[k].label}
            </button>
          ))}
        </div>
        <Field label="Name">
          <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={{ ip: 'Office', country: 'Outside our market', path: 'Admin pages', host: 'Previews' }[kind]} />
        </Field>
        <Field label={KIND[kind].label} description={KIND[kind].hint}>
          <textarea
            value={items}
            onChange={(e) => setItems(e.target.value)}
            rows={6}
            spellCheck={false}
            placeholder={KIND[kind].example}
            className="w-full resize-y rounded-[8px] bg-panel px-3 py-2 font-mono text-base text-fg-1 shadow-[0_0_0_1px_var(--neutral-6)] outline-none placeholder:text-fg-4 hover-fine:not-focus-visible:shadow-[0_0_0_1px_var(--neutral-8)] focus-visible:shadow-[0_0_0_1px_var(--accent),0_0_0_3px_oklch(from_var(--accent)_l_c_h/0.2)]"
          />
        </Field>
        <div className="flex items-center justify-between gap-3">
          <span className="text-sm text-fg-3 tabular-nums">{lines ? `${n(lines)} ${lines === 1 ? 'line' : 'lines'}, up to 10,000` : 'One per line'}</span>
          {kind === 'ip' && (
            <>
              <input ref={file} type="file" accept=".txt,.csv,text/plain" className="sr-only" onChange={(e) => (read(e.target.files?.[0]), (e.target.value = ''))} />
              <Button variant="ghost" leading={<FileUp />} onClick={() => file.current?.click()}>
                Add from a file
              </Button>
            </>
          )}
        </div>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}
