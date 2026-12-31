import { useEffect, useState } from 'react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { Check, ChevronDown, TriangleAlert } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { CopyButton, PillSelect } from '@platform/ui/components/product'
import { put, useResource, type ApiError, type Project } from '../lib/api'
import { Loading } from '../components/Loading'
import { FormError } from '../components/ErrorNote'
import { rowIcon } from '../components/SourceIcon'
import { AppIcon, Arrow, EASE, RIM, Rise, Stage, TILE } from '../components/LinkStage'

/* ─────────────────────────────────────────────────────────
 * AI AGENTS (Deep Links PRD A11, DL-45)
 *   An app's link domain lists its screens for ChatGPT, Gemini,
 *   Claude and Perplexity, so they can send a person to one.
 *
 *   stage    the four assistants → the link one of them gives →
 *            the app open at that screen. Every 2.6s the next
 *            assistant lights (lift, others fade) and the link
 *            and screen change to the next published screen
 *   sent     a tile per assistant: people it sent, opens in app
 *   screens  one quiet row each; open a row to name it; a bar
 *            rises with Save once anything changed
 * ───────────────────────────────────────────────────────── */

type Action = { id: string; title: string; description: string; path: string; link: string; example: string; hidden?: boolean; route?: string; file?: string }
type Res = {
  doc: { app: { name: string }; actions: Action[] }
  published: number
  problems: string[]
  has_routes: boolean
  json_url: string
  text_url: string
  ai: { days: number; taps: Record<string, number>; opens: Record<string, number> }
}
type Edit = { title: string; description: string; hidden: boolean }

const CYCLE = 2600 // ms each assistant stays lit
const ASSISTANTS = [
  { name: 'ChatGPT', id: 'chatgpt' },
  { name: 'Claude', id: 'claude' },
  { name: 'Gemini', id: 'gemini' },
  { name: 'Perplexity', id: 'perplexity' },
]
const SPRING = { type: 'spring', duration: 0.3, bounce: 0 } as const

export function Agents({ project, apps }: { project: Project; apps: { id: string; name: string }[] }) {
  const [app, setApp] = useState(apps[0]?.id ?? '')
  const r = useResource<Res>(app ? `/api/projects/${project.id}/link-apps/${app}/actions` : null)
  const editor = project.role !== 'viewer'
  const [edits, setEdits] = useState<Record<string, Edit>>({})
  const [open, setOpen] = useState('')
  const [saving, setSaving] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => (setEdits({}), setOpen('')), [app])

  const d = r.data
  if (r.error && !d) return <FormError error={r.error} />
  if (!d) return <Loading label="Loading the list for AI agents" />

  const key = (a: Action) => a.route ?? a.path
  const value = (a: Action): Edit => edits[key(a)] ?? { title: a.title, description: a.description, hidden: !!a.hidden }
  const change = (a: Action, e: Partial<Edit>) => setEdits((m) => ({ ...m, [key(a)]: { ...value(a), ...e } }))
  const changed = Object.keys(edits).length
  const save = async () => {
    setSaving(true)
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/link-apps/${app}/actions`, {
        actions: Object.entries(edits).map(([path, e]) => ({ path, title: e.title, description: e.description, hidden: e.hidden })),
      })
      setEdits({})
      setOpen('')
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setSaving(false)
    }
  }
  const live = d.doc.actions.filter((a) => !value(a).hidden)
  const ok = d.problems.length === 0

  return (
    <div className="flex flex-col gap-8">
      {apps.length > 1 && (
        <div className="-mb-4 flex justify-end">
          <PillSelect label="App" value={app} options={apps.map((a) => ({ id: a.id, label: a.name }))} onChange={setApp} />
        </div>
      )}

      <Stage
        hue={290}
        scene={<Scene app={d.doc.app.name} screens={live} />}
        title={`Assistants can open ${d.doc.app.name}`}
        line={
          <span className="flex items-center gap-1.5">
            {ok ? <Check className="size-4 shrink-0 text-[oklch(0.62_0.14_150)]" aria-hidden /> : <TriangleAlert className="size-4 shrink-0 text-[oklch(0.7_0.15_70)]" aria-hidden />}
            {ok ? `${d.published} ${d.published === 1 ? 'screen' : 'screens'} live` : 'The list fails its checks'}
          </span>
        }
        action={
          <>
            <CopyButton size="sm" label="llms.txt" text={d.text_url} />
            <CopyButton size="sm" label="JSON" text={d.json_url} />
          </>
        }
      >
        {(!ok || !d.has_routes) && (
          <ul className="flex flex-col gap-1 border-t border-[var(--neutral-4)] px-6 py-4 text-sm text-pretty text-fg-3">
            {d.problems.map((p) => (
              <li key={p}>{p}</li>
            ))}
            {!d.has_routes && <li>Only the home screen so far. Run platform links routes in your app's code to add the rest.</li>}
          </ul>
        )}
      </Stage>

      <Sent ai={d.ai} />

      <section aria-label="Screens" className="flex flex-col gap-2.5">
        <div className="flex items-baseline justify-between gap-3 px-1">
          <h3 className="text-md font-medium text-fg-1">Screens</h3>
          <span className="tabular text-sm text-fg-4">
            {live.length} of {d.doc.actions.length} listed
          </span>
        </div>
        <ul className={`${RIM} overflow-hidden`}>
          {d.doc.actions.map((a) => (
            <Row key={a.id} action={a} value={value(a)} editor={editor} open={open === a.id} onOpen={() => setOpen(open === a.id ? '' : a.id)} onChange={(e) => change(a, e)} />
          ))}
        </ul>
        {err && <FormError error={err} />}
        <AnimatePresence initial={false}>
          {changed > 0 && (
            <motion.div
              initial={{ opacity: 0, y: 12, filter: 'blur(4px)' }}
              animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
              exit={{ opacity: 0, y: 6, filter: 'blur(4px)' }}
              transition={{ duration: 0.25, ease: EASE }}
              className={`${RIM} sticky bottom-4 z-10 mt-1 flex items-center justify-between gap-3 py-2 pr-2 pl-4`}
            >
              <span className="tabular text-md text-fg-2">
                {changed} {changed === 1 ? 'change' : 'changes'}
              </span>
              <div className="flex gap-1.5">
                <Button size="sm" variant="ghost" disabled={saving} onClick={() => (setEdits({}), setOpen(''))}>
                  Cancel
                </Button>
                <Button size="sm" variant="primary" disabled={saving} onClick={save}>
                  {saving ? 'Saving' : 'Save'}
                </Button>
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </section>
    </div>
  )
}

/* ── the stage: assistant → link → the app at that screen ── */

function Scene({ app, screens }: { app: string; screens: Action[] }) {
  const still = useReducedMotion()
  const [n, setN] = useState(0)
  useEffect(() => {
    if (still) return
    const t = setInterval(() => setN((x) => x + 1), CYCLE)
    return () => clearInterval(t)
  }, [still])
  const who = ASSISTANTS[n % ASSISTANTS.length]
  const shown = screens.length ? screens[n % screens.length] : null
  const path = shown ? shown.path.replace(/\{[^}]+\}/g, '42') : '/'
  return (
    <div aria-hidden className="flex flex-col items-center justify-center gap-4 sm:flex-row sm:gap-3">
      <Rise i={0} className="grid grid-cols-2 gap-2">
        {ASSISTANTS.map((a) => {
          const lit = a.id === who.id
          return (
            <motion.span key={a.id} animate={{ opacity: lit ? 1 : 0.45, y: lit ? -2 : 0, scale: lit ? 1 : 0.96 }} transition={SPRING} className={`${TILE} flex size-11 items-center justify-center [&_svg]:!size-5`}>
              {rowIcon('source', a.name)}
            </motion.span>
          )
        })}
      </Rise>
      <Rise i={1}>
        <Arrow />
      </Rise>
      <Rise i={2} className={`${TILE} flex w-[236px] flex-col gap-1.5 p-3`}>
        <span className="flex items-center gap-1.5 text-[12px] text-fg-3 [&_svg]:!size-3.5">
          {rowIcon('source', who.name)}
          <Swap k={who.id}>{who.name}</Swap>
        </span>
        <span className="text-[13px] leading-[18px] text-fg-1">
          <Swap k={shown?.id ?? 'none'}>{shown ? shown.title : 'Open the app'}</Swap>
        </span>
        <span className="truncate rounded-[6px] bg-[var(--neutral-2)] px-1.5 py-1 font-mono text-[11px] text-[oklch(0.5_0.14_290)] shadow-[inset_0_0_0_1px_var(--neutral-4)]">
          <Swap k={path}>{path}</Swap>
        </span>
      </Rise>
      <Rise i={3}>
        <Arrow />
      </Rise>
      <Rise i={4} className={`${TILE} flex w-[104px] flex-col items-center gap-2 px-3 pt-4 pb-3`}>
        <AppIcon name={app} size={36} />
        <span className="w-full truncate text-center font-mono text-[11px] text-fg-2">
          <Swap k={path}>{path}</Swap>
        </span>
      </Rise>
    </div>
  )
}

/** text that changes with a soft blur, never a jump */
function Swap({ k, children }: { k: string; children: React.ReactNode }) {
  return (
    <AnimatePresence mode="popLayout" initial={false}>
      <motion.span key={k} className="inline-block" initial={{ opacity: 0, y: 4, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, y: -4, filter: 'blur(3px)' }} transition={{ duration: 0.3, ease: EASE }}>
        {children}
      </motion.span>
    </AnimatePresence>
  )
}

/* ── who sent people ── */

function Sent({ ai }: { ai: Res['ai'] }) {
  const byName = Object.fromEntries(Object.entries(ai.taps).map(([k, v]) => [k.toLowerCase(), v]))
  const extra = Object.keys(ai.taps).filter((k) => !ASSISTANTS.some((a) => a.name.toLowerCase() === k.toLowerCase()))
  const tiles = [...ASSISTANTS, ...extra.map((k) => ({ name: k, id: k.toLowerCase() }))]
  const siri = ai.opens.siri ?? 0
  return (
    <section aria-label="Sent by AI assistants" className="flex flex-col gap-2.5">
      <div className="flex items-baseline justify-between gap-3 px-1">
        <h3 className="text-md font-medium text-fg-1">Sent here</h3>
        <span className="text-sm text-fg-4">last {ai.days} days</span>
      </div>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {tiles.map((a, i) => {
          const people = byName[a.name.toLowerCase()] ?? 0
          const opens = ai.opens[a.id] ?? 0
          return (
            <motion.div key={a.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.35, ease: EASE, delay: i * 0.05 }} className={`${RIM} flex flex-col gap-3 p-3.5`}>
              <span className="flex items-center gap-2 text-sm text-fg-2 [&_svg]:!size-4">
                {rowIcon('source', a.name)}
                {a.name}
              </span>
              <span className={`tabular text-2xl leading-8 tracking-[-0.01em] ${people ? 'text-fg-1' : 'text-fg-4'}`}>{people.toLocaleString()}</span>
              <span className="-mt-2 text-sm text-fg-4">{opens ? `people, +${opens.toLocaleString()} in the app` : 'people'}</span>
            </motion.div>
          )
        })}
      </div>
      {siri > 0 && <p className="px-1 text-sm text-fg-3">Siri and Shortcuts opened the app {siri.toLocaleString()} times.</p>}
    </section>
  )
}

/* ── one screen ── */

function Row({ action: a, value: v, editor, open, onOpen, onChange }: { action: Action; value: Edit; editor: boolean; open: boolean; onOpen: () => void; onChange: (e: Partial<Edit>) => void }) {
  const route = a.route ?? a.path
  return (
    <li className="border-b border-[var(--neutral-4)] last:border-b-0">
      <div className="flex items-center gap-3 px-4">
        <button type="button" onClick={editor ? onOpen : undefined} disabled={!editor} aria-expanded={editor ? open : undefined} className="flex min-h-14 min-w-0 flex-1 items-center gap-3 py-2.5 text-left disabled:cursor-default">
          <span className={`shrink-0 rounded-[6px] bg-[var(--neutral-2)] px-1.5 py-0.5 font-mono text-[11.5px] shadow-[inset_0_0_0_1px_var(--neutral-4)] transition-colors duration-150 ${v.hidden ? 'text-fg-4' : 'text-fg-2'}`}>{route}</span>
          <span className="min-w-0 flex-1">
            <span className={`block text-md break-words transition-colors duration-150 ${v.hidden ? 'text-fg-4 line-through decoration-[var(--neutral-6)]' : 'text-fg-1'}`}>{v.title}</span>
            {v.description && !open && <span className="block text-sm text-pretty text-fg-3">{v.description}</span>}
          </span>
          {editor && <ChevronDown className={`size-4 shrink-0 text-fg-4 transition-transform duration-200 ${open ? 'rotate-180' : ''}`} aria-hidden />}
        </button>
        <Switch size="sm" checked={!v.hidden} disabled={!editor} onChange={(e) => onChange({ hidden: !e.target.checked })} aria-label={`List ${route} for assistants`} />
      </div>
      <AnimatePresence initial={false}>
        {open && (
          <motion.div initial={{ opacity: 0, y: -4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -4, transition: { duration: 0.12 } }} transition={{ duration: 0.2, ease: EASE }} className="flex flex-col gap-2 px-4 pb-4">
            <Input value={v.title} maxLength={120} autoFocus aria-label={`What assistants call ${route}`} placeholder="See a product" onChange={(e) => onChange({ title: e.target.value })} />
            <Input value={v.description} maxLength={500} aria-label={`When to use ${route}`} placeholder="When to use it, what to fill in" onChange={(e) => onChange({ description: e.target.value })} />
            {a.file && <span className="px-1 font-mono text-[11.5px] text-fg-4">{a.file}</span>}
          </motion.div>
        )}
      </AnimatePresence>
    </li>
  )
}
