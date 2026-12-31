import { useState } from 'react'
import { Check, ChevronDown, Minus } from 'lucide-react'
import { Input } from '@platform/ui/components/controls'
import { Button } from '@platform/ui/components/primitives'
import { api, type ApiError } from '../../lib/api'
import { Dialog } from '../Dialog'
import { FormError } from '../ErrorNote'
import { LOOK, Poster } from './Poster'
import { BAND, SURFACE } from './Verdict'
import { type Compared, type Walk } from './types'

/* ─────────────────────────────────────────────────────────
 * THE OWNER'S SITE, WHOLE, AND BESIDE OTHERS
 *   every page   one square a page: read and fine, read and something
 *                wrong, not read yet. A few more are read after every
 *                check
 *   beside       the owner's homepage next to up to four they name:
 *                the same yes and no for each. No marks, no ranks
 * ───────────────────────────────────────────────────────── */

const WRONG: Record<string, (n: number) => string> = {
  broken: (n) => `${n} ${n === 1 ? 'page answers' : 'pages answer'} with an error`,
  unfinished: (n) => `${n} ${n === 1 ? 'page still shows' : 'pages still show'} text from a template`,
  hidden: (n) => `${n} ${n === 1 ? 'page is' : 'pages are'} hidden from search`,
  untitled: (n) => `${n} ${n === 1 ? 'page has' : 'pages have'} no title`,
  twins: (n) => `${n} pages share a title with another page`,
}

export function EveryPage({ walk, site }: { walk?: Walk; site: string }) {
  const [open, setOpen] = useState<string | null>(null)
  if (!walk || walk.known < 2) return null
  const bad = Math.min(walk.read, new Set(walk.found.flatMap((f) => f.pages)).size + walk.found.reduce((n, f) => n + Math.max(0, f.n - f.pages.length), 0))
  // past 400 pages one square stands for several, and the words say so
  const per = Math.max(1, Math.ceil(walk.known / 400))
  const [a, b, c] = [bad, walk.read - bad, walk.known - walk.read].map((n) => Math.ceil(n / per))
  return (
    <section aria-label="Every page" className={`${BAND} mt-6`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">Every page of your site</h2>
        <p className="mt-0.5 text-sm text-pretty text-fg-3">{walk.read < walk.known ? 'We read a few more after each check, slowly.' : 'All read. We go round again, a few a day.'}</p>
      </div>
      <div className={`${SURFACE} overflow-hidden`}>
        <Poster {...LOOK.found} className="m-1 grid gap-x-10 gap-y-5 rounded-[6px] p-5 md:grid-cols-[200px_minmax(0,1fr)] md:items-center">
          <p>
            <span className="block text-[40px] leading-[44px] font-semibold tracking-[-0.04em] tabular-nums">{walk.read.toLocaleString()}</span>
            <span className="text-md">of {walk.known.toLocaleString()} pages read</span>
          </p>
          <div>
            <div aria-hidden className="flex flex-wrap gap-[3px]">
              {Array.from({ length: a }, (_, i) => <span key={`a${i}`} className="size-[10px] rounded-[2.5px] bg-danger" />)}
              {Array.from({ length: b }, (_, i) => <span key={`b${i}`} className="size-[10px] rounded-[2.5px] bg-[var(--p-mark)]" />)}
              {Array.from({ length: c }, (_, i) => <span key={`c${i}`} className="size-[10px] rounded-[2.5px] shadow-[inset_0_0_0_1.25px_var(--p-rest)]" />)}
            </div>
            <p className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-sm">
              {bad > 0 && <Key className="bg-danger">Worth a look</Key>}
              <Key className="bg-[var(--p-mark)]">Read</Key>
              {c > 0 && <Key className="shadow-[inset_0_0_0_1.25px_var(--p-rest)]">Not yet</Key>}
              {per > 1 && <span>One square is {per} pages</span>}
            </p>
          </div>
        </Poster>
        {walk.found.length > 0 && (
          <ul className="divide-y divide-[var(--neutral-4)]">
            {walk.found.map((f) => (
              <li key={f.id}>
                <button type="button" aria-expanded={open === f.id} onClick={() => setOpen(open === f.id ? null : f.id)} className="flex min-h-11 w-full items-center justify-between gap-4 px-5 py-2.5 text-left text-md text-fg-1 transition-[background-color] duration-150 hover-fine:bg-[var(--neutral-2)]">
                  {WRONG[f.id]?.(f.n)}
                  <ChevronDown aria-hidden className={`size-4 shrink-0 text-fg-3 transition-transform duration-200 ${open === f.id ? 'rotate-180' : ''}`} />
                </button>
                {open === f.id && (
                  <div className="px-5 pb-4">
                    {f.id === 'hidden' && <p className="mb-2 text-sm text-pretty text-fg-3">Fine if you meant it. If not, take off the noindex tag.</p>}
                    <ul className="grid gap-x-8 text-sm sm:grid-cols-2">
                      {f.pages.map((p) => (
                        <li key={p} className="min-w-0">
                          <a href={site.replace(/\/$/, '') + p} target="_blank" rel="noopener noreferrer" className="block min-h-7 truncate leading-7 text-fg-2 hover-fine:text-fg-1 hover-fine:underline">
                            {p}
                          </a>
                        </li>
                      ))}
                      {f.n > f.pages.length && <li className="leading-7 text-fg-4">and {f.n - f.pages.length} more</li>}
                    </ul>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}

function Key({ className, children }: { className: string; children: string }) {
  return (
    <span className="flex items-center gap-1.5">
      <span aria-hidden className={`size-[10px] rounded-[2.5px] ${className}`} /> {children}
    </span>
  )
}

export const ROW: Record<string, [string, string]> = {
  what: ['Says what it is', 'say what they are in the first lines'],
  next: ['A clear next step', 'offer a clear next step'],
  price: ['Prices', 'show or link to prices'],
  vouch: ['Praise from customers', 'show praise from customers'],
  contact: ['A way to get in touch', 'offer a way to get in touch'],
  follow: ['A way to follow', 'offer a way to follow'],
  hours: ['Opening hours', 'show opening hours'],
  phone: ['A number to tap', 'have a number to tap'],
  address: ['Address', 'show an address'],
  returns: ['Delivery and returns', 'explain delivery and returns'],
  give: ['A way to give', 'ask for donations'],
  app: ['A link to get the app', 'link to the app stores'],
}

export function Beside({ compared: c, peers, projectId, canEdit, onChanged }: { compared?: Compared; peers: string[]; projectId: number; canEdit: boolean; onChanged: () => void }) {
  const [edit, setEdit] = useState(false)
  if (!peers.length || !c)
    return canEdit ? (
      <section aria-label="Compare with similar sites" className={`${BAND} mt-6`}>
        <div className={`${SURFACE} flex flex-wrap items-center gap-x-4 gap-y-3 px-5 py-4`}>
          <span aria-hidden className="flex size-10 items-center justify-center gap-[3px] rounded-[11px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            <span className="h-4 w-1.5 rounded-[2px] bg-fg-1" />
            <span className="h-4 w-1.5 rounded-[2px] bg-[var(--neutral-7)]" />
            <span className="h-4 w-1.5 rounded-[2px] bg-[var(--neutral-7)]" />
          </span>
          <div className="min-w-0 flex-1 basis-[220px]">
            <h2 className="text-md font-medium text-fg-1">{peers.length ? 'Reading the sites you named' : 'See your homepage beside similar ones'}</h2>
            <p className="text-sm text-pretty text-fg-3">{peers.length ? 'They show up here after the next check.' : 'Name up to four. We show what they have and you don’t.'}</p>
          </div>
          <Button onClick={() => setEdit(true)}>{peers.length ? 'Change sites' : 'Choose sites'}</Button>
        </div>
        <PeersDialog open={edit} peers={peers} projectId={projectId} onClose={() => setEdit(false)} onChanged={onChanged} />
      </section>
    ) : null
  const all = [c.you, ...c.peers]
  return (
    <section aria-label="Beside similar sites" className={`${BAND} mt-6`}>
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 pt-3 pb-2.5">
        <div className="min-w-0">
          <h2 className="text-md font-medium text-fg-1">Beside the sites you chose</h2>
          <p className="mt-0.5 text-sm text-pretty text-fg-3">Homepages only, read once a week. An empty ring means we didn&apos;t see it. Parts a script adds later can be missed.</p>
        </div>
        {canEdit && (
          <Button size="sm" onClick={() => setEdit(true)}>
            Change sites
          </Button>
        )}
      </div>
      <div className={`${SURFACE} overflow-hidden`}>
        {c.gaps.length > 0 && (
          <Poster {...LOOK.stayed} className="m-1 flex flex-col gap-1 rounded-[6px] px-5 py-4">
            {c.gaps.map((g) => (
              <p key={g.id} className="text-[19px] leading-[26px] font-medium tracking-[-0.015em] text-pretty">
                {g.n === g.of ? (g.of === 2 ? 'Both' : `All ${g.of}`) : `${g.n} of ${g.of}`} {ROW[g.id]?.[1]}. We didn&apos;t see that on yours.
              </p>
            ))}
          </Poster>
        )}
        <div className="overflow-x-auto">
          <table className="w-full table-fixed border-collapse text-md" style={{ minWidth: 132 + 94 * all.length }}>
            <thead>
              <tr>
                <th className="w-[132px] sm:w-[190px]" />
                {all.map((p, i) => (
                  <th key={p.host} scope="col" className={`px-1.5 pt-4 pb-2.5 text-center align-bottom text-[12px] leading-4 sm:text-sm ${i ? 'font-normal text-fg-3' : 'font-medium text-fg-1'}`}>
                    <span className="block break-words">{i ? <>{p.host.slice(0, p.host.lastIndexOf('.'))}<wbr />{p.host.slice(p.host.lastIndexOf('.'))}</> : 'You'}</span>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {c.rows.map((id) => (
                <tr key={id} className="border-t border-[var(--neutral-4)]">
                  <th scope="row" className="py-2.5 pr-2 pl-5 text-left font-normal text-fg-1">
                    {ROW[id]?.[0]}
                  </th>
                  {all.map((p, i) => (
                    <td key={p.host} className={`px-2 py-2.5 ${i ? '' : 'bg-[var(--neutral-2)]'}`}>
                      <Cell has={p.state === 'ok' ? p.has[id] : undefined} />
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {c.peers.some((p) => p.state !== 'ok') && (
          <p className="border-t border-[var(--neutral-4)] px-5 py-3 text-sm text-pretty text-fg-3">
            {c.peers
              .filter((p) => p.state !== 'ok')
              .map((p) => (p.state === 'refused' ? `${p.host} asks not to be read, so we don't.` : `We couldn't open ${p.host}.`))
              .join(' ')}
          </p>
        )}
      </div>
      <PeersDialog open={edit} peers={peers} projectId={projectId} onClose={() => setEdit(false)} onChanged={onChanged} />
    </section>
  )
}

export function Cell({ has }: { has?: boolean }) {
  return (
    <span className={`mx-auto flex size-6 items-center justify-center rounded-full [&_svg]:size-3.5 ${has ? 'bg-positive-soft text-positive-text' : has === false ? 'border-[1.5px] border-dashed border-[var(--neutral-7)]' : 'text-fg-4'}`}>
      {has ? <Check aria-hidden strokeWidth={3} /> : has === false ? null : <Minus aria-hidden strokeWidth={2} />}
      <span className="sr-only">{has ? 'Yes' : has === false ? 'Not seen on the homepage' : "Couldn't tell"}</span>
    </span>
  )
}

function PeersDialog({ open, peers, projectId, onClose, onChanged }: { open: boolean; peers: string[]; projectId: number; onClose: () => void; onChanged: () => void }) {
  const [list, setList] = useState<string[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const v = list ?? [0, 1, 2, 3].map((i) => peers[i] ?? '')
  const close = () => (onClose(), setTimeout(() => (setList(null), setErr(null)), 200))
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${projectId}/diagnosis/site`, { peers: v.map((x) => x.trim()).filter(Boolean) })
      onChanged()
      close()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      onClose={close}
      title="Sites to compare with"
      help="Ones your visitors would also look at. We read only their homepage."
      footer={
        <>
          <Button onClick={close}>Cancel</Button>
          <Button variant="primary" type="submit" form="peers" disabled={busy}>
            {busy ? 'Saving' : 'Save and check'}
          </Button>
        </>
      }
    >
      <form id="peers" className="flex flex-col gap-2.5" onSubmit={(e) => (e.preventDefault(), save())}>
        {v.map((x, i) => (
          <Input key={i} inputSize="lg" aria-label={`Site ${i + 1}`} value={x} onChange={(e) => setList(v.map((y, n) => (n === i ? e.target.value : y)))} placeholder={i === 0 ? 'example.com' : 'Another one, if you like'} inputMode="url" autoCapitalize="off" autoCorrect="off" spellCheck={false} autoComplete="off" />
        ))}
        <FormError error={err} />
      </form>
    </Dialog>
  )
}

