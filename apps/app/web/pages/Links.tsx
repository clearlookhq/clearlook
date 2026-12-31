import { AnimatePresence, motion } from 'motion/react'
import { Loading } from '../components/Loading'
import { useEffect, useMemo, useRef, useState } from 'react'
import { siWhatsapp } from 'simple-icons'
import { Check, ChevronRight, ChevronsUpDown, Search, Clock, Download, FileSpreadsheet, Globe, Hourglass, Smartphone, Link2, Megaphone, MousePointerClick, Pause, Play, QrCode, ShieldAlert, Trash2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, CopyButton, PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, patch, useResource, type ApiError, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { Dialog, Field } from '../components/Dialog'
import { TEMPLATE_LOGOS } from '../components/TemplateLogos'
import { EmptyState } from '../components/EmptyState'
import { Breakdown, Spark } from '../components/MiniCharts'
import { TimeChart } from '../components/TimeChart'
import { Chip, Chips, Crumbs, FormCard, Mark, READING, Row, Section, Title } from '../components/Profile'
import { countryName, flag } from '../lib/geo'
import { eventLabel } from '../lib/eventNames'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { span } from '../lib/time'
import { BioTab } from './LinksBio'
import { WhatsAppTab } from './LinksWhatsApp'
import { AppsTab, COMPUTERS } from './LinksApps'
import { BulkDialog } from './LinksBulk'
import { AppIcon, Arrow, Rise, Stage, TILE } from '../components/LinkStage'
import { QRRipple } from '../components/qr/QRRipple'
import { DraftCard, isWords, type Draft, type Made } from './LinksCompose'

/* ─────────────────────────────────────────────────────────
 * LINKS (PRD 30.3)
 *   list       one field: "Paste the page you want to share"; the
 *              short link answers at once with Copy and its QR code.
 *              Many from a CSV makes up to 10,000 (LinksBulk.tsx).
 *              Rows: short link, where it goes, 14 day line, clicks
 *   templates  rows grouped by where the link is posted (Social,
 *              Messages, Ads, Email and audio, Print); asks only the
 *              page and a name, and shows the tags it will carry
 *   apps       links that open an iOS or Android app (LinksApps.tsx)
 *   domains    your own link domains with the one DNS record to add;
 *              links already work on this server under /l/
 *   link       the shared inner-page shape: clicks, where they come
 *              from, the QR designer, and the link's settings as rows
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

type Link = {
  id: string
  domain: string
  slug: string
  short_url: string
  destination: string
  title: string
  tags: string[]
  campaign: string
  utm: Record<string, string>
  redirect_type: number
  passthrough: string[]
  status: 'active' | 'paused' | 'flagged' | 'scan_pending'
  flag_reason?: string
  qr_style: { fg?: string; bg?: string; shape?: string }
  app?: { app_id: string; desktop_web?: boolean; desktop_fallback?: string; social?: { title?: string; description?: string; image?: string } }
  created_at: string
  clicks_30d?: number
  trend?: number[]
}

const host = (u: string) => {
  try {
    return new URL(u).host
  } catch {
    return u
  }
}
const bare = (u: string) => u.replace(/^https?:\/\//, '')
const STATUS: Record<Link['status'], string> = { active: 'Active', paused: 'Paused', flagged: 'Behind a warning', scan_pending: 'Being checked' }
// a link held while its new site is checked (DL-41) reads as waiting, not unsafe
const held = (l: Pick<Link, 'status' | 'flag_reason'>) => l.status === 'flagged' && l.flag_reason === 'in_review'
const statusLabel = (l: Pick<Link, 'status' | 'flag_reason'>) => (held(l) ? 'Waiting for a check' : STATUS[l.status])


export function LinksPage({ project, admin = false }: { project: Project; admin?: boolean }) {
  const { path, search } = useLocation()
  const id = path.split('/')[4]
  if (id) return <LinkView project={project} id={decodeURIComponent(id)} />
  const tab = new URLSearchParams(search).get('tab')
  return <LinksHome project={project} admin={admin} tab={tab === 'templates' || tab === 'domains' || tab === 'bio' || tab === 'whatsapp' || tab === 'apps' ? tab : 'links'} />
}

/* ── home ─────────────────────────────────────────────── */

function LinksHome({ project, tab, admin }: { project: Project; tab: 'links' | 'bio' | 'whatsapp' | 'apps' | 'templates' | 'domains'; admin: boolean }) {
  const [q, setQ] = useState('')
  const [debounced, setDebounced] = useState('')
  const [bulk, setBulk] = useState(false)
  useEffect(() => {
    const t = setTimeout(() => setDebounced(q), 250)
    return () => clearTimeout(t)
  }, [q])
  const r = useResource<{ links: Link[]; domains: string[]; instance_prefix: string; scanning: boolean; scan_key_missing?: boolean }>(`/api/projects/${project.id}/links${debounced ? `?q=${encodeURIComponent(debounced)}` : ''}`)
  const links = r.data?.links ?? []
  const canEdit = project.role !== 'viewer'
  // money each link brought (revenue PRD 5.4): payments credited to its campaign, last 30 days
  const money = useResource<{ currency: string; campaigns: Record<string, number> }>(links.length ? `/api/projects/${project.id}/revenue/campaigns` : null)
  const earned = (l: Link) => money.data?.campaigns[(l.campaign || l.utm.campaign || l.slug).toLowerCase()] ?? 0
  const cash = (v: number) => {
    try {
      return new Intl.NumberFormat(undefined, { style: 'currency', currency: money.data!.currency, currencyDisplay: 'narrowSymbol', maximumFractionDigits: 0 }).format(v)
    } catch {
      return Math.round(v).toLocaleString()
    }
  }
  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Links</h1>
          <p className="mt-0.5 text-md text-fg-3">Short links and QR codes that count every click.</p>
        </div>
        <div className="-mx-4 max-w-[calc(100%+2rem)] overflow-x-auto px-4 [scrollbar-width:none] sm:mx-0 sm:max-w-full sm:px-0">
        <IconToggle
          value={tab}
          onChange={(v) => setParams({ tab: v === 'links' ? null : v })}
          items={[
            { id: 'links', label: 'Links', count: r.data ? links.length : undefined },
            { id: 'apps', label: 'App links' },
            { id: 'bio', label: 'Bio page' },
            { id: 'whatsapp', label: 'WhatsApp' },
            { id: 'templates', label: 'Templates' },
            { id: 'domains', label: 'Domains' },
          ]}
        />
        </div>
      </header>

      {tab === 'links' && (
        <>
          {canEdit && (
            <div className={`${COLUMN} pt-6`}>
              <Shorten project={project} domains={r.data?.domains ?? []} prefix={r.data?.instance_prefix ?? ''} onMade={r.reload} onBulk={() => setBulk(true)} />
              <BulkDialog project={project} open={bulk} onClose={() => setBulk(false)} onMade={r.reload} />
            </div>
          )}
          {(links.length > 0 || debounced) && (
            <div className={`${COLUMN} flex items-center justify-between gap-3 pt-8`}>
              <h2 className="text-md font-medium text-fg-1">
                Your links <span className="tabular font-normal text-fg-4">{links.length}</span>
              </h2>
              <label className="flex h-8 w-full max-w-60 items-center gap-2 rounded-[9px] bg-[var(--neutral-3)] px-2.5 transition-[background-color,box-shadow] duration-150 focus-within:bg-raised focus-within:shadow-[0_0_0_1px_var(--neutral-6),0_0_0_4px_oklch(from_var(--accent-9)_l_c_h/0.12)]">
                <Search className="size-3.5 shrink-0 text-fg-4" aria-hidden />
                <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find a link" aria-label="Find a link" className="min-w-0 flex-1 bg-transparent text-sm text-fg-1 outline-none placeholder:text-fg-4" />
              </label>
            </div>
          )}
          <div className={`${COLUMN} ${links.length > 0 || debounced ? 'pt-3' : 'pt-4'}`}>
            {r.error && !r.data && (
              <EmptyState art="error500" title="Links could not load" body={r.error.message}>
                <Button onClick={r.reload}>Try again</Button>
              </EmptyState>
            )}
            {r.loading && !r.data && !r.error && <Loading label="Loading links" />}
            {r.data && !links.length && (debounced ? <EmptyState art="search" title={`No link matches "${debounced}"`} /> : <EmptyState art="invite" title="No links yet" body="Paste any page above. You get a short link and a QR code, and every click is counted." />)}
            {links.length > 0 && (
              <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
                {links.map((l, i) => (
                  <motion.li key={l.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: Math.min(i, 12) * 0.04 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
                    <button onClick={() => navigate(`/p/${project.id}/links/${l.id}`)} className="grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 px-4 py-3.5 text-left transition-colors duration-150 hover-fine:bg-hover md:grid-cols-[minmax(0,1fr)_120px_72px]">
                      <span className="min-w-0">
                        <span className="flex min-w-0 items-center gap-1.5">
                          <span className="truncate font-mono text-md text-fg-1">{bare(l.short_url)}</span>
                          {l.app?.app_id && (
                            <span title="Opens your app" className="flex shrink-0 items-center gap-1 rounded-full bg-accent-soft px-1.5 py-0.5 text-[11px] font-medium text-accent-text">
                              <Smartphone className="size-3" aria-hidden />
                              App
                            </span>
                          )}
                        </span>
                        <span className="block truncate text-sm text-fg-3">
                          {l.status !== 'active' && <span className={l.status === 'flagged' && !held(l) ? 'text-danger-text' : 'text-warning-text'}>{statusLabel(l)} · </span>}
                          {l.title || host(l.destination) + new URL(l.destination).pathname.replace(/\/$/, '')}
                          {l.utm.source && <span className="text-fg-4"> · {l.utm.source}</span>}
                        </span>
                      </span>
                      <span className="hidden md:block">
                        <Spark values={l.trend ?? []} height={24} />
                      </span>
                      <span className="text-right">
                        <span className="tabular block text-md text-fg-1">{(l.clicks_30d ?? 0).toLocaleString()}</span>
                        <span className="block text-xs text-fg-4">clicks</span>
                        {earned(l) > 0 && <span className="tabular block text-xs text-positive-text">{cash(earned(l))}</span>}
                      </span>
                    </button>
                  </motion.li>
                ))}
              </ul>
            )}
            {/* only the person who runs the server can turn scanning on, so only they are told how */}
            {r.data?.scan_key_missing && links.length > 0 && (
              <p className="mt-3 text-sm text-pretty text-fg-4">
                Links are not checked for phishing or malware yet. To turn this on, add a Google Web Risk key to the server as <code className="rounded-[4px] bg-pressed px-1 font-mono text-[12px]">PLATFORM_WEBRISK_KEY</code>.
              </p>
            )}
          </div>
        </>
      )}
      {tab === 'bio' && <BioTab project={project} />}
      {tab === 'whatsapp' && <WhatsAppTab project={project} />}
      {tab === 'apps' && <AppsTab project={project} />}
      {tab === 'templates' && <Templates project={project} />}
      {tab === 'domains' && <Domains project={project} />}
    </div>
  )
}

/** the one field (30.3): paste, and the short link is there with its QR code */
function Shorten({ project, domains, prefix, onMade, onBulk }: { project: Project; domains: string[]; prefix: string; onMade: () => void; onBulk: () => void }) {
  const [dest, setDest] = useState('')
  const [domain, setDomain] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [made, setMade] = useState<(Link | Made) | null>(null)
  const [draft, setDraft] = useState<Draft | null>(null)
  const words = isWords(dest)
  const go = async (text = dest) => {
    setBusy(true)
    setErr(null)
    try {
      if (isWords(text)) {
        // DL-37: plain words become a draft; nothing is made until Make the link
        setMade(null)
        setDraft(await api<Draft>(`/api/projects/${project.id}/links/compose`, { text }))
        return
      }
      setDraft(null)
      const l = await api<Link>(`/api/projects/${project.id}/links`, { destination: text, domain })
      setMade(l)
      setDest('')
      onMade()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div>
      <form
        onSubmit={(e) => (e.preventDefault(), go())}
        className="flex flex-col gap-1.5 rounded-[16px] bg-raised p-1.5 shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)] transition-shadow duration-200 focus-within:shadow-[0_0_0_1px_var(--neutral-7),0_0_0_5px_oklch(from_var(--accent-9)_l_c_h/0.1),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.3)] sm:flex-row sm:items-center"
      >
        <span className="relative flex h-11 shrink-0 items-center gap-1.5 rounded-[11px] bg-[var(--neutral-2)] px-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
          <Link2 className="size-4 shrink-0 text-fg-3" aria-hidden />
          <span className="font-mono text-sm whitespace-nowrap text-fg-2">{(draft?.domain || domain || bare(prefix).replace(/\/$/, '')) + '/'}</span>
          {domains.length > 0 && (
            <>
              <ChevronsUpDown className="size-3.5 shrink-0 text-fg-4" aria-hidden />
              <select value={domain} onChange={(e) => setDomain(e.target.value)} aria-label="Domain" className="absolute inset-0 cursor-pointer opacity-0">
                <option value="">{bare(prefix).replace(/\/$/, '')}</option>
                {domains.map((d) => (
                  <option key={d} value={d}>
                    {d}
                  </option>
                ))}
              </select>
            </>
          )}
        </span>
        <input
          value={dest}
          onChange={(e) => setDest(e.target.value)}
          placeholder="Paste a page, or say what the link is for"
          aria-label="Paste a page, or say what the link is for"
          autoComplete="off"
          spellCheck={words}
          className="h-11 min-w-0 flex-1 bg-transparent px-2.5 text-md text-fg-1 outline-none placeholder:text-fg-4"
        />
        <span className="flex shrink-0 items-center gap-1.5">
          <Button variant="ghost" type="button" leading={<FileSpreadsheet />} onClick={onBulk} className="flex-1 sm:flex-none">
            From CSV
          </Button>
          <Button variant="primary" type="submit" disabled={busy || !dest.trim()} className="min-w-[96px] flex-1 sm:flex-none">
            {busy ? (words ? 'Reading…' : 'Shortening…') : words ? 'Draft it' : 'Shorten'}
          </Button>
        </span>
      </form>
      {err && (
        <p className="mt-2 text-md text-danger-text" role="alert">
          {err.message}
        </p>
      )}
      {draft && (
        <DraftCard
          key={JSON.stringify(draft.reading) + draft.question}
          project={project}
          draft={draft}
          onCancel={() => setDraft(null)}
          onAnswer={(c) => {
            const next = `${dest.trim()} ${c.startsWith('/') ? `to ${c}` : c}`
            setDest(next)
            go(next)
          }}
          onMade={(m) => (setDraft(null), setDest(''), setMade(m), onMade())}
        />
      )}
      <AnimatePresence initial={false}>
        {made && (
          <motion.div key={made.id} initial={{ opacity: 0, y: -4, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0 }} transition={{ duration: 0.3, ease: EASE }} className={`mt-3 flex max-w-[560px] items-center gap-3 rounded-[12px] ${PANEL} p-2.5`}>
            <img src={`/api/projects/${project.id}/links/${made.id}/qr`} alt="" className="size-14 rounded-[6px] bg-white" />
            <span className="min-w-0 flex-1">
              <span className="block truncate font-mono text-md text-fg-1">{bare(made.short_url)}</span>
              <span className="block truncate text-sm text-fg-3">to {bare(made.destination)}</span>
            </span>
            {'whatsapp_url' in made && made.whatsapp_url && (
              <Button size="sm" onClick={() => window.open(made.whatsapp_url, '_blank', 'noopener')}>
                WhatsApp
              </Button>
            )}
            <CopyButton size="sm" text={made.short_url} label="Copy" />
            <Button size="sm" onClick={() => navigate(`/p/${project.id}/links/${made.id}`)}>
              Open
            </Button>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

/* ── templates ────────────────────────────────────────── */

/* where each kind of link gets posted; ids are the server's templates (internal/links/api.go) */
const TEMPLATE_GROUPS: { title: string; ids: string[] }[] = [
  { title: 'Social', ids: ['instagram', 'instagram_story', 'tiktok', 'x', 'x_bio', 'linkedin', 'youtube'] },
  { title: 'Messages', ids: ['whatsapp', 'whatsapp_broadcast', 'telegram'] },
  { title: 'Ads', ids: ['facebook_ad', 'google_ads'] },
  { title: 'Email and audio', ids: ['newsletter', 'podcast'] },
  { title: 'Print', ids: ['qr', 'flyer'] },
]
const GROUP_BAND = 'flex flex-col rounded-[10px] bg-[var(--neutral-3)] p-[3px] pt-0'
const GROUP_INNER = `overflow-hidden rounded-[7px] ${PANEL}`

type Template = { id: string; name: string; source: string; medium: string; note: string }

function Templates({ project }: { project: Project }) {
  const r = useResource<{ templates: Template[] }>(`/api/projects/${project.id}/links/templates`)
  const [pick, setPick] = useState<Template | null>(null)
  const [dest, setDest] = useState('')
  const [campaign, setCampaign] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const make = async () => {
    try {
      const l = await api<Link>(`/api/projects/${project.id}/links`, { destination: dest, template: pick!.id, campaign })
      navigate(`/p/${project.id}/links/${l.id}`)
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const all = r.data?.templates ?? []
  const byId = new Map(all.map((t) => [t.id, t]))
  const grouped = new Set(TEMPLATE_GROUPS.flatMap((g) => g.ids))
  const groups = [...TEMPLATE_GROUPS.map((g) => ({ title: g.title, items: g.ids.map((id) => byId.get(id)).filter((t): t is Template => !!t) })), { title: 'More', items: all.filter((t) => !grouped.has(t.id)) }].filter((g) => g.items.length)
  // two columns, each group kept whole: the next group goes to the shorter column
  const cols: (typeof groups)[] = [[], []]
  const rows = [0, 0]
  for (const g of groups) {
    const c = rows[0] <= rows[1] ? 0 : 1
    cols[c].push(g)
    rows[c] += g.items.length + 1
  }
  return (
    <div className={`${COLUMN} pt-6`}>
      {r.error && !r.data && <ErrorNote error={r.error} />}
      {r.loading && !r.data && !r.error && <Loading label="Loading templates" />}
      <div className="grid grid-cols-1 items-start gap-3 lg:grid-cols-2">
        {cols.map((col, ci) => (
          <div key={ci} className="flex flex-col gap-3">
            {col.map((g) => (
              <section key={g.title} aria-label={g.title} className={GROUP_BAND}>
                <h2 className="flex min-h-10 items-center pl-[12px] text-sm font-medium text-fg-2">{g.title}</h2>
                <ul className={GROUP_INNER}>
                  {g.items.map((t) => (
                    <li key={t.id} className="border-b border-[var(--neutral-5)] last:border-0">
                      <button type="button" onClick={() => (setPick(t), setErr(null))} className="group flex h-[48px] w-full items-center gap-3 px-3.5 text-left transition-colors duration-150 hover-fine:bg-surface focus-visible:bg-surface focus-visible:outline-none">
                        <span aria-hidden className="flex size-5 shrink-0 items-center justify-center">
                          {TEMPLATE_LOGOS[t.id] ?? <Link2 className="size-4 text-fg-3" />}
                        </span>
                        <span className="min-w-0 flex-1 truncate text-md text-fg-1">{t.name}</span>
                        <span className="hidden shrink-0 font-mono text-xs text-fg-4 sm:block">
                          {t.source}/{t.medium}
                        </span>
                        <ChevronRight aria-hidden className="size-4 shrink-0 text-fg-4 transition-transform duration-150 group-hover:translate-x-0.5 group-hover:text-fg-2" />
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          </div>
        ))}
      </div>
      <Dialog
        open={!!pick}
        title={pick?.name ?? ''}
        help={pick?.note || undefined}
        onClose={() => setPick(null)}
        footer={
          <>
            <Button onClick={() => setPick(null)}>Cancel</Button>
            <Button variant="primary" disabled={!dest.trim() || !campaign.trim()} onClick={make}>
              Make the link
            </Button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <Field label="The page">
            <Input value={dest} onChange={(e) => setDest(e.target.value)} placeholder="https://yourshop.com/spring" autoFocus />
          </Field>
          <Field label="Campaign name" description="Shown in your reports, like spring-sale.">
            <Input value={campaign} onChange={(e) => setCampaign(e.target.value)} placeholder="spring-sale" />
          </Field>
          {pick && (
            <div aria-label="Tags the link will carry" className="flex flex-wrap gap-1.5 font-mono text-xs">
              {[
                ['source', pick.source],
                ['medium', pick.medium],
                ['campaign', campaign.trim() || '…'],
              ].map(([k, v]) => (
                <span key={k} className="rounded-[6px] bg-[var(--neutral-2)] px-2 py-1 text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
                  <span className="text-fg-4">utm_{k}=</span>
                  {v}
                </span>
              ))}
            </div>
          )}
          <FormError error={err} />
        </div>
      </Dialog>
    </div>
  )
}

/* ── domains ──────────────────────────────────────────── */

function Domains({ project }: { project: Project }) {
  const r = useResource<{ domains: { hostname: string; state: string; record: { type: string; name: string; value: string }; error: string; https?: { state: 'issuing' | 'ready' | 'failed'; message: string } }[]; instance_prefix: string }>(`/api/projects/${project.id}/link-domains`)
  const [host, setHost] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const [msg, setMsg] = useState<Record<string, string>>({})
  const admin = project.role === 'admin'
  const run = async (fn: () => Promise<unknown>) => {
    setErr(null)
    try {
      await fn()
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <div className={`${READING} pt-6`}>
      <FormCard>
        <Row title="This server" help="Every link already works here, with no DNS change.">
          <span className="font-mono text-sm text-fg-2">{bare(r.data?.instance_prefix ?? '')}…</span>
        </Row>
        {(r.data?.domains ?? []).map((d) => (
          <Row key={d.hostname} stack title={<span className="font-mono">{d.hostname}</span>} help={d.state === 'live' ? (d.https?.state === 'failed' ? d.https.message : d.https?.state === 'issuing' ? 'Live over HTTP. Getting its certificate.' : 'Live. Pick it when you make a link.') : msg[d.hostname] || d.error || 'Add this record where you manage the domain, then check.'}>
            {d.state !== 'live' && (
              <div className="grid grid-cols-[64px_1fr] gap-x-3 gap-y-1 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 font-mono text-sm text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
                <span className="text-fg-4">Type</span>
                <span>{d.record.type}</span>
                <span className="text-fg-4">Name</span>
                <span className="break-all">{d.record.name}</span>
                <span className="text-fg-4">Value</span>
                <span className="break-all">{d.record.value}</span>
              </div>
            )}
            {admin && (
              <div className="flex gap-2">
                {d.state !== 'live' && (
                  <Button size="sm" onClick={() => run(async () => { const x = await api<{ live: boolean; message: string }>(`/api/projects/${project.id}/link-domains/${d.hostname}/check`, {}); setMsg((m) => ({ ...m, [d.hostname]: x.live ? 'Live.' : x.message })) })}>
                    Check now
                  </Button>
                )}
                <Button size="sm" onClick={() => run(() => del(`/api/projects/${project.id}/link-domains/${d.hostname}`))}>
                  Remove
                </Button>
              </div>
            )}
          </Row>
        ))}
        {admin && (
          <Row title="Your own domain" help="Like go.yourshop.com. Links on your domain are less likely to be blocked.">
            <form className="flex w-full items-center gap-2 sm:w-auto" onSubmit={(e) => (e.preventDefault(), run(async () => (await api(`/api/projects/${project.id}/link-domains`, { hostname: host }), setHost(''))))}>
              <Input value={host} onChange={(e) => setHost(e.target.value)} placeholder="go.yourshop.com" className="w-full font-mono sm:w-60" />
              <Button type="submit" disabled={!host.trim()}>
                Add
              </Button>
            </form>
          </Row>
        )}
      </FormCard>
      <FormError error={err} className="mt-3" />
      <p className="mt-3 text-sm text-fg-4">Certificates for your own domains are issued automatically once automatic HTTPS is switched on.</p>
    </div>
  )
}

/* ── one link ─────────────────────────────────────────── */

type After = { clickers: number; visited: number; pageviews: number; tagged: boolean; goals: { name: string; people: number; revenue?: number; currency?: string }[]; actions: { key: string; n: number }[] }

type Stats = { clicks: number; bots: number; visitors: number; qr: number; whatsapp?: number; series: { t: string; value: number }[]; countries: { key: string; n: number }[]; devices: { key: string; n: number }[]; browsers: { key: string; n: number }[]; referrers: { key: string; n: number }[] }

function LinkView({ project, id }: { project: Project; id: string }) {
  const r = useResource<Link>(`/api/projects/${project.id}/links/${id}`)
  const s = useResource<Stats>(`/api/projects/${project.id}/links/${id}/stats?days=30`)
  const l = r.data
  const base = `/api/projects/${project.id}/links/${id}`
  const canEdit = project.role !== 'viewer'
  const range = useMemo(() => ({ from: new Date(Date.now() - 30 * 86400_000).toISOString(), to: new Date().toISOString(), timezone: project.timezone }), [project.timezone, s.data])
  if (r.error)
    return (
      <div className="pt-10">
        <EmptyState art="notfound" title="No such link" body={r.error.message}>
          <Button onClick={() => navigate(`/p/${project.id}/links`)}>Back to Links</Button>
        </EmptyState>
      </div>
    )
  if (!l) return <Loading label="Loading this link" />
  const st = s.data
  const tone = held(l) ? 'var(--warning)' : l.status === 'flagged' ? 'var(--danger)' : l.status === 'paused' ? 'var(--neutral-8)' : 'var(--accent)'
  const breakdown = (rows: { key: string; n: number }[] | undefined, label?: (k: string) => string) => (rows ?? []).map((x) => ({ key: x.key, label: label ? label(x.key) : x.key, value: Number(x.n) }))
  return (
    <div className="pb-24">
      <Crumbs project={project} trail={[{ label: 'Links', to: `/p/${project.id}/links` }]} here={bare(l.short_url)} avatar={<span className="size-2 rounded-full" style={{ background: tone }} />} loading={r.loading}>
        <span className="flex items-center gap-1.5">
          <CopyButton size="sm" text={l.short_url} label="Copy link" />
          <ActionMenu
            label="More for this link"
            actions={[
              { id: 'svg', label: 'Download QR for print (SVG)', icon: <Download />, run: () => void window.open(`${base}/qr?download=1`) },
              { id: 'png', label: 'Download QR image (PNG)', icon: <Download />, run: () => void window.open(`${base}/qr?format=png&size=1024&download=1`) },
              ...(canEdit && l.status !== 'flagged'
                ? [l.status === 'paused' ? { id: 'resume', label: 'Turn back on', icon: <Play />, run: async () => (await patch(base, { status: 'active' }), r.reload()) } : { id: 'pause', label: 'Pause (it shows "not found")', icon: <Pause />, run: async () => (await patch(base, { status: 'paused' }), r.reload()) }]
                : []),
              ...(canEdit ? [{ id: 'delete', label: 'Delete', icon: <Trash2 />, danger: true, run: async () => (await del(base), navigate(`/p/${project.id}/links`)) }] : []),
            ]}
          />
        </span>
      </Crumbs>

      <div className={`${READING} pt-12`}>
        <Title mark={<Mark icon={<Link2 />} tone={tone} />} title={l.title ? l.title : <span className="font-mono text-[22px]">{bare(l.short_url)}</span>}>
          {l.title && <span className="font-mono">{bare(l.short_url)}</span>}
          <span>to</span>
          <a href={l.destination} target="_blank" rel="noreferrer" className="truncate text-fg-1 underline-offset-2 hover-fine:underline">
            {bare(l.destination)}
          </a>
        </Title>
        <Chips>
          <Chip icon={<span className="size-2 rounded-full" style={{ background: tone }} />}>{statusLabel(l)}</Chip>
          <Chip icon={<MousePointerClick />}>{(st?.clicks ?? 0).toLocaleString()} clicks</Chip>
          <Chip icon={<QrCode />}>{(st?.qr ?? 0).toLocaleString()} scans</Chip>
          {(st?.whatsapp ?? 0) > 0 && <Chip icon={<WaMark size={13} />}>{st!.whatsapp!.toLocaleString()} from WhatsApp</Chip>}
          {l.utm.campaign && <Chip icon={<Megaphone />}>{l.utm.campaign}</Chip>}
          <Chip icon={<Clock />}>Made {span(Date.now() - Date.parse(l.created_at))} ago</Chip>
        </Chips>
        {held(l) && (
          <p className="mt-5 flex items-start gap-2 rounded-[10px] bg-warning-soft px-3.5 py-2.5 text-md text-warning-text">
            <Hourglass className="mt-0.5 size-4 shrink-0" /> {host(l.destination)} is new to this server, so the link opens once the site is checked. Most clear in a minute; the rest are seen by a person within a day.
          </p>
        )}
        {l.status === 'flagged' && !held(l) && (
          <p className="mt-5 flex items-start gap-2 rounded-[10px] bg-danger-soft px-3.5 py-2.5 text-md text-danger-text">
            <ShieldAlert className="mt-0.5 size-4 shrink-0" /> Visitors see a warning before they go on, because it was reported as {l.flag_reason === 'reports' ? 'unsafe by several people' : l.flag_reason === 'blocked' ? "unsafe by the server's owner" : l.flag_reason}. If that is a mistake, contact the server's owner.
          </p>
        )}

        <Section title="Clicks">
          <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
            <div className="grid grid-cols-2 gap-[3px] md:grid-cols-4">
              {[
                { k: 'Clicks', v: st?.clicks },
                { k: 'People', v: st?.visitors },
                { k: 'QR scans', v: st?.qr },
                { k: 'Bots not counted', v: st?.bots },
              ].map((x) => (
                <div key={x.k} className={`rounded-[9px] ${PANEL} px-3.5 py-3`}>
                  <div className="text-sm text-fg-3">{x.k}</div>
                  <div className="tabular mt-1 text-2xl leading-8 tracking-[-0.01em] text-fg-1">{(x.v ?? 0).toLocaleString()}</div>
                </div>
              ))}
            </div>
            <div className={`mt-[3px] rounded-[9px] ${PANEL} px-3.5 pt-3 pb-2`}>
              <div className="text-sm text-fg-3">Clicks each day, 30 days</div>
              {(st?.series.length ?? 0) > 1 ? (
                <TimeChart series={[{ id: 'c', label: 'Clicks', tone: 'accent', points: st!.series.map((x) => ({ t: x.t, value: Number(x.value) })) }]} range={range} interval="day" tz={project.timezone} format={(v) => Math.round(v).toLocaleString()} height={180} />
              ) : (
                <EmptyState size="inline" art="linechart" title={st?.clicks ? 'One day so far' : 'No clicks yet'} body={st?.clicks ? 'The line draws itself once the link is clicked on a second day.' : 'Share the link. Clicks show here within seconds.'} />
              )}
            </div>
          </div>
        </Section>

        {(st?.clicks ?? 0) > 0 && (
          <Section title="Where they come from">
            <div className="grid gap-x-8 gap-y-8 sm:grid-cols-2">
              {[
                { t: 'Countries', rows: breakdown(st?.countries, (k) => (k === 'Unknown' ? 'Unknown' : `${flag(k)}  ${countryName(k)}`)) },
                { t: 'Sites', rows: breakdown(st?.referrers) },
                { t: 'Devices', rows: breakdown(st?.devices) },
                { t: 'Browsers', rows: breakdown(st?.browsers) },
              ]
                .filter((x) => x.rows.length)
                .map((x) => (
                  <div key={x.t}>
                    <div className="mb-3 text-sm text-fg-4">{x.t}</div>
                    <Breakdown items={x.rows} total={x.rows.reduce((a, b) => a + b.value, 0)} unit="clicks" ticks={32} />
                  </div>
                ))}
            </div>
          </Section>
        )}

        <LedTo base={base} app={!!l.app?.app_id} />
        {(st?.clicks ?? 0) > 0 && <AfterClick project={project} id={id} />}

        <QR project={project} l={l} scans={st?.qr ?? 0} canEdit={canEdit} onSaved={r.reload} />
        <WhatsAppShare project={project} l={l} />
        <LinkSettings l={l} base={base} canEdit={canEdit} onSaved={r.reload} />
      </div>
    </div>
  )
}

/** each thing, with how many of the visitors did it; unlike a breakdown, the rest did not go
 *  "somewhere else", they just did not do it, so there is no remainder row */
function ShareList({ rows, of }: { rows: { key: string; label: string; n: number }[]; of: number }) {
  return (
    <ul className="flex flex-col gap-3">
      {rows.map((r) => {
        const pct = of ? (100 * r.n) / of : 0
        return (
          <li key={r.key} className="text-md">
            <div className="mb-1.5 flex items-baseline justify-between gap-3">
              <span className="min-w-0 truncate text-fg-1">{r.label}</span>
              <span className="tabular shrink-0 text-fg-2">
                {r.n.toLocaleString()} <span className="text-fg-4">· {pct < 10 ? pct.toFixed(1) : Math.round(pct)}%</span>
              </span>
            </div>
            <div className="h-1.5 overflow-hidden rounded-full bg-[var(--neutral-3)]">
              <div className="h-full rounded-full bg-[var(--neutral-8)]" style={{ width: `${Math.min(100, pct)}%` }} />
            </div>
          </li>
        )
      })}
    </ul>
  )
}

/** what the people who clicked did next on your site (their visitor id carries over from the click) */
function AfterClick({ project, id }: { project: Project; id: string }) {
  const a = useResource<After>(`/api/projects/${project.id}/links/${id}/after?days=30`)
  const d = a.data
  const money = (n: number, cur?: string) => {
    try {
      return n.toLocaleString(undefined, { style: 'currency', currency: cur || 'USD', maximumFractionDigits: 0 })
    } catch {
      return n.toLocaleString()
    }
  }
  return (
    <Section title="After the click">
      {a.error && <ErrorNote error={a.error} />}
      {!d && !a.error && <Loading size="inline" label="Following the clicks" />}
      {d && !d.visited && (
        <EmptyState size="inline" art="search" title="Nothing on your site yet" body="When people who click land on a site with your tracking script, what they do next shows here." />
      )}
      {d && d.visited > 0 && (
        <>
          <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
            <div className="grid grid-cols-3 gap-[3px]">
              {[
                { k: 'Clicked', v: d.clickers },
                { k: 'Visited your site', v: d.visited },
                { k: 'Pages they viewed', v: d.pageviews },
              ].map((x) => (
                <div key={x.k} className={`rounded-[9px] ${PANEL} px-3.5 py-3`}>
                  <div className="truncate text-sm text-fg-3">{x.k}</div>
                  <div className="tabular mt-1 text-2xl leading-8 tracking-[-0.01em] text-fg-1">{x.v.toLocaleString()}</div>
                </div>
              ))}
            </div>
          </div>
          <div className="mt-8 grid gap-x-8 gap-y-8 sm:grid-cols-2">
            <div>
              <div className="mb-3 text-sm text-fg-4">Goals they reached</div>
              {d.goals.length ? (
                <ShareList rows={d.goals.map((g) => ({ key: g.name, label: g.revenue ? `${g.name} · ${money(g.revenue, g.currency)}` : g.name, n: g.people }))} of={d.visited} />
              ) : (
                <p className="text-sm text-pretty text-fg-3">Add a goal on Web, like a sign up or a purchase, to see how many got there.</p>
              )}
            </div>
            {d.actions.length > 0 && (
              <div>
                <div className="mb-3 text-sm text-fg-4">What they did</div>
                <ShareList rows={d.actions.map((x) => ({ key: x.key, label: eventLabel(x.key), n: Number(x.n) }))} of={d.visited} />
              </div>
            )}
          </div>
          <p className="mt-4 text-sm text-pretty text-fg-4">Within a day of each click, on this project's site.{d.tagged ? ' Visits that arrived with this link\'s campaign tags count too.' : ''}</p>
        </>
      )}
    </Section>
  )
}

type Outcomes = { reached: number; signed_in: number; paying: number; revenue: { currency: string; amount_minor: number; payments: number }[]; visitors: Record<string, number>; ai_referred?: Record<string, number>; window_days: number }
type Counts = { clicks: number; store_redirects: number; installs: number; first_opens: number; reopens: number }
type Platforms = { platforms: Record<string, Counts>; sources?: { source: string; name: string; taps: number; opened: number }[] }

const minorDigits = (cur: string) => {
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: cur }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}
const moneyMinor = (minor: number, cur: string) => {
  const n = minor / 10 ** minorDigits(cur)
  try {
    return n.toLocaleString(undefined, { style: 'currency', currency: cur, maximumFractionDigits: 0 })
  } catch {
    return `${n.toLocaleString()} ${cur}`
  }
}

/** what the link led to: people it reached, who signed in after it and what they paid (DL-16) */
function LedTo({ base, app }: { base: string; app: boolean }) {
  const o = useResource<Outcomes>(`${base}/outcomes?days=30`)
  const p = useResource<Platforms>(app ? `${base}/platforms?days=30` : null)
  const d = o.data
  if (o.error) return null
  if (!d) return null
  if (!d.reached && !app) return null
  const rev = d.revenue[0]
  const others = d.revenue.length - 1
  const left = (d.visitors.preview ?? 0) + (d.visitors.ai_agent ?? 0) + (d.visitors.bot ?? 0)
  const rows = [
    { id: 'android', name: 'Android' },
    { id: 'ios', name: 'iPhone and iPad' },
    { id: 'other', name: 'Computers and others' },
  ].filter((r) => p.data?.platforms[r.id])
  return (
    <Section title="What it led to">
      <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
        <div className="grid grid-cols-2 gap-[3px] md:grid-cols-4">
          {[
            { k: 'People reached', v: d.reached.toLocaleString() },
            { k: 'Signed in after', v: d.signed_in.toLocaleString() },
            { k: 'Paid', v: d.paying.toLocaleString() },
            { k: others > 0 ? `Revenue, +${others} more` : 'Revenue', v: rev ? moneyMinor(rev.amount_minor, rev.currency) : '0' },
          ].map((x) => (
            <div key={x.k} className={`rounded-[9px] ${PANEL} px-3.5 py-3`}>
              <div className="truncate text-sm text-fg-3">{x.k}</div>
              <div className="tabular mt-1 text-2xl leading-8 tracking-[-0.01em] text-fg-1">{x.v}</div>
            </div>
          ))}
        </div>
        {rows.length > 0 && (
          <div className={`mt-[3px] overflow-x-auto rounded-[9px] ${PANEL} px-3.5 py-2`}>
            <table className="w-full text-md">
              <thead>
                <tr className="text-left text-sm text-fg-4">
                  <th className="py-1.5 font-normal">Phone</th>
                  {['Taps', 'Opened in the app', 'To the store', 'Installs', 'First opens'].map((h) => (
                    <th key={h} className="py-1.5 text-right font-normal">
                      {h}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => {
                  const c = p.data!.platforms[r.id]
                  return (
                    <tr key={r.id} className="border-t border-[var(--neutral-4)]">
                      <td className="py-2 text-fg-1">{r.name}</td>
                      {[c.clicks, c.reopens, c.store_redirects, c.installs, c.first_opens].map((n, i) => (
                        <td key={i} className="tabular py-2 text-right text-fg-2">
                          {(n ?? 0).toLocaleString()}
                        </td>
                      ))}
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
        {(p.data?.sources?.length ?? 0) > 0 && (
          <div className={`mt-[3px] overflow-x-auto rounded-[9px] ${PANEL} px-3.5 py-2`}>
            <table className="w-full text-md">
              <thead>
                <tr className="text-left text-sm text-fg-4">
                  <th className="py-1.5 font-normal">Tapped in</th>
                  <th className="py-1.5 text-right font-normal">Taps</th>
                  <th className="py-1.5 text-right font-normal">Opened in the app</th>
                  <th className="w-[120px] py-1.5 font-normal" aria-hidden />
                </tr>
              </thead>
              <tbody>
                {p.data!.sources!.map((x) => {
                  const rate = x.taps ? Math.round((x.opened / x.taps) * 100) : 0
                  return (
                    <tr key={x.source} className="border-t border-[var(--neutral-4)]">
                      <td className="py-2 text-fg-1">{x.source === 'direct' ? <span title="The phone handed the link straight to the app, so no page saw which app it was tapped in">Straight to the app</span> : x.name}</td>
                      <td className="tabular py-2 text-right text-fg-2">{x.taps.toLocaleString()}</td>
                      <td className="tabular py-2 text-right text-fg-1">
                        {x.opened.toLocaleString()} <span className="text-fg-4">· {rate}%</span>
                      </td>
                      <td className="py-2 pl-4">
                        <span className="block h-1.5 overflow-hidden rounded-full bg-[var(--neutral-4)]">
                          <span className="block h-full rounded-full" style={{ width: `${rate}%`, background: rate >= 60 ? 'oklch(0.6 0.15 155)' : rate >= 30 ? 'oklch(0.75 0.15 75)' : 'oklch(0.6 0.19 25)' }} />
                        </span>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
      <p className="mt-3 text-sm text-pretty text-fg-4">
        Within {d.window_days} days of each person's first tap. Signed in counts devices that had no sign-in before the link. Payments come from your connected payment provider.
        {d.ai_referred && Object.keys(d.ai_referred).length > 0 &&
          ` Sent by AI assistants: ${Object.entries(d.ai_referred)
            .sort((a, b) => b[1] - a[1])
            .map(([k, n]) => `${n.toLocaleString()} from ${k}`)
            .join(', ')}, counted as people.`}
        {left > 0 && ` Not counted: ${[d.visitors.preview && `${d.visitors.preview.toLocaleString()} link previews`, d.visitors.ai_agent && `${d.visitors.ai_agent.toLocaleString()} AI assistants`, d.visitors.bot && `${d.visitors.bot.toLocaleString()} other bots`].filter(Boolean).join(', ')}.`}
      </p>
    </Section>
  )
}

const FGS = ['#000000', '#1d4ed8', '#0f766e', '#7c3aed', '#be185d', '#c2410c']

/* ─────────────────────────────────────────────────────────
 * QR CODE: a Stage, like the Apps pages
 *   scene    the ripple code in its white card → what a scan opens
 *   footer   scans, one line, SVG and PNG
 *   strip    colour and dots
 *
 *   ripples  400ms after it shows, on every change and download,
 *            and from wherever the code is clicked
 * ───────────────────────────────────────────────────────── */

const QR_SIZE = 168

/** what the link opens: the app at its screen, or the page */
function Opens({ project, l }: { project: Project; l: Link }) {
  const apps = useResource<{ apps: { id: string; name: string; icon?: string }[] }>(l.app?.app_id ? `/api/projects/${project.id}/link-apps` : null)
  const app = l.app?.app_id ? apps.data?.apps.find((a) => a.id === l.app!.app_id) : undefined
  let path = '/'
  try {
    path = new URL(l.destination).pathname || '/'
  } catch {
    /* keep the root */
  }
  return (
    <div className={`${TILE} flex w-[116px] flex-col items-center gap-2 px-3 pt-4 pb-3`}>
      {l.app?.app_id ? (
        <AppIcon name={app?.name ?? host(l.short_url)} src={app?.icon || undefined} size={36} />
      ) : (
        <span className="flex size-9 items-center justify-center rounded-[10px] bg-[var(--neutral-2)] text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
          <Globe className="size-[18px]" />
        </span>
      )}
      <span className="w-full truncate text-center text-[12px] font-medium text-fg-1">{app?.name ?? host(l.destination)}</span>
      <span className="w-full truncate text-center font-mono text-[11px] text-fg-3">{path}</span>
    </div>
  )
}

function QR({ project, l, scans, canEdit, onSaved }: { project: Project; l: Link; scans: number; canEdit: boolean; onSaved: () => void }) {
  const [fg, setFg] = useState(l.qr_style.fg ?? '#000000')
  const [shape, setShape] = useState(l.qr_style.shape ?? 'square')
  const [ripple, setRipple] = useState(0)
  const at = useRef<{ x: number; y: number } | undefined>(undefined)
  const fire = (x = 0.5, y = 0.5) => {
    at.current = { x, y: 1 - y } // the shader measures up from the bottom
    setRipple((n) => n + 1)
  }
  useEffect(() => {
    const t = window.setTimeout(() => fire(), 400)
    return () => window.clearTimeout(t)
  }, [])
  const file = `/api/projects/${project.id}/links/${l.id}/qr?fg=${encodeURIComponent(fg)}&shape=${shape}`
  const save = async (next: { fg?: string; shape?: string }) => {
    fire()
    if (!canEdit) return
    await patch(`/api/projects/${project.id}/links/${l.id}`, { qr_style: { fg: next.fg ?? fg, bg: '#ffffff', shape: next.shape ?? shape } })
    onSaved()
  }
  const download = (href: string) => {
    fire()
    window.setTimeout(() => window.open(href), 180) // let the ripple start first
  }
  return (
    <Section title="QR code">
      <Stage
        hue={250}
        texture="grid"
        scene={
          <div className="flex flex-col items-center justify-center gap-4 sm:flex-row sm:gap-3">
            <Rise i={0} className="rounded-[22px] bg-[var(--neutral-3)] p-1.5 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
              <button
                type="button"
                aria-label="QR code. Click to see it ripple."
                onClick={(e) => {
                  const r = e.currentTarget.getBoundingClientRect()
                  fire((e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height)
                }}
                className="relative flex cursor-pointer items-center justify-center overflow-hidden rounded-[16px] bg-white p-4 shadow-[0_2px_4px_rgba(51,51,51,0.06),0_1px_2px_rgba(51,51,51,0.04),0_0_0_0.5px_#ebebeb] transition-transform duration-150 ease-out active:scale-[0.98]"
              >
                <QRRipple value={l.short_url} src={`${file}&format=png&size=${QR_SIZE * 2}`} size={QR_SIZE} glowColor={fg === '#000000' ? '#1d4ed8' : fg} triggerKey={ripple} origin={at.current} borderRadius={8} />
              </button>
            </Rise>
            <Rise i={1}>
              <Arrow dashed />
            </Rise>
            <Rise i={2}>
              <Opens project={project} l={l} />
            </Rise>
          </div>
        }
        title={
          <>
            <span className="tabular">{scans.toLocaleString()}</span> {scans === 1 ? 'scan' : 'scans'}
          </>
        }
        line="Print it once. Change where the link goes and the printed code follows."
        action={
          <>
            <Button size="sm" leading={<Download />} onClick={() => download(`${file}&download=1`)}>
              SVG
            </Button>
            <Button size="sm" leading={<Download />} onClick={() => download(`${file}&format=png&size=1024&download=1`)}>
              PNG
            </Button>
          </>
        }
      >
        <div className="flex flex-wrap items-center gap-x-6 gap-y-3 border-t border-[var(--neutral-4)] px-6 py-4">
          <div className="flex items-center gap-2.5" role="radiogroup" aria-label="Colour">
            {FGS.map((c) => (
              <button key={c} type="button" role="radio" aria-label={`Colour ${c}`} aria-checked={fg === c} disabled={!canEdit} onClick={() => (setFg(c), save({ fg: c }))} className="relative size-6 rounded-full transition-[scale,box-shadow] duration-150 ease-out before:absolute before:-inset-2 before:content-[''] hover-fine:scale-110 active:scale-[0.96]" style={{ background: c, boxShadow: fg === c ? `0 0 0 2px var(--raised), 0 0 0 3.5px ${c}` : 'inset 0 0 0 1px oklch(0 0 0 / 0.1)' }} />
            ))}
          </div>
          <IconToggle value={shape} onChange={(v) => (setShape(v), save({ shape: v }))} items={[{ id: 'square', label: 'Square dots' }, { id: 'round', label: 'Round dots' }]} />
        </div>
      </Stage>
    </Section>
  )
}

/* ── Share on WhatsApp (DL-27): the message as it will look in the chat, then open WhatsApp ── */

function WaMark({ size = 16 }: { size?: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} aria-hidden fill="currentColor">
      <path d={siWhatsapp.path} />
    </svg>
  )
}

type Share = { link: string; text: string; whatsapp_url: string; to: string }

const AREA =
  'w-full resize-none rounded-[8px] bg-transparent px-3 py-2 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)] outline-none hover-fine:not-focus:shadow-[inset_0_0_0_1px_var(--neutral-8)] focus:shadow-[inset_0_0_0_1px_var(--accent)]'

/* ─────────────────────────────────────────────────────────
 * SHARE ON WHATSAPP: a Stage
 *   scene    the chat as it will look (it types as you type) → what the tap opens
 *   footer   one line, Copy and Open WhatsApp
 *   strip    the message and, optionally, one number
 * ───────────────────────────────────────────────────────── */

function WhatsAppShare({ project, l }: { project: Project; l: Link }) {
  const first = l.app?.social?.title || l.title || ''
  const [text, setText] = useState(first)
  const [to, setTo] = useState('')
  const [share, setShare] = useState<Share | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  useEffect(() => {
    let alive = true
    const t = setTimeout(() => {
      const q = new URLSearchParams({ text })
      if (to.trim()) q.set('to', to)
      api<Share>(`/api/projects/${project.id}/links/${l.id}/share?${q}`)
        .then((d) => alive && (setShare(d), setErr(null)))
        .catch((e: ApiError) => alive && setErr(e))
    }, 250)
    return () => {
      alive = false
      clearTimeout(t)
    }
  }, [project.id, l.id, text, to])
  // what WhatsApp shows: the link's own card, or else the page it opens (the same page WhatsApp reads)
  const [page, setPage] = useState<{ title: string; image: string } | null>(null)
  useEffect(() => {
    if (l.app?.social?.title || !/^https?:/.test(l.destination)) return
    let alive = true
    api<{ title: string; image: string }>(`/api/projects/${project.id}/links/preview-draft`, { url: l.destination })
      .then((p) => alive && setPage(p))
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [project.id, l.destination, l.app?.social?.title])
  const cardTitle = l.app?.social?.title || page?.title || l.title || bare(l.destination)
  const cardImage = l.app?.social?.image || page?.image
  const body = share?.text ?? text
  const [before, after] = share && body.includes(share.link) ? body.split(share.link) : [body, '']
  return (
    <Section title="Share on WhatsApp">
      <Stage
        hue={150}
        texture="cross"
        scene={
          <div className="flex flex-col items-center justify-center gap-4 sm:flex-row sm:gap-3">
            <Rise i={0} className={`${TILE} w-[260px] overflow-hidden`}>
              <div className="flex items-center gap-2 px-3 py-2.5 shadow-[0_1px_0_var(--neutral-4)]">
                <span className="flex size-7 items-center justify-center rounded-full bg-[#25D366] text-white">
                  <WaMark size={15} />
                </span>
                <span className="min-w-0 truncate text-[13px] font-medium text-fg-1">{share?.to ? `+${share.to}` : 'Any chat they pick'}</span>
              </div>
              <div aria-label="How the message looks in WhatsApp" className="flex justify-end bg-[oklch(0.96_0.012_90)] px-3 py-4 [background-image:radial-gradient(oklch(0_0_0/0.06)_0.75px,transparent_0.75px)] [background-size:12px_12px] dark:bg-[oklch(0.22_0.01_160)]">
                <motion.div layout transition={{ type: 'spring', duration: 0.3, bounce: 0 }} className="max-w-[94%] rounded-[10px] rounded-tr-[3px] bg-[oklch(0.93_0.06_150)] p-1 text-[13px] leading-[18px] text-[oklch(0.25_0.02_150)] shadow-[0_1px_1px_oklch(0_0_0/0.08)] dark:bg-[oklch(0.36_0.06_160)] dark:text-[oklch(0.96_0.01_150)]">
                  <div className="flex gap-2 rounded-[7px] bg-[oklch(0_0_0/0.05)] p-1.5 dark:bg-[oklch(0_0_0/0.18)]">
                    {cardImage ? (
                      <img src={cardImage} alt="" className="size-10 shrink-0 rounded-[5px] object-cover outline outline-1 -outline-offset-1 outline-black/10" />
                    ) : (
                      <span className="flex size-10 shrink-0 items-center justify-center rounded-[5px] bg-white/60 text-[oklch(0.45_0.1_150)] dark:bg-black/20">
                        <Link2 className="size-4" />
                      </span>
                    )}
                    <span className="min-w-0 self-center">
                      <span className="block truncate font-medium">{cardTitle}</span>
                      <span className="block truncate opacity-70">{host(l.short_url)}</span>
                    </span>
                  </div>
                  <p className="px-1.5 pt-1.5 pb-0.5 break-words whitespace-pre-wrap">
                    {before}
                    {share && <span className="text-[oklch(0.5_0.12_240)] underline dark:text-[oklch(0.8_0.09_220)]">{share.link}</span>}
                    {after}
                  </p>
                  <span className="flex items-center justify-end gap-0.5 px-1 text-[10px] opacity-60">
                    now <Check className="size-3 text-[oklch(0.6_0.13_235)]" />
                  </span>
                </motion.div>
              </div>
            </Rise>
            <Rise i={1}>
              <Arrow />
            </Rise>
            <Rise i={2}>
              <Opens project={project} l={l} />
            </Rise>
          </div>
        }
        title="Send it in a chat"
        line={l.app?.app_id ? 'People with the app land on the screen. Taps from WhatsApp count on their own.' : 'Taps from WhatsApp count on their own.'}
        action={
          <>
            <CopyButton size="sm" text={() => share?.text ?? text} label="Copy message" />
            <Button size="sm" variant="primary" leading={<WaMark size={14} />} disabled={!share || !!err} onClick={() => share && window.open(share.whatsapp_url, '_blank', 'noopener')}>
              Open WhatsApp
            </Button>
          </>
        }
      >
        <div className="grid gap-4 border-t border-[var(--neutral-4)] px-6 py-5 sm:grid-cols-[1fr_15rem]">
          <Field label="Message" description="Write {link} to put the link inside it.">
            <textarea value={text} onChange={(e) => setText(e.target.value)} rows={2} maxLength={2000} placeholder="New shoes just dropped" className={AREA} />
          </Field>
          <Field label="To one number" description="Optional.">
            <Input value={to} onChange={(e) => setTo(e.target.value)} placeholder="+1 555 0100" inputMode="tel" className="w-full" />
          </Field>
          {err && (
            <div className="sm:col-span-2">
              <FormError error={err} />
            </div>
          )}
        </div>
      </Stage>
    </Section>
  )
}

/** the link's settings as rows, each saving on its own (as in Settings) */
function LinkSettings({ l, base, canEdit, onSaved }: { l: Link; base: string; canEdit: boolean; onSaved: () => void }) {
  const [err, setErr] = useState<ApiError | null>(null)
  const save = async (body: Record<string, unknown>) => {
    setErr(null)
    try {
      await patch(base, body)
      onSaved()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Section title="Settings">
      <FormCard>
        <Row title="Name" help="Only you see it, in your list of links.">
          <TextSetting value={l.title} disabled={!canEdit} placeholder="Spring flyer" onSave={(v) => save({ title: v })} />
        </Row>
        <Row title="Goes to" help="Clicks go here. Changing it keeps the same short link.">
          <TextSetting value={l.destination} disabled={!canEdit} onSave={(v) => save({ destination: v })} wide />
        </Row>
        <Row title="Short name" help={`The part after ${bare(l.short_url).replace(l.slug, '')}. The old name keeps working for good, so printed QR codes and posted links never break.`}>
          <TextSetting value={l.slug} mono disabled={!canEdit} onSave={(v) => save({ slug: v })} />
        </Row>
        {(['source', 'medium', 'campaign'] as const).map((k) => (
          <Row key={k} title={{ source: 'Where it is posted', medium: 'Kind of placement', campaign: 'Campaign' }[k]} help={`utm_${k}`}>
            <TextSetting value={l.utm[k] ?? ''} disabled={!canEdit} placeholder={{ source: 'instagram', medium: 'social', campaign: 'spring-sale' }[k]} onSave={(v) => save({ utm: { ...l.utm, [k]: v } })} />
          </Row>
        ))}
        {l.app?.app_id && (
          <Row title="On computers" help={l.app.desktop_web || l.app.desktop_fallback ? `There's no app to open on a computer, so they go straight to ${host(l.app.desktop_fallback || l.destination)}.` : 'A page with a QR code to open it on a phone, and Continue on the web.'}>
            <PillSelect
              align="end"
              label="On computers"
              value={l.app.desktop_web || l.app.desktop_fallback ? 'web' : 'page'}
              onChange={(v) => canEdit && save({ app: { ...l.app, desktop_web: v === 'web', desktop_fallback: v === 'web' ? l.app?.desktop_fallback ?? '' : '' } })}
              options={COMPUTERS}
            />
          </Row>
        )}
        <Row title="Redirect" help={l.redirect_type === 301 ? 'Browsers may skip the short link on repeat visits, so some clicks are not counted.' : 'Every click comes through us and is counted.'}>
          <PillSelect align="end" label="Redirect" value={String(l.redirect_type)} onChange={(v) => save({ redirect_type: Number(v) })} options={[{ id: '302', label: 'Temporary (302)' }, { id: '307', label: 'Temporary, keeps the method (307)' }, { id: '301', label: 'Permanent (301)' }]} />
        </Row>
      </FormCard>
      <FormError error={err} className="mt-3" />
    </Section>
  )
}

function TextSetting({ value, placeholder, mono, wide, onSave, disabled }: { value: string; placeholder?: string; mono?: boolean; wide?: boolean; onSave: (v: string) => Promise<void>; disabled?: boolean }) {
  const [v, setV] = useState(value)
  const [seen, setSeen] = useState(value)
  const [busy, setBusy] = useState(false)
  if (value !== seen) (setSeen(value), setV(value))
  const dirty = v !== value
  return (
    <form className="flex w-full items-center gap-2 sm:w-auto" onSubmit={async (e) => (e.preventDefault(), dirty && (setBusy(true), await onSave(v).finally(() => setBusy(false))))}>
      <Input value={v} onChange={(e) => setV(e.target.value)} placeholder={placeholder} disabled={disabled} className={`w-full ${wide ? 'sm:w-80' : 'sm:w-56'} ${mono ? 'font-mono' : ''}`} />
      {dirty && !disabled && (
        <Button type="submit" variant="primary" disabled={busy}>
          Save
        </Button>
      )}
    </form>
  )
}
