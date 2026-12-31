import { useMemo, useState, type ReactNode } from 'react'
import { ExternalLink } from 'lucide-react'
import { Input } from '@platform/ui/components/controls'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect } from '@platform/ui/components/product'
import { BarChart } from '../components/BarChart'
import { Card } from '../components/Card'
import { Callout } from '../components/Dialog'
import { DotGlobe } from '../components/DotGlobe'
import { Section } from '../components/Profile'
import { Strip } from '../components/Stats'
import { countryName, flag } from '../lib/geo'
import { setParams, useLocation } from '../lib/router'
import { useStaff } from '../lib/staff'

/* ─────────────────────────────────────────────────────────
 * ADMIN, WEBSITE CHECKS: how clearlook.dev/check is doing
 *   strip    sites, checks, visits, how many of those checked, countries,
 *            and sites that joined Clearlook
 *   days     checks a day, beside the steps from a visit to an install
 *   where    the globe and the countries; where people came from; device
 *   what     what we found, kinds of site, how checks were answered, and
 *            what people did with the report
 *   sites    every site checked, newest first, with a search
 *   Daily totals only (internal/diagnosis/tally.go): a country never says
 *   which site was checked from it.
 * ───────────────────────────────────────────────────────── */

type Item = { key: string; name?: string; n: number; prev: number }
type Site = { host: string; state: string; kind?: string; runs: number; first_at: string; ran_at: string; hidden?: boolean; added?: boolean; installed?: boolean }
type Uses = {
  on: boolean
  days: number
  since: string
  places_at: string
  all_runs: number
  all_sites: number
  now: Record<string, number>
  prev: Record<string, number>
  by_day: { day: string; opened: number; asked: number; finished: number; new: number }[]
  lists: Record<string, Item[]>
  median_seconds: number | null
  added: number
  installed: number
  running: number
  sites: Site[]
}

const RANGES = [
  { id: '7', label: 'Last 7 days' },
  { id: '30', label: 'Last 30 days' },
  { id: '90', label: 'Last 90 days' },
  { id: '365', label: 'Last 12 months' },
]
const SOURCE: Record<string, string> = { direct: 'Typed or no link given', 'clearlook.dev': 'Our own website', other: 'Everything else' }
const DEVICE: Record<string, string> = { phone: 'Phone', computer: 'Computer', tablet: 'Tablet' }
const STATE: Record<string, [string, string]> = {
  healthy: ['Nothing blocking', 'bg-positive-soft text-positive-text'],
  problem: ['Problem found', 'bg-forecast-soft text-forecast-text'],
  unreachable: ["Didn't open", 'bg-danger-soft text-danger-text'],
  blocked_check: ['Turned us away', 'bg-[var(--neutral-3)] text-fg-3'],
}
const REFUSED: Record<string, string> = {
  address: 'Not a website address',
  not_public: 'Not a public website',
  private: 'Owner keeps it private',
  flagged: 'On Google’s unsafe list',
  person: 'Failed the person test',
  too_many: 'One person, too many checks',
  site_busy: 'One site, too many checks',
  busy: 'We were full',
  failed: "Didn't finish",
}
const SHARED: Record<string, string> = { link: 'Copied the link', whatsapp: 'WhatsApp', x: 'X', linkedin: 'LinkedIn', pdf: 'Saved as PDF' }

const num = (n = 0) => n.toLocaleString()
const change = (now = 0, prev = 0) => (prev ? ((now - prev) / prev) * 100 : null)
const day = (iso: string) => new Date(iso).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })

/** one list: the name over a soft bar of its share, then the number and the share */
function Bars({ items, name, icon, total, empty, onHover }: { items?: Item[]; name: (k: string) => string; icon?: (k: string) => ReactNode; total?: number; empty: string; onHover?: (k: string | null) => void }) {
  const [all, setAll] = useState(false)
  if (!items?.length) return <p className="m-auto px-6 py-10 text-center text-md text-pretty text-fg-3">{empty}</p>
  const sum = total || items.reduce((a, x) => a + x.n, 0)
  const top = items[0].n
  return (
    <>
      <ul className="flex flex-col gap-0.5 p-2" onMouseLeave={() => onHover?.(null)}>
        {items.slice(0, all ? undefined : 7).map((x) => (
          <li key={x.key} className="relative flex h-9 items-center gap-2.5 px-2.5 text-md" onMouseEnter={() => onHover?.(x.key)}>
            <span aria-hidden className="absolute inset-y-0.5 left-0 rounded-[6px] bg-accent-soft" style={{ width: `${Math.max(1.5, (100 * x.n) / top)}%` }} />
            {icon && <span className="relative flex w-5 shrink-0 justify-center text-[15px] leading-none">{icon(x.key)}</span>}
            <span className="relative min-w-0 flex-1 truncate text-fg-1" title={name(x.key) || x.name}>{x.name || name(x.key)}</span>
            <span className="tabular relative shrink-0 text-fg-1">{num(x.n)}</span>
            <span className="tabular relative w-10 shrink-0 text-right text-sm text-fg-3">{Math.round((100 * x.n) / Math.max(1, sum))}%</span>
          </li>
        ))}
      </ul>
      {items.length > 7 && (
        <div className="px-3 pb-3">
          <Button size="sm" variant="ghost" onClick={() => setAll(!all)}>{all ? 'Show fewer' : `Show all ${items.length}`}</Button>
        </div>
      )}
    </>
  )
}

/** from opening the page to our script on their site */
function Steps({ u }: { u: Uses }) {
  const read = u.lists.read?.find((x) => x.key === 'own')?.n ?? 0
  const steps: [string, number][] = [
    ['Opened the page', u.now.opened ?? 0],
    ['Pressed Check', u.now.asked ?? 0],
    ['Read their report', read],
    ['Pressed See my real visitors', u.now.install ?? 0],
    ['Added the site', u.added],
    ['Installed Clearlook', u.installed],
  ]
  const top = Math.max(1, ...steps.map(([, n]) => n))
  return (
    <ul className="flex flex-1 flex-col justify-center gap-3 px-4 py-4">
      {steps.map(([label, n], i) => (
        <li key={label}>
          <div className="flex items-baseline justify-between gap-3 text-md">
            <span className="min-w-0 truncate text-fg-2">{label}</span>
            <span className="tabular shrink-0 text-fg-1">{num(n)}</span>
          </div>
          <div className="mt-1 h-2 overflow-hidden rounded-full bg-[var(--neutral-3)]">
            <div className="h-full rounded-full bg-accent transition-[width] duration-500 ease-[cubic-bezier(0.32,0.72,0,1)]" style={{ width: `${(100 * n) / top}%`, opacity: 1 - i * 0.12 }} />
          </div>
        </li>
      ))}
    </ul>
  )
}

function Sites({ sites, all }: { sites: Site[]; all: number }) {
  const [find, setFind] = useState('')
  const [more, setMore] = useState(false)
  const rows = useMemo(() => sites.filter((s) => s.host.includes(find.trim().toLowerCase())), [sites, find])
  return (
    <Section title="Websites checked" count={all} action={<Input aria-label="Find a website" placeholder="Find a website" value={find} onChange={(e) => setFind(e.target.value)} className="w-[200px]" />}>
      {rows.length === 0 ? (
        <p className="text-md text-fg-3">{find ? 'No website by that name was checked.' : 'No website was checked yet.'}</p>
      ) : (
        <div className="overflow-x-auto rounded-[10px] bg-raised shadow-control">
          <table className="w-full min-w-[680px] text-md">
            <thead>
              <tr className="text-left text-sm text-fg-3">
                {['Website', 'What we found', 'Kind of site', 'Checks', 'First', 'Latest'].map((h, i) => (
                  <th key={h} className={`px-3 py-2.5 font-normal whitespace-nowrap ${i > 2 ? 'text-right' : ''}`}>{h}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.slice(0, more ? undefined : 20).map((s) => (
                <tr key={s.host} className="border-t border-[var(--neutral-4)]">
                  <td className="px-3 py-2">
                    <span className="flex items-center gap-2 whitespace-nowrap">
                      {s.hidden ? (
                        <span className="text-fg-1">{s.host}</span>
                      ) : (
                        <a href={`https://clearlook.dev/check/${s.host}`} target="_blank" rel="noopener noreferrer" className="group flex items-center gap-1.5 text-fg-1 hover-fine:text-accent-text">
                          {s.host}
                          <ExternalLink aria-hidden className="size-3.5 text-fg-4 opacity-0 transition-opacity duration-150 group-hover:opacity-100" />
                        </a>
                      )}
                      {s.added && <span className="rounded-2xs bg-accent-soft px-1.5 py-px text-xs font-medium text-accent-text">{s.installed ? 'Uses Clearlook' : 'Added'}</span>}
                      {s.hidden && <span className="rounded-2xs bg-[var(--neutral-3)] px-1.5 py-px text-xs font-medium text-fg-3">Private</span>}
                    </span>
                  </td>
                  <td className="px-3 py-2">{STATE[s.state] ? <span className={`rounded-2xs px-1.5 py-px text-xs font-medium whitespace-nowrap ${STATE[s.state][1]}`}>{STATE[s.state][0]}</span> : <span className="text-fg-3">{s.state}</span>}</td>
                  <td className="px-3 py-2 whitespace-nowrap text-fg-2">{s.kind || <span className="text-fg-4">Not sure</span>}</td>
                  <td className="tabular px-3 py-2 text-right text-fg-1">{num(s.runs)}</td>
                  <td className="tabular px-3 py-2 text-right whitespace-nowrap text-fg-3">{day(s.first_at)}</td>
                  <td className="tabular px-3 py-2 text-right whitespace-nowrap text-fg-3">{day(s.ran_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {rows.length > 20 && (
        <div className="mt-3">
          <Button size="sm" onClick={() => setMore(!more)}>{more ? 'Show 20' : `Show all ${rows.length}`}</Button>
        </div>
      )}
    </Section>
  )
}

export function ChecksTab() {
  const q = new URLSearchParams(useLocation().search).get('days')
  const days = RANGES.some((r) => r.id === q) ? q! : '30'
  const { data: u, error } = useStaff<Uses>(`/api/staff/checks?days=${days}`)
  const [over, setOver] = useState<string | null>(null)
  if (error) return <div className="mt-8"><Callout tone="danger">{error}</Callout></div>
  if (!u) return <div className="mt-8 h-[120px] animate-pulse rounded-[10px] bg-[var(--neutral-3)]" />
  const L = u.lists
  const places = (L.asked_country ?? []).filter((x) => x.key !== 'unknown')
  const none = u.places_at ? 'None in this time.' : 'Fills in with the next check.'
  // a year is read by the month, so the bars stay wide enough to see
  const months = u.days > 90
  const bars = new Map<string, { again: number; fresh: number }>()
  for (const d of u.by_day) {
    const k = (months ? d.day.slice(0, 7) + '-01' : d.day) + 'T00:00:00Z'
    const b = bars.get(k) ?? { again: 0, fresh: 0 }
    bars.set(k, { fresh: b.fresh + d.new, again: b.again + Math.max(0, d.finished - d.new) })
  }
  const times = [...bars.keys()]
  const did: Item[] = [
    ...(L.prompt ?? []).reduce<Item[]>((a, x) => ((a[0].n += x.n), a), [{ key: 'Copied a fix for their AI tool', n: 0, prev: 0 }]),
    ...(L.shared ?? []).map((x) => ({ ...x, key: SHARED[x.key] ? (x.key === 'link' || x.key === 'pdf' ? SHARED[x.key] : `Shared on ${SHARED[x.key]}`) : x.key })),
    { key: 'Compared a competitor', n: u.now.compared ?? 0, prev: 0 },
    { key: 'Opened the technical checks', n: u.now.technical ?? 0, prev: 0 },
    { key: 'Asked an assistant about the site', n: u.now.asked_ai ?? 0, prev: 0 },
    { key: 'Told us the kind of site', n: u.now.kind ?? 0, prev: 0 },
    { key: 'Opened a shared report', n: L.read?.find((x) => x.key === 'link')?.n ?? 0, prev: 0 },
  ].filter((x) => x.n > 0).sort((a, b) => b.n - a.n)
  return (
    <>
      <div className="mt-6 flex flex-wrap items-center justify-between gap-3">
        <p className="text-md text-fg-3">
          {num(u.all_sites)} {u.all_sites === 1 ? 'website' : 'websites'} and {num(u.all_runs)} {u.all_runs === 1 ? 'check' : 'checks'} {u.since && `since ${new Date(u.since).toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric' })}`}
          {u.running > 0 && `. ${u.running} running now`}
        </p>
        <PillSelect label="Time" align="end" value={days} options={RANGES} onChange={(v) => setParams({ days: v === '30' ? null : v })} />
      </div>
      <Strip
        items={[
          { label: 'New websites', value: num(u.now.new), change: change(u.now.new, u.prev.new) },
          { label: 'Checks run', value: num(u.now.finished), change: change(u.now.finished, u.prev.finished), note: u.median_seconds == null ? undefined : `about ${u.median_seconds} s each` },
          { label: 'Page visits', value: num(u.now.opened), change: change(u.now.opened, u.prev.opened) },
          { label: 'Visits that checked', value: u.now.opened ? `${Math.min(100, Math.round((100 * (u.now.asked ?? 0)) / u.now.opened))}%` : '–' },
          { label: 'Countries', value: num(places.length), note: places[0] && countryName(places[0].key) },
          { label: 'Joined Clearlook', value: num(u.added), note: u.added ? `${num(u.installed)} installed` : undefined },
        ]}
      />
      <div className="mt-8 grid gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <Card label="Checks" title="Checks">
          <div className="p-3">
            <BarChart
              lines={[
                { name: 'New websites', color: 'var(--accent)', rows: times.map((t) => ({ t, value: bars.get(t)!.fresh })) },
                { name: 'Checked again', color: 'color-mix(in oklab, var(--accent) 40%, var(--panel))', rows: times.map((t) => ({ t, value: bars.get(t)!.again })) },
              ]}
              times={times}
              interval={months ? 'month' : 'day'}
              tz="UTC"
              height={240}
              compact
            />
          </div>
        </Card>
        <Card label="From a visit to a customer" title="From a visit to a customer">
          <Steps u={u} />
        </Card>
      </div>
      <div className="mt-4 grid gap-4 lg:grid-cols-2">
        <div className="lg:col-span-2">
          <Card label="Countries" title="Countries" action={<a href="https://db-ip.com" target="_blank" rel="noopener noreferrer" className="text-sm text-fg-4 hover-fine:text-fg-2">IP geolocation by DB-IP</a>}>
            <div className="grid flex-1 items-center md:grid-cols-[minmax(0,1fr)_320px]">
              <div className="flex min-h-[200px] flex-col self-stretch">
                <Bars items={L.asked_country} name={(k) => (k === 'unknown' ? 'Not known' : countryName(k))} icon={(k) => (k === 'unknown' ? null : flag(k))} empty={none} onHover={(k) => setOver(k === 'unknown' ? null : k)} />
              </div>
              <div className="h-[300px] border-t border-[var(--neutral-4)] p-3 md:border-t-0 md:border-l">
                <DotGlobe rows={places.map((x) => ({ key: x.key, visitors: x.n }))} focus={over} of={['check', 'checks']} />
              </div>
            </div>
          </Card>
        </div>
        <Card label="Where they came from" title="Where they came from">
          <Bars items={L.opened_source} name={(k) => SOURCE[k] ?? k} empty={none} />
        </Card>
        <Card label="Device" title="Device">
          <Bars items={L.opened_device} name={(k) => DEVICE[k] ?? k} empty={none} />
        </Card>
        <Card label="What we found" title="What we found">
          <Bars items={L.state} name={(k) => STATE[k]?.[0] ?? k} empty={none} />
        </Card>
        <Card label="Kinds of site" title="Kinds of site">
          <Bars items={L.site_kind} name={(k) => k} empty={none} />
        </Card>
        <Card label="Most common problems" title="Most common problems">
          <Bars items={L.finding} name={(k) => k} total={u.now.finished} empty={none} />
        </Card>
        <Card label="Built with" title="Built with">
          <Bars items={L.platform} name={(k) => k} total={u.now.finished} empty={none} />
        </Card>
        <Card label="What they did next" title="What they did next">
          <Bars items={did} name={(k) => k} total={u.now.read} empty={none} />
        </Card>
        <Card label="Turned away" title="Turned away">
          <Bars items={merge(L.refused, L.ended)} name={(k) => REFUSED[k] ?? k} total={u.now.asked} empty="Nobody was turned away." />
        </Card>
      </div>
      <Sites sites={u.sites} all={u.all_sites} />
    </>
  )
}

/** refused at the door, and checks that ended with no report */
function merge(...lists: (Item[] | undefined)[]) {
  const by = new Map<string, Item>()
  for (const x of lists.flatMap((l) => l ?? [])) by.set(x.key, { ...x, n: x.n + (by.get(x.key)?.n ?? 0) })
  return [...by.values()].sort((a, b) => b.n - a.n)
}
