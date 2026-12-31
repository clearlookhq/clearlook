import { AnimatePresence, motion, Reorder, useDragControls } from 'motion/react'
import { useEffect, useState, type ReactNode } from 'react'
import { ExternalLink, GripVertical, Link2, Mail, MessageSquare, Phone, Plus, Trash2 } from 'lucide-react'
import { Button, IconButton, buttonClass } from '@platform/ui/components/primitives'
import { ActionMenu, CopyButton, PillSelect } from '@platform/ui/components/product'
import { cn } from '@platform/ui/components/cn'
import { del, put, useResource, type ApiError, type Project } from '../lib/api'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { Dialog } from '../components/Dialog'
import { QrCard } from '../components/qr/QrCard'
import { TEMPLATE_LOGOS } from '../components/TemplateLogos'

/* ─────────────────────────────────────────────────────────
 * BIO PAGE (link-in-bio)
 *   left    the page as you edit it: the profile in place (name
 *           and bio typed where they show), a row of "add" chips,
 *           then one card per button (drag to reorder, taps on
 *           the right); a save bar appears once something changed
 *   right   sticky: the link with copy, open and QR, a phone with
 *           the live page, and the last 7 days under it
 * The page is plain HTML the server renders at /@handle. Every
 * button is a short link, so each tap is counted; contact
 * buttons also count as contacts, by channel only.
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'

type Kind = 'link' | 'whatsapp' | 'phone' | 'sms' | 'email' | 'telegram' | 'instagram'
type BioButton = { id?: string; kind: Kind; label: string; url?: string; number?: string; message?: string; email?: string; username?: string; link_id?: string }
type BioPage = { handle: string; domain: string; display_name: string; bio: string; buttons: BioButton[] }
type BioData = {
  page: BioPage | null
  url?: string
  base: string
  domains: string[]
  stats?: { views: number; visitors: number; taps: number; buttons: Record<string, number>; referrers: { key: string; n: number }[] }
}

const KINDS: { id: Kind; label: string; fallback: string; icon: ReactNode }[] = [
  { id: 'link', label: 'Link', fallback: '', icon: <Link2 /> },
  { id: 'whatsapp', label: 'WhatsApp', fallback: 'Chat on WhatsApp', icon: TEMPLATE_LOGOS.whatsapp },
  { id: 'phone', label: 'Phone call', fallback: 'Call', icon: <Phone /> },
  { id: 'sms', label: 'Text message', fallback: 'Send a text', icon: <MessageSquare /> },
  { id: 'email', label: 'Email', fallback: 'Email', icon: <Mail /> },
  { id: 'telegram', label: 'Telegram', fallback: 'Message on Telegram', icon: TEMPLATE_LOGOS.telegram },
  { id: 'instagram', label: 'Instagram', fallback: 'Message on Instagram', icon: TEMPLATE_LOGOS.instagram },
]
const kindOf = (k: Kind) => KINDS.find((x) => x.id === k)!

const EMPTY: BioPage = { handle: '', domain: '', display_name: '', bio: '', buttons: [] }
const suggest = (name: string) =>
  name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 30)

const initials = (name: string) =>
  name
    .replace(/^@/, '')
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w.match(/[\p{L}\p{N}]/u)?.[0]?.toUpperCase() ?? '')
    .join('') || '?'

export function BioTab({ project }: { project: Project }) {
  const r = useResource<BioData>(`/api/projects/${project.id}/bio`)
  const [draft, setDraft] = useState<Draft | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [openKey, setOpenKey] = useState<string | null>(null)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const canEdit = project.role !== 'viewer'
  useEffect(() => {
    if (r.data?.page) setDraft(toDraft(r.data.page))
  }, [r.data])

  if (r.loading && !r.data) return <Loading label="Loading the bio page" />
  if (r.error && !r.data)
    return (
      <div className={`${COLUMN} pt-6`}>
        <EmptyState art="error500" title="The bio page could not load" body={r.error.message}>
          <Button onClick={r.reload}>Try again</Button>
        </EmptyState>
      </div>
    )
  const data = r.data!
  if (!draft)
    return (
      <div className={`${COLUMN} pt-6`}>
        <EmptyState art="invite" title="No bio page yet" body="One link for your Instagram or TikTok bio. Every tap and every message is counted.">
          {canEdit && (
            <Button variant="primary" onClick={() => setDraft(toDraft({ ...EMPTY, handle: suggest(project.name), display_name: project.name }))}>
              Make a bio page
            </Button>
          )}
        </EmptyState>
      </div>
    )

  const saved = data.page
  const page = fromDraft(draft)
  const dirty = !saved || JSON.stringify(page) !== JSON.stringify(saved)
  const set = (p: Partial<Draft>) => setDraft({ ...draft, ...p })
  const setButton = (k: string, p: Partial<BioButton>) => set({ buttons: draft.buttons.map((b) => (b._k === k ? { ...b, ...p } : b)) })
  const add = (kind: Kind) => {
    const k = key()
    set({ buttons: [...draft.buttons, { kind, label: kindOf(kind).fallback, _k: k }] })
    setOpenKey(k)
  }
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await put(`/api/projects/${project.id}/bio`, page)
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  const remove = async () => {
    setBusy(true)
    try {
      await del(`/api/projects/${project.id}/bio`)
      setDraft(null)
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  const fieldErr = (f: string) => (err?.field === f ? err.message : null)
  const host = (draft.domain ? `${draft.domain}/@` : data.base.replace(/^https?:\/\//, ''))

  const live = data.url && saved ? data.url : undefined
  return (
    <div className={`${COLUMN} pt-2 pb-10`}>
      <div className="grid items-start gap-x-6 gap-y-6 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div className="flex min-w-0 flex-col gap-6">
          {/* the profile, as people see it: cover, avatar, name and bio typed in place */}
          <section className="overflow-hidden rounded-[18px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)]">
            <div aria-hidden className="relative h-[120px] bg-[linear-gradient(120deg,oklch(0.93_0.05_255),oklch(0.95_0.04_200)_55%,oklch(0.96_0.05_150))] dark:bg-[linear-gradient(120deg,oklch(0.3_0.06_255),oklch(0.28_0.05_200)_55%,oklch(0.3_0.05_150))]">
              <div className="absolute inset-0 [background-image:radial-gradient(oklch(0_0_0/0.09)_1px,transparent_1.2px)] [background-size:10px_10px] [mask-image:linear-gradient(to_bottom,black,transparent)] dark:[background-image:radial-gradient(oklch(1_0_0/0.12)_1px,transparent_1.2px)]" />
            </div>
            <div className="relative px-6 pb-5">
              <div className="-mt-12 flex items-end justify-between gap-3">
                <span className="flex size-24 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-3xl font-medium text-fg-2 shadow-[0_0_0_4px_var(--raised),0_0_0_5px_var(--neutral-5)]" aria-hidden>
                  {initials(page.display_name || project.name)}
                </span>
                <div className="flex items-center gap-1 pb-1">
                  {live ? (
                    <LinkActions project={project} url={live} />
                  ) : (
                    <span className="rounded-full bg-[var(--neutral-3)] px-3 py-1 text-sm text-fg-3">Not published yet</span>
                  )}
                  {canEdit && saved && (
                    <ActionMenu
                      label="More for the bio page"
                      actions={[
                        { id: 'delete', label: 'Delete the bio page', icon: <Trash2 />, danger: true, run: () => setConfirmDelete(true) },
                      ]}
                    />
                  )}
                </div>
              </div>
              <div className="mt-3 flex flex-col">
                <Inline value={draft.display_name} onChange={(v) => set({ display_name: v })} disabled={!canEdit} placeholder={project.name} label="Name" maxLength={60} className="text-2xl leading-8 font-medium tracking-[-0.015em] text-fg-1" />
                <label className="flex items-center font-mono text-sm text-fg-3">
                  <span className="shrink-0 text-fg-4">{host}</span>
                  <input
                    value={draft.handle}
                    disabled={!canEdit}
                    onChange={(e) => set({ handle: e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, '').slice(0, 30) })}
                    aria-label="Handle"
                    spellCheck={false}
                    autoComplete="off"
                    style={{ width: `${Math.max(4, draft.handle.length + 1)}ch` }}
                    className="-mx-1 rounded-[5px] bg-transparent px-1 py-0.5 text-fg-2 outline-none enabled:hover-fine:bg-[var(--neutral-3)] focus:bg-[var(--neutral-2)] focus:shadow-[inset_0_0_0_1px_var(--accent)]"
                  />
                  {data.domains.length > 0 && (
                    <span className="ml-2 font-sans">
                      <PillSelect size="sm" label="Domain" value={draft.domain} onChange={(v) => set({ domain: v })} options={[{ id: '', label: data.base.replace(/^https?:\/\//, '').replace(/\/@$/, '') }, ...data.domains.map((d) => ({ id: d, label: d }))]} />
                    </span>
                  )}
                </label>
                <div className="mt-2">
                  <Inline value={draft.bio} onChange={(v) => set({ bio: v })} disabled={!canEdit} placeholder="Add a bio..." label="Bio" maxLength={160} className="text-md text-fg-2" />
                </div>
                {(fieldErr('display_name') || fieldErr('bio') || fieldErr('handle')) && <Problem>{fieldErr('display_name') || fieldErr('bio') || fieldErr('handle')}</Problem>}
              </div>
              {/* the ways to reach you, as icons, like the top of the page */}
              {draft.buttons.length > 0 && (
                <div className="mt-4 flex flex-wrap gap-2">
                  {draft.buttons.map((b) => (
                    <span key={b._k} title={b.label || kindOf(b.kind).label} className="flex size-9 items-center justify-center rounded-[10px] bg-raised text-fg-2 shadow-[0_0_0_1px_var(--neutral-5)] [&_svg]:size-[18px]">
                      {kindOf(b.kind).icon}
                    </span>
                  ))}
                </div>
              )}
            </div>
          </section>

          {/* the buttons, top to bottom as on the page */}
          <section className="rounded-[18px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)]">
            <header className="flex flex-wrap items-center justify-between gap-3 px-5 pt-4 pb-3">
              <div>
                <h2 className="text-md font-medium text-fg-1">
                  Buttons <span className="tabular ml-1 text-fg-4">{draft.buttons.length}</span>
                </h2>
                <p className="text-sm text-fg-3">{draft.buttons.length > 1 && canEdit ? 'Drag to reorder. Click one to edit it.' : 'Contact buttons count as contacts, by channel only.'}</p>
              </div>
              {canEdit && draft.buttons.length < 24 && <ActionMenu label="Add a button" text="Add button" icon={<Plus />} actions={KINDS.map((k) => ({ id: k.id, label: k.label, icon: k.icon, run: () => add(k.id) }))} />}
            </header>
            {draft.buttons.length === 0 ? (
              <p className="border-t border-[var(--neutral-4)] px-5 py-8 text-center text-md text-fg-3">No buttons yet. Add a way to reach you on WhatsApp, or a link to your shop.</p>
            ) : (
              <Reorder.Group axis="y" values={draft.buttons} onReorder={(buttons) => set({ buttons })} className="flex flex-col border-t border-[var(--neutral-4)]">
                {draft.buttons.map((b, i) => (
                  <ButtonRow
                    key={b._k}
                    b={b}
                    taps={b.id ? data.stats?.buttons[b.id] : undefined}
                    canEdit={canEdit}
                    open={openKey === b._k}
                    onToggle={() => setOpenKey(openKey === b._k ? null : b._k)}
                    error={err?.field?.startsWith(`buttons.${i}`) ? err.message : null}
                    onChange={(p) => setButton(b._k, p)}
                    onRemove={() => set({ buttons: draft.buttons.filter((x) => x._k !== b._k) })}
                  />
                ))}
              </Reorder.Group>
            )}
          </section>

          <Dialog
            open={confirmDelete}
            tone="danger"
            title="Delete the bio page?"
            help={`${live?.replace(/^https?:\/\//, '') ?? 'The page'} stops working, and its QR code with it. Its views and taps stay in your reports.`}
            onClose={() => setConfirmDelete(false)}
            footer={
              <>
                <Button onClick={() => setConfirmDelete(false)}>Keep it</Button>
                <Button variant="danger" disabled={busy} onClick={() => (setConfirmDelete(false), remove())}>
                  Delete
                </Button>
              </>
            }
          />

          <AnimatePresence initial={false}>
            {canEdit && (dirty || err) && (
              <motion.div
                key="save"
                initial={{ opacity: 0, y: 8 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: 4, transition: { duration: 0.12 } }}
                transition={{ duration: 0.2, ease: EASE }}
                className="sticky bottom-4 z-10 flex items-center justify-end gap-2 rounded-[12px] bg-raised px-3 py-2.5 shadow-[0_0_0_1px_var(--neutral-6),0_8px_24px_oklch(from_var(--shadow-ink)_l_c_h/0.1)]"
              >
                <span className="mr-auto min-w-0 pl-1 text-md text-fg-2">{err && !err.field ? <FormError error={err} /> : err ? 'Fix the field above to save.' : saved ? 'Unsaved changes' : 'Not published yet'}</span>
                {dirty && (
                  <Button onClick={() => (setDraft(saved ? toDraft(saved) : null), setErr(null))} disabled={busy}>
                    Discard
                  </Button>
                )}
                <Button variant="primary" onClick={save} disabled={busy || !dirty || draft.handle.length < 3}>
                  {busy ? 'Saving' : saved ? 'Save' : 'Publish'}
                </Button>
              </motion.div>
            )}
          </AnimatePresence>
        </div>

        {/* the facts rail */}
        <aside className="flex min-w-0 flex-col gap-6 lg:sticky lg:top-[72px]">
          <RailCard title="Last 7 days">
            <dl className="grid grid-cols-3 gap-3">
              {(
                [
                  ['Views', data.stats?.views],
                  ['Visitors', data.stats?.visitors],
                  ['Taps', data.stats?.taps],
                ] as const
              ).map(([k, v]) => (
                <div key={k}>
                  <dt className="text-sm text-fg-3">{k}</dt>
                  <dd className="tabular mt-0.5 text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">{(v ?? 0).toLocaleString()}</dd>
                </div>
              ))}
            </dl>
          </RailCard>
          <RailCard title="Where visitors came from">
            {(data.stats?.referrers.length ?? 0) === 0 ? (
              <p className="text-sm text-fg-3">Shows once people open your page from Instagram, TikTok or anywhere else.</p>
            ) : (
              <ul className="flex flex-col gap-2.5">
                {data.stats!.referrers.slice(0, 5).map((x) => {
                  const top = Math.max(1, ...data.stats!.referrers.map((y) => Number(y.n)))
                  return (
                    <li key={x.key} className="flex flex-col gap-1">
                      <span className="flex items-center justify-between gap-3 text-md">
                        <span className="truncate text-fg-2">{x.key === '(direct)' ? 'Direct' : x.key.replace(/^www\./, '')}</span>
                        <span className="tabular text-fg-1">{Number(x.n).toLocaleString()}</span>
                      </span>
                      <span className="h-1 overflow-hidden rounded-full bg-[var(--neutral-3)]">
                        <motion.span className="block h-full rounded-full bg-accent" initial={{ width: 0 }} animate={{ width: `${(100 * Number(x.n)) / top}%` }} transition={{ duration: 0.5, ease: EASE }} />
                      </span>
                    </li>
                  )
                })}
              </ul>
            )}
          </RailCard>
          {live && (
            <section>
              <h2 className="text-md font-medium text-fg-1">QR code</h2>
              <p className="mb-3 text-sm text-fg-3">Scans count as visits from QR.</p>
              {/* scans open the page with ?qr=1 */}
              <QrCard value={`${live}?qr=1`} svgHref={`/api/projects/${project.id}/bio/qr?download=1`} pngHref={`/api/projects/${project.id}/bio/qr?format=png&size=1024&download=1`} />
            </section>
          )}
        </aside>
      </div>
    </div>
  )
}

function RailCard({ title, help, children }: { title: string; help?: string; children: ReactNode }) {
  return (
    <section className="rounded-[18px] bg-raised px-5 pt-4 pb-5 shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)]">
      <h2 className="text-md font-medium text-fg-1">{title}</h2>
      {help && <p className="text-sm text-fg-3">{help}</p>}
      <div className="mt-3">{children}</div>
    </section>
  )
}

/** copy (the kit's CopyButton), open */
function LinkActions({ url }: { project: Project; url: string }) {
  return (
    <>
      <CopyButton size="sm" text={url} label="Copy link" />
      <a href={url} target="_blank" rel="noreferrer" className={buttonClass({ size: 'sm', leading: true })}>
        <ExternalLink />
        View page
      </a>
    </>
  )
}

/* buttons carry a client key (_k) so reordering and new rows keep their identity; it never leaves */
type Draft = Omit<BioPage, 'buttons'> & { buttons: (BioButton & { _k: string })[] }
let seq = 0
const key = () => `b${++seq}`
const toDraft = (p: BioPage): Draft => ({ ...structuredClone(p), buttons: p.buttons.map((b) => ({ ...structuredClone(b), _k: key() })) })
const fromDraft = (d: Draft): BioPage => ({ ...d, buttons: d.buttons.map(({ _k, ...b }) => b) })

function Problem({ children }: { children: ReactNode }) {
  return (
    <p className="w-full text-sm text-danger-text" role="alert">
      {children}
    </p>
  )
}

/** text typed where it shows: no box until you point at it */
function Inline(p: { value: string; onChange: (v: string) => void; placeholder: string; label: string; maxLength: number; disabled?: boolean; className?: string; mono?: boolean; type?: string }) {
  return (
    <input
      value={p.value}
      onChange={(e) => p.onChange(e.target.value)}
      placeholder={p.placeholder}
      aria-label={p.label}
      maxLength={p.maxLength}
      disabled={p.disabled}
      type={p.type}
      spellCheck={!p.mono}
      autoComplete="off"
      className={cn(
        '-mx-1.5 w-[calc(100%+12px)] min-w-0 truncate rounded-[6px] bg-transparent px-1.5 py-0.5 outline-none transition-[background-color,box-shadow] duration-150 placeholder:text-fg-4',
        'enabled:hover-fine:bg-[var(--neutral-3)] focus:bg-[var(--neutral-2)] focus:shadow-[inset_0_0_0_1px_var(--accent)]',
        p.mono && 'font-mono',
        p.className,
      )}
    />
  )
}

function ButtonRow(p: { b: BioButton & { _k: string }; taps?: number; canEdit: boolean; open: boolean; onToggle: () => void; error: string | null; onChange: (x: Partial<BioButton>) => void; onRemove: () => void }) {
  const { b, canEdit, open } = p
  const k = kindOf(b.kind)
  const drag = useDragControls()
  const off = !canEdit
  const detail = b.kind === 'link' ? b.url : b.kind === 'email' ? b.email : b.kind === 'telegram' || b.kind === 'instagram' ? (b.username ? `@${b.username}` : '') : b.number
  return (
    <Reorder.Item
      value={b}
      dragListener={false}
      dragControls={drag}
      layout="position"
      transition={{ duration: 0.2, ease: EASE }}
      whileDrag={{ scale: 1.01, boxShadow: '0 0 0 1px var(--neutral-6), 0 12px 32px oklch(0 0 0 / 0.12)', borderRadius: 12 }}
      className="group relative border-b border-[var(--neutral-4)] bg-raised last:border-b-0 last:rounded-b-[18px]"
    >
      <div className="flex items-center gap-3 py-3 pr-4 pl-2">
        {canEdit ? (
          <button type="button" aria-label="Drag to reorder" onPointerDown={(e) => drag.start(e)} className="flex h-8 w-5 shrink-0 cursor-grab touch-none items-center justify-center rounded-[5px] text-fg-4 opacity-60 transition-opacity group-hover:opacity-100 hover-fine:bg-hover hover-fine:text-fg-2 active:cursor-grabbing [&_svg]:size-4">
            <GripVertical />
          </button>
        ) : (
          <span className="w-5 shrink-0" />
        )}
        <button type="button" onClick={p.onToggle} aria-expanded={open} className="flex min-w-0 flex-1 items-center gap-3 text-left">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-[11px] bg-[var(--neutral-2)] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-4)] [&_svg]:size-[18px]" aria-hidden>
            {k.icon}
          </span>
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="truncate text-md font-medium text-fg-1">{b.label.trim() || k.fallback || 'Untitled button'}</span>
            <span className="truncate text-sm text-fg-3">{detail || <span className="text-fg-4">Add {k.id === 'link' ? 'the address' : k.id === 'email' ? 'the email address' : k.id === 'telegram' || k.id === 'instagram' ? 'the username' : 'the number'}</span>}</span>
          </span>
        </button>
        {p.taps !== undefined && (
          <span className="tabular shrink-0 text-sm text-fg-3" title="Taps in the last 7 days">
            <span className="text-fg-1">{p.taps.toLocaleString()}</span> {p.taps === 1 ? 'tap' : 'taps'}
          </span>
        )}
        {canEdit && (
          <IconButton label="Remove" onClick={p.onRemove} className="opacity-0 transition-opacity duration-150 group-hover:opacity-100 focus-visible:opacity-100 max-lg:opacity-100">
            <Trash2 />
          </IconButton>
        )}
      </div>
      <AnimatePresence initial={false}>
        {(open || p.error) && (
          <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: 'auto', opacity: 1 }} exit={{ height: 0, opacity: 0 }} transition={{ duration: 0.22, ease: EASE }} className="overflow-hidden">
            <div className="grid gap-3 pr-5 pb-4 pl-[72px] sm:grid-cols-2">
              <Field label="Words on the button">
                <Box value={b.label} onChange={(v) => p.onChange({ label: v })} disabled={off} placeholder={k.fallback || 'Visit my shop'} maxLength={60} />
              </Field>
              {b.kind === 'link' && (
                <Field label="Page address">
                  <Box value={b.url ?? ''} onChange={(v) => p.onChange({ url: v })} disabled={off} placeholder="https://yourshop.com" maxLength={2000} mono />
                </Field>
              )}
              {(b.kind === 'whatsapp' || b.kind === 'phone' || b.kind === 'sms') && (
                <Field label="Number with country code">
                  <Box value={b.number ?? ''} onChange={(v) => p.onChange({ number: v })} disabled={off} placeholder="+1 555 0100" maxLength={30} type="tel" mono />
                </Field>
              )}
              {b.kind === 'whatsapp' && (
                <div className="sm:col-span-2">
                  <Field label="Message they start with">
                    <Box value={b.message ?? ''} onChange={(v) => p.onChange({ message: v })} disabled={off} placeholder="Hi, I saw your page" maxLength={500} />
                  </Field>
                </div>
              )}
              {b.kind === 'email' && (
                <Field label="Email address">
                  <Box value={b.email ?? ''} onChange={(v) => p.onChange({ email: v })} disabled={off} placeholder="hello@yourshop.com" maxLength={254} type="email" mono />
                </Field>
              )}
              {(b.kind === 'telegram' || b.kind === 'instagram') && (
                <Field label={`${k.label} username`}>
                  <Box value={b.username ?? ''} onChange={(v) => p.onChange({ username: v.replace(/^@/, '') })} disabled={off} placeholder="username" maxLength={64} mono />
                </Field>
              )}
              {p.error && (
                <div className="sm:col-span-2">
                  <Problem>{p.error}</Problem>
                </div>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </Reorder.Item>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex min-w-0 flex-col gap-1.5">
      <span className="text-sm text-fg-3">{label}</span>
      {children}
    </label>
  )
}

function Box(p: { value: string; onChange: (v: string) => void; placeholder: string; maxLength: number; disabled?: boolean; mono?: boolean; type?: string }) {
  return (
    <input
      value={p.value}
      onChange={(e) => p.onChange(e.target.value)}
      placeholder={p.placeholder}
      maxLength={p.maxLength}
      disabled={p.disabled}
      type={p.type}
      spellCheck={!p.mono}
      autoComplete="off"
      className={cn('h-9 w-full rounded-[9px] bg-[var(--neutral-2)] px-3 text-md text-fg-1 outline-none shadow-[inset_0_0_0_1px_var(--neutral-5)] transition-shadow placeholder:text-fg-4 focus:shadow-[inset_0_0_0_1px_var(--accent),0_0_0_3px_color-mix(in_oklab,var(--accent)_18%,transparent)]', p.mono && 'font-mono text-sm')}
    />
  )
}
