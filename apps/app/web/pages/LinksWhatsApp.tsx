import { useState, type ReactNode } from 'react'
import { ChevronRight, Pencil, Plus } from 'lucide-react'
import { Button, IconButton } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, CopyMark, useCopy } from '@platform/ui/components/product'
import { api, del, put, useResource, type ApiError, type Project } from '../lib/api'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { FormCard, Row } from '../components/Profile'
import { TEMPLATE_LOGOS } from '../components/TemplateLogos'
import { rowIcon } from '../components/SourceIcon'

/* ─────────────────────────────────────────────────────────
 * WHATSAPP CODES (see who visits, phase 3)
 *   setup    your number and the message people send, once
 *   strip    taps → chats → sales over the last 30 days
 *   codes    one row per place you post the link: its code (IG1),
 *            the short link to copy, taps, chats you marked, and
 *            the money its sales brought
 * Each link opens WhatsApp with your message and "(ref IG1)", so
 * the chat itself says which post it came from. Mark a chat when
 * you answer one; a sale goes to Revenue under the code, so the
 * Revenue page credits the same place.
 * ───────────────────────────────────────────────────────── */

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL = 'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const BAND = 'rounded-[10px] bg-[var(--neutral-3)] p-[3px]'

type Code = { link_id: string; code: string; place: string; source: string; campaign: string; short_url: string; clicks: number; chats: number }
type Data = { setup: { number: string; message: string } | null; codes: Code[]; days: number }

/** places people post a WhatsApp link; the prefix starts the code, the source is what Revenue credits */
const PLACES: { place: string; source: string; prefix: string; logo: string }[] = [
  { place: 'Instagram bio', source: 'Instagram', prefix: 'IG', logo: 'instagram' },
  { place: 'Instagram story', source: 'Instagram', prefix: 'IS', logo: 'instagram_story' },
  { place: 'TikTok bio', source: 'TikTok', prefix: 'TT', logo: 'tiktok' },
  { place: 'Facebook', source: 'Facebook', prefix: 'FB', logo: 'facebook_ad' },
  { place: 'X post', source: 'X', prefix: 'X', logo: 'x' },
  { place: 'WhatsApp status', source: 'WhatsApp', prefix: 'WS', logo: 'whatsapp' },
  { place: 'YouTube', source: 'YouTube', prefix: 'YT', logo: 'youtube' },
  { place: 'Flyer or poster', source: 'Print', prefix: 'FL', logo: 'flyer' },
]
const logoFor = (c: Code) => {
  const p = PLACES.find((x) => x.place === c.place)
  return p ? TEMPLATE_LOGOS[p.logo] : rowIcon('source', c.source)
}

export function WhatsAppTab({ project }: { project: Project }) {
  const base = `/api/projects/${project.id}/whatsapp`
  const r = useResource<Data>(base)
  const money = useResource<{ currency: string; campaigns: Record<string, number> }>(r.data?.codes.length ? `/api/projects/${project.id}/revenue/campaigns` : null)
  const canEdit = project.role !== 'viewer'
  const [data, setData] = useState<Data | null>(null)
  const d = data ?? r.data
  const [editing, setEditing] = useState(false)
  const [adding, setAdding] = useState(false)
  const [selling, setSelling] = useState<Code | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const run = async (fn: () => Promise<Data>) => {
    setErr(null)
    try {
      setData(await fn())
    } catch (e) {
      setErr(e as ApiError)
    }
  }

  if (r.error && !r.data)
    return (
      <div className={`${COLUMN} pt-6`}>
        <ErrorNote error={r.error} onRetry={r.reload} />
      </div>
    )
  if (!d)
    return (
      <div className={`${COLUMN} pt-6`}>
        <Loading label="Loading WhatsApp codes" />
      </div>
    )

  if (!d.setup || editing) {
    return (
      <div className={COLUMN}>
        <div className="max-w-[640px] pt-6">
          <SetupForm
            initial={d.setup}
            canEdit={canEdit}
            onCancel={d.setup ? () => setEditing(false) : undefined}
            onSave={async (s) => {
              setData(await put<Data>(base, s))
              setEditing(false)
            }}
          />
        </div>
      </div>
    )
  }

  const cur = money.data?.currency
  const earned = (c: Code) => money.data?.campaigns[c.campaign.toLowerCase()] ?? 0
  const cash = (v: number) => {
    if (!cur || v <= 0) return '–'
    try {
      return new Intl.NumberFormat(undefined, { style: 'currency', currency: cur, currencyDisplay: 'narrowSymbol', notation: v >= 10000 ? 'compact' : 'standard', maximumFractionDigits: v >= 10000 ? 1 : 0 }).format(v)
    } catch {
      return Math.round(v).toLocaleString()
    }
  }
  const taps = d.codes.reduce((a, c) => a + c.clicks, 0)
  const chats = d.codes.reduce((a, c) => a + c.chats, 0)
  const sales = d.codes.reduce((a, c) => a + earned(c), 0)

  return (
    <div className={`${COLUMN} flex flex-col gap-4 pt-6`}>
      <div className={BAND}>
        <div className={`grid grid-cols-3 rounded-[7px] ${PANEL}`}>
          {[
            ['Taps', taps.toLocaleString()],
            ['Chats', chats.toLocaleString()],
            ['Sales', cash(sales)],
          ].map(([k, v], i) => (
            <div key={k} className="relative px-4 py-3 sm:px-5">
              {i > 0 && <ChevronRight aria-hidden className="absolute top-1/2 -left-2 size-4 -translate-y-1/2 text-fg-4" />}
              <div className="text-sm text-fg-3">{k}</div>
              <div className="tabular mt-0.5 text-[22px] leading-7 font-medium tracking-[-0.02em] text-fg-1">{v}</div>
            </div>
          ))}
        </div>
        <p className="px-3 pt-2 pb-1.5 text-xs text-fg-4">Last {d.days} days. Taps are counted for you; mark a chat when you answer one.</p>
      </div>

      <section aria-label="Your codes" className={`${BAND} pt-0`}>
        <header className="flex min-h-11 items-center gap-3 pr-2 pl-[12px]">
          <h2 className="text-sm font-medium text-fg-2">Where you post it</h2>
          <span className="flex-1" />
          {canEdit && (
            <button type="button" onClick={() => setEditing(true)} className="hidden items-center gap-1.5 truncate text-sm text-fg-3 transition-colors duration-150 hover-fine:text-fg-1 sm:flex" title="Change the number or message">
              <Pencil aria-hidden className="size-3.5" />
              <span className="tabular">{d.setup.number}</span>
            </button>
          )}
          {canEdit && (
            <Button size="sm" leading={<Plus />} onClick={() => setAdding(true)}>
              Add a place
            </Button>
          )}
        </header>
        <div className={`overflow-hidden rounded-[7px] ${PANEL}`}>
          {d.codes.length === 0 ? (
            <EmptyState art="invite" title="No places yet" body="Add the first place you post your WhatsApp link, like your Instagram bio." />
          ) : (
            <>
              <div className="hidden h-9 items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 text-xs text-fg-4 md:flex">
                <span className="flex-1">Place</span>
                <span className="w-[190px]">Link</span>
                <span className="w-[56px] text-right">Taps</span>
                <span className="w-[84px] text-right">Chats</span>
                <span className="w-[84px] text-right">Sales</span>
                <span className="w-8" />
              </div>
              <ul>
                {d.codes.map((c) => (
                  <CodeRow
                    key={c.link_id}
                    c={c}
                    logo={logoFor(c)}
                    sales={cash(earned(c))}
                    canEdit={canEdit}
                    onChat={() => run(() => api<Data>(`${base}/codes/${c.link_id}/chats`, {}))}
                    onUndo={() => run(() => del<Data>(`${base}/codes/${c.link_id}/chats/last`))}
                    onSale={() => setSelling(c)}
                    onRemove={() => run(() => del<Data>(`${base}/codes/${c.link_id}`))}
                  />
                ))}
              </ul>
            </>
          )}
        </div>
      </section>
      <FormError error={err} />

      <AddPlace
        open={adding}
        onClose={() => setAdding(false)}
        onAdd={async (p) => {
          setData(await api<Data>(`${base}/codes`, p))
          setAdding(false)
          money.reload()
        }}
      />
      <AddSale
        code={selling}
        currency={cur ?? ''}
        onClose={() => setSelling(null)}
        onSave={async (amount, currency) => {
          await api(`/api/projects/${project.id}/revenue/manual`, { amount, currency, source: selling!.source, note: selling!.campaign })
          setSelling(null)
          money.reload()
        }}
      />
    </div>
  )
}

function CodeRow({ c, logo, sales, canEdit, onChat, onUndo, onSale, onRemove }: { c: Code; logo: ReactNode; sales: string; canEdit: boolean; onChat: () => void; onUndo: () => void; onSale: () => void; onRemove: () => void }) {
  const { done: copied, copy: copyText } = useCopy()
  const bare = c.short_url.replace(/^https?:\/\//, '')
  const copy = () => void copyText(c.short_url)
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-0 md:h-[52px] md:flex-nowrap md:py-0">
      <span className="flex min-w-0 flex-1 items-center gap-2.5">
        <span aria-hidden className="flex size-5 shrink-0 items-center justify-center [&_svg]:size-5">
          {logo}
        </span>
        <span className="truncate text-md text-fg-1">{c.place}</span>
        <span className="shrink-0 rounded-[6px] bg-[var(--neutral-2)] px-1.5 py-0.5 font-mono text-xs text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{c.code}</span>
      </span>
      <button type="button" onClick={copy} title="Copy the link" aria-label={copied ? 'Copied' : `Copy the link ${bare}`} className="group flex w-full min-w-0 items-center gap-1.5 text-left font-mono text-xs text-fg-3 hover-fine:text-fg-1 md:w-[190px]">
        <span className="truncate">{bare}</span>
        <CopyMark done={copied} className={`size-3.5 ${copied ? '' : 'opacity-60 group-hover:opacity-100'}`} />
      </button>
      <span className="tabular w-[56px] text-right text-md text-fg-2 max-md:w-auto max-md:text-left">
        <span className="text-fg-4 md:hidden">Taps </span>
        {c.clicks.toLocaleString()}
      </span>
      <span className="flex w-[84px] items-center justify-end gap-1 max-md:w-auto">
        <span className="tabular text-md text-fg-2">
          <span className="text-fg-4 md:hidden">Chats </span>
          {c.chats.toLocaleString()}
        </span>
        {canEdit && (
          <IconButton label={`I answered a chat from ${c.code}`} size="sm" onClick={onChat}>
            <Plus />
          </IconButton>
        )}
      </span>
      <span className={`tabular w-[84px] text-right text-md max-md:w-auto ${sales === '–' ? 'text-fg-4' : 'text-fg-1'}`}>
        <span className="text-fg-4 md:hidden">Sales </span>
        {sales}
      </span>
      <span className="flex w-8 justify-end">
        {canEdit && (
          <ActionMenu
            label={`More for ${c.code}`}
            actions={[
              { id: 'sale', label: 'Add a sale', run: onSale },
              { id: 'copy', label: 'Copy the link', run: copy },
              ...(c.chats > 0 ? [{ id: 'undo', label: 'Undo the last chat', run: onUndo }] : []),
              { id: 'remove', label: 'Remove this place', run: onRemove, danger: true },
            ]}
          />
        )}
      </span>
    </li>
  )
}

function SetupForm({ initial, canEdit, onSave, onCancel }: { initial: Data['setup']; canEdit: boolean; onSave: (s: { number: string; message: string }) => Promise<void>; onCancel?: () => void }) {
  const [number, setNumber] = useState(initial?.number ?? '')
  const [message, setMessage] = useState(initial?.message ?? 'Hi, I want to order')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await onSave({ number, message })
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="flex flex-col gap-4">
      {!initial && (
        <div>
          <h2 className="text-lg font-medium text-fg-1">See which post brings your WhatsApp chats</h2>
          <p className="mt-1 text-md text-pretty text-fg-3">You get one link per place you post. Each opens WhatsApp with your message and a short code like (ref IG1), so every chat tells you where it came from.</p>
        </div>
      )}
      <FormCard>
        <Row title="Your WhatsApp number" help="With the country code.">
          <Input value={number} onChange={(e) => setNumber(e.target.value)} placeholder="+1 555 0100" inputMode="tel" className="w-full sm:w-64" disabled={!canEdit} autoFocus />
        </Row>
        <Row stack title="The message people send" help="The code is added at the end for you.">
          <Input value={message} onChange={(e) => setMessage(e.target.value)} placeholder="Hi, I want to order" disabled={!canEdit} />
          <p className="rounded-[8px] bg-[var(--neutral-2)] px-3 py-2 text-sm text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            {message.trim() || 'Hi'} <span className="font-mono text-fg-4">(ref IG1)</span>
          </p>
        </Row>
      </FormCard>
      <FormError error={err} />
      {canEdit && (
        <div className="flex justify-end gap-2">
          {onCancel && <Button onClick={onCancel}>Cancel</Button>}
          <Button variant="primary" disabled={busy || number.replace(/\D/g, '').length < 7} onClick={save}>
            {initial ? 'Save' : 'Continue'}
          </Button>
        </div>
      )}
    </div>
  )
}

function AddPlace({ open, onClose, onAdd }: { open: boolean; onClose: () => void; onAdd: (p: { place: string; source: string; prefix?: string }) => Promise<void> }) {
  const [own, setOwn] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const add = async (p: { place: string; source: string; prefix?: string }) => {
    setErr(null)
    try {
      await onAdd(p)
      setOwn('')
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Dialog open={open} title="Add a place" help="You get a new link with its own code." onClose={onClose} footer={<Button onClick={onClose}>Done</Button>}>
      <div className="flex flex-col gap-4">
        <ul className="grid grid-cols-1 gap-1 sm:grid-cols-2">
          {PLACES.map((p) => (
            <li key={p.place}>
              <button type="button" onClick={() => add(p)} className="flex h-10 w-full items-center gap-2.5 rounded-[8px] px-2.5 text-left text-md text-fg-1 transition-colors duration-150 hover-fine:bg-surface">
                <span aria-hidden className="flex size-5 items-center justify-center [&_svg]:size-5">
                  {TEMPLATE_LOGOS[p.logo]}
                </span>
                <span className="flex-1 truncate">{p.place}</span>
              </button>
            </li>
          ))}
        </ul>
        <Field label="Somewhere else">
          <div className="flex gap-2">
            <Input value={own} onChange={(e) => setOwn(e.target.value)} placeholder="Market stall banner" className="min-w-0 flex-1" onKeyDown={(e) => e.key === 'Enter' && own.trim() && add({ place: own.trim(), source: own.trim() })} />
            <Button disabled={!own.trim()} onClick={() => add({ place: own.trim(), source: own.trim() })}>
              Add
            </Button>
          </div>
        </Field>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

function AddSale({ code, currency, onClose, onSave }: { code: Code | null; currency: string; onClose: () => void; onSave: (amount: number, currency: string) => Promise<void> }) {
  const [amount, setAmount] = useState('')
  const [cur, setCur] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const c = (cur || currency || 'NGN').toUpperCase()
  const n = Number(amount.replace(/[^\d.]/g, ''))
  const save = async () => {
    setErr(null)
    try {
      await onSave(n, c)
      setAmount('')
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Dialog
      open={!!code}
      title={code ? `A sale from ${code.place}` : ''}
      help={code ? `Counted under ${code.code} here and under ${code.source} on Revenue.` : undefined}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={!(n > 0) || c.length !== 3} onClick={save}>
            Add the sale
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <div className="flex gap-2">
          <Field label="Amount">
            <Input value={amount} onChange={(e) => setAmount(e.target.value)} inputMode="decimal" placeholder="25000" autoFocus />
          </Field>
          <Field label="Currency">
            <Input value={cur || currency} onChange={(e) => setCur(e.target.value.slice(0, 3))} placeholder="NGN" className="w-24 uppercase" />
          </Field>
        </div>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}
