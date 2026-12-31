import { useEffect, useState } from 'react'
import { Eye, Plus, Search, Share, Trash2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Switch } from '@platform/ui/components/controls'
import { ActionMenu } from '@platform/ui/components/product'
import { del, patch, put, useResource, type ApiError, type Project } from '../../lib/api'
import { usePhone, Dialog } from '../Dialog'
import { EmptyState } from '../EmptyState'
import { ErrorNote, FormError } from '../ErrorNote'
import { Panel, Pill, Setting } from '../SettingsKit'
import { openCard } from './open'
import { Done, type MadeCard } from './ShareCard'

/* Settings › Shared cards: what is out there, how often its page was opened, and taking one back.
 * The switch stops new ones for the whole site; cards already out stay until they are removed. */

const when = (iso: string) => new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric' }).format(new Date(iso))

export function SharedCards({ project, onChanged }: { project: Project; onChanged: () => void }) {
  const root = `/api/projects/${project.id}/share-cards`
  const r = useResource<{ cards: MadeCard[]; on: boolean }>(project.role === 'admin' ? root : null)
  const phone = usePhone()
  const [again, setAgain] = useState<MadeCard | null>(null)
  const [going, setGoing] = useState<MadeCard | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    addEventListener('clearlook:card-made', r.reload)
    return () => removeEventListener('clearlook:card-made', r.reload)
  }, [r.reload])
  const act = async (f: () => Promise<unknown>) => {
    setBusy(true)
    setErr(null)
    try {
      await f()
      setGoing(null)
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  if (project.role !== 'admin')
    return (
      <div className="mt-6">
        <EmptyState size="inline" art="invite" title="For owners and admins" body="They can turn this site’s numbers into pictures to post." />
      </div>
    )
  if (r.error) return <div className="mt-6"><ErrorNote error={r.error} onRetry={r.reload} /></div>
  if (!r.data) return null
  const { cards, on } = r.data
  return (
    <>
      <Panel>
        <Setting title="Share cards" help="Owners and admins can turn this site’s numbers into pictures to post.">
          <Switch checked={on} disabled={busy} aria-label="Share cards" onChange={(e) => { const v = e.target.checked; act(() => put(`${root}/switch`, { on: v })).then(onChanged) }} />
        </Setting>
      </Panel>
      <FormError error={going ? null : err} className="mt-3" />
      {!cards.length ? (
        <div className="mt-6">
          <EmptyState size="inline" art="invite" title="No cards yet" body="Make one from any number, or start here.">
            {on && <Button size="sm" leading={<Plus />} onClick={() => openCard()}>Make a card</Button>}
          </EmptyState>
        </div>
      ) : (
        <Panel title={<span className="flex items-center justify-between gap-3">Cards you made{on && <Button size="sm" leading={<Plus />} onClick={() => openCard()}>Make a card</Button>}</span>}>
          {cards.map((c) => (
            <div key={c.code} className="flex items-center gap-4 px-5 py-3.5 max-sm:px-4">
              <button type="button" onClick={() => setAgain(c)} aria-label={`Share ${c.title}, ${c.period} again`} className="press flex size-14 shrink-0 items-center justify-center overflow-hidden rounded-[9px] bg-[var(--neutral-3)]">
                <img src={`${c.image}?size=square`} alt="" loading="lazy" width={56} height={56} className="size-full outline-1 -outline-offset-1 outline-black/10 dark:outline-white/10" />
              </button>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="truncate text-md font-medium text-fg-1">{c.title}</span>
                  <span className="tabular text-md text-fg-2">{c.main}</span>
                  {c.indexed && <Pill>In search</Pill>}
                </div>
                <div className="mt-0.5 truncate text-sm text-fg-3">{c.period} · {when(c.created_at)}{c.app && ` · Made by ${c.app}`}</div>
              </div>
              <span className="tabular shrink-0 text-sm text-fg-3 max-sm:hidden">{c.url ? `${c.views.toLocaleString()} ${c.views === 1 ? 'open' : 'opens'}` : 'No link'}</span>
              <ActionMenu
                label={`Actions for ${c.title}`}
                actions={[
                  { id: 'share', label: 'Share again', icon: <Share />, run: () => setAgain(c) },
                  ...(c.url
                    ? [
                        { id: 'open', label: 'Open its page', icon: <Eye />, run: () => void window.open(c.url, '_blank', 'noopener') },
                        { id: 'index', label: c.indexed ? 'Hide from search engines' : 'Let search engines list it', icon: <Search />, run: () => void act(() => patch(`${root}/${c.code}`, { indexed: !c.indexed })) },
                      ]
                    : []),
                  { id: 'remove', label: 'Remove', icon: <Trash2 />, danger: true, run: () => (setErr(null), setGoing(c)) },
                ]}
              />
            </div>
          ))}
        </Panel>
      )}
      {again && <Done key={again.code} open card={again} root={root} phone={phone} onClose={() => setAgain(null)} />}
      <Dialog
        open={!!going}
        title="Remove this card?"
        help="Its page and picture stop working at once. Copies already posted or saved by apps and people may stay up."
        tone="danger"
        onClose={() => setGoing(null)}
        footer={
          <>
            <Button variant="ghost" onClick={() => setGoing(null)}>Cancel</Button>
            <Button variant="danger" disabled={busy} onClick={() => going && act(() => del(`${root}/${going.code}`))}>Remove</Button>
          </>
        }
      >
        <FormError error={err} />
      </Dialog>
    </>
  )
}
