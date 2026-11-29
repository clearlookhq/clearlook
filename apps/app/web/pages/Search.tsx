import { useEffect, useState } from 'react'
import { Button } from '@platform/ui/components/primitives'
import { PillSelect, TextTabs } from '@platform/ui/components/product'
import { api, del, put, useResource, type ApiError, type Project } from '../lib/api'
import { Card } from '../components/Card'
import { EmptyState } from '../components/EmptyState'
import { FormError } from '../components/ErrorNote'
import { LineChart } from '../components/LineChart'
import { Loading } from '../components/Loading'
import { Rows } from '../components/Rows'

/* ─────────────────────────────────────────────────────────
 * SEARCH (Databuddy PRD DD-2): Google Search Console, read-only
 *   connect   Google's consent page in a small window (read-only)
 *   property  pick which Search Console property this project reads
 *   tiles     clicks · seen · click rate · average position
 *   chart     clicks a day (Google's figures settle two days late)
 *   tabs      searches · nearly page one · seen but skipped · pages
 *             (pages carry what Google visitors who landed there paid)
 * ───────────────────────────────────────────────────────── */

type Row = { key: string; clicks: number; impressions: number; ctr: number; position: number; revenue?: number; lcp?: number; errors?: number }
type Conn = { ready: boolean; connected: boolean; site: string; email: string; sites?: string[] }
type Report = {
  site: string
  from: string
  to: string
  totals?: Row
  days: Row[]
  queries: Row[]
  nearly_page_one: Row[]
  seen_but_skipped: Row[]
  pages: Row[]
}
const n = (v: number) => Math.round(v).toLocaleString()
const path = (u: string) => {
  try {
    return new URL(u).pathname
  } catch {
    return u
  }
}
const siteName = (s: string) => s.replace(/^sc-domain:/, '').replace(/^https?:\/\//, '').replace(/\/$/, '')

const TABS = [
  { id: 'queries', label: 'Searches' },
  { id: 'nearly_page_one', label: 'Nearly page one' },
  { id: 'seen_but_skipped', label: 'Seen but skipped' },
  { id: 'pages', label: 'Pages' },
] as const
type Tab = (typeof TABS)[number]['id']
const NOTE: Record<Tab, string> = {
  queries: '',
  nearly_page_one: 'Ranked 8 to 20: a better page or a few links could move these onto page one.',
  seen_but_skipped: 'On page one and often shown, but rarely clicked: the title and description need work.',
  pages: 'Speed is how long the main content took to show for people who came from Google (75th percentile); errors are what their visits hit.',
}

export function SearchPage({ project }: { project: Project }) {
  const conn = useResource<Conn>(`/api/projects/${project.id}/search/connection`)
  const c = conn.data
  const ready = !!c?.connected && !!c.site
  const rep = useResource<Report>(ready ? `/api/projects/${project.id}/search` : null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [tab, setTab] = useState<Tab>('queries')
  const admin = project.role !== 'viewer' && project.role !== 'editor'

  // the consent window posts back when it's done
  useEffect(() => {
    const on = (e: MessageEvent) => {
      if (e.origin === location.origin && e.data?.type === 'clearlook:gsc') conn.reload()
    }
    window.addEventListener('message', on)
    return () => window.removeEventListener('message', on)
  }, [conn])

  const connect = async () => {
    setErr(null)
    try {
      const r = await api<{ url: string }>(`/api/projects/${project.id}/search/connect`, {})
      window.open(r.url, 'gsc', 'width=520,height=680')
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const pick = async (site: string) => {
    setBusy(true)
    try {
      await put(`/api/projects/${project.id}/search/site`, { site })
      conn.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
    setBusy(false)
  }
  const disconnect = async () => {
    await del(`/api/projects/${project.id}/search/connection`).catch(() => {})
    conn.reload()
  }

  const r = rep.data
  const t = r?.totals
  const rows = r ? r[tab] : []
  return (
    <div className="pb-24">
      <header className="mx-auto flex w-full max-w-[1120px] flex-wrap items-end justify-between gap-3 px-4 pt-8 sm:px-8">
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Search</h1>
          <p className="mt-0.5 text-md text-fg-3">{ready ? `${siteName(c!.site)} on Google, last 28 days` : 'What people search on Google before they find you.'}</p>
        </div>
        {ready && admin && (
          <Button size="sm" variant="secondary" onClick={disconnect}>
            Disconnect
          </Button>
        )}
      </header>
      <div className="mx-auto w-full max-w-[1120px] px-4 pt-6 sm:px-8">
        {conn.loading && !c && <Loading label="Loading" />}
        {c && !c.ready && <EmptyState art="search" title="Google isn't set up on this server" body="Search Console uses the server's Google sign-in. Add a Google client to the server's settings, then connect here." />}
        {c?.ready && !c.connected && (
          <EmptyState art="search" title="Connect Google Search Console" body="See the searches that bring people, the pages they land on, and what those visitors paid. Clearlook can only read; it never changes anything in Google.">
            {admin ? <Button onClick={connect}>Connect Search Console</Button> : <p className="text-sm text-fg-3">Ask an admin of this project to connect it.</p>}
            <FormError error={err} />
          </EmptyState>
        )}
        {c?.connected && !c.site && (
          <EmptyState art="search" title="Pick a property" body={c.sites?.length ? `Connected as ${c.email || 'your Google account'}. Which site should this project read?` : 'This Google account has no verified Search Console property. Add your site in Search Console, then come back.'}>
            {!!c.sites?.length && admin && <PillSelect label="Property" value={'' as string} placeholder="Choose a property" options={c.sites.map((s) => ({ id: s, label: siteName(s) }))} onChange={(v) => !busy && pick(v)} />}
            <FormError error={err} />
          </EmptyState>
        )}
        {ready && rep.loading && !r && <Loading label="Asking Google" />}
        {ready && rep.error && !r && <EmptyState art="error500" title="Google didn't answer" body={rep.error.message} />}
        {r && (
          <div className="flex flex-col gap-4">
            <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
              {[
                ['Clicks', t ? n(t.clicks) : '0'],
                ['Seen in results', t ? n(t.impressions) : '0'],
                ['Click rate', t ? `${t.ctr}%` : '0%'],
                ['Average position', t ? String(t.position) : 'None'],
              ].map(([k, v]) => (
                <div key={k} className="rounded-[12px] bg-panel px-4 py-3.5 shadow-[0_0_0_1px_var(--neutral-6)]">
                  <p className="text-sm text-fg-3">{k}</p>
                  <p className="tabular mt-1 text-2xl leading-8 font-medium tracking-[-0.01em] text-fg-1">{v}</p>
                </div>
              ))}
            </div>
            <Card label="Clicks from Google" title="Clicks from Google">
              <div className="p-3.5">
                <LineChart name="Clicks" labels={r.days.map((d) => d.key)} series={r.days.map((d) => d.clicks)} format={n} height={200} />
              </div>
            </Card>
            <Card label="Google searches" title="Google searches" action={<TextTabs items={TABS.map((x) => ({ ...x }))} value={tab} onChange={(v) => setTab(v as Tab)} />}>
              {NOTE[tab] && <p className="border-b border-[var(--neutral-5)] px-3.5 py-2.5 text-sm text-pretty text-fg-3">{NOTE[tab]}</p>}
              {tab === 'pages' ? (
                <Rows
                  rows={rows}
                  cols={['Page', 'Clicks', 'Speed', 'Errors', 'Paid']}
                  cells={(x) => [
                    path(x.key),
                    n(x.clicks),
                    x.lcp ? <span key="s" className={x.lcp > 4000 ? 'text-danger-text' : x.lcp > 2500 ? 'text-warning-text' : ''}>{(x.lcp / 1000).toFixed(1)} s</span> : '',
                    x.errors ? <span key="e" className="text-danger-text">{n(x.errors)}</span> : '',
                    x.revenue ? n(x.revenue) : '',
                  ]}
                  empty="No pages in this range."
                />
              ) : (
                <Rows
                  rows={rows}
                  cols={['Search', 'Clicks', 'Seen', 'Rate', 'Position']}
                  cells={(x) => [x.key, n(x.clicks), n(x.impressions), `${x.ctr}%`, String(x.position)]}
                  empty={tab === 'queries' ? 'No searches in this range.' : 'Nothing here right now.'}
                />
              )}
            </Card>
          </div>
        )}
      </div>
    </div>
  )
}
