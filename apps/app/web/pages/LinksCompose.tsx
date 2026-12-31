/* ─────────────────────────────────────────────────────────
 * LINKS IN PLAIN WORDS (DL-37, A3 + A4)
 *
 * The Shorten field takes words too: "invite link for Black Friday to the sale screen, with a QR
 * and a WhatsApp message". The server reads them (POST /links/compose); this card shows what
 * it read, the preview copied from the page (POST /links/preview-draft), and the message. The
 * link is made only when the person presses Make the link, through the normal POST /links.
 * ───────────────────────────────────────────────────────── */

import { useEffect, useState } from 'react'
import { motion } from 'motion/react'
import { siWhatsapp } from 'simple-icons'
import { ImageOff } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Switch } from '@platform/ui/components/controls'
import { api, type ApiError, type Project } from '../lib/api'
import { FormError } from '../components/ErrorNote'

export type Draft = {
  ready: boolean
  question?: string
  missing?: string
  choices?: string[]
  reading: { what: string; value: string; from?: string }[]
  app_id?: string
  app_name?: string
  domain?: string
  destination?: string
  title?: string
  qr: boolean
  whatsapp: boolean
  share_text?: string
  to?: string
  create?: Record<string, unknown>
}
export type PreviewDraft = { url: string; title: string; description: string; image: string; color?: string; site_name?: string; from: Record<string, string> }
export type Made = { id: string; short_url: string; destination: string; whatsapp_url?: string }

const EASE = [0.32, 0.72, 0, 1] as const
const CARD =
  'rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]'
const AREA =
  'w-full resize-none rounded-[10px] bg-[var(--neutral-2)] px-3 py-2.5 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)] outline-none placeholder:text-fg-4 focus-visible:shadow-[inset_0_0_0_1.5px_var(--accent-9)]'
const hostOf = (u: string) => {
  try {
    return new URL(u).host.replace(/^www\./, '')
  } catch {
    return u
  }
}

/** a route as people say it: /orders/:orderId → Order, /sale/:campaign → Sale, / → Home */
export const screenName = (path: string) => {
  const parts = path.split(/[/?#]/).filter((p) => p && !p.startsWith(':') && !p.startsWith('{') && p !== '*')
  if (!parts.length) return 'Home'
  let w = parts[parts.length - 1].replace(/[-_]+/g, ' ')
  if (/ies$/i.test(w)) w = w.replace(/ies$/i, 'y')
  else if (/[^s]s$/i.test(w) && !/(news|status|settings|sales)$/i.test(w)) w = w.slice(0, -1)
  return w.charAt(0).toUpperCase() + w.slice(1)
}

/** looks like words, not one address: "invite link for Black Friday" vs "https://shop.com/sale" */
export const isWords = (s: string) => /\s/.test(s.trim()) && !/^https?:\/\/\S+$/.test(s.trim())

/** what the server read, one chip per reading */
function Reading({ items }: { items: Draft['reading'] }) {
  return (
    <ul className="flex flex-wrap gap-1.5" aria-label="What we read">
      {items.map((r, i) => (
        <motion.li
          key={r.what + r.value}
          initial={{ opacity: 0, y: 4 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.3, ease: EASE, delay: Math.min(i, 8) * 0.04 }}
          title={r.from ? `From “${r.from}”` : undefined}
          className="flex h-7 items-center gap-1.5 rounded-[8px] bg-[var(--neutral-2)] px-2.5 text-sm shadow-[inset_0_0_0_1px_var(--neutral-4)]"
        >
          <span className="text-fg-3">{r.what}</span>
          <span title={r.value} className="max-w-[16rem] truncate font-medium text-fg-1">{r.what === 'Screen' && r.value.startsWith('/') ? screenName(r.value) : r.value}</span>
        </motion.li>
      ))}
    </ul>
  )
}

/** the preview card as chat apps show it; every part copied from the page */
function PreviewCard({ p }: { p: PreviewDraft }) {
  const [broken, setBroken] = useState(false)
  return (
    <div className="flex overflow-hidden rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)]" style={p.color ? { boxShadow: `inset 3px 0 0 ${p.color}, inset 0 0 0 1px var(--neutral-4)` } : undefined}>
      {p.image && !broken ? (
        <img src={p.image} alt="" onError={() => setBroken(true)} className="size-[84px] shrink-0 object-cover outline outline-1 -outline-offset-1 outline-[oklch(0_0_0/0.1)] dark:outline-[oklch(1_0_0/0.1)]" />
      ) : (
        <span className="flex size-[84px] shrink-0 items-center justify-center text-fg-4" title="The page has no picture">
          <ImageOff className="size-5" aria-hidden />
        </span>
      )}
      <span className="flex min-w-0 flex-col justify-center gap-0.5 px-3 py-2.5">
        <span className="truncate text-md font-medium text-fg-1">{p.title || hostOf(p.url)}</span>
        {p.description && <span className="line-clamp-2 text-sm text-pretty text-fg-3">{p.description}</span>}
        <span className="truncate text-xs text-fg-4">{p.site_name || hostOf(p.url)}</span>
      </span>
    </div>
  )
}

export function DraftCard({ project, draft, onMade, onCancel, onAnswer }: { project: Project; draft: Draft; onMade: (m: Made) => void; onCancel: () => void; onAnswer: (choice: string) => void }) {
  const [preview, setPreview] = useState<PreviewDraft | null>(null)
  const [previewMsg, setPreviewMsg] = useState<string | null>(null)
  const [usePreview, setUsePreview] = useState(true)
  const [message, setMessage] = useState(draft.share_text ?? '')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const appLink = !!draft.app_id

  // A4: copy the preview from the page the link opens (app links carry a social preview)
  useEffect(() => {
    if (!draft.ready || !appLink || !draft.destination) return
    let alive = true
    setPreview(null)
    setPreviewMsg(null)
    api<PreviewDraft>(`/api/projects/${project.id}/links/preview-draft`, { url: draft.destination })
      .then((p) => alive && setPreview(p))
      .catch((e: ApiError) => alive && setPreviewMsg(e.message))
    return () => {
      alive = false
    }
  }, [project.id, draft.ready, draft.destination, appLink])

  const make = async () => {
    if (!draft.create) return
    setBusy(true)
    setErr(null)
    try {
      const body: Record<string, unknown> = { ...draft.create }
      if (appLink && preview && usePreview) {
        body.app = { ...(body.app as object), social: { title: preview.title, description: preview.description, image: preview.image } }
      }
      const l = await api<Made>(`/api/projects/${project.id}/links`, body)
      if (draft.whatsapp && message.trim()) {
        const q = new URLSearchParams({ text: message })
        if (draft.to) q.set('to', draft.to)
        const s = await api<{ whatsapp_url: string }>(`/api/projects/${project.id}/links/${l.id}/share?${q}`).catch(() => null)
        if (s) l.whatsapp_url = s.whatsapp_url
      }
      onMade(l)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }

  if (!draft.ready) {
    return (
      <motion.div initial={{ opacity: 0, y: -4 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.3, ease: EASE }} className={`${CARD} mt-3 max-w-[640px] p-4`}>
        <p className="text-md text-pretty text-fg-1">{draft.question}</p>
        {draft.choices && draft.choices.length > 0 && (
          <div className="mt-3 flex flex-wrap gap-1.5">
            {draft.choices
              .filter((c) => c !== '…')
              .slice(0, 12)
              .map((c) => (
                <Button key={c} size="sm" onClick={() => onAnswer(c)} title={c.startsWith('/') ? c : undefined}>
                  {c.startsWith('/') ? screenName(c) : c}
                </Button>
              ))}
          </div>
        )}
      </motion.div>
    )
  }

  return (
    <motion.div initial={{ opacity: 0, y: -4, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.3, ease: EASE }} className={`${CARD} mt-3 max-w-[640px] overflow-hidden`}>
      <div className="flex flex-col gap-4 p-4">
        <Reading items={draft.reading} />
        <div className="min-w-0">
          <div className="text-xs text-fg-4">Opens</div>
          <div className="truncate font-mono text-md text-fg-1">{draft.destination?.replace(/^https?:\/\//, '')}</div>
        </div>

        {appLink && (
          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-3">
              <span className="text-sm text-fg-3">{preview ? 'Preview, copied from the page' : previewMsg ? 'No preview' : 'Reading the page…'}</span>
              {preview && <Switch checked={usePreview} onChange={(e) => setUsePreview(e.target.checked)} aria-label="Use this preview" />}
            </div>
            {preview && (
              <motion.div initial={{ opacity: 0 }} animate={{ opacity: usePreview ? 1 : 0.45 }} transition={{ duration: 0.2 }}>
                <PreviewCard p={preview} />
              </motion.div>
            )}
            {previewMsg && <p className="text-sm text-pretty text-fg-3">{previewMsg}</p>}
            {!preview && !previewMsg && <div className="h-[84px] animate-pulse rounded-[10px] bg-[var(--neutral-2)]" aria-hidden />}
          </div>
        )}

        {draft.whatsapp && (
          <label className="flex flex-col gap-1.5">
            <span className="flex items-center gap-1.5 text-sm text-fg-3">
              <svg viewBox="0 0 24 24" width={14} height={14} aria-hidden style={{ color: '#25D366' }}>
                <path d={siWhatsapp.path} fill="currentColor" />
              </svg>
              WhatsApp message{draft.to ? ` to +${draft.to}` : ''}
            </span>
            <textarea value={message} onChange={(e) => setMessage(e.target.value)} rows={2} maxLength={2000} className={AREA} />
          </label>
        )}
        {err && <FormError error={err} />}
      </div>
      <div className="flex items-center justify-end gap-2 border-t border-[var(--neutral-4)] px-4 py-3">
        <Button variant="ghost" onClick={onCancel}>
          Cancel
        </Button>
        <Button variant="primary" onClick={make} disabled={busy}>
          {busy ? 'Making…' : 'Make the link'}
        </Button>
      </div>
    </motion.div>
  )
}
