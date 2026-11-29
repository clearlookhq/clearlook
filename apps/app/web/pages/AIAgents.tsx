import { useMemo, useState } from 'react'
import { IconToggle } from '@platform/ui/components/patterns'
import { useResource, type Project } from '../lib/api'
import { setParams, useLocation } from '../lib/router'
import { PRESETS, rangeFor, type Preset } from '../lib/dates'
import { DateRange } from '../components/DateRange'
import { Card } from '../components/Card'
import { EmptyState } from '../components/EmptyState'
import { Loading } from '../components/Loading'
import { SendToAgent } from '../components/SendToAgent'
import { CopyBlock, Rows } from '../components/Rows'

/* ─────────────────────────────────────────────────────────
 * AI AGENTS (Databuddy PRD DD-1)
 *   tiles     people AI sent · what they paid · crawler reads · pages read
 *   people    AI assistants that sent visitors, with the money they
 *             brought; the pages those visitors land on
 *   crawlers  each AI bot: who runs it, training / search / answers,
 *             reads and pages, last seen (reported by the site's server)
 *   pages     what AI reads most, and whether people visit it at all
 *   files     an llms.txt draft from the site's top pages; robots.txt
 *             lines that keep training bots out and let search in
 * ───────────────────────────────────────────────────────── */

type Data = {
  visitors: number
  assistants: { name: string; visitors: number; revenue?: number }[]
  landing: { name: string; visitors: number }[]
  bots: { name: string; operator: string; kind: 'training' | 'search' | 'answers'; reads: number; pages: number; last: string }[]
  pages: { path: string; reads: number; bots: number; people: number }[]
  top_pages: string[]
  known_bots: { Name: string; Operator: string; Kind: string }[]
}
const KIND: Record<string, string> = { training: 'Training', search: 'Search', answers: 'Answers' }

export function AIAgentsPage({ project }: { project: Project }) {
  const { search } = useLocation()
  const preset = (PRESETS.find((r) => r.id === new URLSearchParams(search).get('range'))?.id ?? '30d') as Preset
  const range = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const q = new URLSearchParams({ from: range.from.slice(0, 10), to: range.to.slice(0, 10) })
  const r = useResource<Data>(`/api/projects/${project.id}/ai?${q}`)
  const d = r.data
  const [robots, setRobots] = useState<'training' | 'all' | 'none'>('training')
  const reads = d?.bots.reduce((a, b) => a + b.reads, 0) ?? 0
  const money = d?.assistants.reduce((a, b) => a + (b.revenue ?? 0), 0) ?? 0
  const canEdit = project.role !== 'viewer'

  const llms = useMemo(() => {
    if (!d) return ''
    // public pages only: signed-in app screens and account pages don't belong in a guide for AI
    const app = /^\/(app|login|signin|sign-in|signup|sign-up|register|onboarding|account|settings|admin|dashboard|auth|checkout|cart)(\/|$)/
    const pages = d.top_pages.filter((p) => p && p !== '/' && !app.test(p)).slice(0, 10)
    return `# ${project.name}\n\n> One sentence on what ${project.name} is and who it's for.\n\n## Pages\n${(pages.length ? pages : ['/pricing', '/docs']).map((p) => `- [${p}](https://your-site.com${p}): what this page answers`).join('\n')}\n`
  }, [d, project.name])
  const robotsTxt = useMemo(() => {
    if (!d) return ''
    const pick = d.known_bots.filter((b) => (robots === 'all' ? true : robots === 'training' ? b.Kind === 'training' : false))
    const extra = robots === 'training' ? ['Google-Extended', 'Applebot-Extended'] : robots === 'all' ? ['Google-Extended', 'Applebot-Extended'] : []
    const names = [...new Set([...pick.map((b) => b.Name), ...extra])]
    if (!names.length) return '# Every AI crawler may read the site.\nUser-agent: *\nAllow: /\n'
    return names.map((n) => `User-agent: ${n}\nDisallow: /`).join('\n\n') + '\n\nUser-agent: *\nAllow: /\n'
  }, [d, robots])

  return (
    <div className="pb-24">
      <header className="mx-auto flex w-full max-w-[1120px] flex-wrap items-end justify-between gap-3 px-4 pt-8 sm:px-8">
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">AI agents</h1>
          <p className="mt-0.5 text-md text-fg-3">Who AI sends you, and what AI reads.</p>
        </div>
        <DateRange tz={project.timezone} value={preset} onChange={(v) => setParams({ range: v === '30d' ? null : v })} options={PRESETS.filter((p) => p.id !== '30m')} />
      </header>
      <div className="mx-auto w-full max-w-[1120px] px-4 pt-6 sm:px-8">
        {r.loading && !d && <Loading label="Loading" />}
        {r.error && !d && <EmptyState art="error500" title="This could not load" body={r.error.message} />}
        {d && (
          <div className="flex flex-col gap-4">
            <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
              {[
                ['People AI sent', d.visitors.toLocaleString()],
                ['They paid', money ? Math.round(money).toLocaleString() : 'None yet'],
                ['Crawler reads', reads.toLocaleString()],
                ['Pages read', d.pages.length.toLocaleString()],
              ].map(([k, v]) => (
                <div key={k} className="rounded-[12px] bg-panel px-4 py-3.5 shadow-[0_0_0_1px_var(--neutral-6)]">
                  <p className="text-sm text-fg-3">{k}</p>
                  <p className="tabular mt-1 text-2xl leading-8 font-medium tracking-[-0.01em] text-fg-1">{v}</p>
                </div>
              ))}
            </div>
            <div className="grid gap-4 md:grid-cols-2">
              <Card label="AI assistants" title="AI assistants">
                <Rows rows={d.assistants} cols={['Sent by', 'People', 'Paid']} cells={(x) => [x.name, x.visitors.toLocaleString(), x.revenue ? Math.round(x.revenue).toLocaleString() : '']} empty="No one came from an AI assistant in this range." />
              </Card>
              <Card label="Where they land" title="Where they land">
                <Rows rows={d.landing} cols={['Page', 'People']} cells={(x) => [x.name, x.visitors.toLocaleString()]} empty="Pages show here once AI assistants send people." />
              </Card>
            </div>
            <Card label="AI crawlers" title="AI crawlers">
              {d.bots.length ? (
                <Rows
                  rows={d.bots}
                  cols={['Crawler', 'Reads', 'Pages', 'Kind']}
                  cells={(x) => [
                    <span key="n">
                      {x.name} <span className="text-fg-4">· {x.operator}</span>
                    </span>,
                    x.reads.toLocaleString(),
                    x.pages.toLocaleString(),
                    KIND[x.kind] ?? x.kind,
                  ]}
                  empty=""
                />
              ) : (
                <EmptyState size="inline" art="radar" title="No crawler reads yet" body="AI crawlers don't run your site's script, so your server tells Clearlook when one reads a page.">
                  {canEdit && <SendToAgent projectId={project.id} feature="crawlers" compact />}
                </EmptyState>
              )}
            </Card>
            {d.pages.length > 0 && (
              <Card label="Pages AI reads" title="Pages AI reads">
                <Rows
                  rows={d.pages}
                  cols={['Page', 'Reads', 'Crawlers', 'People']}
                  cells={(x) => [x.path, x.reads.toLocaleString(), x.bots.toLocaleString(), x.people ? x.people.toLocaleString() : <span key="z" className="text-warning-text">None</span>]}
                  empty=""
                />
              </Card>
            )}
            <div className="grid gap-4 md:grid-cols-2">
              <Card label="llms.txt" title="llms.txt">
                <div className="flex flex-col gap-2 p-3.5">
                  <p className="text-sm text-pretty text-fg-3">A short guide for AI to your site, from your most visited pages. Edit the lines, then serve it at /llms.txt.</p>
                  <CopyBlock text={llms} />
                </div>
              </Card>
              <Card
                label="robots.txt"
                title="robots.txt"
                action={
                  <IconToggle
                    value={robots}
                    onChange={setRobots}
                    items={[
                      { id: 'training', label: 'Keep training out' },
                      { id: 'all', label: 'Keep all AI out' },
                      { id: 'none', label: 'Let all in' },
                    ]}
                  />
                }
              >
                <div className="flex flex-col gap-2 p-3.5">
                  <p className="text-sm text-pretty text-fg-3">{robots === 'training' ? 'Search and answer bots still read and cite you; bots that collect training data are told to stay out.' : robots === 'all' ? 'Every known AI crawler is told to stay out, so AI answers stop citing you too.' : 'Every crawler may read the site.'}</p>
                  <CopyBlock text={robotsTxt} />
                </div>
              </Card>
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
