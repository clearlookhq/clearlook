import { motion } from 'motion/react'
import { SendToAgent } from '../components/SendToAgent'
import { useEffect, useState } from 'react'
import { Check, Copy, CreditCard, Download } from 'lucide-react'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, ApiError, put, useResource, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { Dialog, Field, RadioCard } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { Loading } from '../components/Loading'
import { FormError } from '../components/ErrorNote'

/* ─────────────────────────────────────────────────────────
 * REVENUE (revenue PRD 3)
 *   top      four tiles: confirmed revenue, customers, revenue per
 *            visitor, and (grey) seen on page, not yet confirmed
 *   switch   Found you (first touch, default) | Closed the sale
 *   table    one row per source, sorted by money; provider chips
 *            filter the page; Unknown explained, never "Direct";
 *            sources that sent visitors but no sales under a rule
 *   setup    one question: "Do you already use a Paystack webhook?"
 *            no  → our address + the whsec_ signing secret
 *            yes → a forward line with a key that only records revenue
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

type Row = {
  source: string
  visitors: number
  customers: number
  payments: number
  revenue: number
  renewals: number
  refunded: number
  churned: number
  said: Record<string, number>
  revenue_per_visitor: number | null
  conversion: number | null
  paid_via: Record<string, number>
  top_campaign: string
  top_page: string
}
type Report = {
  currency: string
  currencies: string[]
  model: 'first' | 'last'
  revenue: number
  customers: number
  visitors: number
  revenue_per_visitor: number | null
  seen: number
  seen_count: number
  providers: string[]
  sources: Row[]
  no_sales: Row[]
  connected: boolean
  any_payment: boolean
  answers: number
}
type Connection = { provider: string; mode: 'test' | 'live'; webhook_url: string; forward_url: string; secret_set: boolean; forward_set: boolean; last_event_at: string }

const PROVIDER: Record<string, string> = { paystack: 'Paystack', stripe: 'Stripe', manual: 'Manual', lemonsqueezy: 'Lemon Squeezy', paddle: 'Paddle', polar: 'Polar', flutterwave: 'Flutterwave' }
const RANGES = [
  { id: '7', label: 'Last 7 days' },
  { id: '30', label: 'Last 30 days' },
  { id: '90', label: 'Last 90 days' },
  { id: '365', label: 'Last 12 months' },
] as const

const day = (d: Date) => d.toISOString().slice(0, 10)
const fmt = (v: number, cur: string, small = false) => {
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: cur, currencyDisplay: 'narrowSymbol', maximumFractionDigits: small && v < 100 ? 2 : 0 }).format(v)
  } catch {
    return `${cur} ${Math.round(v).toLocaleString()}`
  }
}
const pct = (v: number) => `${(v * 100).toFixed(v < 0.1 ? 1 : 0)}%`

export function RevenuePage({ project }: { project: Project }) {
  const { search } = useLocation()
  const qs = new URLSearchParams(search)
  const model = qs.get('model') === 'last' ? 'last' : 'first'
  const range = (RANGES.find((r) => r.id === qs.get('range'))?.id ?? '30') as (typeof RANGES)[number]['id']
  const provider = qs.get('provider') ?? ''
  const gross = qs.get('gross') === '1'
  const test = qs.get('mode') === 'test'
  const [setup, setSetup] = useState(false)
  const [sale, setSale] = useState(false)
  const to = new Date()
  const from = new Date(to.getTime() - Number(range) * 864e5)
  const params = new URLSearchParams({ from: day(from), to: day(to), model, ...(provider ? { provider } : {}), ...(gross ? { gross: '1' } : {}), ...(test ? { mode: 'test' } : {}) })
  const r = useResource<Report>(`/api/projects/${project.id}/revenue/report?${params}`)
  const rep = r.data
  const admin = project.role === 'admin'

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-end justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Revenue</h1>
          <p className="mt-0.5 text-md text-fg-3">Which sources and posts bring paying customers.</p>
        </div>
        <div className="flex flex-col items-end gap-1">
          <IconToggle
            value={model}
            onChange={(v) => setParams({ model: v === 'first' ? null : v })}
            items={[
              { id: 'first', label: 'Found you' },
              { id: 'last', label: 'Closed the sale' },
            ]}
          />
        </div>
      </header>
      <p className={`${COLUMN} pt-2 text-right text-sm text-fg-4`}>{model === 'first' ? 'Credit goes to where each customer first came from.' : 'Credit goes to the last source before each payment.'}</p>

      <div className={`${COLUMN} flex flex-wrap items-center gap-2 pt-4`}>
        <PillSelect label="Range" value={range} options={RANGES.map((x) => ({ id: x.id, label: x.label }))} onChange={(v) => setParams({ range: v === '30' ? null : v })} />
        {rep && rep.providers.length > 1 && (
          <PillSelect label="Paid via" value={provider || 'all'} options={[{ id: 'all', label: 'Every provider' }, ...rep.providers.map((p) => ({ id: p, label: PROVIDER[p] ?? p }))]} onChange={(v) => setParams({ provider: v === 'all' ? null : v })} />
        )}
        <IconToggle
          value={gross ? 'gross' : 'net'}
          onChange={(v) => setParams({ gross: v === 'gross' ? '1' : null })}
          items={[
            { id: 'net', label: 'After refunds' },
            { id: 'gross', label: 'Before refunds' },
          ]}
        />
        <IconToggle value={test ? 'test' : 'live'} onChange={(v) => setParams({ mode: v === 'test' ? 'test' : null })} items={[{ id: 'live', label: 'Live' }, { id: 'test', label: 'Test' }]} />
        <span className="flex-1" />
        {rep?.any_payment && (
          <a href={`/api/projects/${project.id}/revenue/payments.csv?${params}`} download className={buttonClass({ variant: 'ghost' })}>
            <Download className="size-4" aria-hidden /> CSV
          </a>
        )}
        {project.role !== 'viewer' && (
          <Button variant="ghost" onClick={() => setSale(true)}>
            Add a sale
          </Button>
        )}
        {admin && (
          <Button variant="secondary" onClick={() => setSetup(true)}>
            <CreditCard className="size-4" aria-hidden /> {rep?.connected ? 'Payment setup' : 'Connect payments'}
          </Button>
        )}
      </div>

      <div className={`${COLUMN} pt-5`}>
        {r.error && !rep && (
          <EmptyState art="error500" title="Revenue could not load" body={r.error.message}>
            <Button onClick={r.reload}>Try again</Button>
          </EmptyState>
        )}
        {r.loading && !rep && !r.error && <Loading label="Loading revenue" />}
        {rep && !rep.any_payment && <FirstSteps connected={rep.connected} onSetup={admin ? () => setSetup(true) : undefined} agent={project.role !== 'viewer' ? project.id : undefined} />}
        {rep && rep.any_payment && <Body rep={rep} provider={provider} projectId={project.id} query={params.toString()} admin={admin} />}
      </div>
      {setup && <Setup project={project} onClose={() => (setSetup(false), r.reload())} />}
      {sale && <AddSale project={project} currency={rep?.currency ?? 'NGN'} onClose={() => (setSale(false), r.reload())} />}
    </div>
  )
}

function Tiles({ rep }: { rep: Report }) {
  const cur = rep.currency
  const tiles = [
    { label: 'Revenue', value: fmt(rep.revenue, cur) },
    { label: 'Customers', value: rep.customers.toLocaleString() },
    { label: 'Revenue per visitor', value: rep.revenue_per_visitor == null ? 'None yet' : fmt(rep.revenue_per_visitor, cur, true) },
  ]
  return (
    <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
      {tiles.map((t, i) => (
        <motion.div key={t.label} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: i * 0.05 }} className={`rounded-[12px] px-4 py-3.5 ${PANEL}`}>
          <p className="text-sm text-fg-3">{t.label}</p>
          <p className="tabular mt-1 text-2xl leading-8 font-medium tracking-[-0.01em] text-fg-1">{t.value}</p>
        </motion.div>
      ))}
      <motion.div initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: 0.15 }} className="rounded-[12px] bg-pressed px-4 py-3.5">
        <p className="text-sm text-fg-4">Seen on page, not yet confirmed</p>
        <p className="tabular mt-1 text-lg leading-8 text-fg-3">
          {fmt(rep.seen, cur)} <span className="text-sm text-fg-4">· {rep.seen_count}</span>
        </p>
      </motion.div>
    </div>
  )
}

/** the after-payment question (PRD 6): off by default, one switch, the answers editable */
function AskSwitch({ projectId, admin }: { projectId: number; admin: boolean }) {
  const r = useResource<{ on: boolean; options: string[]; question: string; defaults: string[] }>(`/api/projects/${projectId}/revenue/survey`)
  const [edit, setEdit] = useState(false)
  const [text, setText] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const save = async (on: boolean, options: string[]) => {
    setErr(null)
    try {
      await put(`/api/projects/${projectId}/revenue/survey`, { on, options })
      r.reload()
      return true
    } catch (e) {
      setErr(e as ApiError)
      return false
    }
  }
  if (!r.data) return null
  return (
    <div className={`flex flex-wrap items-center gap-3 rounded-[12px] px-4 py-3 ${PANEL}`}>
      <Switch size="sm" checked={r.data.on} disabled={!admin} onChange={(e) => save(e.target.checked, r.data!.options)} aria-label="Ask customers where they heard of you" />
      <span className="min-w-0 flex-1">
        <span className="block text-md text-fg-1">Ask customers where they heard of you</span>
        <span className="block text-sm text-pretty text-fg-3">One tap right after paying, once per customer. Answers show beside each source, never instead of it.</span>
      </span>
      {admin && (
        <Button variant="secondary" size="sm" onClick={() => (setText(r.data!.options.join('\n')), setEdit(true))}>
          Edit answers
        </Button>
      )}
      <FormError error={err} />
      {edit && (
        <Dialog
          open
          title="Answers to offer"
          help="One per line, up to 10. Buyers can also type their own; it's grouped for you."
          onClose={() => setEdit(false)}
          footer={
            <>
              <Button variant="ghost" onClick={() => setText(r.data!.defaults.join('\n'))}>
                Use the defaults
              </Button>
              <Button onClick={async () => (await save(r.data!.on, text.split('\n'))) && setEdit(false)}>Save</Button>
            </>
          }
        >
          <textarea value={text} onChange={(e) => setText(e.target.value)} rows={9} aria-label="Answers, one per line" className="w-full rounded-[10px] bg-pressed px-3 py-2 text-[16px] text-fg-1 outline-none sm:text-md" />
          <FormError error={err} />
        </Dialog>
      )}
    </div>
  )
}

function Body({ rep, provider, projectId, query, admin }: { rep: Report; provider: string; projectId: number; query: string; admin: boolean }) {
  const [open, setOpen] = useState<string | null>(null)
  const cur = rep.currency
  const unknown = rep.sources.find((s) => s.source === 'Unknown')?.revenue ?? 0
  const grid = 'grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 px-4 md:grid-cols-[minmax(0,1.4fr)_80px_120px_110px_90px_minmax(0,1.1fr)_minmax(0,1fr)]'
  return (
    <>
      <Tiles rep={rep} />
      <div className="mt-3">
        <AskSwitch projectId={projectId} admin={admin} />
      </div>
      {rep.currencies.length > 1 && <p className="mt-2 text-sm text-fg-4">Other currencies are shown in {cur} at each payment's day's rate.</p>}
      <div className={`mt-6 overflow-hidden rounded-[12px] ${PANEL}`}>
        <div className={`${grid} border-b border-[var(--neutral-5)] py-2.5 text-xs font-medium text-fg-4`}>
          <span>Source</span>
          <span className="hidden text-right md:block">Customers</span>
          <span className="text-right">Revenue</span>
          <span className="hidden text-right md:block">Per visitor</span>
          <span className="hidden text-right md:block">Conversion</span>
          <span className="hidden md:block">Paid via</span>
          <span className="hidden md:block">Top campaign or page</span>
        </div>
        {!rep.sources.length && <p className="px-4 py-6 text-md text-fg-3">No confirmed payments in this range{provider ? ` through ${PROVIDER[provider] ?? provider}` : ''}.</p>}
        {rep.sources.map((s, i) => (
          <motion.div key={s.source} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: Math.min(i, 12) * 0.04 }} className="border-b border-[var(--neutral-5)] py-3 last:border-b-0">
            <div className={`${grid} cursor-pointer`} role="button" tabIndex={0} onClick={() => setOpen(s.source)} onKeyDown={(e) => e.key === 'Enter' && setOpen(s.source)}>
              <span className="min-w-0">
                <span className="block truncate text-md text-fg-1">{s.source}</span>
                <span className="block truncate text-sm text-fg-4 md:hidden">
                  {s.customers} {s.customers === 1 ? 'customer' : 'customers'}
                </span>
              </span>
              <span className="tabular hidden text-right text-md text-fg-2 md:block">{s.customers}</span>
              <span className="tabular text-right text-md text-fg-1">
                {fmt(s.revenue, cur)}
                {s.renewals > 0 && <span className="block text-xs text-fg-4">{fmt(s.renewals, cur)} kept paying</span>}
                {s.churned > 0 && (
                  <span className="block text-xs text-fg-4">
                    {s.churned} stopped paying
                  </span>
                )}
              </span>
              <span className="tabular hidden text-right text-md text-fg-2 md:block">{s.revenue_per_visitor != null ? fmt(s.revenue_per_visitor, cur, true) : ''}</span>
              <span className="tabular hidden text-right text-md text-fg-2 md:block">{s.conversion != null ? pct(s.conversion) : ''}</span>
              <span className="hidden flex-wrap gap-1 md:flex">
                {Object.entries(s.paid_via).map(([p, n]) => (
                  <button key={p} onClick={(e) => (e.stopPropagation(), setParams({ provider: provider === p ? null : p }))} className="rounded-full bg-pressed px-2 py-0.5 text-xs text-fg-2 transition-colors duration-150 hover-fine:bg-hover">
                    {PROVIDER[p] ?? p} {n}
                  </button>
                ))}
              </span>
              <span className="hidden truncate text-sm text-fg-3 md:block">{s.top_campaign || s.top_page}</span>
            </div>
            {s.source === 'Unknown' && (
              <p className="px-4 pt-1.5 text-sm text-pretty text-fg-4">These sales had no source. They often come from WhatsApp, DMs or a friend. Share a Clearlook link there to see them.</p>
            )}
            {Object.keys(s.said ?? {}).length > 0 && (
              <p className="px-4 pt-1 text-sm text-fg-3">
                Customers said:{' '}
                {Object.entries(s.said)
                  .sort((a, b) => b[1] - a[1])
                  .slice(0, 3)
                  .map(([k, n]) => `${k}${n > 1 ? ` ×${n}` : ''}`)
                  .join(', ')}
              </p>
            )}
          </motion.div>
        ))}
      </div>
      {rep.revenue > 0 && unknown / rep.revenue > 0.3 && (
        <p className="mt-3 text-sm text-pretty text-fg-3">
          {Math.round((unknown / rep.revenue) * 100)}% of revenue has no source.{' '}
          <button onClick={() => navigate(`/p/${projectId}/links?tab=templates`)} className="text-fg-1 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:decoration-current">
            Share Clearlook links on WhatsApp and Instagram
          </button>{' '}
          to see which post sold.
        </p>
      )}
      {open && <SourceDrill projectId={projectId} source={open} query={query} currency={cur} onClose={() => setOpen(null)} />}
      {rep.no_sales.length > 0 && (
        <div className="mt-6">
          <p className="px-1 text-sm font-medium text-fg-3">Sent visitors, no sales yet</p>
          <ul className="mt-2 flex flex-wrap gap-2">
            {rep.no_sales.map((s) => (
              <li key={s.source} className="rounded-full bg-pressed px-3 py-1 text-sm text-fg-2">
                {s.source} <span className="tabular text-fg-4">{s.visitors.toLocaleString()}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  )
}

function FirstSteps({ connected, onSetup, agent }: { connected: boolean; onSetup?: () => void; agent?: number }) {
  const steps = [
    { title: 'Clearlook is installed', done: true, body: 'The script already notices Paystack payments on your pages.' },
    { title: 'Connect Paystack or Stripe', done: connected, body: 'So refunds, renewals and the exact amounts count.' },
    { title: 'Waiting for the first payment', done: false, body: 'A test mode payment works too.' },
  ]
  return (
    <div className={`rounded-[12px] px-6 py-6 ${PANEL}`}>
      <h2 className="text-lg leading-7 font-medium text-fg-1">See which posts make you money</h2>
      <ol className="mt-4 flex flex-col gap-3">
        {steps.map((s, i) => (
          <li key={s.title} className="flex gap-3">
            <span className={`mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-full text-xs ${s.done ? 'bg-[var(--orange-9,var(--accent-9))] text-white' : 'bg-pressed text-fg-3'}`}>{s.done ? <Check className="size-3.5" aria-hidden /> : i + 1}</span>
            <span>
              <span className="block text-md text-fg-1">{s.title}</span>
              <span className="block text-sm text-fg-3">{s.body}</span>
            </span>
          </li>
        ))}
      </ol>
      {onSetup && !connected && (
        <Button className="mt-5" onClick={onSetup}>
          Connect payments
        </Button>
      )}
      {agent && (
        <div className="mt-6 border-t border-[var(--neutral-5)] pt-5">
          <SendToAgent projectId={agent} feature="revenue" />
        </div>
      )}
    </div>
  )
}

function CopyLine({ text, label }: { text: string; label: string }) {
  const [done, setDone] = useState(false)
  return (
    <div className="flex items-center gap-2 rounded-[10px] bg-pressed py-1.5 pr-1.5 pl-3">
      <code className="min-w-0 flex-1 truncate font-mono text-[12px] text-fg-1">{text}</code>
      <Button
        variant="ghost"
        size="sm"
        aria-label={`Copy ${label}`}
        onClick={() => {
          navigator.clipboard?.writeText(text)
          setDone(true)
          setTimeout(() => setDone(false), 1500)
        }}
      >
        {done ? <Check className="size-4" aria-hidden /> : <Copy className="size-4" aria-hidden />}
      </Button>
    </div>
  )
}

/** one question decides the path (PRD 4.1); never asks for a Paystack secret key */
function Setup({ project, onClose }: { project: Project; onClose: () => void }) {
  const [prov, setProv] = useState<Prov>('paystack')
  return (
    <Dialog open title="Payment setup" help="Clearlook never asks for a secret or API key." onClose={onClose} width={560} footer={<Button variant="secondary" onClick={onClose}>Done</Button>}>
      <div className="mb-5">
        <PillSelect label="Provider" value={prov} onChange={(v) => setProv(v as Prov)} options={PROVIDERS.map((p) => ({ id: p.id, label: p.label }))} />
      </div>
      {prov === 'paystack' ? <PaystackSetup project={project} /> : prov === 'stripe' ? <StripeSetup project={project} /> : <OtherSetup key={prov} project={project} prov={prov} />}
    </Dialog>
  )
}

type Prov = 'paystack' | 'stripe' | 'lemonsqueezy' | 'paddle' | 'polar' | 'flutterwave'
const PROVIDERS: { id: Prov; label: string; where?: string; events?: string; placeholder?: string; meta?: string }[] = [
  { id: 'paystack', label: 'Paystack' },
  { id: 'stripe', label: 'Stripe' },
  { id: 'lemonsqueezy', label: 'Lemon Squeezy', where: 'Settings, Webhooks, add a webhook with a signing secret you choose.', events: 'order_created, order_refunded, subscription_payment_success, subscription_cancelled, subscription_payment_failed', meta: 'checkout[custom][clearlook_vid]' },
  { id: 'paddle', label: 'Paddle', where: 'Developer tools, Notifications, new destination. Copy its secret key (pdl_ntfset_…).', events: 'transaction.completed, adjustment.created, adjustment.updated, subscription.canceled, transaction.payment_failed', placeholder: 'pdl_ntfset_…', meta: 'custom_data.clearlook_vid' },
  { id: 'polar', label: 'Polar', where: 'Settings, Webhooks, add an endpoint (Raw format). Copy its secret.', events: 'order.paid, order.refunded, subscription.canceled, subscription.past_due', placeholder: 'whsec_…', meta: 'metadata.clearlook_vid' },
  { id: 'flutterwave', label: 'Flutterwave', where: 'Settings, Webhooks: paste the address and set a Secret hash. Paste the same secret hash here.', events: 'charge.completed', meta: 'meta.clearlook_vid' },
]

/** Lemon Squeezy, Paddle, Polar, Flutterwave by webhook and signing secret (RS-16) */
function OtherSetup({ project, prov }: { project: Project; prov: Prov }) {
  const p = PROVIDERS.find((x) => x.id === prov)!
  const base = `/api/projects/${project.id}/revenue/connections`
  const [mode, setMode] = useState<'live' | 'test'>('test')
  const [hook, setHook] = useState('')
  const [secret, setSecret] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [saved, setSaved] = useState(false)
  useEffect(() => {
    setHook('')
    setSaved(false)
    put<{ webhook_url: string }>(`${base}/${prov}/${mode}`, {})
      .then((r) => setHook(r.webhook_url))
      .catch((e) => setErr(e as ApiError))
  }, [mode, base, prov])
  const save = async () => {
    setErr(null)
    try {
      await put(`${base}/${prov}/${mode}`, { signing_secret: secret.trim() })
      setSecret('')
      setSaved(true)
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <div className="flex flex-col gap-4">
      <IconToggle value={mode} onChange={(v) => setMode(v)} items={[{ id: 'test', label: 'Test mode' }, { id: 'live', label: 'Live mode' }]} />
      <Field label={`1. Add this address in ${p.label}`} description={p.where}>
        {hook ? <CopyLine text={hook} label="webhook address" /> : <Loading label="Making the address" />}
      </Field>
      {p.events && (
        <Field label="2. Send these events">
          <p className="font-mono text-[12px] leading-5 text-pretty text-fg-2">{p.events}</p>
        </Field>
      )}
      <Field label={`${p.events ? 3 : 2}. Paste the signing secret`} description="It can only check that an event came from the provider. Never paste an API key.">
        <div className="flex gap-2">
          <Input value={secret} onChange={(e) => setSecret(e.target.value)} placeholder={p.placeholder ?? 'Signing secret'} aria-label={`${p.label} signing secret`} className="flex-1 font-mono" autoComplete="off" />
          <Button onClick={save} disabled={!secret.trim()}>
            Save
          </Button>
        </div>
      </Field>
      {saved && <p className="text-sm text-fg-2">Saved. {p.label} payments will show from now on.</p>}
      <AgentPrompt prov={prov} />
      <FormError error={err} />
    </div>
  )
}

/** a bank transfer or cash sale, with the source if you know it (RS-16) */
function AddSale({ project, currency, onClose }: { project: Project; currency: string; onClose: () => void }) {
  const [amount, setAmount] = useState('')
  const [cur, setCur] = useState(currency)
  const [date, setDate] = useState(new Date().toISOString().slice(0, 10))
  const [source, setSource] = useState('')
  const [note, setNote] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/revenue/manual`, { amount: Number(amount.replace(/,/g, '')), currency: cur, date, source, note })
      onClose()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      title="Add a sale"
      help="For bank transfers, cash and anything paid outside a connected provider."
      onClose={onClose}
      footer={
        <Button onClick={save} disabled={busy || !(Number(amount.replace(/,/g, '')) > 0) || cur.length !== 3}>
          Add the sale
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <div className="grid grid-cols-[minmax(0,1fr)_96px] gap-2">
          <Field label="Amount">
            <Input value={amount} onChange={(e) => setAmount(e.target.value)} inputMode="decimal" placeholder="25,000" aria-label="Amount" />
          </Field>
          <Field label="Currency">
            <Input value={cur} onChange={(e) => setCur(e.target.value.toUpperCase().slice(0, 3))} aria-label="Currency" />
          </Field>
        </div>
        <Field label="Date">
          <Input type="date" value={date} onChange={(e) => setDate(e.target.value)} aria-label="Date" />
        </Field>
        <Field label="Where they came from" description="Optional. Leave empty for Unknown.">
          <Input value={source} onChange={(e) => setSource(e.target.value)} placeholder="WhatsApp" aria-label="Source" />
        </Field>
        <Field label="Note" description="Optional, like the campaign or order.">
          <Input value={note} onChange={(e) => setNote(e.target.value)} aria-label="Note" />
        </Field>
        <FormError error={err} />
      </div>
    </Dialog>
  )
}

/* setup prompts per provider (RV-5): what a coding agent adds so each payment names its visit */
const PROMPT_HOW: Record<Prov, string> = {
  paystack:
    'Paystack Popup / InlineJS and the payment return page need nothing: Clearlook already adds the visitor. Where a payment is started on the server (POST /transaction/initialize), send the ids from the browser and add them to metadata: metadata: { clearlook_vid, clearlook_uid }.',
  stripe:
    'Payment Links need nothing. Where a Checkout Session is created on the server, send the ids from the browser and set client_reference_id: clearlook_vid and metadata: { clearlook_vid, clearlook_uid }. For subscriptions also set subscription_data.metadata: { clearlook_vid, clearlook_uid } so renewals carry it.',
  lemonsqueezy: 'Checkout links need nothing. Where checkouts are created through the API, put the ids in checkout_data.custom: { clearlook_vid, clearlook_uid }.',
  paddle: 'Paddle.Checkout.open needs nothing. Where transactions are created on the server, put the ids in custom_data: { clearlook_vid, clearlook_uid }.',
  polar: 'Where a checkout session is created (API, SDK or embedded checkout), put the ids in metadata: { clearlook_vid, clearlook_uid }.',
  flutterwave: 'In FlutterwaveCheckout({...}) or the /payments API call, add meta: { clearlook_vid, clearlook_uid }.',
}
const agentPrompt = (prov: Prov) =>
  `Clearlook analytics is installed on this site. Tie each ${PROVIDERS.find((p) => p.id === prov)!.label} payment to the visit that led to it.

In the browser, read the visitor's ids right before checkout:
  const ids = window.clearlook?.checkout?.() ?? {}   // { clearlook_vid, clearlook_uid }

${PROMPT_HOW[prov]}

Rules: never block or delay checkout if Clearlook isn't loaded; when the ids are missing, send nothing extra. Don't change prices, products or anything else about the checkout. For plain HTML forms that post to the server, add the attribute data-clearlook-checkout to the <form> and read the hidden clearlook_vid field it gets.`

function AgentPrompt({ prov }: { prov: Prov }) {
  const [done, setDone] = useState(false)
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-[10px] bg-pressed px-3 py-2.5">
      <span className="min-w-0 flex-1 text-sm text-pretty text-fg-2">Checkout built in your own code? Your coding agent can add the visitor in one step.</span>
      <Button
        variant="secondary"
        size="sm"
        onClick={() => {
          navigator.clipboard?.writeText(agentPrompt(prov))
          setDone(true)
          setTimeout(() => setDone(false), 1500)
        }}
      >
        {done ? <Check className="size-4" aria-hidden /> : <Copy className="size-4" aria-hidden />} Copy prompt for your coding agent
      </Button>
    </div>
  )
}

const STRIPE_EVENTS = ['checkout.session.completed', 'invoice.paid', 'charge.refunded', 'customer.subscription.deleted', 'invoice.payment_failed']

/** Stripe by webhook (RS-12): the address, the five events, and the endpoint's signing secret */
function StripeSetup({ project }: { project: Project }) {
  const base = `/api/projects/${project.id}/revenue/connections`
  const conns = useResource<{ connections: Connection[] }>(base)
  const [mode, setMode] = useState<'live' | 'test'>('test')
  const [hook, setHook] = useState('')
  const [secret, setSecret] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [saved, setSaved] = useState(false)
  const cur = conns.data?.connections.find((c) => c.provider === 'stripe' && c.mode === mode)
  useEffect(() => {
    setHook('')
    setSaved(false)
    put<{ webhook_url: string }>(`${base}/stripe/${mode}`, {})
      .then((r) => setHook(r.webhook_url))
      .catch((e) => setErr(e as ApiError))
  }, [mode, base])
  const save = async () => {
    setErr(null)
    try {
      await put(`${base}/stripe/${mode}`, { signing_secret: secret.trim() })
      setSecret('')
      setSaved(true)
      conns.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <div className="flex flex-col gap-4">
      <IconToggle value={mode} onChange={(v) => setMode(v)} items={[{ id: 'test', label: 'Test mode' }, { id: 'live', label: 'Live mode' }]} />
      {cur?.secret_set && <p className="text-sm text-fg-3">{cur.last_event_at ? `Last heard from Stripe ${new Date(cur.last_event_at).toLocaleString()}.` : 'Set up. Nothing has arrived yet.'}</p>}
      <Field label="1. Add this endpoint in Stripe" description={`Developers, Webhooks, Add endpoint${mode === 'test' ? ' (in test mode)' : ''}.`}>
        {hook ? <CopyLine text={hook} label="webhook address" /> : <Loading label="Making the address" />}
      </Field>
      <Field label="2. Send these events">
        <ul className="flex flex-wrap gap-1.5">
          {STRIPE_EVENTS.map((e) => (
            <li key={e} className="rounded-[6px] bg-pressed px-1.5 py-0.5 font-mono text-[12px] text-fg-2">
              {e}
            </li>
          ))}
        </ul>
      </Field>
      <Field label="3. Paste the endpoint's signing secret" description="On the endpoint's page, Signing secret. It starts with whsec_ and can only check that an event came from Stripe.">
        <div className="flex gap-2">
          <Input value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="whsec_…" aria-label="Stripe signing secret" className="flex-1 font-mono" autoComplete="off" />
          <Button onClick={save} disabled={!secret.trim()}>
            Save
          </Button>
        </div>
      </Field>
      {saved && <p className="text-sm text-fg-2">Saved. Stripe payments will show from now on.</p>}
      <AgentPrompt prov="stripe" />
      <FormError error={err} />
    </div>
  )
}

function PaystackSetup({ project }: { project: Project }) {
  const base = `/api/projects/${project.id}/revenue/connections`
  const conns = useResource<{ connections: Connection[] }>(base)
  const [mode, setMode] = useState<'live' | 'test'>('test')
  const [uses, setUses] = useState<'no' | 'yes' | null>(null)
  const [secret, setSecret] = useState('')
  const [hook, setHook] = useState('')
  const [fwd, setFwd] = useState<{ key: string; forward_url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [saved, setSaved] = useState(false)
  const [imported, setImported] = useState('')
  const upload = async (f: File) => {
    setBusy(true)
    setErr(null)
    setImported('')
    try {
      const fd = new FormData()
      fd.append('file', f)
      const res = await fetch(`/api/projects/${project.id}/revenue/import/paystack`, { method: 'POST', body: fd, credentials: 'same-origin' })
      const out = await res.json()
      if (!res.ok) throw new ApiError(out.code ?? 'error', out.message ?? 'The file could not be added.')
      setImported(`Added ${out.imported} ${out.imported === 1 ? 'payment' : 'payments'}, ${out.matched} matched to a visitor.${out.too_old ? ` ${out.too_old} older than 90 days left out.` : ''}`)
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const cur = conns.data?.connections.find((c) => c.provider === 'paystack' && c.mode === mode)

  const address = async () => {
    setErr(null)
    try {
      const r = await put<{ webhook_url: string }>(`${base}/paystack/${mode}`, {})
      setHook(r.webhook_url)
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const pick = (v: 'no' | 'yes') => {
    setUses(v)
    setSaved(false)
    setFwd(null)
    if (v === 'no') address()
  }
  const save = async () => {
    setBusy(true)
    setErr(null)
    try {
      await put(`${base}/paystack/${mode}`, { signing_secret: secret.trim() })
      setSecret('')
      setSaved(true)
      conns.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const makeKey = async () => {
    setBusy(true)
    setErr(null)
    try {
      setFwd(await api<{ key: string; forward_url: string }>(`${base}/paystack/${mode}/forward-key`, {}))
      conns.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const snippet = fwd
    ? `// in your Paystack webhook handler, after your own signature check:\nawait fetch("${fwd.forward_url}", {\n  method: "POST",\n  headers: { "Authorization": "Bearer ${fwd.key}", "Content-Type": "application/json" },\n  body: rawBody, // Paystack's body, as it came\n})`
    : ''
  const prompt = fwd
    ? `In my Paystack webhook handler, after the existing signature check passes, send the same raw request body on to Clearlook with a POST to ${fwd.forward_url}, with the header "Authorization: Bearer ${fwd.key}" and "Content-Type: application/json". Don't wait for it before answering Paystack, and ignore its errors. Keep the key in an environment variable named CLEARLOOK_REVENUE_KEY.`
    : ''

  return (
    <>
      <div className="flex flex-col gap-5">
        <IconToggle
          value={mode}
          onChange={(v) => (setMode(v), setUses(null), setHook(''), setFwd(null), setSaved(false))}
          items={[
            { id: 'test', label: 'Test mode' },
            { id: 'live', label: 'Live mode' },
          ]}
        />
        {cur && (cur.secret_set || cur.forward_set) && (
          <p className="text-sm text-fg-3">
            {mode === 'live' ? 'Live' : 'Test'} payments are set up{cur.secret_set ? ' by webhook' : ' by forwarding'}.{' '}
            {cur.last_event_at ? `Last heard from Paystack ${new Date(cur.last_event_at).toLocaleString()}.` : 'Nothing has arrived yet.'}
          </p>
        )}
        <Field label="Do you already use a Paystack webhook?">
          <div className="flex flex-col gap-2">
            <RadioCard on={uses === 'no'} title="No" detail="Use Clearlook's webhook address" onClick={() => pick('no')} />
            <RadioCard on={uses === 'yes'} title="Yes, my server uses it" detail="Add one line that forwards payments to Clearlook" onClick={() => pick('yes')} />
          </div>
        </Field>

        {uses === 'no' && (
          <div className="flex flex-col gap-4">
            <Field label="1. Paste this address into Paystack" description={`Settings, API Keys & Webhooks, ${mode === 'live' ? 'Live' : 'Test'} Webhook URL.`}>
              {hook ? <CopyLine text={hook} label="webhook address" /> : <Loading label="Making the address" />}
            </Field>
            <Field label="2. Paste the webhook signing secret here" description="Developers, API configuration. It starts with whsec_ and can only check that a message came from Paystack.">
              <div className="flex gap-2">
                <Input value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="whsec_…" aria-label="Webhook signing secret" className="flex-1 font-mono" autoComplete="off" />
                <Button onClick={save} disabled={busy || !secret.trim()}>
                  Save
                </Button>
              </div>
            </Field>
            {saved && <p className="text-sm text-fg-2">Saved. Paystack payments will be confirmed from now on.</p>}
          </div>
        )}

        {uses === 'yes' && (
          <div className="flex flex-col gap-4">
            {!fwd ? (
              <div>
                <p className="text-md text-pretty text-fg-2">Your server keeps its webhook. It sends each Paystack event on to Clearlook with a key that can only record revenue.</p>
                <Button className="mt-3" onClick={makeKey} disabled={busy}>
                  {cur?.forward_set ? 'Make a new key' : 'Make the key'}
                </Button>
                {cur?.forward_set && <p className="mt-2 text-sm text-fg-4">A new key stops the old one.</p>}
              </div>
            ) : (
              <>
                <p className="text-sm text-fg-3">The key is shown once. Keep it in your server's settings.</p>
                <CopyLine text={fwd.key} label="key" />
                <pre className="overflow-x-auto rounded-[10px] bg-pressed p-3 font-mono text-[12px] leading-5 text-fg-1">{snippet}</pre>
                <div className="flex flex-wrap gap-2">
                  <Button variant="secondary" onClick={() => navigator.clipboard?.writeText(snippet)}>
                    <Copy className="size-4" aria-hidden /> Copy code
                  </Button>
                  <Button variant="secondary" onClick={() => navigator.clipboard?.writeText(prompt)}>
                    <Copy className="size-4" aria-hidden /> Copy prompt for your coding agent
                  </Button>
                </div>
              </>
            )}
          </div>
        )}
        <AgentPrompt prov="paystack" />
        <Field label="Past payments" description="Upload Paystack's transactions export (Transactions, Export). The last 90 days are added; the same file twice changes nothing.">
          <label className="inline-flex w-fit cursor-pointer items-center gap-2 rounded-[10px] bg-pressed px-3 py-2 text-md text-fg-1 transition-colors duration-150 hover-fine:bg-hover">
            <input type="file" accept=".csv,text/csv" className="sr-only" onChange={(e) => e.target.files?.[0] && upload(e.target.files[0])} disabled={busy} />
            {busy ? 'Adding…' : 'Upload CSV'}
          </label>
          {imported && <p className="mt-2 text-sm text-fg-2">{imported}</p>}
        </Field>
        <FormError error={err} />
      </div>
    </>
  )
}

type Step = { at: string; kind: 'arrived' | 'came_back' | 'paid' | 'renewed' | 'refunded'; source?: string; campaign?: string; page?: string; amount?: number; provider?: string }
type Customer = { key: string; revenue: number; payments: number; providers: string[]; first_paid: string; campaign: string; page: string; path: Step[] }
type Drill = { campaigns: { name: string; revenue: number; customers: number }[]; pages: { name: string; revenue: number; customers: number }[]; customers: Customer[] }

const when = (iso: string) => new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
function stepText(s: Step, cur: string) {
  const where = s.campaign ? ` (${s.campaign})` : s.page && s.page !== '/' ? ` to ${s.page}` : ''
  switch (s.kind) {
    case 'arrived':
      return `Arrived from ${s.source}${where}`
    case 'came_back':
      return `Came back from ${s.source}${where}`
    case 'paid':
      return `Paid ${fmt(s.amount ?? 0, cur)} via ${PROVIDER[s.provider ?? ''] ?? s.provider}`
    case 'renewed':
      return `Renewed ${fmt(s.amount ?? 0, cur)}`
    case 'refunded':
      return `Refunded ${fmt(s.amount ?? 0, cur)}`
  }
}

/** source → campaigns and pages → customers → one customer's path (PRD 3.3) */
function SourceDrill({ projectId, source, query, currency, onClose }: { projectId: number; source: string; query: string; currency: string; onClose: () => void }) {
  const q = new URLSearchParams(query)
  q.set('source', source)
  q.set('currency', currency)
  const r = useResource<Drill>(`/api/projects/${projectId}/revenue/drill?${q}`)
  const [pick, setPick] = useState<string | null>(null)
  const d = r.data
  const groups = d ? (d.campaigns.length ? { title: 'Campaigns', rows: d.campaigns } : { title: 'Pages they first landed on', rows: d.pages }) : null
  return (
    <Dialog open title={source} help="Where its money came from, and each customer's path." onClose={onClose} width={600} footer={<Button variant="secondary" onClick={onClose}>Close</Button>}>
      {r.loading && !d && <Loading label="Loading" />}
      {r.error && !d && <FormError error={r.error} />}
      {d && (
        <div className="flex flex-col gap-5">
          {groups && groups.rows.length > 0 && (
            <section>
              <p className="text-sm font-medium text-fg-3">{groups.title}</p>
              <ul className="mt-2 flex flex-col">
                {groups.rows.map((c) => (
                  <li key={c.name} className="flex items-center justify-between gap-4 border-b border-[var(--neutral-5)] py-2 last:border-b-0">
                    <span className="min-w-0 truncate text-md text-fg-1">
                      {c.name.startsWith('t.co/') ? (
                        <a href={`https://x.com/search?q=${encodeURIComponent(c.name)}&f=live`} target="_blank" rel="noopener noreferrer" className="underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:decoration-current">
                          X post {c.name}
                        </a>
                      ) : (
                        c.name
                      )}
                    </span>
                    <span className="tabular shrink-0 text-md text-fg-2">
                      {fmt(c.revenue, currency)} <span className="text-sm text-fg-4">· {c.customers}</span>
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          )}
          <section>
            <p className="text-sm font-medium text-fg-3">Customers</p>
            <ul className="mt-2 flex flex-col">
              {d.customers.map((c) => (
                <li key={c.key} className="border-b border-[var(--neutral-5)] last:border-b-0">
                  <button onClick={() => setPick(pick === c.key ? null : c.key)} aria-expanded={pick === c.key} className="flex w-full items-center justify-between gap-4 py-2 text-left">
                    <span className="min-w-0">
                      <span className="block truncate text-md text-fg-1">{c.key}</span>
                      <span className="block truncate text-sm text-fg-4">
                        {c.payments} {c.payments === 1 ? 'payment' : 'payments'} · first {when(c.first_paid)}
                      </span>
                    </span>
                    <span className="tabular shrink-0 text-md text-fg-1">{fmt(c.revenue, currency)}</span>
                  </button>
                  {pick === c.key && (
                    <ol className="mb-3 ml-1 flex flex-col gap-2 border-l border-[var(--neutral-6)] pl-4">
                      {c.path.map((s, i) => (
                        <li key={i} className="text-sm">
                          <span className="tabular text-fg-4">{when(s.at)}</span> <span className={s.kind === 'refunded' ? 'text-danger-text' : 'text-fg-2'}>{stepText(s, currency)}</span>
                        </li>
                      ))}
                    </ol>
                  )}
                </li>
              ))}
            </ul>
          </section>
        </div>
      )}
    </Dialog>
  )
}
