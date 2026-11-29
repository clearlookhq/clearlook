import { useEffect, useState } from 'react'
import { Sparkles } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect } from '@platform/ui/components/product'
import { api, put, useResource, type ApiError, type Project } from '../lib/api'
import { eventLabel } from '../lib/eventNames'
import { FormError } from '../components/ErrorNote'
import { Panel, Setting } from '../components/SettingsKit'

/* ─────────────────────────────────────────────────────────
 * BUSINESS (Databuddy PRD DD-4): what the AI should know
 *   brief       markdown: what it is, who it's for, how it makes
 *               money, what success looks like; Ask reads it
 *   activation  the event that shows a new user got value
 *   return      the event that shows they came back
 *   draft       the team's own model writes a first version from
 *               the site's own pages and events; nothing is saved
 *               until someone saves it
 * ───────────────────────────────────────────────────────── */

type Ctx = { brief: string; activation: string; return: string; source: 'you' | 'ai'; updated_at?: string }

export function BusinessSettings({ project }: { project: Project }) {
  const r = useResource<{ context: Ctx; events: string[]; can_draft: boolean }>(`/api/projects/${project.id}/context`)
  const [f, setF] = useState<Ctx | null>(null)
  const [busy, setBusy] = useState<'' | 'save' | 'draft'>('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [saved, setSaved] = useState(false)
  const [read, setRead] = useState<string | null>(null)
  const edit = project.role !== 'viewer'
  useEffect(() => {
    if (r.data && !f) setF(r.data.context)
  }, [r.data, f])
  if (!r.data || !f) return null
  const events = r.data.events
  const opts = [{ id: '', label: 'Not set' }, ...events.map((e) => ({ id: e, label: eventLabel(e), hint: e.startsWith('$') ? e : undefined }))]
  const dirty = JSON.stringify([f.brief, f.activation, f.return]) !== JSON.stringify([r.data.context.brief, r.data.context.activation, r.data.context.return])

  const save = async () => {
    setBusy('save')
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/context`, f)
      r.reload()
      setSaved(true)
      setTimeout(() => setSaved(false), 1600)
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy('')
  }
  const draft = async () => {
    setBusy('draft')
    setErr(null)
    try {
      const d = await api<{ draft: Ctx; read: string[]; host: string }>(`/api/projects/${project.id}/context/draft`, {})
      setF({ ...d.draft, activation: d.draft.activation || f.activation, return: d.draft.return || f.return })
      setRead(d.host ? `Drafted from ${d.read.length} ${d.read.length === 1 ? 'page' : 'pages'} on ${d.host} and your events. Edit it, then save.` : 'Drafted from your events only: the site could not be read. Edit it, then save.')
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy('')
  }

  return (
    <>
      <Panel
        title="Brief"
        help="A few lines the AI reads with every question: what the business is, who it's for, how it makes money and what success looks like."
      >
        <div className="flex flex-col gap-3 px-5 py-4">
          <textarea
            value={f.brief}
            onChange={(e) => setF({ ...f, brief: e.target.value, source: 'you' })}
            readOnly={!edit}
            rows={10}
            maxLength={4000}
            aria-label="Brief"
            placeholder={'**What it is**: …\n**Who it\'s for**: …\n**How it makes money**: …\n**What success looks like**: …'}
            className="w-full resize-y rounded-[10px] bg-raised px-3 py-2.5 text-[16px] leading-6 text-fg-1 shadow-control transition-[box-shadow] duration-[var(--dur-1)] outline-none placeholder:text-fg-4 hover-fine:not-focus:shadow-[var(--shadow-control-hover)] sm:text-md"
          />
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-sm text-fg-4 tabular-nums">{read ?? `${f.brief.length.toLocaleString()} of 4,000 characters${r.data.context.source === 'ai' && !dirty ? ', first drafted by AI' : ''}`}</p>
            {edit && r.data.can_draft && (
              <Button size="sm" variant="secondary" leading={<Sparkles />} onClick={draft} disabled={!!busy}>
                {busy === 'draft' ? 'Reading your site' : f.brief ? 'Draft again' : 'Draft from my site'}
              </Button>
            )}
          </div>
        </div>
      </Panel>
      <Panel title="Key moments" help="Retention starts from these, and the AI uses them for questions about activation and coming back.">
        <Setting title="Activation" help="The moment a new user gets real value, like creating their first project.">
          <PillSelect label="Activation" value={f.activation} options={opts} onChange={(v) => edit && setF({ ...f, activation: v })} align="end" />
        </Setting>
        <Setting title="Return" help="What someone does when they come back and use the product.">
          <PillSelect label="Return" value={f.return} options={opts} onChange={(v) => edit && setF({ ...f, return: v })} align="end" />
        </Setting>
      </Panel>
      {edit && (
        <div className="mt-4 flex items-center justify-end gap-3">
          <FormError error={err} />
          {saved && <span className="text-sm text-positive-text">Saved</span>}
          <Button onClick={save} disabled={!dirty || !!busy}>
            {busy === 'save' ? 'Saving' : 'Save'}
          </Button>
        </div>
      )}
    </>
  )
}
