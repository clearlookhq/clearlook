import { motion } from 'motion/react'
import { SendToAgent } from '../components/SendToAgent'
import { Loading } from '../components/Loading'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { Bug, Check, Play, Send, ChevronDown, Clock, Copy, FileCode, GitBranch, Layers, RotateCcw, SquareKanban, Tag, Trash2, UserRound, Users, VolumeX } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { ActionMenu, CopyButton, CopyMark, PillSelect, useCopy } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, del, patch, useResource, type Project } from '../lib/api'
import { navigate, setParams, useLocation } from '../lib/router'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { CopyField } from '../components/CopyField'
import { Spark } from '../components/MiniCharts'
import { TimeChart } from '../components/TimeChart'
import { Chip, Chips, Crumbs, Fact, List, Mark, READING, Section, Title } from '../components/Profile'
import { ago } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * ERRORS (PRD 14.7)
 *   list    Unresolved · Resolved · Muted with counts, per environment;
 *           a row: level dot, type and message, where it broke,
 *           New or Came back, 14 day line, events, people, last seen
 *   setup   until the first error: the DSN and a three line snippet;
 *           only the DSN changes in an existing Sentry setup
 *   issue   the shared inner-page shape: crumbs with Resolve and its
 *           menu, title, chips, then How often, Stack trace,
 *           Breadcrumbs, Where it happens, Latest event, History
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'
const PANEL =
  'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'

const LEVEL: Record<string, string> = { fatal: 'var(--danger)', error: 'var(--danger)', warning: 'var(--warning)', info: 'var(--accent)', debug: 'var(--neutral-8)' }

type Issue = {
  id: string
  short_id: number
  title: string
  type: string
  message: string
  culprit: string
  level: string
  first_seen: string
  last_seen: string
  first_release: string
  last_release: string
  status: 'unresolved' | 'resolved' | 'muted'
  substatus: string
  resolution: string
  fix_release: string
  events: number
  users: number
  trend: number[]
  assignee_id: number
  assignee: string
}

const WHOSE = [
  { id: 'anyone', label: 'Anyone' },
  { id: 'me', label: 'Assigned to me' },
  { id: 'none', label: 'Nobody yet' },
]

const SINCE = [
  { id: 'all', label: 'Any time' },
  { id: '24h', label: 'Last 24 hours' },
  { id: '7d', label: 'Last 7 days' },
  { id: '30d', label: 'Last 30 days' },
  { id: '90d', label: 'Last 90 days' },
]
const n = (v: number | undefined) => (v ?? 0).toLocaleString()

function stateWords(i: Pick<Issue, 'status' | 'substatus' | 'resolution' | 'fix_release'>) {
  if (i.status === 'resolved') return i.resolution === 'in_next_release' ? 'Resolved in the next release' : i.resolution === 'in_release' ? `Resolved in ${i.fix_release}` : 'Resolved'
  if (i.status === 'muted') return 'Muted'
  return { new: 'New', regressed: 'Came back', ongoing: 'Ongoing', escalating: 'Getting worse' }[i.substatus] ?? 'Unresolved'
}

export function ErrorsPage({ project }: { project: Project }) {
  const { path } = useLocation()
  const id = path.split('/')[4]
  return id ? <IssueView project={project} id={decodeURIComponent(id)} /> : <IssueList project={project} />
}

/* ── list ─────────────────────────────────────────────── */

function IssueList({ project }: { project: Project }) {
  const { search } = useLocation()
  const params = new URLSearchParams(search)
  const status = (params.get('status') as Issue['status']) || 'unresolved'
  const env = params.get('env') || 'production'
  const since = SINCE.some((x) => x.id === params.get('since')) ? params.get('since')! : 'all'
  const noise = params.get('noise') === '1'
  const whose = WHOSE.some((x) => x.id === params.get('assignee')) ? params.get('assignee')! : 'anyone'
  const [q, setQ] = useState('')
  const [maps, setMaps] = useState(false)
  const [debounced, setDebounced] = useState('')
  useEffect(() => {
    const t = setTimeout(() => setDebounced(q), 250)
    return () => clearTimeout(t)
  }, [q])
  const r = useResource<{ issues: Issue[]; counts: Record<string, number>; environments: string[]; noise?: number }>(`/api/projects/${project.id}/issues?status=${status}&env=${encodeURIComponent(env)}${since !== 'all' ? `&since=${since}` : ''}${noise ? '&noise=1' : ''}${whose !== 'anyone' ? `&assignee=${whose}` : ''}${debounced ? `&q=${encodeURIComponent(debounced)}` : ''}`)
  const setup = useResource<{ dsn: string; issues: number }>(`/api/projects/${project.id}/errors/setup`)
  useEffect(() => {
    const t = setInterval(r.reload, 20_000)
    return () => clearInterval(t)
  }, [r.reload])
  const issues = r.data?.issues ?? []
  const envs = r.data?.environments.length ? r.data.environments : ['production']
  const never = setup.data && setup.data.issues === 0
  const arrived = useCallback(() => (setup.reload(), r.reload()), [setup.reload, r.reload])

  return (
    <div className="pb-24">
      <header className={`${COLUMN} flex flex-wrap items-center justify-between gap-3 pt-8`}>
        <div>
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Errors</h1>
          {r.data && !never && <p className="mt-0.5 text-md text-fg-3">{r.data.counts.unresolved ? `${n(r.data.counts.unresolved)} to look at in ${env}.` : `Nothing broken in ${env}.`}</p>}
        </div>
        {!never && (
          <span className="flex flex-wrap items-center gap-2">
          <Button size="sm" leading={<FileCode />} onClick={() => setMaps(true)}>
            Source maps
          </Button>
          <IconToggle
            value={status}
            onChange={(v) => setParams({ status: v === 'unresolved' ? null : v })}
            items={[
              { id: 'unresolved', label: 'Unresolved', count: r.data?.counts.unresolved },
              { id: 'resolved', label: 'Resolved' },
              { id: 'muted', label: 'Muted' },
            ]}
          />
          </span>
        )}
      </header>
      <SourceMaps project={project} open={maps} onClose={() => setMaps(false)} />

      {never ? (
        <div className={`${COLUMN} pt-6`}>
          <Setup project={project} dsn={setup.data!.dsn} onArrived={arrived} />
        </div>
      ) : (
        <>
          <div className={`${COLUMN} flex flex-wrap items-center gap-2 pt-6`}>
            <PillSelect label="Environment" value={env} onChange={(v) => setParams({ env: v === 'production' ? null : v })} options={envs.map((e) => ({ id: e, label: e }))} />
            <PillSelect label="Last seen" value={since} onChange={(v) => setParams({ since: v === 'all' ? null : v })} options={SINCE} />
            <PillSelect label="Owner" value={whose} onChange={(v) => setParams({ assignee: v === 'anyone' ? null : v })} options={WHOSE} />
            <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find by message or file" aria-label="Find an issue" className="w-full sm:w-72" />
            {(noise || !!r.data?.noise) && (
              <button onClick={() => setParams({ noise: noise ? null : '1' })} aria-pressed={noise} className="press ml-auto flex h-8 items-center gap-1.5 rounded-[8px] px-2.5 text-sm text-fg-3 hover-fine:bg-[var(--neutral-3)] hover-fine:text-fg-1">
                <VolumeX className="size-3.5" />
                {noise ? 'Hide ignored noise' : <span>Show ignored noise <span className="tabular">({n(r.data?.noise)})</span></span>}
              </button>
            )}
          </div>
          <div className={`${COLUMN} pt-4`}>
            {r.error && !r.data && (
              <EmptyState art="error500" title="Errors could not load" body={r.error.message}>
                <Button onClick={r.reload}>Try again</Button>
              </EmptyState>
            )}
            {r.loading && !r.data && !r.error && <Loading label="Loading errors" />}
            {r.data && !issues.length && (
              <EmptyState art={status === 'unresolved' ? 'streak' : 'search'} title={debounced ? `Nothing matches "${debounced}"` : status === 'unresolved' ? 'Nothing broken' : status === 'resolved' ? 'Nothing resolved yet' : 'Nothing muted'} body={status === 'unresolved' && !debounced ? `No open errors in ${env}. New ones show here within seconds.` : undefined} />
            )}
            {issues.length > 0 && (
              <ul className={`overflow-hidden rounded-[12px] ${PANEL}`}>
                {issues.map((i, k) => (
                  <motion.li key={i.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: Math.min(k, 12) * 0.04 }} className="border-b border-[var(--neutral-5)] last:border-b-0">
                    <button
                      onClick={() => navigate(`/p/${project.id}/errors/${i.id}?env=${encodeURIComponent(env)}`)}
                      className="grid w-full grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-2 px-4 py-3.5 text-left transition-colors duration-150 hover-fine:bg-hover md:grid-cols-[minmax(0,1fr)_120px_64px_64px_96px]"
                    >
                      <span className="flex min-w-0 items-start gap-3">
                        <span className="mt-[7px] size-2.5 shrink-0 rounded-full" style={{ background: LEVEL[i.level] ?? LEVEL.error }} aria-label={i.level} role="img" />
                        <span className="min-w-0">
                          <span className="block truncate text-md text-fg-1">
                            <span className="font-medium">{i.type}</span>
                            {i.message && <span className="text-fg-2">: {i.message.split('\n')[0]}</span>}
                          </span>
                          <span className="block truncate text-sm text-fg-3">
                            {(i.substatus === 'new' || i.substatus === 'regressed') && i.status === 'unresolved' && <span className={i.substatus === 'regressed' ? 'text-danger-text' : 'text-accent-text'}>{stateWords(i)} · </span>}
                            <span className="font-mono text-[12px]">{i.culprit || 'No stack trace'}</span>
                            {i.assignee && <span> · {i.assignee}</span>}
                          </span>
                        </span>
                      </span>
                      <span className="hidden md:block">
                        <Spark values={i.trend} height={24} />
                      </span>
                      <span className="hidden text-right md:block">
                        <span className="tabular block text-md text-fg-1">{n(i.events)}</span>
                        <span className="block text-xs text-fg-4">events</span>
                      </span>
                      <span className="hidden text-right md:block">
                        <span className="tabular block text-md text-fg-1">{n(i.users)}</span>
                        <span className="block text-xs text-fg-4">{i.users === 1 ? 'visitor' : 'visitors'}</span>
                      </span>
                      <span className="text-right text-sm text-fg-3">{ago(i.last_seen)}</span>
                    </button>
                  </motion.li>
                ))}
              </ul>
            )}
          </div>
        </>
      )}
    </div>
  )
}

/** the Sentry SDK for each platform, set up with this project's DSN */
const PLATFORMS = [
  { id: 'browser', label: 'Browser' },
  { id: 'react', label: 'React' },
  { id: 'nextjs', label: 'Next.js' },
  { id: 'react-native', label: 'React Native' },
  { id: 'node', label: 'Node' },
  { id: 'python', label: 'Python' },
  { id: 'go', label: 'Go' },
  { id: 'php', label: 'PHP' },
  { id: 'ruby', label: 'Ruby' },
  { id: 'ios', label: 'iOS (Swift)' },
  { id: 'android', label: 'Android (Kotlin)' },
  { id: 'flutter', label: 'Flutter' },
] as const
type Platform = (typeof PLATFORMS)[number]['id']

function snippet(p: Platform, dsn: string): string {
  const js = (pkg: string, extra = '') => `// npm install ${pkg}\nimport * as Sentry from '${pkg}'\n\nSentry.init({\n  dsn: '${dsn}',\n  release: 'my-app@1.0.0',\n})${extra}`
  switch (p) {
    case 'browser':
      return js('@sentry/browser')
    case 'react':
      return js('@sentry/react').replace('// npm install @sentry/react\n', '// npm install @sentry/react\n// in main.tsx, before the app renders\n')
    case 'nextjs':
      return `// npm install @sentry/nextjs\n// in instrumentation-client.ts and sentry.server.config.ts\nimport * as Sentry from '@sentry/nextjs'\n\nSentry.init({\n  dsn: '${dsn}',\n  release: 'my-app@1.0.0',\n})`
    case 'react-native':
      return js('@sentry/react-native', '\n\nexport default Sentry.wrap(App)')
    case 'node':
      return `// npm install @sentry/node\n// in instrument.js, loaded before anything else\nconst Sentry = require('@sentry/node')\n\nSentry.init({\n  dsn: '${dsn}',\n  release: 'my-app@1.0.0',\n})`
    case 'python':
      return `# pip install sentry-sdk\nimport sentry_sdk\n\nsentry_sdk.init(\n    dsn="${dsn}",\n    release="my-app@1.0.0",\n)`
    case 'go':
      return `// go get github.com/getsentry/sentry-go\nimport "github.com/getsentry/sentry-go"\n\nerr := sentry.Init(sentry.ClientOptions{\n\tDsn:     "${dsn}",\n\tRelease: "my-app@1.0.0",\n})\nif err != nil {\n\tlog.Fatalf("sentry.Init: %s", err)\n}\ndefer sentry.Flush(2 * time.Second)`
    case 'php':
      return `// composer require sentry/sentry\n\\Sentry\\init([\n    'dsn' => '${dsn}',\n    'release' => 'my-app@1.0.0',\n]);`
    case 'ruby':
      return `# bundle add sentry-ruby\nrequire "sentry-ruby"\n\nSentry.init do |config|\n  config.dsn = "${dsn}"\n  config.release = "my-app@1.0.0"\nend`
    case 'ios':
      return `// Swift Package Manager: https://github.com/getsentry/sentry-cocoa\nimport Sentry\n\nSentrySDK.start { options in\n    options.dsn = "${dsn}"\n    options.releaseName = "my-app@1.0.0"\n}`
    case 'android':
      return `// build.gradle.kts: implementation("io.sentry:sentry-android:<latest>")\n// AndroidManifest.xml: <meta-data android:name="io.sentry.auto-init" android:value="false" />\nimport io.sentry.android.core.SentryAndroid\n\nSentryAndroid.init(this) { options ->\n    options.dsn = "${dsn}"\n    options.release = "my-app@1.0.0"\n}`
    case 'flutter':
      return `// flutter pub add sentry_flutter\nimport 'package:sentry_flutter/sentry_flutter.dart';\n\nFuture<void> main() async {\n  await SentryFlutter.init(\n    (options) {\n      options.dsn = '${dsn}';\n      options.release = 'my-app@1.0.0';\n    },\n    appRunner: () => runApp(const MyApp()),\n  );\n}`
  }
}

/** before the first error: the DSN, the few lines to send errors, and a test error to see one arrive */
function Setup({ project, dsn, onArrived }: { project: Project; dsn: string; onArrived: () => void }) {
  const [tab, setTab] = useState<Platform>('browser')
  const [test, setTest] = useState<'idle' | 'sending' | 'waiting' | 'failed'>('idle')
  const [why, setWhy] = useState('')
  const code = snippet(tab, dsn)
  // after a test error, look every two seconds until it is listed (the worker groups it first)
  useEffect(() => {
    if (test !== 'waiting') return
    const t = setInterval(onArrived, 2000)
    const stop = setTimeout(() => (setTest('failed'), setWhy('It has not arrived yet. Check that the worker is running, then try again.')), 60_000)
    return () => (clearInterval(t), clearTimeout(stop))
  }, [test, onArrived])
  const sendTest = async () => {
    setTest('sending')
    setWhy('')
    try {
      await api(`/api/projects/${project.id}/errors/test`, {})
      setTest('waiting')
      onArrived()
    } catch (e) {
      setTest('failed')
      setWhy(e instanceof Error ? e.message : 'The test error could not be sent.')
    }
  }
  return (
    <div className="mx-auto max-w-[600px] py-6">
      <EmptyState
        art="satellite"
        title="Waiting for your first error"
        body="Already use Sentry? Change only the DSN. New here? Add the Sentry SDK with this DSN."
        footer={project.role !== 'viewer' && <SendToAgent projectId={project.id} feature="errors" />}
      >
        {project.role !== 'viewer' && (
          <div className="flex flex-col items-center gap-2">
            <Button leading={<Send />} disabled={test === 'sending' || test === 'waiting'} onClick={sendTest}>
              {test === 'waiting' ? 'Test error sent' : 'Send test error'}
            </Button>
            {test === 'waiting' && <p className="text-sm text-fg-3">On its way. It shows here in a few seconds.</p>}
            {test === 'failed' && <p className="text-sm text-danger-text">{why}</p>}
          </div>
        )}
      </EmptyState>

      {/* one column, one left edge: the DSN, then the code for the chosen platform */}
      <div className="-mt-4 flex flex-col gap-4">
        <CopyField label="DSN" text={dsn} />
        <div className="flex flex-col gap-1.5">
          <span className="text-sm font-medium text-fg-2">Add the SDK</span>
          <div className="overflow-hidden rounded-[12px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            <div className="flex items-center justify-between gap-2 border-b border-[var(--neutral-4)] py-1 pr-1 pl-1">
              <PillSelect label="Platform" size="sm" value={tab} onChange={setTab} options={PLATFORMS.map((p) => ({ id: p.id, label: p.label }))} />
              <CopyButton text={code} label="Copy" size="sm" />
            </div>
            <pre className="overflow-x-auto px-4 py-3.5 font-mono text-[12px] leading-5 text-fg-1 [tab-size:4]">{code}</pre>
          </div>
          <p className="text-sm text-pretty text-fg-4">Send a release name, and resolving "in the next release" knows which build has the fix.</p>
        </div>
      </div>
    </div>
  )
}

/* ── one issue ────────────────────────────────────────── */

type Frame = { function?: string; module?: string; filename?: string; abs_path?: string; lineno?: number; colno?: number; in_app: boolean; context_line?: string; pre_context?: string[]; post_context?: string[]; mapped?: boolean; generated?: string }
type Detail = {
  issue: { id: string; short_id: number; title: string; type: string; message: string; culprit: string; level: string; platform: string; first_seen: string; last_seen: string; first_release: string; last_release: string; assignee_id: number; assignee: string }
  state: { status: Issue['status']; substatus: string; resolution: string; fix_release: string; resolved_at: string; mute_until: string; first_seen?: string; last_seen?: string }
  totals: { total: number; day: number; fortnight: number; users: number; sessions: number; handled: number; known: number }
  series: { t: string; value: number }[]
  latest: { id: string; timestamp: string; trace_id?: string; exception_type: string; message: string; frames: { type: string; value: string; frames: Frame[] }[]; level: string; handled: boolean | null; release: string; user_id: string; occurrences: number; properties: { tags?: Record<string, string>; request?: { url?: string; method?: string }; contexts?: { browser?: { name?: string }; os?: { name?: string } }; breadcrumbs?: { category?: string; message?: string; timestamp?: number | string; level?: string; type?: string }[]; server_name?: string; transaction?: string } } | null
  tags: Record<string, { value: string; n: number }[]>
  history: { at: string; kind: string; detail: Record<string, string> | null }[]
  environments: { name: string; status: string; events: number }[]
  releases: string[]
  recordings?: { session_id: string; timestamp: string; user_id: string; at_ms: number; duration_ms: number }[]
}

// a recording opens a second before the error, with the error marked on its track (SR-38)
const replayAt = (pid: number, x: { session_id: string; at_ms: number }) => `/p/${pid}/replays/${x.session_id}?t=${Math.max(0, (x.at_ms - 1000) / 1000).toFixed(1)}&mark=${x.at_ms}`
const mmss = (ms: number) => `${Math.floor(ms / 60000)}:${String(Math.floor((ms % 60000) / 1000)).padStart(2, '0')}`

function IssueView({ project, id }: { project: Project; id: string }) {
  const { search } = useLocation()
  const env = new URLSearchParams(search).get('env') || 'production'
  const r = useResource<Detail>(`/api/projects/${project.id}/issues/${id}?env=${encodeURIComponent(env)}`)
  const [busy, setBusy] = useState(false)
  const { copy } = useCopy()
  const [pickRelease, setPickRelease] = useState(false)
  const [askRepo, setAskRepo] = useState(false)
  const [askJira, setAskJira] = useState(false)
  const team = useResource<{ members: { id: number; name: string | null; email: string }[] }>(`/api/orgs/${project.orgId}/members`)
  const canEdit = project.role !== 'viewer'
  const change = async (body: Record<string, unknown>) => {
    setBusy(true)
    try {
      await patch(`/api/projects/${project.id}/issues/${id}`, { environment: env, ...body })
      r.reload()
    } finally {
      setBusy(false)
    }
  }
  const d = r.data
  const range = useMemo(() => ({ from: new Date(Date.now() - 30 * 86400_000).toISOString(), to: new Date().toISOString(), timezone: project.timezone }), [project.timezone, d])
  if (r.error)
    return (
      <div className="pt-10">
        <EmptyState art="notfound" title="No such issue" body={r.error.message}>
          <Button onClick={() => navigate(`/p/${project.id}/errors`)}>Back to Errors</Button>
        </EmptyState>
      </div>
    )
  if (!d) return <Loading label="Loading this error" />
  const i = d.issue
  const s = d.state
  const tone = LEVEL[i.level] ?? LEVEL.error
  const exceptions = d.latest?.frames ?? []
  const p = d.latest?.properties ?? {}
  return (
    <div className="pb-24">
      <Crumbs project={project} trail={[{ label: 'Errors', to: `/p/${project.id}/errors${env !== 'production' ? `?env=${env}` : ''}` }]} here={`#${i.short_id} ${i.type}`} avatar={<span className="size-2 rounded-full" style={{ background: tone }} />} loading={r.loading || busy}>
        <span className="flex flex-wrap items-center gap-1.5">
          {!!d.recordings?.length && (
            <Button size="sm" leading={<Play />} onClick={() => navigate(replayAt(project.id, d.recordings![0]))}>
              Watch it happen
            </Button>
          )}
          {d.environments.length > 1 && <PillSelect align="end" label="Environment" value={env} onChange={(v) => setParams({ env: v === 'production' ? null : v })} options={d.environments.map((e) => ({ id: e.name, label: e.name }))} />}
          {canEdit && (
            <PillSelect
              label="Assignee"
              align="end"
              value={String(i.assignee_id || 0)}
              onChange={(v) => change({ assignee: Number(v) })}
              options={[{ id: '0', label: 'Nobody' }, ...(team.data?.members ?? []).map((m) => ({ id: String(m.id), label: m.name || m.email }))]}
            />
          )}
          <ActionMenu
            label="Create ticket"
            text="Ticket"
            icon={<SquareKanban />}
            actions={[
              { id: 'copy', label: 'Copy as a ticket', icon: <Copy />, run: () => void copy(`${ticketTitle(d)}\n\n${ticketBody(d, project, env)}`) },
              { id: 'github', label: 'GitHub issue', icon: <GitBranch />, run: () => (repoFor(project.id) ? openTicket('github', d, project, env) : setAskRepo(true)) },
              { id: 'linear', label: 'Linear issue', icon: <SquareKanban />, run: () => openTicket('linear', d, project, env) },
              { id: 'jira', label: 'Jira issue', icon: <SquareKanban />, run: () => (jiraFor(project.id) ? openJira(d, project, env) : setAskJira(true)) },
            ]}
          />
          {canEdit && s.status !== 'resolved' && (
            <Button size="sm" variant="primary" leading={<Check />} disabled={busy} onClick={() => change({ status: 'resolved', resolution: 'now' })}>
              Resolve
            </Button>
          )}
          {canEdit && s.status !== 'unresolved' && (
            <Button size="sm" leading={<RotateCcw />} disabled={busy} onClick={() => change({ status: 'unresolved' })}>
              Unresolve
            </Button>
          )}
          {canEdit && (
            <ActionMenu
              label="More for this issue"
              actions={[
                { id: 'next', label: 'Resolve in the next release', icon: <Layers />, run: () => change({ status: 'resolved', resolution: 'in_next_release' }) },
                { id: 'in', label: 'Resolve in a release…', icon: <Tag />, run: () => setPickRelease(true) },
                { id: 'mute1', label: 'Mute for an hour', icon: <VolumeX />, run: () => change({ status: 'muted', mute_hours: 1 }) },
                { id: 'mute24', label: 'Mute for a day', icon: <VolumeX />, run: () => change({ status: 'muted', mute_hours: 24 }) },
                { id: 'mute', label: 'Mute until I unmute it', icon: <VolumeX />, run: () => change({ status: 'muted' }) },
              ]}
            />
          )}
        </span>
      </Crumbs>

      <div className={`${READING} pt-12`}>
        <Title mark={<Mark icon={<Bug />} tone={tone} />} title={i.type}>
          <span className="text-fg-1">{i.message.split('\n')[0] || 'No message'}</span>
          {i.culprit && (
            <>
              <span className="text-fg-4" aria-hidden>·</span>
              <span className="font-mono text-base text-fg-4">{i.culprit}</span>
            </>
          )}
        </Title>
        <Chips>
          <Chip icon={<span className="size-2 rounded-full" style={{ background: s.status === 'resolved' ? 'var(--positive)' : s.status === 'muted' ? 'var(--neutral-8)' : s.substatus === 'regressed' ? 'var(--danger)' : 'var(--warning)' }} />}>{stateWords({ ...s, fix_release: s.fix_release })}</Chip>
          <Chip icon={<Layers />}>{env}</Chip>
          {i.assignee && <Chip icon={<UserRound />}>{i.assignee}</Chip>}
          <Chip icon={<Bug />}>{n(d.totals.total)} events</Chip>
          <Chip icon={<Users />}>{n(d.totals.users)} {d.totals.users === 1 ? 'visitor' : 'visitors'}</Chip>
          <Chip icon={<Clock />}>Last seen {ago(s.last_seen ?? i.last_seen)}</Chip>
          {i.first_release && <Chip icon={<Tag />}>Since {i.first_release}</Chip>}
        </Chips>

        {/^(mapping|dSYM|Flutter symbols) for /.test((p as { maps_missing?: string[] }).maps_missing?.[0] ?? '') ? (
          <div className="mt-5 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3 text-md shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            <p className="text-fg-1">
              {(p as { maps_missing?: string[] }).maps_missing![0].startsWith('mapping')
                ? "This release build renames your code, and its mapping file isn't here yet, so the frames below are hard to read."
                : "This build's symbol file isn't here yet, so the frames below are addresses instead of your code."}
            </p>
            <p className="mt-1 text-sm text-fg-3">
              Missing: <span className="font-mono">{(p as { maps_missing?: string[] }).maps_missing![0]}</span>. Send each build's symbol file with the upload token from your build step; this crash and the ones after it then read as your code.
            </p>
            <div className="mt-2">
              <Button size="sm" onClick={() => navigate(`/p/${project.id}/app?tab=setup`)}>
                Set up symbol uploads
              </Button>
            </div>
          </div>
        ) : (p as { maps_missing?: string[] }).maps_missing?.length ? (
          <div className="mt-5 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-3 text-md shadow-[inset_0_0_0_1px_var(--neutral-5)]">
            <p className="text-fg-1">This code is minified and we have no source map for it, so the frames below are hard to read.</p>
            <p className="mt-1 text-sm text-fg-3">
              Missing: <span className="font-mono">{(p as { maps_missing?: string[] }).maps_missing!.map((u) => u.replace(/^https?:\/\/[^/]+/, '~')).join(', ')}</span>
              {d.latest?.release ? ` in release ${d.latest.release}` : ''}. Upload maps with your build:
            </p>
            <div className="mt-2">
              <MapUpload project={project} file={((p as { maps_missing?: string[] }).maps_missing![0] ?? '').replace(/^https?:\/\/[^/]+/, '~')} release={d.latest?.release} />
            </div>
          </div>
        ) : null}

        <Section title="How often">
          <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
            <div className="grid grid-cols-2 gap-[3px] md:grid-cols-4">
              {[
                { k: 'Last 24 hours', v: d.totals.day },
                { k: 'Last 14 days', v: d.totals.fortnight },
                { k: 'All time', v: d.totals.total },
                { k: 'Visitors', v: d.totals.users },
              ].map((x) => (
                <div key={x.k} className={`rounded-[9px] ${PANEL} px-3.5 py-3`}>
                  <div className="text-sm text-fg-3">{x.k}</div>
                  <div className="tabular mt-1 text-2xl leading-8 tracking-[-0.01em] text-fg-1">{n(x.v)}</div>
                </div>
              ))}
            </div>
            <div className={`mt-[3px] rounded-[9px] ${PANEL} px-3.5 pt-3 pb-2`}>
              <div className="text-sm text-fg-3">Events each day, 30 days</div>
              {d.series.length > 1 ? (
                <TimeChart series={[{ id: 'e', label: 'Events', tone: 'accent', points: d.series.map((x) => ({ t: x.t, value: Number(x.value) })) }]} range={range} interval="day" tz={project.timezone} format={(v) => Math.round(v).toLocaleString()} height={180} />
              ) : (
                <EmptyState size="inline" art="linechart" title="One day so far" body="The line draws itself once this is seen on a second day." />
              )}
            </div>
          </div>
        </Section>

        <Section title="Stack trace">
          {exceptions.some((x) => x.frames?.length) ? <Stack exceptions={exceptions} /> : <EmptyState size="inline" art="noresults" title="No stack trace" body="The SDK sent a message without frames. Capture an Error object to get one." />}
        </Section>

        {d.latest?.trace_id && <ServerSide projectId={project.id} traceId={d.latest.trace_id} />}

        {(p.breadcrumbs?.length ?? 0) > 0 && (
          <Section title="What happened before" count={p.breadcrumbs!.length} closed={p.breadcrumbs!.length > 12}>
            <List>
              {p.breadcrumbs!.slice(-30).reverse().map((b, k) => (
                <li key={k} className="flex items-baseline gap-3 border-b border-[var(--neutral-5)] px-3.5 py-2 text-md last:border-b-0">
                  <span className="w-24 shrink-0 truncate text-sm text-fg-3">{b.category ?? b.type ?? 'event'}</span>
                  <span className="min-w-0 flex-1 truncate text-fg-1">{b.message ?? ''}</span>
                  <span className="tabular shrink-0 text-sm text-fg-4">{b.timestamp ? new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit', timeZone: project.timezone }).format(new Date(typeof b.timestamp === 'number' ? b.timestamp * 1000 : b.timestamp)) : ''}</span>
                </li>
              ))}
            </List>
          </Section>
        )}

        {Object.keys(d.tags).length > 0 && (
          <Section title="Where it happens">
            <div className="grid gap-x-8 gap-y-6 sm:grid-cols-2">
              {Object.entries(d.tags).map(([name, vals]) => {
                const total = vals.reduce((a, x) => a + x.n, 0) || 1
                return (
                  <div key={name}>
                    <div className="mb-2 text-sm text-fg-4">{{ release: 'Release', browser: 'Browser', os: 'System', url: 'Page', server: 'Server' }[name] ?? name}</div>
                    <ul className="flex flex-col gap-1.5">
                      {vals.map((v) => (
                        <li key={v.value} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 text-md">
                          <span className="min-w-0">
                            <span className="block truncate text-fg-1">{v.value}</span>
                            <span className="mt-1 block h-1 overflow-hidden rounded-full bg-[var(--neutral-4)]">
                              <span className="block h-full rounded-full bg-accent" style={{ width: `${(100 * v.n) / total}%` }} />
                            </span>
                          </span>
                          <span className="tabular text-sm text-fg-3">{Math.round((100 * v.n) / total)}%</span>
                        </li>
                      ))}
                    </ul>
                  </div>
                )
              })}
            </div>
          </Section>
        )}

        <Section title="Recordings" count={d.recordings?.length}>
          {d.recordings?.length ? (
            <List>
              {d.recordings.map((x) => (
                <li key={x.session_id} className="border-b border-[var(--neutral-5)] last:border-b-0">
                  <button onClick={() => navigate(replayAt(project.id, x))} className="group flex w-full items-center gap-3.5 px-3.5 py-3 text-left transition-colors hover-fine:bg-hover">
                    <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-fg-2 transition-colors group-hover:bg-[var(--accent)] group-hover:text-white">
                      <Play className="ml-0.5 size-3.5 fill-current" />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-md text-fg-1">{x.user_id || 'Anonymous visitor'}</span>
                      <span className="block text-sm text-fg-3">
                        {new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', timeZone: project.timezone }).format(new Date(x.timestamp))} · at {mmss(x.at_ms)} of {mmss(x.duration_ms)}
                      </span>
                    </span>
                    {/* where in the recording it broke */}
                    <span className="relative hidden h-1.5 w-32 shrink-0 rounded-full bg-[var(--neutral-4)] sm:block" aria-hidden>
                      <span className="absolute inset-y-0 left-0 rounded-full bg-[var(--neutral-7)]" style={{ width: `${Math.min(100, (100 * x.at_ms) / Math.max(1, x.duration_ms))}%` }} />
                      <span className="absolute top-1/2 size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-danger ring-2 ring-panel" style={{ left: `${Math.min(100, (100 * x.at_ms) / Math.max(1, x.duration_ms))}%` }} />
                    </span>
                    <span className="shrink-0 text-sm text-fg-3 transition-colors group-hover:text-fg-1">Watch</span>
                  </button>
                </li>
              ))}
            </List>
          ) : (
            <EmptyState size="inline" art="radar" title="No recording of this error yet" body="It links here when replay is on and Sentry runs on the same page as our script." />
          )}
        </Section>

        {d.latest && (
          <Section title="Latest event">
            <dl className="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3">
              <Fact label="When" value={new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit', timeZone: project.timezone }).format(new Date(d.latest.timestamp))} />
              <Fact label="Release" value={d.latest.release} />
              <Fact label="Person" value={d.latest.user_id} />
              <Fact label="Page" value={p.request?.url} />
              <Fact label="Browser" value={p.contexts?.browser?.name} />
              <Fact label="System" value={p.contexts?.os?.name} />
              <Fact label="Caught" value={d.latest.handled == null ? '' : d.latest.handled ? 'Yes, by your code' : 'No, it crashed through'} />
              <Fact label="Server" value={p.server_name} />
              {d.latest.occurrences > 1 && <Fact label="Burst" value={`${d.latest.occurrences} at once`} />}
            </dl>
          </Section>
        )}

        <Section title="History" count={d.history.length} closed>
          <List>
            {d.history.map((h, k) => (
              <li key={k} className="flex items-baseline gap-3 border-b border-[var(--neutral-5)] px-3.5 py-2 text-md last:border-b-0">
                <span className="min-w-0 flex-1 text-fg-1">
                  {h.kind === 'assigned'
                    ? `Assigned to ${(() => {
                        const m = team.data?.members.find((x) => String(x.id) === String(h.detail?.user_id))
                        return m ? m.name || m.email : 'someone'
                      })()}`
                    : ({ first_seen: 'First seen', regressed: 'Came back', resolved: 'Resolved', unresolved: 'Unresolved', muted: 'Muted', unmuted: 'Unmuted', unassigned: 'Unassigned' }[h.kind] ?? h.kind)}
                  {h.detail?.release && <span className="text-fg-3"> in {h.detail.release.replace('after:', 'the release after ')}</span>}
                </span>
                <span className="text-sm text-fg-4">{ago(h.at)}</span>
              </li>
            ))}
          </List>
        </Section>
      </div>
      <JiraDialog open={askJira} projectId={project.id} onClose={() => setAskJira(false)} onSaved={() => (setAskJira(false), openJira(d, project, env))} />
      <RepoDialog open={askRepo} projectId={project.id} onClose={() => setAskRepo(false)} onSaved={() => (setAskRepo(false), openTicket('github', d, project, env))} />
      <ReleaseDialog open={pickRelease} releases={d.releases} onClose={() => setPickRelease(false)} onPick={(rel) => (setPickRelease(false), change({ status: 'resolved', resolution: 'in_release', release: rel }))} />
    </div>
  )
}

/** frames newest first; the app's own frames open with their code, the rest fold away */
/** runs of frames that repeat (a recursion, React's render loop without source maps): the first copy
 *  stays, the rest fold into one row. Frames match by function, file, line and column. */
type Folded = { f: Frame } | { more: number; len: number }
function fold(frames: Frame[]): Folded[] {
  const key = (f: Frame) => `${f.function ?? ''}@${f.filename ?? f.abs_path ?? ''}:${f.lineno ?? ''}:${f.colno ?? ''}`
  const ks = frames.map(key)
  const out: Folded[] = []
  for (let i = 0; i < frames.length; ) {
    let best = { len: 0, times: 1 }
    for (let len = 1; len <= 12 && i + 2 * len <= frames.length; len++) {
      let times = 1
      while (i + (times + 1) * len <= frames.length && ks.slice(i, i + len).every((k, j) => k === ks[i + times * len + j])) times++
      if (times > 1 && times * len > best.times * best.len) best = { len, times }
    }
    if (best.len && best.times * best.len >= 3) {
      for (let j = 0; j < best.len; j++) out.push({ f: frames[i + j] })
      out.push({ more: best.times - 1, len: best.len })
      i += best.times * best.len
    } else out.push({ f: frames[i++] })
  }
  return out
}

function Stack({ exceptions }: { exceptions: { type: string; value: string; frames: Frame[] }[] }) {
  const [all, setAll] = useState(false)
  const chain = [...exceptions].reverse()
  return (
    <div className="flex flex-col gap-5">
      {chain.map((x, k) => {
        const frames = [...(x.frames ?? [])].reverse()
        const shown = all ? frames : frames.filter((f) => f.in_app)
        return (
          <div key={k}>
            {chain.length > 1 && (
              <div className="mb-2 text-md">
                <span className="font-medium text-fg-1">{x.type}</span>
                <span className="text-fg-3">: {x.value}</span>
                {k > 0 && <span className="text-fg-4"> (caused the one above)</span>}
              </div>
            )}
            <List>
              {fold(shown.length ? shown : frames).map((x, j) =>
                'f' in x ? (
                  <FrameRow key={j} f={x.f} open={x.f.in_app && j === 0} />
                ) : (
                  <li key={j} className="border-b border-[var(--neutral-5)] px-3.5 py-2 text-sm text-fg-4 last:border-b-0">
                    The {x.len === 1 ? 'frame above repeats' : `${x.len} frames above repeat`} {x.more} more {x.more === 1 ? 'time' : 'times'}
                  </li>
                ),
              )}
            </List>
          </div>
        )
      })}
      {chain.some((x) => (x.frames ?? []).some((f) => !f.in_app)) && (
        <div>
          <Button size="sm" onClick={() => setAll(!all)}>
            {all ? 'Only my code' : 'Show every frame'}
          </Button>
        </div>
      )}
    </div>
  )
}

function FrameRow({ f, open: initial }: { f: Frame; open: boolean }) {
  const [open, setOpen] = useState(initial)
  const file = f.filename || f.abs_path || f.module || '?'
  const hasCode = !!f.context_line
  return (
    <li className="border-b border-[var(--neutral-5)] last:border-b-0">
      <button title={f.generated ? `From ${f.generated} through its source map` : undefined} onClick={() => hasCode && setOpen(!open)} aria-expanded={hasCode ? open : undefined} className={`flex w-full items-center gap-2 px-3.5 py-2 text-left font-mono text-sm ${hasCode ? 'hover-fine:bg-hover' : 'cursor-default'}`}>
        <span className={`min-w-0 flex-1 truncate ${f.in_app ? 'text-fg-1' : 'text-fg-4'}`}>
          {file}
          <span className={f.in_app ? 'text-fg-3' : ''}> {f.function ? `in ${f.function}` : f.mapped ? 'at the top level' : ''}</span>
          {f.lineno ? <span className="text-fg-4"> at line {f.lineno}</span> : null}
        </span>
        {!f.in_app && <span className="shrink-0 font-sans text-xs text-fg-4">library</span>}
        {hasCode && <ChevronDown className={`size-3.5 shrink-0 text-fg-4 transition-transform duration-200 ${open ? '' : '-rotate-90'}`} />}
      </button>
      {open && hasCode && (
        <pre className="overflow-x-auto border-t border-[var(--neutral-5)] bg-[var(--neutral-2)] py-2 font-mono text-[12px] leading-5">
          {(f.pre_context ?? []).map((l, k) => (
            <div key={`a${k}`} className="px-3.5 text-fg-3">
              <span className="mr-3 inline-block w-8 text-right text-fg-4 select-none">{(f.lineno ?? 0) - (f.pre_context!.length - k)}</span>
              {l}
            </div>
          ))}
          <div className="bg-[oklch(from_var(--danger)_l_c_h/0.1)] px-3.5 text-fg-1">
            <span className="mr-3 inline-block w-8 text-right text-danger-text select-none">{f.lineno}</span>
            {f.context_line}
          </div>
          {(f.post_context ?? []).map((l, k) => (
            <div key={`b${k}`} className="px-3.5 text-fg-3">
              <span className="mr-3 inline-block w-8 text-right text-fg-4 select-none">{(f.lineno ?? 0) + k + 1}</span>
              {l}
            </div>
          ))}
        </pre>
      )}
    </li>
  )
}

function ReleaseDialog({ open, releases, onClose, onPick }: { open: boolean; releases: string[]; onClose: () => void; onPick: (r: string) => void }) {
  const [v, setV] = useState('')
  const value = v || releases[0] || ''
  return (
    <Dialog
      open={open}
      title="Resolve in a release"
      help="It comes back only if an event arrives from this release or a newer one."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" disabled={!value.trim()} onClick={() => onPick(value.trim())}>
            Resolve
          </Button>
        </>
      }
    >
      <Field label="Release with the fix">
        {releases.length ? (
          <PillSelect variant="field" label="Release with the fix" value={value} onChange={setV} options={releases.map((x) => ({ id: x, label: x }))} />
        ) : (
          <Input value={v} onChange={(e) => setV(e.target.value)} placeholder="1.4.2" />
        )}
      </Field>
    </Dialog>
  )
}

/** how to upload maps: a build step first (every map, every build), one file by hand second.
 *  The example names match: the map for ~/assets/x.js is dist/assets/x.js.map. */
function MapUpload({ project, file, release }: { project: Project; file?: string; release?: string }) {
  const [how, setHow] = useState<'build' | 'hand'>('build')
  const { done, copy } = useCopy()
  const url = file && file.startsWith('~/') ? file : '~/assets/app.js'
  const dir = url.slice(1, url.lastIndexOf('/')) || '/assets'
  const map = `dist${url.slice(1)}.map`
  const endpoint = `${location.origin}/api/projects/${project.id}/sourcemaps`
  const rel = release || 'my-app@1.0.0'
  const tick = '`'
  const build = [
    `// vite.config.ts: after each build, upload every map, and keep maps off the site`,
    `import { defineConfig } from 'vite'`,
    `import { readdir, readFile } from 'node:fs/promises'`,
    ``,
    `const uploadMaps = () => ({`,
    `  name: 'upload-source-maps',`,
    `  apply: 'build' as const,`,
    `  async closeBundle() {`,
    `    for (const f of await readdir('dist${dir}')) {`,
    `      if (!f.endsWith('.js.map')) continue`,
    `      const form = new FormData()`,
    `      form.set('map', new Blob([await readFile(${tick}dist${dir}/\${f}${tick})]), f)`,
    `      form.set('release', process.env.RELEASE ?? '${rel}')`,
    `      form.set('url', ${tick}~${dir}/\${f.slice(0, -4)}${tick})`,
    `      await fetch('${endpoint}', {`,
    `        method: 'POST',`,
    `        headers: { Authorization: ${tick}Bearer \${process.env.API_KEY}${tick} },`,
    `        body: form,`,
    `      })`,
    `    }`,
    `  },`,
    `})`,
    ``,
    `export default defineConfig({`,
    `  build: { sourcemap: 'hidden' },`,
    `  plugins: [uploadMaps()],`,
    `})`,
  ].join('\n')
  const hand = [`curl -H "Authorization: Bearer <api key>" \\`, `  -F map=@${map} \\`, `  -F release=${rel} -F url=${url} \\`, `  ${endpoint}`].join('\n')
  const code = how === 'build' ? build : hand
  return (
    <div className="flex flex-col gap-2">
      <div>
        <IconToggle value={how} onChange={setHow} items={[{ id: 'build', label: 'In your build' }, { id: 'hand', label: 'By hand' }]} />
      </div>
      <div className="relative rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
        <button type="button" onClick={() => void copy(code)} aria-label={done ? 'Copied' : 'Copy the code'} className="press absolute top-2 right-2 flex size-7 items-center justify-center rounded-[6px] text-fg-3 hover-fine:bg-[var(--neutral-4)] hover-fine:text-fg-1">
          <CopyMark done={done} className="size-3.5" />
        </button>
        <pre className="max-h-80 overflow-auto px-3.5 py-3 font-mono text-[12px] leading-5 text-fg-1">{code}</pre>
      </div>
      <p className="text-sm text-fg-3">{how === 'build' ? 'Webpack, Rollup and other bundlers work the same way: after the build, send each .js.map.' : 'One map at a time, for a quick check or a custom pipeline.'}</p>
    </div>
  )
}

/** what maps are uploaded, and how to add them (14.6) */
function SourceMaps({ project, open, onClose }: { project: Project; open: boolean; onClose: () => void }) {
  const r = useResource<{ sourcemaps: { id: string; debug_id: string; release: string; url: string; file_name: string; size: number; sources: number; created_at: string; last_used_at: string }[] }>(open ? `/api/projects/${project.id}/sourcemaps` : null)
  const list = r.data?.sourcemaps ?? []
  return (
    <Dialog open={open} width={560} title="Source maps" help="Upload a map with each build so errors show your code, not the minified file." onClose={onClose} footer={<Button variant="primary" onClick={onClose}>Done</Button>}>
      <div className="flex flex-col gap-4">
        <MapUpload project={project} />
        <p className="text-sm text-fg-3">Use a personal API key from Settings. A map with a Debug ID needs no release or url.</p>
        {r.data && !list.length && <EmptyState size="inline" art="report" title="No source maps yet" body="Upload them with your build to see your own code in stack traces." />}
        {list.length > 0 && (
          <ul className={`max-h-72 overflow-y-auto rounded-[10px] ${PANEL}`}>
            {list.map((m) => (
              <li key={m.id} className="flex items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-b-0">
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-mono text-sm text-fg-1">{m.url || m.file_name}</span>
                  <span className="block truncate text-sm text-fg-3">
                    {m.release || 'Any release'}
                    {m.debug_id && ` · Debug ID ${m.debug_id.slice(0, 8)}`} · {m.sources} {m.sources === 1 ? 'source' : 'sources'} · {m.last_used_at ? `used ${ago(m.last_used_at)}` : 'not used yet'}
                  </span>
                </span>
                {project.role !== 'viewer' && (
                  <button onClick={async () => (await del(`/api/projects/${project.id}/sourcemaps/${m.id}`), r.reload())} aria-label={`Remove the map for ${m.url || m.file_name}`} className="press flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-[var(--neutral-3)] hover-fine:text-danger-text">
                    <Trash2 className="size-4" />
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </Dialog>
  )
}

/* ── tickets: one issue, written up for any tracker ───── */

const ticketTitle = (d: Detail) => `#${d.issue.short_id} ${d.issue.type}: ${(d.issue.message.split('\n')[0] || 'No message').slice(0, 180)}`

function ticketBody(d: Detail, project: Project, env: string) {
  const i = d.issue
  const frames = (d.latest?.frames?.[0]?.frames ?? []).filter((f) => f.in_app).slice(-6).reverse()
  const lines = [
    `**${i.type}**: ${i.message.split('\n')[0] || 'No message'}`,
    '',
    `- Where: \`${i.culprit || 'unknown'}\``,
    `- How often: ${d.totals.total.toLocaleString()} events, ${d.totals.users.toLocaleString()} ${d.totals.users === 1 ? 'visitor' : 'visitors'} (${env})`,
    `- First seen ${new Date(i.first_seen).toUTCString()}${i.first_release ? ` in ${i.first_release}` : ''}`,
    `- Last seen ${new Date(i.last_seen).toUTCString()}${i.last_release ? ` in ${i.last_release}` : ''}`,
  ]
  if (frames.length) {
    lines.push('', '```', ...frames.map((f) => `at ${f.function || '?'} (${f.filename || f.abs_path || '?'}:${f.lineno ?? '?'}:${f.colno ?? '?'})`), '```')
  }
  lines.push('', `Details: ${location.origin}/p/${project.id}/errors/${i.id}?env=${encodeURIComponent(env)}`)
  return lines.join('\n')
}

const REPO_KEY = (pid: number) => `errors.repo.${pid}`
function repoFor(pid: number) {
  try {
    return localStorage.getItem(REPO_KEY(pid)) ?? ''
  } catch {
    return ''
  }
}

function openTicket(where: 'github' | 'linear', d: Detail | undefined, project: Project, env: string) {
  if (!d) return
  const title = encodeURIComponent(ticketTitle(d))
  const body = encodeURIComponent(ticketBody(d, project, env).slice(0, 6000))
  const url = where === 'github' ? `https://github.com/${repoFor(project.id)}/issues/new?title=${title}&body=${body}` : `https://linear.new?title=${title}&description=${body}`
  window.open(url, '_blank', 'noopener,noreferrer')
}

/* Jira cannot fill a new issue from a link without its own project and issue type ids, so the
 * ticket is copied and Jira's Create issue page opens, ready to paste into. */
const JIRA_KEY = (pid: number) => `errors.jira.${pid}`
function jiraFor(pid: number) {
  try {
    return localStorage.getItem(JIRA_KEY(pid)) ?? ''
  } catch {
    return ''
  }
}

function openJira(d: Detail | undefined, project: Project, env: string) {
  if (!d) return
  navigator.clipboard?.writeText(`${ticketTitle(d)}\n\n${ticketBody(d, project, env)}`).catch(() => {})
  window.open(`https://${jiraFor(project.id)}/secure/CreateIssue!default.jspa`, '_blank', 'noopener,noreferrer')
}

function JiraDialog({ open, projectId, onClose, onSaved }: { open: boolean; projectId: number; onClose: () => void; onSaved: () => void }) {
  const [site, setSite] = useState('')
  useEffect(() => {
    if (open) setSite(jiraFor(projectId))
  }, [open, projectId])
  const clean = site.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/.*$/, '')
  const ok = /^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(clean)
  const save = () => {
    try {
      localStorage.setItem(JIRA_KEY(projectId), clean)
    } catch {
      /* private window: it is asked again next time */
    }
    onSaved()
  }
  return (
    <Dialog
      open={open}
      title="Your Jira address"
      help="The ticket is copied, then Jira's Create issue page opens. Paste it in and pick the project."
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" disabled={!ok} onClick={save}>
            Copy and open Jira
          </Button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), ok && save())}>
        <Field label="Jira address">
          <Input inputSize="lg" value={site} onChange={(e) => setSite(e.target.value)} placeholder="yourteam.atlassian.net" autoCapitalize="none" autoComplete="off" spellCheck={false} />
        </Field>
      </form>
    </Dialog>
  )
}

function RepoDialog({ open, projectId, onClose, onSaved }: { open: boolean; projectId: number; onClose: () => void; onSaved: () => void }) {
  const [repo, setRepo] = useState('')
  useEffect(() => {
    if (open) setRepo(repoFor(projectId))
  }, [open, projectId])
  const clean = repo.trim().replace(/^https?:\/\/github\.com\//, '').replace(/\.git$|\/$/g, '')
  const ok = /^[\w.-]+\/[\w.-]+$/.test(clean)
  const save = () => {
    try {
      localStorage.setItem(REPO_KEY(projectId), clean)
    } catch {
      /* private window: it is asked again next time */
    }
    onSaved()
  }
  return (
    <Dialog
      open={open}
      title="Which repository?"
      help="Tickets open as a new GitHub issue there, filled in. You review it before it is created."
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" disabled={!ok} onClick={save}>
            Open GitHub
          </Button>
        </>
      }
    >
      <form onSubmit={(e) => (e.preventDefault(), ok && save())}>
        <Field label="Repository">
          <Input inputSize="lg" value={repo} onChange={(e) => setRepo(e.target.value)} placeholder="owner/repo" autoCapitalize="none" autoComplete="off" spellCheck={false} />
        </Field>
      </form>
    </Dialog>
  )
}

/** the same request on the server: its spans and log lines, when a drain or OpenTelemetry sends them
 *  (matched by the error's trace id). Shows nothing when there are none. */
function ServerSide({ projectId, traceId }: { projectId: number; traceId: string }) {
  type L = { ts: string; level: string; message: string; status?: number; method?: string; path?: string }
  type S = { span_id: string; name: string; duration_ms: number; ok: boolean; status?: number }
  const r = useResource<{ spans: S[]; logs: L[] }>(`/api/projects/${projectId}/traces/${encodeURIComponent(traceId)}`)
  const spans = r.data?.spans ?? []
  const logs = r.data?.logs ?? []
  if (!spans.length && !logs.length) return null
  return (
    <Section title="On the server" count={logs.length || undefined}>
      <div className="flex flex-col gap-3 text-md">
        {spans.length > 0 && (
          <ul className="flex flex-col">
            {spans.slice(0, 12).map((x) => (
              <li key={x.span_id} className="flex items-center gap-3 border-b border-[var(--neutral-4)] py-1.5 font-mono text-[12px] last:border-b-0">
                <span className="size-2 shrink-0 rounded-full" style={{ background: x.ok ? 'var(--positive)' : 'var(--danger)' }} />
                <span className="min-w-0 flex-1 truncate text-fg-1">{x.name}</span>
                {x.status != null && <span className="tabular text-fg-3">{x.status}</span>}
                <span className="tabular w-[72px] text-right text-fg-3">{x.duration_ms < 1000 ? `${Math.round(x.duration_ms)} ms` : `${(x.duration_ms / 1000).toFixed(1)} s`}</span>
              </li>
            ))}
          </ul>
        )}
        {logs.slice(0, 8).map((l, i) => (
          <div key={i} className="flex items-start gap-3 font-mono text-[12px]">
            <span className="tabular shrink-0 text-fg-4">{new Date(l.ts).toLocaleTimeString()}</span>
            <span className={`shrink-0 ${l.level === 'error' || l.level === 'fatal' ? 'text-[var(--danger)]' : 'text-fg-3'}`}>{l.level}</span>
            <span className="min-w-0 flex-1 break-words text-fg-1">{l.message || `${l.method ?? ''} ${l.path ?? ''} ${l.status ?? ''}`}</span>
          </div>
        ))}
        <div>
          <button onClick={() => navigate(`/p/${projectId}/logs?trace_id=${encodeURIComponent(traceId)}`)} className="text-sm text-fg-2 underline-offset-2 hover-fine:underline">
            Every log line in this trace
          </button>
        </div>
      </div>
    </Section>
  )
}
