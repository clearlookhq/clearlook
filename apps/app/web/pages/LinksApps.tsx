import { Fragment, useEffect, useRef, useState } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { ArrowLeftRight, BadgeCheck, Bot, Gift, UserPlus, CalendarDays, FlaskConical, Check as Check2, ChevronDown, Clock, Globe, ImagePlus, Lightbulb, Link2, Plus, ShieldCheck, Smartphone, Stethoscope, Tags, Users, Webhook, Wrench, X } from 'lucide-react'
import { siAndroid, siApple, siAppstore, siFirebase, siGoogle, siGoogleplay, type SimpleIcon } from 'simple-icons'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { CopyButton, CopyMark, PillSelect, useCopy } from '@platform/ui/components/product'
import { api, del, patch, upload, useResource, type ApiError, type Project } from '../lib/api'
import { setParams, useLocation } from '../lib/router'
import { Dialog, Field } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { Loading } from '../components/Loading'
import { READING } from '../components/Profile'
import { Poster } from '../components/diagnosis/Poster'
import { AppIcon, Arrow, Rise, Stage } from '../components/LinkStage'
import { FormError } from '../components/ErrorNote'
import { ago } from '../lib/time'
import { Webhooks } from './LinksWebhooks'
import { Fixes } from './LinksFixes'
import { ThisWeek } from './LinksWeek'
import { Tests } from './LinksTests'
import { Agents } from './LinksAgents'
import { LinkDoctor, type Diagnosis } from '../components/LinkDoctor'

/* ─────────────────────────────────────────────────────────
 * APPS (Master Plan Now 1: Firebase Dynamic Links replacement)
 *   list      one card per app: its domain, Android and iOS rows,
 *             the two files phones fetch, Test my setup, a new link
 *   form      one dialog for add and edit; the server checks every
 *             field and the error lands under the field it names
 *   test      each check is a row with a status icon and, when it
 *             is not ok, the exact fix in plain words
 *   link      "Make a link": the page in the app and a name; the
 *             short link answers at once with Copy
 *   invites   the referral kit (DL-21): four counts, the people who
 *             brought the most, and rewards waiting to be given
 *   webhooks  the six link events sent to the app's server (DL-22,
 *             LinksWebhooks.tsx)
 *   doctor    paste a link and say what happened: the cause, the fix
 *             and the receipts (DL-39, components/LinkDoctor.tsx)
 * ───────────────────────────────────────────────────────── */

type App = {
  id: string
  name: string
  domain: string
  android_package: string
  android_sha256: string[]
  ios_bundle_id: string
  ios_team_id: string
  ios_app_store_id: string
  ios_deferral: boolean
  files: { apple?: string; android?: string }
  icon: string
}

type Check = { id: string; title: string; state: 'ok' | 'fail' | 'wait' | 'tip'; detail?: string }
type Command = { platform: 'android' | 'ios'; what: string; run: string }
type MatrixRow = { platform: string; source: string; name: string; taps: number; opened: number; rate: number }
type Live = {
  link_id: string
  short_url: string
  deep_link: string
  qr_url: string
  summary: string
  platforms: Record<string, { opened_in_app: boolean; tapped: boolean; fix?: string }>
  /** DL-25: each app and browser the link was tapped from, and how often the app opened */
  matrix?: MatrixRow[]
}

const EASE = [0.32, 0.72, 0, 1] as const

type AppsView = string // an app's id, or week | doctor | fixes | tests | agents | invites | webhooks | sites | firebase

/** one part of the Apps tab at a time: raised pills on the page, the chosen one slides (phones) */
type SubTab<T> = { id: T; label: string; icon: React.ReactNode; gap?: boolean; group?: string; count?: number }

/** wide screens: the parts in groups down the left; the chosen one is a raised card that slides */
function SideMenu<T extends string>({ value, onChange, items }: { value: T; onChange: (v: T) => void; items: SubTab<T>[] }) {
  const groups: { label: string; items: SubTab<T>[] }[] = []
  for (const x of items) {
    const g = x.group ?? ''
    if (groups.at(-1)?.label !== g) groups.push({ label: g, items: [] })
    groups.at(-1)!.items.push(x)
  }
  return (
    <nav aria-label="Apps" className="sticky top-6 hidden w-[216px] shrink-0 self-start lg:block">
      <div className="flex flex-col gap-5">
        {groups.map((g) => (
          <div key={g.label}>
            {g.label && <div className="px-3 pb-1.5 text-sm text-fg-4">{g.label}</div>}
            <ul className="flex flex-col gap-0.5">
              {g.items.map((x) => {
                const on = value === x.id
                return (
                  <li key={x.id}>
                    <button
                      type="button"
                      onClick={() => onChange(x.id)}
                      aria-current={on ? 'page' : undefined}
                      className={`press relative flex h-9 w-full items-center rounded-[10px] px-3 text-left text-md transition-colors duration-150 ${on ? 'text-fg-1' : 'text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1'}`}
                    >
                      {on && (
                        <motion.span
                          layoutId="apps-side"
                          aria-hidden
                          className="absolute inset-0 rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_4px_10px_-6px_oklch(from_var(--shadow-ink)_l_c_h/0.2)]"
                          transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
                        />
                      )}
                      <span className="relative flex min-w-0 flex-1 items-center gap-2.5">
                        <span className={`flex size-4 shrink-0 items-center justify-center transition-opacity duration-150 ${on ? 'opacity-100' : 'opacity-70'}`}>{x.icon}</span>
                        <span className="min-w-0 flex-1 break-words">{x.label}</span>
                        {x.count != null && x.count > 0 && <span className={`tabular shrink-0 text-sm ${on ? 'text-fg-2' : 'text-fg-4'}`}>{x.count.toLocaleString()}</span>}
                      </span>
                    </button>
                  </li>
                )
              })}
            </ul>
          </div>
        ))}
      </div>
    </nav>
  )
}
function SubTabs<T extends string>({ value, onChange, items }: { value: T; onChange: (v: T) => void; items: SubTab<T>[] }) {
  return (
    <div role="tablist" aria-label="Apps" className="-mx-1 mb-5 flex items-center gap-0.5 overflow-x-auto px-1 py-1 [scrollbar-width:none] [mask-image:linear-gradient(to_right,black_calc(100%-24px),transparent)] sm:flex-wrap sm:overflow-visible sm:[mask-image:none] lg:hidden">
      {items.map((x) => (
        <span key={x.id} className="flex shrink-0 items-center gap-1">
          {x.gap && <span aria-hidden className="mx-1.5 h-4 w-px bg-[var(--neutral-6)]" />}
          <button
            type="button"
            role="tab"
            ref={value === x.id ? (el) => el?.scrollIntoView({ block: 'nearest', inline: 'nearest' }) : undefined}
            aria-selected={value === x.id}
            onClick={() => onChange(x.id)}
            className={`press relative flex h-9 items-center rounded-[10px] px-2.5 text-md whitespace-nowrap transition-colors duration-150 ${value === x.id ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}
          >
            {value === x.id && (
              <motion.span
                layoutId="apps-subtab"
                aria-hidden
                className="absolute inset-0 rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_4px_10px_-6px_oklch(from_var(--shadow-ink)_l_c_h/0.2)]"
                transition={{ type: 'spring', duration: 0.3, bounce: 0 }}
              />
            )}
            <span className="relative flex items-center gap-1.5">
              <span className={`flex size-4 items-center justify-center transition-opacity duration-150 ${value === x.id ? 'opacity-100' : 'opacity-70'}`}>{x.icon}</span>
              {x.label}
            </span>
          </button>
        </span>
      ))}
    </div>
  )
}

export function AppsTab({ project }: { project: Project }) {
  const r = useResource<{ apps: App[]; domains: string[]; free_domain: string; from_firebase?: boolean }>(`/api/projects/${project.id}/link-apps`)
  const [editing, setEditing] = useState<App | 'new' | null>(null)
  const [importing, setImporting] = useState<Vendor | null>(null)
  const admin = project.role === 'admin'
  const apps = r.data?.apps ?? []
  const noDomain = r.data && !r.data.domains.length && !r.data.free_domain
  const { search } = useLocation()
  // what waits for someone: open fixes, and tests to start or running
  const fixes = useResource<{ repairs: unknown[] }>(apps.length ? `/api/projects/${project.id}/link-repairs?state=open` : null)
  const tests = useResource<{ tests: { state: string }[] }>(apps.length ? `/api/projects/${project.id}/link-tests` : null)
  const views: SubTab<AppsView>[] = [
    ...apps.map((a) => ({ id: a.id, label: a.name, icon: <AppIcon name={a.name} src={a.icon || undefined} size={16} />, group: 'Apps' })),
    { id: 'week', label: 'This week', icon: <CalendarDays className="size-4" />, gap: true, group: 'Watch' },
    { id: 'doctor', label: 'Doctor', icon: <Stethoscope className="size-4" />, group: 'Watch' },
    { id: 'fixes', label: 'Fixes', icon: <Wrench className="size-4" />, group: 'Watch', count: fixes.data?.repairs.length },
    { id: 'tests', label: 'Tests', icon: <FlaskConical className="size-4" />, group: 'Watch', count: tests.data?.tests.filter((t) => t.state === 'suggested' || t.state === 'running').length },
    { id: 'agents', label: 'AI agents', icon: <Bot className="size-4" />, group: 'Grow' },
    { id: 'invites', label: 'Invites', icon: <Users className="size-4" />, group: 'Grow' },
    { id: 'webhooks', label: 'Webhooks', icon: <Webhook className="size-4" />, group: 'Connect' },
    { id: 'sites', label: 'Sites', icon: <ShieldCheck className="size-4" />, group: 'Connect' },
    ...(project.role !== 'viewer' ? [{ id: 'firebase', label: 'Switch', icon: <ArrowLeftRight className="size-4" />, group: 'Connect' }] : []),
  ]
  const asked = new URLSearchParams(search).get('view') as AppsView | null
  const view: AppsView = asked && views.some((v) => v.id === asked) ? asked : (apps[0]?.id ?? '')
  const shown = apps.filter((a) => a.id === view)
  return (
    <div className={`${apps.length > 0 ? 'mx-auto w-full max-w-[1120px] px-4 sm:px-8 lg:flex lg:gap-10' : READING} pt-6`}>
      {apps.length > 0 && <SideMenu value={view} onChange={(v) => setParams({ view: v === apps[0]?.id ? null : v })} items={views} />}
      <div className={apps.length > 0 ? 'min-w-0 max-w-[760px] flex-1' : ''}>
      {r.error && !r.data && (
        <EmptyState art="error500" title="Apps could not load" body={r.error.message}>
          <Button onClick={r.reload}>Try again</Button>
        </EmptyState>
      )}
      {r.loading && !r.data && !r.error && <Loading label="Loading apps" />}
      {r.data && !apps.length && (
        <EmptyState art="invite" title="Open your app from a link" body="Links that open the right screen in your iOS or Android app, or the store when it isn't installed. A free swap for Firebase Dynamic Links.">
          {admin && (noDomain ? <Button onClick={() => setParams({ tab: 'domains' })}>Add a domain first</Button> : <Button variant="primary" onClick={() => setEditing('new')}>Add your app</Button>)}
        </EmptyState>
      )}
      {apps.length > 0 && <SubTabs value={view} onChange={(v) => setParams({ view: v === apps[0]?.id ? null : v })} items={views} />}
      {(shown.length > 0 || !apps.length) && (
      <>
      <div className="flex flex-col gap-6">
        {shown.map((a, i) => (
          <motion.div key={a.id} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: Math.min(i, 6) * 0.05 }}>
            <AppCard project={project} app={a} admin={admin} fromFirebase={!!r.data?.from_firebase} onEdit={() => setEditing(a)} onChanged={r.reload} />
          </motion.div>
        ))}
      </div>
      {admin && apps.length > 0 && (
        <div className="mt-4">
          <Button onClick={() => setEditing('new')}>Add another app</Button>
        </div>
      )}
      </>
      )}
      {apps.length > 0 && view === 'doctor' && (
        <LinkDoctor
          initialLink={new URLSearchParams(search).get('link') ?? ''}
          placeholder={`https://${apps[0].domain}/abc`}
          ask={(link, said) => api<Diagnosis>(`/api/projects/${project.id}/links/doctor`, { link, said })}
        />
      )}
      {apps.length > 0 && view === 'fixes' && <Fixes project={project} />}
      {apps.length > 0 && view === 'week' && <ThisWeek project={project} />}
      {apps.length > 0 && view === 'tests' && <Tests project={project} apps={apps.filter((a) => a.android_package).map((a) => ({ id: a.id, name: a.name }))} />}
      {apps.length > 0 && view === 'agents' && <Agents project={project} apps={apps.map((a) => ({ id: a.id, name: a.name }))} />}
      {apps.length > 0 && view === 'invites' && <Invites project={project} />}
      {apps.length > 0 && view === 'webhooks' && <Webhooks project={project} />}
      {apps.length > 0 && view === 'sites' && <Allowed project={project} admin={admin} />}
      {apps.length > 0 && view === 'firebase' && <SwitchIn onOpen={setImporting} />}
      </div>
      <ImportDialog project={project} vendor={importing ?? 'firebase'} open={importing !== null} onClose={() => setImporting(null)} />
      {r.data && (
        <AppForm
          project={project}
          app={editing === 'new' ? null : editing}
          open={editing !== null}
          domains={r.data.domains}
          freeDomain={r.data.free_domain}
          fromFirebase={!!r.data.from_firebase}
          onClose={() => setEditing(null)}
          onSaved={() => (setEditing(null), r.reload())}
        />
      )}
    </div>
  )
}

/* ── the card ── */

const RIM = 'rounded-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.25)]'
const LIFT = 'shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]'
const TILE = `rounded-[12px] bg-raised ${LIFT}`

function SimpleMark({ icon, size = 20 }: { icon: SimpleIcon; size?: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} aria-hidden className="shrink-0" style={{ color: icon.hex === '000000' ? 'var(--fg-1)' : `#${icon.hex}` }}>
      <path d={icon.path} fill="currentColor" />
    </svg>
  )
}
const MARK = { android: siAndroid, apple: siApple, google: siGoogle, store: siAppstore, play: siGoogleplay }


/** a phone, drawn small: the app opening on it, or its store page */
function Phone({ app, kind, store, delay }: { app: App; kind: 'android' | 'apple'; store?: boolean; delay: number }) {
  return (
    <motion.div initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.5, ease: EASE, delay }} className={`${TILE} flex h-[128px] w-[72px] flex-col items-center rounded-[16px] p-1.5`}>
      <span className="mt-0.5 h-1 w-5 rounded-full bg-[var(--neutral-5)]" />
      <span className="flex flex-1 flex-col items-center justify-center gap-1.5">
        {store ? <SimpleMark icon={kind === 'apple' ? MARK.store : MARK.play} size={26} /> : <AppIcon name={app.name} src={app.icon || undefined} size={30} />}
        <span className="max-w-[60px] truncate text-[9.5px] leading-3 font-medium text-fg-2">{store ? (kind === 'apple' ? 'App Store' : 'Google Play') : app.name}</span>
      </span>
      <SimpleMark icon={kind === 'apple' ? MARK.apple : MARK.android} size={11} />
    </motion.div>
  )
}

/** what a link does, drawn: the short link, then each phone the app is set up for */
function Scene({ app }: { app: App }) {
  const phones: ['android' | 'apple', boolean][] = []
  if (app.android_package) phones.push(['android', false])
  if (app.ios_bundle_id) phones.push(['apple', false])
  if (app.ios_bundle_id && app.ios_app_store_id) phones.push(['apple', true])
  else if (app.android_package) phones.push(['android', true])
  return (
    <div aria-hidden className="flex items-center gap-3">
      <motion.span initial={{ opacity: 0, x: -8 }} animate={{ opacity: 1, x: 0 }} transition={{ duration: 0.5, ease: EASE }} className={`${TILE} flex items-center gap-1.5 rounded-full py-1.5 pr-3 pl-2 text-[12px] font-medium whitespace-nowrap text-fg-1`}>
        <Link2 className="size-3.5 text-[var(--p-mark)]" strokeWidth={2} /> {app.domain}/…
      </motion.span>
      <svg width="28" height="12" viewBox="0 0 28 12" className="shrink-0 text-[var(--p-mark)]">
        <path d="M1 6h22m-5-4.5L23 6l-5 4.5" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" strokeDasharray="3 3" />
      </svg>
      <div className="flex items-end gap-2">
        {phones.map(([k, st], i) => (
          <Phone key={k + st} app={app} kind={k} store={st} delay={0.12 + i * 0.08} />
        ))}
      </div>
    </div>
  )
}

/** a short line that wraps between pairs, never inside one */
function Fingerprint({ f }: { f: string }) {
  return (
    <span className="font-mono text-[11.5px] leading-[18px] break-normal text-fg-3">
      {f.split(':').map((x, i, all) => (
        <span key={i}>
          {x}
          {i < all.length - 1 && (
            <>
              :<wbr />
            </>
          )}
        </span>
      ))}
    </span>
  )
}

function Platform({ mark, title, line, children }: { mark: SimpleIcon; title: string; line: string; children?: React.ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-3 rounded-[10px] bg-[var(--neutral-2)] p-3.5 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
      <div className="flex items-center gap-3">
        <span className={`${TILE} flex size-10 items-center justify-center`}>
          <SimpleMark icon={mark} />
        </span>
        <div className="min-w-0">
          <div className="text-md font-medium text-fg-1">{title}</div>
          <div className="truncate font-mono text-[12px] text-fg-3">{line}</div>
        </div>
      </div>
      {children}
    </div>
  )
}

function AppCard({ project, app, admin, fromFirebase, onEdit, onChanged }: { project: Project; app: App; admin: boolean; fromFirebase: boolean; onEdit: () => void; onChanged: () => void }) {
  const [checks, setChecks] = useState<Check[] | null>(null)
  const [commands, setCommands] = useState<Command[]>([])
  const [testing, setTesting] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [making, setMaking] = useState(false)
  const [keys, setKeys] = useState(false)
  const test = async () => {
    setTesting(true)
    setErr(null)
    try {
      const r = await api<{ checks: Check[]; commands?: Command[] }>(`/api/projects/${project.id}/link-apps/${app.id}/test`, {})
      setChecks(r.checks)
      setCommands(r.commands ?? [])
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setTesting(false)
    }
  }
  const remove = async () => {
    setErr(null)
    try {
      await del(`/api/projects/${project.id}/link-apps/${app.id}`)
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const n = app.android_sha256.length
  return (
    <article className={`${RIM} overflow-hidden`}>
      <Poster hue={235} texture="grid" className="m-1 rounded-[10px] p-5">
        <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-5">
          <div className="flex min-w-0 flex-col gap-3">
            <div className="flex items-center gap-3">
              <AppIcon name={app.name} src={app.icon || undefined} size={44} />
              <div className="min-w-0">
                <div className="text-lg font-semibold tracking-[-0.01em] text-balance">{app.name}</div>
                <div className="truncate font-mono text-[12.5px] opacity-80">{app.domain}</div>
              </div>
            </div>
            <div className="flex gap-2">
              {project.role !== 'viewer' && (
                <Button size="sm" variant="primary" onClick={() => setMaking(true)}>
                  Make a link
                </Button>
              )}
              {admin && (
                <Button size="sm" onClick={onEdit}>
                  Edit
                </Button>
              )}
            </div>
          </div>
          <Scene app={app} />
        </div>
      </Poster>

      <div className="grid gap-2 px-1 pt-1 sm:grid-cols-2">
        {app.android_package ? (
          <Platform mark={MARK.android} title="Android" line={app.android_package}>
            <button type="button" aria-expanded={keys} onClick={() => setKeys(!keys)} className="flex items-center gap-1 self-start text-sm text-fg-3 hover-fine:text-fg-1">
              {n} signing {n === 1 ? 'key' : 'keys'}
              <ChevronDown className={`size-3.5 transition-transform duration-200 ${keys ? 'rotate-180' : ''}`} />
            </button>
            {keys && (
              <ul className="flex flex-col gap-1.5">
                {app.android_sha256.map((f) => (
                  <li key={f}>
                    <Fingerprint f={f} />
                  </li>
                ))}
              </ul>
            )}
          </Platform>
        ) : (
          <Missing mark={MARK.android} title="No Android app" onAdd={admin ? onEdit : undefined} />
        )}
        {app.ios_bundle_id ? (
          <Platform mark={MARK.apple} title="iOS" line={`${app.ios_team_id}.${app.ios_bundle_id}`}>
            <span className="flex items-center gap-1.5 text-sm text-fg-3">
              <SimpleMark icon={MARK.store} size={14} />
              {app.ios_app_store_id ? `App Store ${app.ios_app_store_id}` : 'No App Store ID yet'}
            </span>
          </Platform>
        ) : (
          <Missing mark={MARK.apple} title="No iOS app" onAdd={admin ? onEdit : undefined} />
        )}
      </div>

      {admin && fromFirebase && app.ios_bundle_id && !app.ios_deferral && <KeepDeferral project={project} app={app} onChanged={onChanged} />}
      <Checks project={project} app={app} checks={checks} testing={testing} onTest={test} />
      {checks && <LiveTest project={project} app={app} commands={commands} />}
      <DailyCheck project={project} app={app} />
      <Screens project={project} app={app} />

      <div className="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--neutral-4)] px-5 py-3 text-sm text-fg-3">
        <span>
          Phones read{' '}
          {app.files.apple && (
            <a className="text-fg-2 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:text-fg-1" href={app.files.apple} target="_blank" rel="noreferrer">
              apple-app-site-association
            </a>
          )}
          {app.files.apple && app.files.android && ' and '}
          {app.files.android && (
            <a className="text-fg-2 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:text-fg-1" href={app.files.android} target="_blank" rel="noreferrer">
              assetlinks.json
            </a>
          )}{' '}
          here. Nothing to upload.
        </span>
        {admin && (
          <button type="button" onClick={remove} className="text-fg-3 hover-fine:text-danger-text">
            Remove app
          </button>
        )}
      </div>
      {err && (
        <div className="px-5 pb-4">
          <FormError error={err} />
        </div>
      )}
      <MakeLink project={project} app={app} open={making} onClose={() => setMaking(false)} />
    </article>
  )
}

/* ── the daily check (DL-26): what Clearlook found last time, and Check now ── */

/** a failing daily check, named by what broke (its title says what passing looks like) */
const FAILED: Record<string, string> = {
  android_file: "Android can't read assetlinks.json",
  apple_file: "iPhones can't read apple-app-site-association",
  app_store_id: 'App Store page not found',
  play_store: 'Google Play page not found',
  app_store: 'App Store page not found',
  android_google: "Google's copy is out of date",
  android_signing: 'A signing key is missing',
  apple_cdn: "Apple's copy is out of date",
  route: 'A screen is gone',
}

type Health = { state: 'ok' | 'fail' | 'wait' | 'unchecked'; checked_at?: string; failing_since?: string; checks: Check[] }

function DailyCheck({ project, app }: { project: Project; app: App }) {
  const r = useResource<Health>(`/api/projects/${project.id}/link-apps/${app.id}/health`)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const now = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/link-apps/${app.id}/health`, {})
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const h = r.data
  const bad = h?.checks.filter((c) => c.state === 'fail') ?? []
  const tone = !h || h.state === 'unchecked' ? 'var(--neutral-7)' : h.state === 'fail' ? 'var(--danger)' : h.state === 'wait' ? 'var(--warning)' : 'var(--green-9)'
  const line =
    !h || h.state === 'unchecked'
      ? 'Checked every day. You get an email or chat message if a store page or a file breaks.'
      : h.state === 'fail'
        ? `${bad.length === 1 ? 'One check is' : `${bad.length} checks are`} failing${h.failing_since && Date.now() - Date.parse(h.failing_since) > 3_600_000 ? `, first seen ${ago(h.failing_since)}` : ''}.`
        : h.state === 'wait'
          ? `Some pages didn't answer ${ago(h.checked_at)}. We'll look again tomorrow.`
          : `All good ${ago(h.checked_at)}. Checked every day.`
  return (
    <section aria-label="Daily check" className="border-t border-[var(--neutral-4)] px-5 py-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <span className="flex min-w-0 items-center gap-2.5 text-sm text-fg-2">
          <span className="size-2 shrink-0 rounded-full" style={{ background: tone }} />
          <span className="text-pretty">{line}</span>
        </span>
        <span className="flex gap-2">
          {bad.length > 0 && (
            <Button size="sm" variant="primary" onClick={() => setParams({ view: 'fixes' })}>
              See the fix
            </Button>
          )}
          <Button size="sm" onClick={now} disabled={busy}>
            {busy ? 'Checking…' : 'Check now'}
          </Button>
        </span>
      </div>
      {bad.length > 0 && (
        <ul className="mt-2.5 flex flex-wrap gap-1.5 pl-[18px]">
          {bad.map((c) => (
            <li key={c.id} title={c.detail} className="flex items-center gap-1.5 rounded-full bg-danger-soft py-1 pr-2.5 pl-1.5 text-sm text-danger-text">
              <X className="size-3.5" strokeWidth={2.5} aria-hidden />
              {FAILED[c.id] ?? c.title}
            </li>
          ))}
        </ul>
      )}
      {err && (
        <div className="mt-2">
          <FormError error={err} />
        </div>
      )}
    </section>
  )
}

/* ── Screens (DL-36): the paths the app opens, read from its code; links to others are stopped ── */

type RouteMap = {
  checking: boolean
  source?: string
  routes: { path: string; prefix?: boolean; file?: string }[]
  updated_at?: string
}
const SOURCE: Record<string, string> = {
  go_router: 'go_router',
  auto_route: 'auto_route',
  react_navigation: 'React Navigation',
  expo_router: 'Expo Router',
  android: 'the Android manifest',
  ios: 'the iOS link code',
  manual: 'a list you gave',
}

function Screens({ project, app }: { project: Project; app: App }) {
  const r = useResource<RouteMap>(`/api/projects/${project.id}/link-apps/${app.id}/routes`)
  const [open, setOpen] = useState(false)
  const m = r.data
  if (!m) return null
  const n = m.routes.length
  const line = m.checking
    ? `New links must open one of ${n === 1 ? 'its one screen' : `its ${n} screens`}, from ${SOURCE[m.source ?? ''] ?? m.source}. Updated ${ago(m.updated_at ?? '')}.`
    : 'Links can open any path. Run platform links routes in the app folder to stop links to screens it doesn’t have.'
  return (
    <section aria-label="Screens" className="border-t border-[var(--neutral-4)] px-5 py-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <span className="flex min-w-0 items-center gap-2.5 text-sm text-fg-2">
          <span className="size-2 shrink-0 rounded-full" style={{ background: m.checking ? 'var(--green-9)' : 'var(--neutral-7)' }} />
          <span className="text-pretty">{line}</span>
        </span>
        {m.checking && (
          <Button size="sm" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
            {open ? 'Hide screens' : 'See screens'}
          </Button>
        )}
      </div>
      {open && (
        <ul className="mt-2.5 flex flex-col gap-1.5 pl-[18px]">
          {m.routes.map((x) => (
            <li key={x.path + (x.prefix ? '*' : '')} className="flex min-w-0 items-baseline justify-between gap-4 text-sm">
              <span className="font-mono text-fg-1">
                {x.path}
                {x.prefix && <span className="font-sans text-fg-3"> and under it</span>}
              </span>
              {x.file && <span className="truncate font-mono text-xs text-fg-3">{x.file}</span>}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function Missing({ mark, title, onAdd }: { mark: SimpleIcon; title: string; onAdd?: () => void }) {
  return (
    <div className="flex items-center gap-3 rounded-[10px] p-3.5 shadow-[inset_0_0_0_1.5px_var(--neutral-5)] [background-image:repeating-linear-gradient(135deg,var(--neutral-3)_0_1px,transparent_1px_10px)]">
      <span className="flex size-10 items-center justify-center rounded-[12px] border-[1.5px] border-dashed border-[var(--neutral-6)] opacity-60">
        <SimpleMark icon={mark} />
      </span>
      <span className="flex-1 text-md text-fg-3">{title}</span>
      {onAdd && (
        <Button size="sm" onClick={onAdd}>
          Add
        </Button>
      )}
    </div>
  )
}

/* ── Test my setup: one tile per check; the one you pick lifts, the rest fade ── */

const STATE: Record<Check['state'], { word: string; tone: string; icon: typeof Check2 }> = {
  ok: { word: 'Works', tone: 'oklch(0.6 0.15 155)', icon: Check2 },
  fail: { word: 'Needs a fix', tone: 'oklch(0.58 0.21 25)', icon: X },
  wait: { word: 'Not yet', tone: 'oklch(0.68 0.15 70)', icon: Clock },
  tip: { word: 'A tip', tone: 'oklch(0.62 0.14 250)', icon: Lightbulb },
}
const CHECK: Record<string, { mark: SimpleIcon; short: string }> = {
  android_file: { mark: MARK.android, short: 'Android reads the file' },
  android_google: { mark: MARK.google, short: "Google's copy" },
  android_signing: { mark: MARK.play, short: 'Signing keys' },
  apple_file: { mark: MARK.apple, short: 'iPhone reads the file' },
  apple_cdn: { mark: MARK.apple, short: "Apple's copy" },
  app_store_id: { mark: MARK.store, short: 'App Store' },
}
const WORST: Check['state'][] = ['fail', 'wait', 'tip', 'ok']

function Checks({ project, app, checks, testing, onTest }: { project: Project; app: App; checks: Check[] | null; testing: boolean; onTest: () => void }) {
  const [picked, setPicked] = useState<string | null>(null)
  // before a run, tiles the daily check covers show its last answer, so a failure is red straight away
  const daily = useResource<Health>(`/api/projects/${project.id}/link-apps/${app.id}/health`)
  const last = new Map((daily.data?.checks ?? []).map((c) => [c.id === 'app_store' ? 'app_store_id' : c.id, c]))
  const ids = Object.keys(CHECK).filter((id) => (id.startsWith('android') ? app.android_package : app.ios_bundle_id))
  const slots: (Check & { known: boolean })[] = checks
    ? checks.map((c) => ({ ...c, known: true }))
    : ids.map((id) => {
        const d = last.get(id)
        return d ? { ...d, id, known: true } : { id, title: '', state: 'wait' as const, known: false }
      })
  const shown = slots.filter((c) => c.known)
  // open on the first thing to fix
  const first = shown.length ? [...shown].sort((a, b) => WORST.indexOf(a.state) - WORST.indexOf(b.state))[0] : null
  const on = shown.find((c) => c.id === picked) ?? (checks || first?.state === 'fail' ? first : null)
  const good = checks?.filter((c) => c.state === 'ok').length ?? 0
  const failing = shown.filter((c) => c.state === 'fail').length
  return (
    <section aria-label="Test my setup" className="px-5 pt-5 pb-5">
      <div className="mb-3 flex items-center justify-between gap-3">
        <div>
          <div className="text-md font-medium text-fg-1">Test my setup</div>
          <div className="text-sm text-fg-3">{checks ? `${good} of ${checks.length} work` : failing ? `${shown.filter((c) => c.state === 'fail').map((c) => CHECK[c.id]?.short ?? c.title).join(' and ')} failed today's daily check. Test again after a fix.` : `${slots.length} checks, about 10 seconds.`}</div>
        </div>
        <Button size="sm" variant={checks ? undefined : 'primary'} onClick={onTest} disabled={testing}>
          {testing ? 'Checking…' : checks ? 'Check again' : 'Test my setup'}
        </Button>
      </div>
      <div role="group" aria-label="Checks" className="grid grid-cols-2 gap-2 sm:[grid-template-columns:repeat(var(--n),minmax(0,1fr))]" style={{ ['--n' as string]: slots.length }}>
        {slots.map((c, i) => {
          const meta = CHECK[c.id] ?? { mark: MARK.apple, short: c.title }
          const st = STATE[c.state]
          const lit = c.known && on?.id === c.id
          const faded = !!on && !lit
          return (
            <motion.button
              key={c.id}
              type="button"
              disabled={testing}
              aria-pressed={lit}
              aria-label={c.known ? `${meta.short}: ${st.word}` : meta.short}
              onClick={() => (c.known ? setPicked(c.id) : onTest())}
              initial={false}
              animate={testing ? { y: [0, -4, 0], transition: { duration: 0.6, repeat: Infinity, delay: i * 0.08, ease: 'easeInOut' } } : { y: lit ? -4 : 0, opacity: faded ? 0.7 : 1, filter: faded ? 'blur(0.4px)' : 'blur(0px)' }}
              transition={{ duration: 0.25, ease: EASE }}
              className={`relative flex flex-col items-center gap-2 rounded-[12px] px-2 pt-3.5 pb-3 text-center bg-raised ${lit ? 'shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.08),0_2px_4px_oklch(from_var(--shadow-ink)_l_c_h/0.08),0_18px_30px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.4)]' : LIFT}`}
            >
              <span className="relative flex size-10 items-center justify-center rounded-[11px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)]">
                <SimpleMark icon={meta.mark} />
                {!c.known && <span aria-hidden className="absolute -top-1 -right-1 size-2.5 rounded-full bg-[var(--neutral-6)] shadow-[0_0_0_2px_var(--bg-raised,white)]" />}
                {c.known && (
                  <span style={{ background: st.tone }} className="absolute -top-1.5 -right-1.5 flex size-[18px] items-center justify-center rounded-full text-white shadow-[0_0_0_2px_var(--bg-raised,white)]">
                    <st.icon className="size-3" strokeWidth={3} />
                  </span>
                )}
              </span>
              <span className="text-[12px] leading-4 font-medium text-balance text-fg-1">{meta.short}</span>
            </motion.button>
          )
        })}
      </div>
      <AnimatePresence mode="wait" initial={false}>
        {on && (
          <motion.div key={on.id} initial={{ opacity: 0, y: 4, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, y: -2 }} transition={{ duration: 0.22, ease: EASE }} className="mt-3 flex gap-3 rounded-[10px] bg-[var(--neutral-2)] p-3.5 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
            <span style={{ background: STATE[on.state].tone }} className="mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full text-white">
              {(() => {
                const I = STATE[on.state].icon
                return <I className="size-3" strokeWidth={3} />
              })()}
            </span>
            <div className="min-w-0">
              <div className="text-md font-medium text-fg-1">{on.state === 'fail' ? (FAILED[on.id] ?? on.title) : on.title}</div>
              <div className="text-sm text-pretty break-words text-fg-3">{on.detail ?? 'All good. Nothing to do here.'}</div>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </section>
  )
}

/* ── DL-25: where the test link was tapped (Instagram, Safari…) and whether the app opened ── */

function Matrix({ rows }: { rows: MatrixRow[] }) {
  if (rows.length === 0) {
    return <div className="text-sm text-pretty text-fg-3">Tap it from Instagram, TikTok, WhatsApp and the phone's browser too. Each app shows here with how often it opened the app.</div>
  }
  return (
    <div className="flex flex-col">
      <div className="pb-1.5 text-sm font-medium text-fg-1">Tapped from</div>
      {rows.map((r) => {
        const tone = r.opened === r.taps ? STATE.ok : r.opened === 0 ? STATE.fail : STATE.wait
        return (
          <div key={r.platform + r.source} className="flex items-center gap-2.5 border-t border-[var(--neutral-4)] py-2 text-sm first-of-type:border-t-0">
            <SimpleMark icon={PHONE[r.platform]?.mark ?? MARK.android} size={13} />
            <span className="min-w-0 flex-1 truncate text-fg-1">{r.name}</span>
            <span className="text-fg-3 tabular-nums">
              {r.opened} of {r.taps} opened the app
            </span>
            <span style={{ color: tone.tone }} className="w-11 text-right font-medium tabular-nums">
              {r.rate}%
            </span>
          </div>
        )
      })}
    </div>
  )
}

/* ── the live test: one link to tap on real phones; each phone lights up when the app opens it ── */

const PHONE: Record<string, { mark: SimpleIcon; name: string }> = { android: { mark: MARK.android, name: 'Android' }, ios: { mark: MARK.apple, name: 'iPhone' } }

function LiveTest({ project, app, commands }: { project: Project; app: App; commands: Command[] }) {
  const base = `/api/projects/${project.id}/link-apps/${app.id}/live-test`
  const [live, setLive] = useState<Live | null>(null)
  const [page, setPage] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const { done: didCopy, copy: copyText } = useCopy()
  const [which, setWhich] = useState('')
  const copied = didCopy ? which : ''
  useEffect(() => {
    api<Live>(base).then(setLive, () => {})
  }, [base])
  const done = !!live && Object.values(live.platforms).every((p) => p.opened_in_app)
  useEffect(() => {
    if (!live) return
    // the app reports the open; look again every few seconds while someone is testing (slower once
    // every phone has opened it, since the matrix keeps filling as they try other apps)
    const t = setInterval(() => api<Live>(base).then(setLive, () => {}), done ? 10000 : 4000)
    return () => clearInterval(t)
  }, [live, done, base])
  const start = async () => {
    setBusy(true)
    setErr(null)
    try {
      setLive(await api<Live>(base, page.trim() ? { deep_link: page.trim() } : {}))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const copy = (v: string) => (setWhich(v), void copyText(v))
  return (
    <section aria-label="Try it on a phone" className="border-t border-[var(--neutral-4)] px-5 pt-5 pb-5">
      <div className="mb-3 flex items-center gap-2">
        <Smartphone className="size-4 text-fg-3" />
        <div className="text-md font-medium text-fg-1">Try it on a phone</div>
      </div>
      {!live ? (
        <div className="flex flex-col gap-2">
          <div className="text-sm text-fg-3">We make a test link. Scan it or send it to a phone with the app, tap it, and each phone shows here when the app opens it.</div>
          {project.role !== 'viewer' && (
            <div className="flex flex-wrap gap-2">
              <Input className="min-w-[16rem] flex-1" placeholder="A page your app opens, like https://yourapp.com/product/42" value={page} onChange={(e) => setPage(e.target.value)} aria-label="A page your app opens" />
              <Button size="sm" variant="primary" onClick={start} disabled={busy}>
                {busy ? 'Making…' : 'Make a test link'}
              </Button>
            </div>
          )}
        </div>
      ) : (
        <div className="flex flex-wrap items-start gap-5">
          <img src={`${live.qr_url}?size=176`} alt={`QR code for ${live.short_url}`} width={120} height={120} className="rounded-[10px] bg-white p-1.5 shadow-[0_0_0_1px_var(--neutral-4)]" />
          <div className="flex min-w-0 flex-1 flex-col gap-3">
            <button type="button" onClick={() => copy(live.short_url)} className="flex items-center gap-1.5 self-start font-mono text-[13px] text-fg-1 hover-fine:text-fg-2">
              {live.short_url} <CopyMark done={copied === live.short_url} className="size-3.5 text-fg-3" /> <span className="text-sm text-positive-text" aria-live="polite">{copied === live.short_url ? 'Copied' : ''}</span>
            </button>
            <div className="flex flex-wrap gap-2">
              {Object.entries(live.platforms).map(([k, p]) => {
                const tone = p.opened_in_app ? STATE.ok : p.tapped ? STATE.fail : STATE.wait
                return (
                  <span key={k} className={`flex items-center gap-2 rounded-[10px] bg-raised px-3 py-2 text-sm ${p.opened_in_app ? LIFT : 'opacity-70'}`}>
                    <SimpleMark icon={PHONE[k]?.mark ?? MARK.android} size={14} />
                    {PHONE[k]?.name ?? k}
                    <span style={{ color: tone.tone }} className="font-medium">
                      {p.opened_in_app ? 'Opened the app' : p.tapped ? 'Went to the web' : 'Waiting for a tap'}
                    </span>
                  </span>
                )
              })}
            </div>
            <div className="text-sm text-pretty text-fg-3">{live.summary}</div>
            {Object.values(live.platforms)
              .filter((p) => p.fix)
              .map((p) => (
                <div key={p.fix} className="text-sm text-pretty text-fg-2">
                  {p.fix}
                </div>
              ))}
            <Matrix rows={live.matrix ?? []} />
          </div>
        </div>
      )}
      {err && (
        <div className="mt-3">
          <FormError error={err} />
        </div>
      )}
      {commands.length > 0 && (
        <ul className="mt-4 flex flex-col gap-1.5">
          {commands.map((c) => (
            <li key={c.run} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
              <span className="text-fg-3">{c.what}</span>
              <button type="button" onClick={() => copy(c.run)} className="flex items-center gap-1.5 rounded-[8px] bg-[var(--neutral-2)] px-2 py-1 font-mono text-[12px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
                {c.run} <CopyMark done={copied === c.run} className="size-3 text-fg-3" />
                {copied === c.run && <span className="font-sans text-positive-text">Copied</span>}
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

type Form = { name: string; domain: string; subdomain: string; android_package: string; android_sha256: string[]; ios_bundle_id: string; ios_team_id: string; ios_app_store_id: string; ios_deferral: boolean }

const empty = (d: string): Form => ({ name: '', domain: d, subdomain: '', android_package: '', android_sha256: [''], ios_bundle_id: '', ios_team_id: '', ios_app_store_id: '', ios_deferral: false })

function AppForm({ project, app, open, domains, freeDomain, fromFirebase = false, onClose, onSaved }: { project: Project; app: App | null; open: boolean; domains: string[]; freeDomain: string; fromFirebase?: boolean; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState<Form>(empty(domains[0] ?? ''))
  const [err, setErr] = useState<ApiError | null>(null)
  const [busy, setBusy] = useState(false)
  const [seen, setSeen] = useState<string | null>(null)
  // the icon: a picked file waits here until the app is saved (a new app has no id yet)
  const [icon, setIcon] = useState<{ file: File; url: string } | null>(null)
  const [dropIcon, setDropIcon] = useState(false)
  // a fresh form each time the dialog opens, for the app it opens on
  const key = open ? (app?.id ?? 'new') : null
  if (key !== seen) {
    setSeen(key)
    setErr(null)
    setIcon(null)
    setDropIcon(false)
    // moving from Firebase: offer what Firebase did on iPhone (it stays a choice, P1)
    setF(app ? { ...app, subdomain: '', android_sha256: app.android_sha256.length ? app.android_sha256 : [''] } : { ...empty(domains[0] ?? (freeDomain ? '' : '')), ios_deferral: fromFirebase })
  }
  const set = (k: keyof Form) => (e: React.ChangeEvent<HTMLInputElement>) => setF((x) => ({ ...x, [k]: e.target.value }))
  const bad = (field: string) => (err?.field === field ? err.message : null)
  const useFree = !!freeDomain && (f.domain === '' || !domains.length)
  const save = async () => {
    setBusy(true)
    setErr(null)
    const body = { ...f, android_sha256: f.android_sha256.filter((x) => x.trim()), domain: useFree ? undefined : f.domain, subdomain: useFree ? f.subdomain : undefined }
    try {
      const saved = app ? await patch<App>(`/api/projects/${project.id}/link-apps/${app.id}`, body) : await api<App>(`/api/projects/${project.id}/link-apps`, body)
      const id = saved?.id ?? app?.id
      if (id && icon) await upload(`/api/projects/${project.id}/link-apps/${id}/icon`, [icon.file])
      else if (id && dropIcon) await del(`/api/projects/${project.id}/link-apps/${id}/icon`)
      onSaved()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      title={app ? `Edit ${app.name}` : 'Add your app'}
      help="Fill in Android, iOS, or both."
      onClose={onClose}
      width={540}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={save} disabled={busy}>
            {app ? 'Save' : 'Add the app'}
          </Button>
        </>
      }
    >
      <form className="flex flex-col gap-5" onSubmit={(e) => (e.preventDefault(), save())}>
        <div className="flex items-end gap-4">
          <IconPick name={f.name || 'App'} src={icon?.url ?? (dropIcon ? undefined : app?.icon || undefined)} error={bad('file')} onPick={(file) => (setIcon({ file, url: URL.createObjectURL(file) }), setDropIcon(false))} onRemove={app?.icon || icon ? () => (setIcon(null), setDropIcon(true)) : undefined} />
          <div className="min-w-0 flex-1">
            <Field label="Name" hint={bad('name')}>
              <Input value={f.name} onChange={set('name')} placeholder="Tandem Shop" aria-invalid={!!bad('name')} />
            </Field>
          </div>
        </div>
        <Field label="Link domain" description="Where this app's links live." hint={bad('domain') ?? bad('subdomain')}>
          {useFree ? (
            <div className="flex items-center gap-2">
              <Input value={f.subdomain} onChange={set('subdomain')} placeholder="yourapp" className="w-40 font-mono" aria-invalid={!!bad('subdomain')} />
              <span className="font-mono text-sm text-fg-3">.{freeDomain}</span>
            </div>
          ) : (
            <select value={f.domain} onChange={(e) => setF((x) => ({ ...x, domain: e.target.value }))} className="h-9 rounded-[8px] bg-panel px-2.5 font-mono text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
              {domains.map((d) => (
                <option key={d}>{d}</option>
              ))}
              {freeDomain && <option value="">A free name on {freeDomain}</option>}
            </select>
          )}
        </Field>

        <fieldset className="flex flex-col gap-4 border-t border-[var(--neutral-5)] pt-5">
          <legend className="sr-only">Android</legend>
          <div className="text-md font-medium text-fg-1">Android</div>
          <Field label="Package name" hint={bad('android_package')}>
            <Input value={f.android_package} onChange={set('android_package')} placeholder="com.tandem.shop" className="font-mono" aria-invalid={!!bad('android_package')} />
          </Field>
          <Field label="SHA-256 signing fingerprints" description="Your upload key, and the App signing key from Play Console under Test and release, App integrity." hint={bad('android_sha256')}>
            <div className="flex flex-col gap-2">
              {f.android_sha256.map((v, i) => (
                <Input
                  key={i}
                  value={v}
                  onChange={(e) => setF((x) => ({ ...x, android_sha256: x.android_sha256.map((y, j) => (j === i ? e.target.value : y)) }))}
                  placeholder="14:6D:E9:83:C5:73:06:50:D8:EE:B9:95:2F:34:FC:64:16:A0:83:42:…"
                  className="font-mono text-[12px]"
                  aria-invalid={!!bad('android_sha256')}
                  aria-label={`Fingerprint ${i + 1}`}
                />
              ))}
              {f.android_sha256.length < 10 && (
                <button type="button" className="self-start text-sm text-fg-3 underline decoration-[var(--neutral-7)] underline-offset-2 hover-fine:text-fg-1" onClick={() => setF((x) => ({ ...x, android_sha256: [...x.android_sha256, ''] }))}>
                  Add another fingerprint
                </button>
              )}
            </div>
          </Field>
        </fieldset>

        <fieldset className="flex flex-col gap-4 border-t border-[var(--neutral-5)] pt-5">
          <legend className="sr-only">iOS</legend>
          <div className="text-md font-medium text-fg-1">iOS</div>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <Field label="Bundle ID" hint={bad('ios_bundle_id')}>
              <Input value={f.ios_bundle_id} onChange={set('ios_bundle_id')} placeholder="com.tandem.shop" className="font-mono" aria-invalid={!!bad('ios_bundle_id')} />
            </Field>
            <Field label="Team ID" hint={bad('ios_team_id')}>
              <Input value={f.ios_team_id} onChange={set('ios_team_id')} placeholder="A1B2C3D4E5" className="font-mono uppercase" maxLength={10} aria-invalid={!!bad('ios_team_id')} />
            </Field>
          </div>
          <Field label="App Store ID" description="The number in your app's store address. People without the app go there." hint={bad('ios_app_store_id')}>
            <Input value={f.ios_app_store_id} onChange={set('ios_app_store_id')} placeholder="1234567890" inputMode="numeric" className="w-48 font-mono" aria-invalid={!!bad('ios_app_store_id')} />
          </Field>
          <label className="flex items-center justify-between gap-4">
            <span>
              <span className="block text-md text-fg-1">Open the link after an install</span>
              <span className="block text-sm text-fg-3">The App Store button copies the link, and the app reads it on first open. iPhone shows a one-time "Allow Paste" prompt for that.</span>
              {fromFirebase && <span className="mt-1 block text-sm text-fg-2">Firebase did this for your iPhone users, so it's on to match.</span>}
            </span>
            <Switch checked={f.ios_deferral} onChange={(e) => setF((x) => ({ ...x, ios_deferral: e.target.checked }))} aria-label="Open the link after an install on iPhone" />
          </label>
        </fieldset>
        {err && !err.field && <FormError error={err} />}
        <button type="submit" hidden />
      </form>
    </Dialog>
  )
}

/** the app's icon in the form: the picture people see on the link's page, a button to change it */
function IconPick({ name, src, error, onPick, onRemove }: { name: string; src?: string; error?: string | null; onPick: (f: File) => void; onRemove?: () => void }) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <div className="flex shrink-0 flex-col items-center gap-1.5">
      <button type="button" onClick={() => input.current?.click()} aria-label={src ? 'Change icon' : 'Add icon'} className="group relative flex flex-col items-center gap-1.5 rounded-[14px] p-1 transition-transform duration-150 ease-out outline-none focus-visible:shadow-[0_0_0_2px_var(--accent-9)] active:scale-[0.96]">
        <AnimatePresence initial={false} mode="popLayout">
          <motion.span key={src ?? 'letter'} initial={{ opacity: 0, scale: 0.9, filter: 'blur(4px)' }} animate={{ opacity: 1, scale: 1, filter: 'blur(0px)' }} exit={{ opacity: 0, scale: 0.9, filter: 'blur(4px)' }} transition={{ type: 'spring', duration: 0.3, bounce: 0 }} className="block">
            <AppIcon name={name} src={src} size={56} />
          </motion.span>
        </AnimatePresence>
        <span aria-hidden className="absolute top-1 left-1 flex size-14 items-center justify-center rounded-[28%] bg-black/45 text-white opacity-0 transition-opacity duration-150 group-hover:opacity-100 group-focus-visible:opacity-100">
          <ImagePlus className="size-5" />
        </span>
        <span className="text-[12px] font-medium text-accent-text">{src ? 'Change icon' : 'Add icon'}</span>
      </button>
      <input ref={input} type="file" accept="image/png,image/jpeg,image/webp" hidden onChange={(e) => (e.target.files?.[0] && onPick(e.target.files[0]), (e.target.value = ''))} />
      {onRemove && src && (
        <button type="button" onClick={onRemove} className="-mt-1 text-[12px] text-fg-3 hover-fine:text-fg-1">
          Remove
        </button>
      )}
      {error && <span className="max-w-[9rem] text-center text-[12px] text-danger-text">{error}</span>}
    </div>
  )
}

/** came from Firebase, iPhone deferral off: one row offering what Firebase did */
function KeepDeferral({ project, app, onChanged }: { project: Project; app: App; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const on = async () => {
    setBusy(true)
    setErr(null)
    try {
      await patch(`/api/projects/${project.id}/link-apps/${app.id}`, { ...app, ios_deferral: true })
      onChanged()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="mx-1 mt-2 flex flex-wrap items-center justify-between gap-3 rounded-[10px] bg-accent-soft px-4 py-3">
      <span className="flex min-w-0 items-start gap-2.5">
        <span className="mt-[3px]">
          <SimpleMark icon={MARK.apple} size={15} />
        </span>
        <span className="min-w-0">
          <span className="block text-md text-fg-1">Firebase opened the link after an iPhone install. Keep that?</span>
          <span className="block text-sm text-pretty text-fg-3">The app reads the copied link on first open, so iPhone shows a one-time "Allow Paste" prompt.</span>
        </span>
      </span>
      <Button size="sm" variant="primary" disabled={busy} onClick={on}>
        Turn it on
      </Button>
      {err && <FormError error={err} />}
    </div>
  )
}

type Extra = { title: string; description: string; image: string; desktop: string; web: boolean; android_min: string; ios_min: string; scheme: string; skip: boolean }
const noExtra: Extra = { title: '', description: '', image: '', desktop: '', web: false, android_min: '', ios_min: '', scheme: '', skip: false }

export const COMPUTERS = [
  { id: 'page', label: 'Show the QR page' },
  { id: 'web', label: 'Go straight to the website' },
]

function MakeLink({ project, app, open, onClose }: { project: Project; app: App; open: boolean; onClose: () => void }) {
  const [page, setPage] = useState('')
  const [slug, setSlug] = useState('')
  const [made, setMade] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const [more, setMore] = useState(false)
  const [o, setO] = useState<Extra>(noExtra)
  const close = () => (setPage(''), setSlug(''), setMade(null), setErr(null), setMore(false), setO(noExtra), onClose())
  const opt = (k: keyof Extra) => (e: React.ChangeEvent<HTMLInputElement>) => setO((x) => ({ ...x, [k]: e.target.value }))
  // A4: the preview copied from the page, never written; the owner sees it and can change it
  const [filling, setFilling] = useState(false)
  const [filled, setFilled] = useState<string | null>(null)
  const [fillErr, setFillErr] = useState<string | null>(null)
  const fill = async () => {
    setFilling(true)
    setFillErr(null)
    try {
      const d = await api<{ title: string; description: string; image: string }>(`/api/projects/${project.id}/links/preview-draft`, { url: page.trim() })
      setO((x) => ({ ...x, title: d.title, description: d.description, image: d.image }))
      setFilled(page.trim().replace(/^https?:\/\//, '').split('/')[0])
    } catch (e) {
      setFillErr((e as ApiError).message)
    } finally {
      setFilling(false)
    }
  }
  const bad = (f: string) => (err?.field === f ? err.message : null)
  const make = async () => {
    setErr(null)
    try {
      const l = await api<{ short_url: string }>(`/api/projects/${project.id}/links`, {
        destination: page,
        slug: slug || undefined,
        app: {
          app_id: app.id,
          android: { min_version: o.android_min },
          ios: { min_version: o.ios_min, scheme: o.scheme },
          desktop_web: o.web,
          desktop_fallback: o.web ? o.desktop : '',
          skip_preview: o.skip,
          social: { title: o.title, description: o.description, image: o.image },
        },
      })
      setMade(l.short_url)
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  return (
    <Dialog
      open={open}
      title={`A link that opens ${app.name}`}
      help="Phones with the app open this page in it. Phones without it go to the store, then to this page after install."
      onClose={close}
      footer={
        made ? (
          <Button variant="primary" onClick={close}>
            Done
          </Button>
        ) : (
          <>
            <Button onClick={close}>Cancel</Button>
            <Button variant="primary" onClick={make} disabled={!page.trim()}>
              Make the link
            </Button>
          </>
        )
      }
    >
      {made ? (
        <div className="flex items-center justify-between gap-3 rounded-[10px] bg-[var(--neutral-2)] px-3 py-2.5 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          <span className="truncate font-mono text-md text-fg-1">{made.replace(/^https?:\/\//, '')}</span>
          <CopyButton size="sm" text={made} />
        </div>
      ) : (
        <form className="flex flex-col gap-4" onSubmit={(e) => (e.preventDefault(), page.trim() && make())}>
          <Field label="The page in your app" description="The web address of the same screen. Your app gets its path, like /product/42." hint={err?.field === 'destination' ? err.message : null}>
            <Input value={page} onChange={(e) => setPage(e.target.value)} placeholder="https://tandem.shop/product/42" aria-invalid={err?.field === 'destination'} />
          </Field>
          <Field label="Name (optional)" hint={err?.field === 'slug' ? err.message : null}>
            <div className="flex items-center gap-1.5">
              <span className="font-mono text-sm text-fg-3">{app.domain}/</span>
              <Input value={slug} onChange={(e) => setSlug(e.target.value)} placeholder="drop" className="min-w-0 flex-1 font-mono" aria-invalid={err?.field === 'slug'} />
            </div>
          </Field>
          <button type="button" aria-expanded={more} onClick={() => setMore(!more)} className="flex items-center gap-1 self-start text-sm text-fg-3 hover-fine:text-fg-1">
            More options <ChevronDown className={`size-3.5 transition-transform duration-200 ${more ? 'rotate-180' : ''}`} />
          </button>
          {more && (
            <div className="flex flex-col gap-4 border-t border-[var(--neutral-5)] pt-4">
              <div className="flex items-center justify-between gap-3">
                <span className="text-sm text-pretty text-fg-3">{filled ? `Copied from ${filled}. Change anything before you make the link.` : 'What WhatsApp, Slack and X show.'}</span>
                <Button size="sm" type="button" onClick={fill} disabled={!page.trim() || filling}>
                  {filling ? 'Reading…' : 'Fill from the page'}
                </Button>
              </div>
              {fillErr && <p className="-mt-2 text-sm text-pretty text-danger-text">{fillErr}</p>}
              <Field label="Preview title" hint={bad('social_title')}>
                <Input value={o.title} onChange={opt('title')} placeholder="New drop" />
              </Field>
              <Field label="Preview text">
                <Input value={o.description} onChange={opt('description')} placeholder="Out now" />
              </Field>
              <Field label="Preview picture" hint={bad('social_image')}>
                <Input value={o.image} onChange={opt('image')} placeholder="https://tandem.shop/drop.jpg" aria-invalid={!!bad('social_image')} />
              </Field>
              <div className="flex items-center justify-between gap-4">
                <span>
                  <span className="block text-md text-fg-1">On computers</span>
                  <span className="block text-sm text-pretty text-fg-3">{o.web ? 'No app to open there, so they go to the website.' : 'A page with a QR code to open it on a phone.'}</span>
                </span>
                <PillSelect align="end" label="On computers" value={o.web ? 'web' : 'page'} onChange={(v) => setO((x) => ({ ...x, web: v === 'web' }))} options={COMPUTERS} />
              </div>
              {o.web && (
                <Field label="Website for computers (optional)" description="Empty uses the page in your app above." hint={bad('desktop_fallback')}>
                  <Input value={o.desktop} onChange={opt('desktop')} placeholder={page.trim() || 'https://tandem.shop/product/42'} aria-invalid={!!bad('desktop_fallback')} />
                </Field>
              )}
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                {app.android_package && (
                  <Field label="Lowest Android version" description="Version code. Older apps go to Play to update.">
                    <Input value={o.android_min} onChange={opt('android_min')} placeholder="42" inputMode="numeric" className="font-mono" />
                  </Field>
                )}
                {app.ios_bundle_id && (
                  <Field label="Lowest iOS version" description="Your app gets it and decides.">
                    <Input value={o.ios_min} onChange={opt('ios_min')} placeholder="3.1" className="font-mono" />
                  </Field>
                )}
              </div>
              {app.ios_bundle_id && (
                <>
                  <Field label="iOS app scheme" description="Adds Open in the app to the iPhone page." hint={bad('ios_scheme')}>
                    <div className="flex items-center gap-1.5">
                      <Input value={o.scheme} onChange={opt('scheme')} placeholder="tandem" className="w-40 font-mono" aria-invalid={!!bad('ios_scheme')} />
                      <span className="font-mono text-sm text-fg-3">://</span>
                    </div>
                  </Field>
                  <label className="flex items-center justify-between gap-4">
                    <span>
                      <span className="block text-md text-fg-1">Skip the iPhone page</span>
                      <span className="block text-sm text-fg-3">Go straight to the App Store.</span>
                    </span>
                    <Switch checked={o.skip} onChange={(e) => setO((x) => ({ ...x, skip: e.target.checked }))} aria-label="Skip the iPhone page" />
                  </label>
                </>
              )}
            </div>
          )}
          {err && !['destination', 'slug', 'social_image', 'desktop_fallback', 'ios_scheme'].includes(err.field ?? '') && <FormError error={err} />}
          <button type="submit" hidden />
        </form>
      )}
    </Dialog>
  )
}

/* ── where links may go (S1, S2): the places a link may send people besides its own site ── */

type Referral = { id: string; referrer_user_id: string; invitee_user_id: string; joined_at: string; qualified_event?: string; qualified_at?: string; qualified_by?: 'app' | 'server'; reward_status: 'pending' | 'qualified' | 'rewarded' | 'rejected' }
type Referrer = { user_id: string; invitees: number; qualified: number; rewarded: number; last_at: string }

/** the referral kit (DL-21): who brought people in, and the rewards still to give */
function Invites({ project }: { project: Project }) {
  const r = useResource<{ days: number; totals: { invite_links: number; joined: number; qualified: number; rewarded: number }; top: Referrer[]; referrals: Referral[] }>(`/api/projects/${project.id}/referrals`)
  const [busy, setBusy] = useState<string | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  if (!r.data) return null
  const t = r.data.totals
  const waiting = r.data.referrals.filter((x) => x.reward_status === 'qualified')
  const canEdit = project.role !== 'viewer'
  const mark = async (x: Referral, status: 'rewarded' | 'rejected') => {
    setBusy(x.id)
    setErr(null)
    try {
      await patch(`/api/projects/${project.id}/referrals/${x.id}`, { reward_status: status })
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(null)
    }
  }
  const empty = !t.invite_links && !t.joined
  const steps = [
    { k: 'Invite links', v: t.invite_links, icon: Link2 },
    { k: 'Joined', v: t.joined, icon: UserPlus },
    { k: 'Counted', v: t.qualified, icon: BadgeCheck },
    { k: 'Rewarded', v: t.rewarded, icon: Gift },
  ]
  const calls = [
    { fn: 'setUserId', when: 'after sign in' },
    { fn: 'createInviteLink', when: 'to share' },
    { fn: 'qualifyReferral', when: 'when they sign up' },
  ]
  return (
    <section aria-label="Invites" className="flex flex-col gap-6">
      <Stage
        hue={158}
        texture="cross"
        scene={
          <div aria-hidden className="flex flex-col items-center justify-center gap-3 sm:flex-row sm:gap-2">
            {steps.map((x, i) => (
              <Fragment key={x.k}>
                {i > 0 && (
                  <Rise i={i * 2 - 1}>
                    <Arrow dashed={!x.v} />
                  </Rise>
                )}
                <Rise i={i * 2} className={`${TILE} flex w-[112px] flex-col gap-2 p-3 transition-opacity duration-300 ${x.v || empty ? '' : 'opacity-60'}`}>
                  <x.icon className="size-4 text-[var(--p-mark)]" strokeWidth={1.75} />
                  <span className={`tabular text-2xl leading-7 tracking-[-0.01em] ${x.v ? 'text-fg-1' : 'text-fg-4'}`}>{x.v.toLocaleString()}</span>
                  <span className="text-[12px] text-fg-3">{x.k}</span>
                </Rise>
              </Fragment>
            ))}
          </div>
        }
        title={empty ? 'Friends bring friends' : `${t.joined.toLocaleString()} joined from invites`}
        line={empty ? 'Three calls in your app.' : `Last ${r.data.days} days.`}
        action={
          <a href="https://docs.clearlook.dev/app-links/referrals" target="_blank" rel="noreferrer" className={buttonClass({ size: 'sm' })}>
            How it works
          </a>
        }
      >
        {empty && (
          <ol className="grid grid-cols-1 border-t border-[var(--neutral-4)] sm:grid-cols-3 sm:divide-x sm:divide-[var(--neutral-4)]">
            {calls.map((c, i) => (
              <li key={c.fn} className="flex items-center gap-3 border-b border-[var(--neutral-4)] px-6 py-4 last:border-b-0 sm:border-b-0">
                <span className="tabular flex size-6 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-[12px] text-fg-2">{i + 1}</span>
                <span className="min-w-0">
                  <code className="block font-mono text-[12.5px] break-all text-fg-1">{c.fn}</code>
                  <span className="block text-sm text-fg-3">{c.when}</span>
                </span>
              </li>
            ))}
          </ol>
        )}
      </Stage>
      {!empty && (r.data.top.length > 0 || waiting.length > 0) && (
        <div className={`${RIM} px-5 pb-5`}>
          {r.data.top.length > 0 && (
            <div className="mt-6">
              <div className="mb-2 text-sm text-fg-4">Who brought the most</div>
              <ul className="divide-y divide-[var(--neutral-4)]">
                {r.data.top.slice(0, 10).map((x) => (
                  <li key={x.user_id} className="flex items-center gap-3 py-2 text-md">
                    <span className="min-w-0 flex-1 truncate font-mono text-[13px] text-fg-1">{x.user_id}</span>
                    <span className="tabular shrink-0 text-fg-2">{x.qualified.toLocaleString()} counted</span>
                    <span className="tabular hidden w-24 shrink-0 text-right text-fg-3 sm:block">{x.invitees.toLocaleString()} joined</span>
                    <span className="hidden w-24 shrink-0 text-right text-sm text-fg-4 sm:block">{ago(x.last_at)}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {waiting.length > 0 && (
            <div className="mt-6">
              <div className="mb-2 text-sm text-fg-4">Rewards to give ({waiting.length})</div>
              <ul className="divide-y divide-[var(--neutral-4)]">
                {waiting.slice(0, 20).map((x) => (
                  <li key={x.id} className="flex items-center gap-3 py-2 text-md">
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-fg-1">
                        <span className="font-mono text-[13px]">{x.referrer_user_id}</span> <span className="text-fg-3">invited</span> <span className="font-mono text-[13px]">{x.invitee_user_id}</span>
                      </div>
                      <div className="text-sm text-fg-4">
                        {x.qualified_event || 'signup'} {ago(x.qualified_at)}, {x.qualified_by === 'server' ? 'confirmed by your server' : 'from the app'}
                      </div>
                    </div>
                    {canEdit && (
                      <div className="flex shrink-0 gap-1.5">
                        <Button size="sm" variant="ghost" disabled={busy === x.id} onClick={() => mark(x, 'rejected')}>
                          Reject
                        </Button>
                        <Button size="sm" disabled={busy === x.id} onClick={() => mark(x, 'rewarded')}>
                          Mark rewarded
                        </Button>
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
      {err && <p className="text-sm text-danger-text">{err.message}</p>}
    </section>
  )
}

function Allowed({ project, admin }: { project: Project; admin: boolean }) {
  const r = useResource<{ allowed: { pattern: string }[]; suggested: string[] }>(`/api/projects/${project.id}/link-allowed`)
  const [v, setV] = useState('')
  const [err, setErr] = useState<ApiError | null>(null)
  const add = async (pattern: string) => {
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/link-allowed`, { pattern })
      setV('')
      r.reload()
    } catch (e) {
      setErr(e as ApiError)
    }
  }
  const remove = async (pattern: string) => {
    await del(`/api/projects/${project.id}/link-allowed/${encodeURIComponent(pattern)}`)
    r.reload()
  }
  const list = r.data?.allowed ?? []
  return (
    <section aria-label="Where links may go" className={`${RIM} p-5`}>
      <div className="text-md font-medium text-fg-1">Where links may go</div>
      <p className="mt-0.5 text-sm text-pretty text-fg-3">Old Firebase links and the pages for each phone may only send people to your own sites and the stores. List any other site you use.</p>
      <ul className="mt-4 flex flex-wrap gap-2">
        {list.map((a) => (
          <li key={a.pattern} className={`${TILE} flex items-center gap-2 rounded-full py-1.5 pr-1.5 pl-3 text-sm text-fg-1`}>
            <Globe className="size-3.5 text-fg-3" strokeWidth={1.75} />
            <span className="font-mono text-[12.5px]">{a.pattern}</span>
            {admin && (
              <button type="button" aria-label={`Remove ${a.pattern}`} onClick={() => remove(a.pattern)} className="flex size-6 items-center justify-center rounded-full text-fg-4 hover-fine:bg-[var(--neutral-3)] hover-fine:text-fg-1">
                <X className="size-3.5" />
              </button>
            )}
          </li>
        ))}
        {!list.length && <li className="text-sm text-fg-4">Only your own sites and the stores for now.</li>}
      </ul>
      {admin && (
        <form className="mt-4 flex items-center gap-2" onSubmit={(e) => (e.preventDefault(), v.trim() && add(v))}>
          <Input value={v} onChange={(e) => setV(e.target.value)} placeholder="partner.example or *.partner.example" className="max-w-72 font-mono" aria-label="A site links may go to" aria-invalid={!!err} />
          <Button size="sm" type="submit" disabled={!v.trim()}>
            Add
          </Button>
        </form>
      )}
      {err && <p className="mt-2 text-sm text-danger-text">{err.message}</p>}
      {admin && !!r.data?.suggested.length && (
        <div className="mt-3 flex flex-wrap items-center gap-1.5 text-sm text-fg-3">
          Your links already use
          {r.data.suggested.map((sg) => (
            <button key={sg} type="button" onClick={() => add(sg)} className="flex items-center gap-1 rounded-full bg-[var(--neutral-3)] px-2.5 py-0.5 font-mono text-[12px] text-fg-2 hover-fine:text-fg-1">
              <Plus className="size-3" /> {sg}
            </button>
          ))}
        </div>
      )}
    </section>
  )
}

/* ── import from Firebase (DL-13) ── */

type ImportResult = {
  links: Record<string, number>
  domains: { hostname: string; status: string; fix?: string }[]
  apps: { name: string; status: string; fix?: string }[]
  moves?: { from: string; to: string; links: number; note: string }[]
  warnings?: string[]
  problems: { link?: string; message: string }[]
}

/* ── Switch: Firebase, Branch or AppsFlyer OneLink (DL-13, DL-40). The move drawn, three facts,
 * then the code: platform links migrate rewrites the app and opens a pull request ── */

type Vendor = 'firebase' | 'branch' | 'onelink'

const VENDORS: Record<Vendor, { name: string; short: string; old: string; file: string; help: string }> = {
  firebase: {
    name: 'Firebase',
    short: 'Firebase',
    old: 'yourapp.page.link/AbCd',
    file: 'Choose the CSV files',
    help: "Google's export, one CSV per domain. In Google Takeout pick Firebase Dynamic Links, then Advanced options, and tick links made by the SDK and API, or those are left out. Google can take up to a day.",
  },
  branch: {
    name: 'Branch',
    short: 'Branch',
    old: 'yourapp.app.link/AbCd',
    file: 'Choose the CSV or JSON file',
    help: "Your Quick Links as CSV or JSON Lines, or a list of long links, one a line. Each link's data ($deeplink_path, ~campaign and your own keys like coupon) comes along.",
  },
  onelink: {
    name: 'AppsFlyer OneLink',
    short: 'AppsFlyer',
    old: 'yourapp.onelink.me/H5hv/AbCd',
    file: 'Choose the CSV file',
    help: 'Your OneLink links as CSV, or long links, one a line. pid, c and af_channel become the source, campaign and medium; deep_link_value comes along on the page address.',
  },
}

function VendorMark({ vendor, size = 24 }: { vendor: Vendor; size?: number }) {
  if (vendor === 'firebase') return <SimpleMark icon={siFirebase} size={size} />
  return (
    <span style={{ width: size, height: size, fontSize: size * 0.5 }} className="flex shrink-0 items-center justify-center rounded-[28%] bg-[var(--neutral-12)] font-semibold text-[var(--neutral-1)]">
      {VENDORS[vendor].short[0]}
    </span>
  )
}

function SwitchIn({ onOpen }: { onOpen: (v: Vendor) => void }) {
  const [vendor, setVendor] = useState<Vendor>('firebase')
  const { done: copied, copy } = useCopy()
  const v = VENDORS[vendor]
  const run = 'platform links migrate'
  const facts = [
    { icon: Link2, title: 'Same short names', body: 'Every link keeps the name people already have.' },
    { icon: vendor === 'firebase' ? Clock : Tags, title: vendor === 'firebase' ? 'Archived stay off' : 'Your data comes along', body: vendor === 'firebase' ? 'Links you archived come in switched off.' : 'Campaigns and your own keys stay on each link.' },
    { icon: Globe, title: v.old.split('/')[0].replace('yourapp.', '') + ' moves', body: 'Those links move to your own domain.' },
  ]
  return (
    <div className="rounded-[16px] bg-[var(--neutral-3)] p-[3px]">
      <article className={`${RIM} overflow-hidden`}>
        <Poster hue={45} texture="grid" className="m-1 rounded-[10px] px-5 pt-4 pb-9">
          <div role="radiogroup" aria-label="Coming from" className="mx-auto mb-7 flex w-fit gap-0.5 rounded-[10px] bg-[oklch(from_var(--shadow-ink)_l_c_h/0.06)] p-0.5">
            {(Object.keys(VENDORS) as Vendor[]).map((k) => (
              <button
                key={k}
                type="button"
                role="radio"
                aria-checked={vendor === k}
                onClick={() => setVendor(k)}
                className={`press relative h-7 rounded-[8px] px-2.5 text-sm transition-colors duration-150 ${vendor === k ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-1'}`}
              >
                {vendor === k && <motion.span layoutId="switch-vendor" aria-hidden className="absolute inset-0 rounded-[8px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.08)]" transition={{ type: 'spring', duration: 0.3, bounce: 0 }} />}
                <span className="relative">{VENDORS[k].short}</span>
              </button>
            ))}
          </div>
          <div aria-hidden className="flex flex-col items-center justify-center gap-3 sm:flex-row">
            <motion.span key={vendor + 'm'} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE }} className={`${TILE} flex size-12 items-center justify-center`}>
              <VendorMark vendor={vendor} />
            </motion.span>
            <motion.span key={vendor + 'o'} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: 0.08 }} className="flex h-10 items-center gap-1.5 rounded-[10px] border-[1.5px] border-dashed border-[var(--neutral-7)] px-3 font-mono text-[12px] text-fg-3">
              <Link2 className="size-3.5" />
              <span className="line-through decoration-[oklch(from_var(--shadow-ink)_l_c_h/0.35)]">{v.old}</span>
            </motion.span>
            <span className="flex rotate-90 items-center gap-1 text-fg-4 sm:rotate-0">
              <span className="h-px w-6 bg-current" />
              <ChevronDown className="size-3.5 -rotate-90" />
            </span>
            <motion.span key={vendor + 'n'} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.4, ease: EASE, delay: 0.16 }} className={`${TILE} flex h-10 items-center gap-1.5 px-3 font-mono text-[12px] text-fg-1`}>
              <Link2 className="size-3.5 text-fg-3" />
              go.yourapp.com/{v.old.split('/').slice(1).join('/')}
            </motion.span>
          </div>
        </Poster>
        <div className="flex flex-wrap items-end justify-between gap-x-8 gap-y-4 px-6 pt-5 pb-6">
          <div className="min-w-0">
            <h2 className="text-lg font-medium tracking-[-0.01em] text-balance text-fg-1">Bring your {v.short} links</h2>
            <p className="mt-1 max-w-[46ch] text-md text-pretty text-fg-3">Upload the export. You see every link before anything changes.</p>
          </div>
          <Button variant="primary" onClick={() => onOpen(vendor)}>
            Import from {v.short}
          </Button>
        </div>
        <ul className="grid grid-cols-1 border-t border-[var(--neutral-4)] sm:grid-cols-3 sm:divide-x sm:divide-[var(--neutral-4)]">
          {facts.map((f) => (
            <li key={f.title} className="flex gap-3 border-b border-[var(--neutral-4)] px-6 py-4 last:border-b-0 sm:border-b-0">
              <f.icon className="mt-0.5 size-4 shrink-0 text-fg-3" aria-hidden />
              <span>
                <span className="block text-md text-fg-1">{f.title}</span>
                <span className="block text-sm text-pretty text-fg-3">{f.body}</span>
              </span>
            </li>
          ))}
        </ul>
        <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 border-t border-[var(--neutral-4)] px-6 py-4">
          <span className="text-md text-fg-1">
            Then the app’s code <span className="text-fg-3">· rewritten in a pull request, never merged for you</span>
          </span>
          <button type="button" onClick={() => void copy(run)} className="flex items-center gap-1.5 rounded-[8px] bg-[var(--neutral-2)] px-2 py-1 font-mono text-[12px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
            {run} <CopyMark done={copied} className="size-3 text-fg-3" />
            {copied && <span className="font-sans text-positive-text">Copied</span>}
          </button>
        </div>
      </article>
    </div>
  )
}

function ImportDialog({ project, vendor, open, onClose }: { project: Project; vendor: Vendor; open: boolean; onClose: () => void }) {
  const [files, setFiles] = useState<File[]>([])
  const [web, setWeb] = useState('')
  const [preview, setPreview] = useState<ImportResult | null>(null)
  const [done, setDone] = useState<ImportResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const v = VENDORS[vendor]
  const path = `/api/v1/links/import?project=${project.id}` + (vendor !== 'firebase' && web.trim() ? `&web=${encodeURIComponent(web.trim())}` : '')
  const close = () => (setFiles([]), setPreview(null), setDone(null), setErr(null), setWeb(''), onClose())
  const pick = async (list: File[]) => {
    setFiles(list)
    setPreview(null)
    setErr(null)
    if (!list.length) return
    setBusy(true)
    try {
      setPreview(await upload<ImportResult>(path + '&dry_run=1', list))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const run = async () => {
    setBusy(true)
    try {
      setDone(await upload<ImportResult>(path, files))
    } catch (e) {
      setErr(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const shown = done ?? preview
  const n = (k: string) => shown?.links[k] ?? 0
  const adding = done ? n('created') : n('would_add')
  return (
    <Dialog
      open={open}
      onClose={close}
      width={560}
      title={`Import from ${v.name}`}
      help={v.help}
      footer={
        done ? (
          <Button variant="primary" onClick={close}>
            Done
          </Button>
        ) : (
          <>
            <Button onClick={close}>Cancel</Button>
            <Button variant="primary" onClick={run} disabled={busy || !preview || !adding}>
              {adding ? `Import ${adding.toLocaleString()} links` : 'Import'}
            </Button>
          </>
        )
      }
    >
      {!done && vendor !== 'firebase' && (
        <div className="mb-4">
          <Field label="Page for links that name none" description={vendor === 'branch' ? "Branch's default fallback URL, from Link settings" : "The OneLink template's web page"}>
            <Input value={web} onChange={(e) => setWeb(e.target.value)} onBlur={() => files.length && void pick(files)} placeholder="https://yourapp.com" inputMode="url" />
          </Field>
        </div>
      )}
      {!done && (
        <label className="flex cursor-pointer flex-col items-center gap-1.5 rounded-[12px] border border-dashed border-[var(--neutral-6)] bg-[var(--neutral-2)] px-4 py-6 text-center hover-fine:bg-[var(--neutral-3)]">
          <VendorMark vendor={vendor} size={22} />
          <span className="text-md text-fg-1">{files.length ? files.map((f) => f.name).join(', ') : v.file}</span>
          <span className="text-sm text-fg-3">Clearlook's own CSV, JSON Lines or JSON export works too</span>
          <input type="file" multiple accept=".csv,.jsonl,.json,.txt,text/csv,text/plain,application/json" className="sr-only" onChange={(e) => void pick(Array.from(e.target.files ?? []))} />
        </label>
      )}
      {busy && <Loading size="inline" label={done || !preview ? 'Reading the files' : 'Importing'} />}
      <FormError error={err} />
      {shown && (
        <div className="mt-4 flex flex-col gap-4">
          <div className="rounded-[12px] bg-[var(--neutral-3)] p-[3px]">
            <div className="grid grid-cols-4 gap-[3px]">
              {[
                { k: done ? 'Imported' : 'New', v: adding },
                { k: 'Already here', v: n('exists') },
                { k: 'Waiting', v: n('waiting') },
                { k: 'Failed', v: n('failed') },
              ].map((x) => (
                <div key={x.k} className="rounded-[9px] bg-raised px-3 py-2.5">
                  <div className="truncate text-sm text-fg-3">{x.k}</div>
                  <div className="tabular mt-0.5 text-xl text-fg-1">{x.v.toLocaleString()}</div>
                </div>
              ))}
            </div>
          </div>
          {(shown.moves ?? []).map((m) => (
            <div key={m.from + m.to} className="flex items-center gap-2 text-md">
              <span className="font-mono text-fg-3 line-through decoration-[var(--neutral-7)]">{m.from}</span>
              <span className="text-fg-4">to</span>
              <span className="font-mono text-fg-1">{m.to}</span>
              <span className="tabular ml-auto shrink-0 text-sm text-fg-3">{m.links.toLocaleString()} links</span>
            </div>
          ))}
          {[...shown.domains.filter((d) => d.fix).map((d) => d.fix!), ...shown.apps.filter((a) => a.fix).map((a) => a.fix!), ...shown.problems.slice(0, 5).map((p) => `${p.link ?? ''} ${p.message}`.trim()), ...(shown.warnings ?? [])].map((t) => (
            <p key={t} className="flex items-start gap-2 text-sm text-pretty text-fg-2">
              <Lightbulb className="mt-0.5 size-3.5 shrink-0 text-fg-3" />
              {t}
            </p>
          ))}
        </div>
      )}
    </Dialog>
  )
}
