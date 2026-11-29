import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronsUpDown, FlaskConical, Globe2, Plus } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { Dialog, Field } from './components/Dialog'
import { FormError } from './components/ErrorNote'
import type { ApiError } from './lib/api'
import { api, type Me, type Project } from './lib/api'
import { navigate } from './lib/router'
import { Mark } from './Mark'

/* ─────────────────────────────────────────────────────────
 * PROJECT MENU: the project name at the top of the sidebar
 *   your projects (the current one ticked), then the sample
 *   project: a made-up product with ten weeks of data to try
 *   every page on. Owners and admins can add it; it opens at
 *   once and fills in over about a minute.
 *   Opens like every menu: 0.22s from 0.97 out of a short blur.
 * ───────────────────────────────────────────────────────── */

type Demo = { project_id: number; status: 'none' | 'filling' | 'ready' }

export function ProjectMenu({ project, me }: { project: Project; me: Me }) {
  const [open, setOpen] = useState(false)
  const [adding, setAdding] = useState(false)
  const [demo, setDemo] = useState<Demo | null>(null)
  const [making, setMaking] = useState(false)
  const btn = useRef<HTMLButtonElement>(null)
  const card = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState({ left: 12, top: 64 })
  const org = me.organisations.find((o) => o.id === project.orgId)
  const canMake = !!org && (org.role === 'owner' || org.role === 'admin')

  useEffect(() => {
    const add = () => setAdding(true)
    addEventListener('app:add-site', add)
    return () => removeEventListener('app:add-site', add)
  }, [])

  useEffect(() => {
    if (!open) return
    api<Demo>(`/api/orgs/${project.orgId}/demo`)
      .then(setDemo)
      .catch(() => setDemo(null))
    const down = (e: PointerEvent) => !btn.current?.contains(e.target as Node) && !card.current?.contains(e.target as Node) && setOpen(false)
    const key = (e: KeyboardEvent) => e.key === 'Escape' && (setOpen(false), btn.current?.focus())
    addEventListener('pointerdown', down)
    addEventListener('keydown', key)
    return () => (removeEventListener('pointerdown', down), removeEventListener('keydown', key))
  }, [open, project.orgId])

  const goTo = (id: number) => {
    setOpen(false)
    // a project made just now is not in the list yet: load the app fresh
    // the same page in the other project (a person or a saved item there would not exist)
    const page = location.pathname.match(/^\/p\/\d+\/([a-z]+)/)?.[1] ?? 'web'
    if (me.projects.some((p) => p.id === id)) navigate(`/p/${id}/${page}`)
    else location.assign(`/p/${id}/web`)
  }
  const sample = async () => {
    if (demo && demo.project_id) return goTo(demo.project_id)
    setMaking(true)
    try {
      const r = await api<Demo>(`/api/orgs/${project.orgId}/demo`, {})
      goTo(r.project_id)
    } catch {
      setMaking(false)
    }
  }
  const projects = me.projects.filter((p) => p.orgId === project.orgId)
  const showSample = demo ? demo.project_id === 0 && canMake : false

  return (
    <>
      <button
        ref={btn}
        aria-label={`Project: ${project.name}`}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => {
          const r = btn.current!.getBoundingClientRect()
          setPos({ left: r.left, top: r.bottom + 6 })
          setOpen(!open)
        }}
        className="press flex h-10 min-w-0 flex-1 items-center gap-2.5 rounded-[10px] pr-2 pl-1.5 text-left hover-fine:bg-hover"
      >
        <Mark />
        <span className="min-w-0 leading-tight">
          <span className="block truncate text-[15px] font-medium tracking-[-0.01em] text-fg-1">{project.name}</span>
          <span className="block truncate text-[12px] text-fg-4">{project.org}</span>
        </span>
        <ChevronsUpDown className="size-3.5 shrink-0 text-fg-4" strokeWidth={1.75} />
      </button>
      {createPortal(
        <AnimatePresence>
          {open && (
            <motion.div
              ref={card}
              role="menu"
              initial={{ opacity: 0, scale: 0.97, y: -4, filter: 'blur(3px)' }}
              animate={{ opacity: 1, scale: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.22, ease: [0.32, 0.72, 0, 1] } }}
              exit={{ opacity: 0, scale: 0.98, transition: { duration: 0.12 } }}
              style={{ ...pos, transformOrigin: 'top left' }}
              className="fixed z-[100] w-[264px] rounded-[12px] bg-raised p-1 shadow-[0_0_0_1px_var(--line),0_12px_32px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.22),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]"
            >
              <div className="px-2.5 pt-1.5 pb-1 text-sm text-fg-4">Websites in {project.org}</div>
              {projects.map((p) => (
                <button
                  key={p.id}
                  role="menuitemradio"
                  aria-checked={p.id === project.id}
                  onClick={() => goTo(p.id)}
                  className="flex h-9 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-left text-md text-fg-1 hover-fine:bg-hover"
                >
                  <span className="min-w-0 flex-1 truncate">{p.name}</span>
                  {demo && demo.project_id === p.id && <span className="rounded-full bg-pressed px-1.5 py-px text-[11px] text-fg-3">Sample</span>}
                  {p.id === project.id && <Check className="size-4 shrink-0 text-fg-2" strokeWidth={2} />}
                </button>
              ))}
              {canMake && (
                <button
                  role="menuitem"
                  onClick={() => (setOpen(false), setAdding(true))}
                  className="flex h-9 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-left text-md text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1"
                >
                  <Plus className="size-4 text-fg-3" />
                  Add a website
                </button>
              )}
              {showSample && (
                <>
                  <div className="mx-2 my-1 h-px bg-line" />
                  <button
                    role="menuitem"
                    onClick={sample}
                    disabled={making}
                    className="flex w-full items-start gap-2.5 rounded-[8px] px-2.5 py-2 text-left hover-fine:bg-hover disabled:opacity-60"
                  >
                    <FlaskConical className="mt-0.5 size-4 shrink-0 text-fg-3" />
                    <span className="min-w-0">
                      <span className="block text-md text-fg-1">{making ? 'Making it' : 'Explore sample data'}</span>
                      <span className="block text-sm text-pretty text-fg-3">A made-up product with ten weeks of visits, people, errors and recordings.</span>
                    </span>
                  </button>
                </>
              )}
            </motion.div>
          )}
        </AnimatePresence>,
        document.body,
      )}
      <AddSite open={adding} orgId={project.orgId} onClose={() => setAdding(false)} />
    </>
  )
}

/** the free server's safety switch put the site on a waitlist (PRD 7.5) */
export type SiteWait = { waitlist: true; id: number; place: number; name: string; message: string }

/** one question: the address. The project is named after it and opens on Connect your site. */
function AddSite({ open, orgId, onClose }: { open: boolean; orgId: number; onClose: () => void }) {
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [wait, setWait] = useState<SiteWait | null>(null)
  useEffect(() => {
    if (open) (setUrl(''), setErr(null), setBusy(false), setWait(null))
  }, [open])
  const add = async () => {
    setBusy(true)
    setErr(null)
    try {
      const r = await api<{ project_id: number } | SiteWait>(`/api/orgs/${orgId}/projects`, { url })
      if ('waitlist' in r) return (setWait(r), setBusy(false))
      location.assign(`/p/${r.project_id}/connect`)
    } catch (e) {
      setErr(e as ApiError)
      setBusy(false)
    }
  }
  if (wait)
    return (
      <Dialog open={open} title={`${wait.name} is on the waitlist`} onClose={onClose} footer={<Button variant="primary" onClick={onClose}>Done</Button>}>
        <p className="text-md text-pretty text-fg-2">{wait.message}</p>
        <p className="mt-3 text-md text-fg-1 tabular-nums">Your place: {wait.place.toLocaleString()}</p>
      </Dialog>
    )
  return (
    <Dialog
      open={open}
      title="Add a website"
      help="Each website gets its own numbers, people and recordings."
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" disabled={!url.trim() || busy} onClick={add}>
            {busy ? 'Adding' : 'Add website'}
          </Button>
        </>
      }
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (url.trim() && !busy) add()
        }}
      >
        <Field label="Address">
          <Input inputSize="lg" leading={<Globe2 />} value={url} onChange={(e) => setUrl(e.target.value)} placeholder="yoursite.com" inputMode="url" autoCapitalize="none" autoComplete="off" spellCheck={false} />
        </Field>
        <FormError error={err} />
      </form>
    </Dialog>
  )
}
