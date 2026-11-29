import { AnimatePresence, motion } from 'motion/react'
import { Loading } from '../components/Loading'
import { useEffect, useMemo, useState } from 'react'
import { Clock, Copy, Download, Link2, Megaphone, MousePointerClick, Pause, Play, QrCode, ShieldAlert, Trash2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, PillSelect } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, patch, useResource, type ApiError, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { Dialog, Field, RadioCard } from '../components/Dialog'
import { TEMPLATE_LOGOS } from '../components/TemplateLogos'
import { EmptyState } from '../components/EmptyState'
import { Breakdown, Spark } from '../components/MiniCharts'
import { TimeChart } from '../components/TimeChart'
import { Chip, Chips, Crumbs, FormCard, Mark, READING, Row, Section, Title } from '../components/Profile'
import { countryName, flag } from '../lib/geo'
import { eventLabel } from '../lib/eventNames'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { span } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * LINKS (PRD 30.3)
 *   list       one field: "Paste the page you want to share"; the
 *              short link answers at once with Copy and its QR code.
 *              Rows: short link, where it goes, 14 day line, clicks
 *   templates  a tile per campaign kind; asks only the page and a name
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


export function LinksPage({ project, admin = false }: { project: Project; admin?: boolean }) {
  const { path, search } = useLocation()
  const id = path.split('/')[4]
  if (id) return <LinkView project={project} id={decodeURIComponent(id)} />
  const tab = new URLSearchParams(search).get('tab')
  return <LinksHome project={project} admin={admin} tab={tab === 'templates' || tab === 'domains' ? tab : 'links'} />
}

/* ── home ─────────────────────────────────────────────── */

function LinksHome({ project, tab, admin }: { project: Project; tab: 'links' | 'templates' | 'domains'; admin: boolean }) {
  const [q, setQ] = useState('')
  const [debounced, setDebounced] = useState('')
  useEffect(() => {
    const t = setTimeout(() => setDebounced(q), 250)
    return () => clearTimeout(t)
  }, [q])
  const r = useResource<{ links: Link[]; domains: string[]; instance_prefix: string; scanning: boolean }>(`/api/projects/${project.id}/links${debounced ? `?q=${encodeURIComponent(debounced)}` : ''}`)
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
        <IconToggle
          value={tab}
          onChange={(v) => setParams({ tab: v === 'links' ? null : v })}
          items={[
            { id: 'links', label: 'Links', count: r.data ? links.length : undefined },
            { id: 'templates', label: 'Templates' },
            { id: 'domains', label: 'Domains' },
          ]}
        />
      </header>

      {tab === 'links' && (
        <>
          {canEdit && (
            <div className={`${COLUMN} pt-6`}>
              <Shorten project={project} domains={r.data?.domains ?? []} prefix={r.data?.instance_prefix ?? ''} onMade={r.reload} />
            </div>
          )}
          {links.length > 0 && (
            <div className={`${COLUMN} pt-6`}>
              <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find a link" aria-label="Find a link" className="w-full sm:w-72" />
            </div>
          )}
          <div className={`${COLUMN} pt-4`}>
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
                        <span className="block truncate font-mono text-md text-fg-1">{bare(l.short_url)}</span>
                        <span className="block truncate text-sm text-fg-3">
                          {l.status !== 'active' && <span className={l.status === 'flagged' ? 'text-danger-text' : 'text-warning-text'}>{STATUS[l.status]} · </span>}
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
            {admin && r.data && !r.data.scanning && links.length > 0 && (
              <p className="mt-3 text-sm text-pretty text-fg-4">
                Links are not checked for phishing or malware yet. To turn this on, add a free Google Safe Browsing key to the server as <code className="rounded-[4px] bg-pressed px-1 font-mono text-[12px]">SAFE_BROWSING_API_KEY</code>.
              </p>
            )}
          </div>
        </>
      )}
      {tab === 'templates' && <Templates project={project} />}
      {tab === 'domains' && <Domains project={project} />}
    </div>
  )
}

/** the one field (30.3): paste, and the short link is there with its QR code */
function Shorten({ project, domains, prefix, onMade }: { project: Project; domains: string[]; prefix: string; onMade: () => void }) {
  const [dest, setDest] = useState('')
  const [domain, setDomain] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [made, setMade] = useState<Link | null>(null)
  const go = async () => {
    setBusy(true)
    setErr(null)
    try {
      const l = await api<Link>(`/api/projects/${project.id}/links`, { destination: dest, domain })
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
      <form onSubmit={(e) => (e.preventDefault(), go())} className="flex flex-wrap items-center gap-2">
        {domains.length > 0 && <PillSelect label="Domain" value={domain} onChange={setDomain} options={[{ id: '', label: bare(prefix).replace(/\/$/, '') }, ...domains.map((d) => ({ id: d, label: d }))]} />}
        <Input value={dest} onChange={(e) => setDest(e.target.value)} placeholder="Paste the page you want to share" aria-label="Paste the page you want to share" className="min-w-0 flex-1 sm:max-w-[440px]" autoComplete="off" spellCheck={false} />
        <Button variant="primary" type="submit" disabled={busy || !dest.trim()}>
          {busy ? 'Shortening…' : 'Shorten'}
        </Button>
      </form>
      {err && (
        <p className="mt-2 text-md text-danger-text" role="alert">
          {err.message}
        </p>
      )}
      <AnimatePresence initial={false}>
        {made && (
          <motion.div key={made.id} initial={{ opacity: 0, y: -4, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0 }} transition={{ duration: 0.3, ease: EASE }} className={`mt-3 flex max-w-[560px] items-center gap-3 rounded-[12px] ${PANEL} p-2.5`}>
            <img src={`/api/projects/${project.id}/links/${made.id}/qr`} alt="" className="size-14 rounded-[6px] bg-white" />
            <span className="min-w-0 flex-1">
              <span className="block truncate font-mono text-md text-fg-1">{bare(made.short_url)}</span>
              <span className="block truncate text-sm text-fg-3">to {bare(made.destination)}</span>
            </span>
            <Button size="sm" leading={<Copy />} onClick={() => navigator.clipboard?.writeText(made.short_url)}>
              Copy
            </Button>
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

function Templates({ project }: { project: Project }) {
  const r = useResource<{ templates: { id: string; name: string; source: string; medium: string; note: string }[] }>(`/api/projects/${project.id}/links/templates`)
  const [pick, setPick] = useState<{ id: string; name: string; note: string } | null>(null)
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
  return (
    <div className={`${COLUMN} pt-6`}>
      <p className="mb-4 text-md text-fg-3">Pick where the link will be posted. We tag it so its visits land in the right channel.</p>
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {(r.data?.templates ?? []).map((t) => (
          <RadioCard key={t.id} on={false} icon={TEMPLATE_LOGOS[t.id]} title={t.name} detail={`${t.source} · ${t.medium}`} onClick={() => (setPick(t), setErr(null))} />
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

type Stats = { clicks: number; bots: number; visitors: number; qr: number; series: { t: string; value: number }[]; countries: { key: string; n: number }[]; devices: { key: string; n: number }[]; browsers: { key: string; n: number }[]; referrers: { key: string; n: number }[] }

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
  const tone = l.status === 'flagged' ? 'var(--danger)' : l.status === 'paused' ? 'var(--neutral-8)' : 'var(--accent)'
  const breakdown = (rows: { key: string; n: number }[] | undefined, label?: (k: string) => string) => (rows ?? []).map((x) => ({ key: x.key, label: label ? label(x.key) : x.key, value: Number(x.n) }))
  return (
    <div className="pb-24">
      <Crumbs project={project} trail={[{ label: 'Links', to: `/p/${project.id}/links` }]} here={bare(l.short_url)} avatar={<span className="size-2 rounded-full" style={{ background: tone }} />} loading={r.loading}>
        <span className="flex items-center gap-1.5">
          <Button size="sm" leading={<Copy />} onClick={() => navigator.clipboard?.writeText(l.short_url)}>
            Copy link
          </Button>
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
          <Chip icon={<span className="size-2 rounded-full" style={{ background: tone }} />}>{STATUS[l.status]}</Chip>
          <Chip icon={<MousePointerClick />}>{(st?.clicks ?? 0).toLocaleString()} clicks</Chip>
          <Chip icon={<QrCode />}>{(st?.qr ?? 0).toLocaleString()} scans</Chip>
          {l.utm.campaign && <Chip icon={<Megaphone />}>{l.utm.campaign}</Chip>}
          <Chip icon={<Clock />}>Made {span(Date.now() - Date.parse(l.created_at))} ago</Chip>
        </Chips>
        {l.status === 'flagged' && (
          <p className="mt-5 flex items-start gap-2 rounded-[10px] bg-danger-soft px-3.5 py-2.5 text-md text-danger-text">
            <ShieldAlert className="mt-0.5 size-4 shrink-0" /> Visitors see a warning before they go on, because it was reported as {l.flag_reason === 'reports' ? 'unsafe by several people' : l.flag_reason}. If that is a mistake, contact the server's owner.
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

        {(st?.clicks ?? 0) > 0 && <AfterClick project={project} id={id} />}

        <QR project={project} l={l} canEdit={canEdit} onSaved={r.reload} />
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

const FGS = ['#000000', '#1d4ed8', '#0f766e', '#7c3aed', '#be185d', '#c2410c']

function QR({ project, l, canEdit, onSaved }: { project: Project; l: Link; canEdit: boolean; onSaved: () => void }) {
  const [fg, setFg] = useState(l.qr_style.fg ?? '#000000')
  const [shape, setShape] = useState(l.qr_style.shape ?? 'square')
  const src = `/api/projects/${project.id}/links/${l.id}/qr?fg=${encodeURIComponent(fg)}&shape=${shape}`
  const save = async (next: { fg?: string; shape?: string }) => {
    if (!canEdit) return
    await patch(`/api/projects/${project.id}/links/${l.id}`, { qr_style: { fg: next.fg ?? fg, bg: '#ffffff', shape: next.shape ?? shape } })
    onSaved()
  }
  return (
    <Section title="QR code">
      <div className="flex flex-wrap items-start gap-6">
        <div className={`rounded-[12px] ${PANEL} p-3`}>
          <img src={src} alt={`QR code for ${bare(l.short_url)}`} className="size-44 bg-white" />
        </div>
        <div className="flex min-w-[220px] flex-1 flex-col gap-4">
          <Field label="Colour">
            <div className="flex items-center gap-2">
              {FGS.map((c) => (
                <button key={c} type="button" aria-label={`Colour ${c}`} aria-pressed={fg === c} onClick={() => (setFg(c), save({ fg: c }))} className="size-6 rounded-full transition-[transform,scale] duration-150 hover-fine:scale-110 active:scale-[0.94]" style={{ background: c, boxShadow: fg === c ? `0 0 0 2px var(--panel), 0 0 0 4px ${c}` : 'inset 0 0 0 1px oklch(0 0 0 / 0.1)' }} />
              ))}
            </div>
          </Field>
          <Field label="Dots">
            <div className="flex">
              <IconToggle value={shape} onChange={(v) => (setShape(v), save({ shape: v }))} items={[{ id: 'square', label: 'Square' }, { id: 'round', label: 'Round' }]} />
            </div>
          </Field>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" leading={<Download />} onClick={() => window.open(`${src}&download=1`)}>
              SVG for print
            </Button>
            <Button size="sm" leading={<Download />} onClick={() => window.open(`${src}&format=png&size=1024&download=1`)}>
              PNG image
            </Button>
          </div>
          <p className="text-sm text-fg-3">Scans are counted apart from clicks.</p>
        </div>
      </div>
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
        <Row title="Short name" help={`The part after ${bare(l.short_url).replace(l.slug, '')}. The old name stops working for 30 days.`}>
          <TextSetting value={l.slug} mono disabled={!canEdit} onSave={(v) => save({ slug: v })} />
        </Row>
        {(['source', 'medium', 'campaign'] as const).map((k) => (
          <Row key={k} title={{ source: 'Where it is posted', medium: 'Kind of placement', campaign: 'Campaign' }[k]} help={`utm_${k}`}>
            <TextSetting value={l.utm[k] ?? ''} disabled={!canEdit} placeholder={{ source: 'instagram', medium: 'social', campaign: 'spring-sale' }[k]} onSave={(v) => save({ utm: { ...l.utm, [k]: v } })} />
          </Row>
        ))}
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
