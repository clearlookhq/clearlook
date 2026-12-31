import { useState } from 'react'
import { Button, Spinner } from '@platform/ui/components/primitives'
import { CopyButton } from '@platform/ui/components/product'
import { api, type ApiError } from '../../lib/api'
import { FormError } from '../ErrorNote'
import type { From, Issue } from './types'

/* ─────────────────────────────────────────────────────────
 * WORDS THEY COULD USE
 *   own      a sentence of theirs from elsewhere on the site, as it is
 *   draft    signed in, when they press: up to two lines by the server's
 *            AI, marked as drafts. Words the site doesn't use yet are
 *            named, so they check them (internal/diagnosis/draft.go)
 * ───────────────────────────────────────────────────────── */

type Draft = { text: string; new: string[] }

function Line({ text, note }: { text: string; note: string }) {
  return (
    <li className="flex items-center gap-3 rounded-[10px] bg-[var(--neutral-2)] py-3 pr-2.5 pl-4">
      <span className="min-w-0 flex-1">
        <span className="block text-lg leading-6 font-medium tracking-[-0.01em] text-pretty break-words text-fg-1">{text}</span>
        <span className="mt-0.5 block text-sm text-pretty text-fg-3">{note}</span>
      </span>
      <CopyButton size="sm" text={text} />
    </li>
  )
}

export function Words({ issue, projectId, canDraft }: { issue: Issue; projectId: From; canDraft: boolean }) {
  const [drafts, setDrafts] = useState<Draft[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const own = issue.own ?? []
  const at = issue.pages?.[0]
  const made = issue.id === 'C1' && at ? `Drafts for ${at}, for you to edit` : 'Drafts, for you to edit'
  if (!own.length && !canDraft) return null
  const write = async () => {
    setBusy(true)
    setErr(null)
    try {
      setDrafts((await api<{ drafts: Draft[] }>(`/api/projects/${projectId}/diagnosis/issues/${issue.id}/draft`, {})).drafts)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className="border-t border-[var(--neutral-4)] py-4">
      <div className="flex min-h-8 items-center justify-between gap-3">
        <h4 className="text-sm text-fg-3">{own.length ? 'You already say it better here' : drafts?.length ? made : 'Words you could use'}</h4>
        {canDraft && !drafts?.length && (
          <Button size="sm" onClick={write} disabled={busy} leading={busy ? <Spinner size={12} /> : undefined}>
            {busy ? 'Writing' : 'Write a draft'}
          </Button>
        )}
      </div>
      {own.length > 0 && (
        <ul className="mt-2 grid gap-1.5">
          {own.map((o) => (
            <Line key={o.text} text={o.text} note={o.from === 'description' ? `The description of ${o.path === '/' ? 'your homepage, which visitors never see' : o.path}` : `On ${o.path}`} />
          ))}
        </ul>
      )}
      {drafts && drafts.length > 0 && (
        <>
          {own.length > 0 && <h4 className="mt-4 text-sm text-fg-3">{made}</h4>}
          <ul className="mt-2 grid gap-1.5">
            {drafts.map((d) => (
              <Line key={d.text} text={d.text} note={d.new.length ? `New on your site, so check: ${d.new.join(', ')}` : 'Only words your site already uses'} />
            ))}
          </ul>
        </>
      )}
      {drafts?.length === 0 && <p role="status" className="mt-1.5 text-md text-pretty text-fg-2">Your site doesn&apos;t say enough for us to write one without making things up.</p>}
      <FormError error={err} />
    </section>
  )
}
