import { useEffect, useState, type ReactNode } from 'react'
import { X } from 'lucide-react'
import type { ArtKey } from '@platform/ui/kit/DotArt'
import { Art, Backdrop } from './Auth'
import { Mark } from '../Mark'
import { Button } from '@platform/ui/components/primitives'
import { api, useResource, type Project } from '../lib/api'
import { navigate, useLocation } from '../lib/router'
import { useSetup } from '../lib/setup'
import { ConnectSite } from '../components/ConnectSite'
import { StoreCopy } from '../components/StoreCopy'
import { EmptyState } from '../components/EmptyState'
import { Loading } from '../components/Loading'
import { CloudflareSetup, DataHome, type Collector } from '../components/CloudflareSetup'
import { SelfHostPicker } from '../components/SelfHost'

const COLUMN = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'

/** /p/{id}/connect: the same connect step as onboarding, any time after it */
export function ConnectPage({ project }: { project: Project }) {
  const setup = useSetup(project.id)
  const seen = useEventCount(project.id)
  const { search } = useLocation()
  const [connected, setConnected] = useState(0)
  const col = useResource<Collector>(`/api/projects/${project.id}/collector`)
  const q = new URLSearchParams(search)
  if (!setup || col.loading) return <Loading label="Loading" />
  // where the data lives (PRD "Your own Cloudflare", screen 1): asked until a site has its first
  // event or a collector; a Cloudflare site goes on with its own steps
  const mode = q.get('mode') ?? (col.data?.connected ? 'cloudflare' : seen > 0 ? 'hosted' : '')
  const to = (m: string, step?: number) => navigate(`/p/${project.id}/connect?mode=${m}${step ? `&step=${step}` : ''}`)
  if (mode === 'cloudflare')
    return setup.key ? (
      <SetupFrame project={project}>
        <CloudflareSetup project={project} writeKey={setup.key} step={Number(q.get('step')) || 1} onStep={(n) => to('cloudflare', n)} />
      </SetupFrame>
    ) : (
      <Centered project={project} art="key" title="Ask an admin" help="Only a project admin can connect a site. Ask one to open this page.">
        <span />
      </Centered>
    )
  if (mode === '')
    return (
      <Centered project={project} art="satellite" title="Where should your data live?" help="Pick a home for this site. You can move it later.">
        <DataHome onPick={(h) => to(h)} />
      </Centered>
    )
  if (mode === 'self')
    return (
      <Centered project={project} art="radar" title="Where do you want to run Clearlook?" help="Everything, with no limits. You pay your host; Clearlook is free.">
        <SelfHostPicker onBack={() => navigate(`/p/${project.id}/connect`)} />
      </Centered>
    )
  // the optional step after connecting (PRD 39, onboarding): keep a copy of the data in a place you own
  if (new URLSearchParams(search).get('step') === 'copy')
    return (
      <SetupFrame project={project}>
      <div className={`${COLUMN} pt-8 pb-16`}>
        <div className="mx-auto w-full max-w-[520px]">
          <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Keep a copy of your data</h1>
          <p className="mt-1 text-md text-pretty text-fg-3">Optional. A full copy every 6 hours in a place you own. Your dashboards keep working here as before.</p>
          <div className="mt-6">
            <StoreCopy project={project} onboarding onConnected={() => setConnected((n) => n + 1)} />
          </div>
          <div className="mt-6 flex gap-2">
            <OpenWeb project={project} version={connected} />
          </div>
        </div>
      </div>
      </SetupFrame>
    )
  return (
    <SetupFrame project={project}>
    <div className={`${COLUMN} pt-8 pb-16`}>
      <div className="mx-auto w-full max-w-[520px]">
        <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-fg-1">Connect your site</h1>
        <p className="mt-1 text-md text-pretty text-fg-3">Tell us where it lives and we will show the quickest way in. The script is 2 KB and sets no cookies.</p>
        <div className="mt-6">
          {setup.key ? (
            <ConnectSite projectId={project.id} writeKey={setup.key} seen={seen} />
          ) : (
            <EmptyState art="key" title="Ask an admin" body="Only a project admin can connect a site. Ask one to open this page." size="inline" />
          )}
          {seen > 0 && (
            <div className="mt-4 flex flex-wrap gap-2">
              <Button variant="primary" onClick={() => navigate(`/p/${project.id}/connect?step=copy`)}>
                Continue
              </Button>
              <Button variant="ghost" onClick={() => navigate(`/p/${project.id}/web`)}>
                Open Web
              </Button>
            </div>
          )}
        </div>
      </div>
    </div>
    </SetupFrame>
  )
}

/* ── the onboarding frame: no sidebar or top bar, just the mark, the site and a way out ── */

function SetupFrame({ project, children, center }: { project: Project; children: ReactNode; center?: boolean }) {
  return (
    <div className="relative isolate flex min-h-dvh flex-col bg-raised">
      {center && <Backdrop />}
      <header className="flex h-16 shrink-0 items-center gap-2.5 px-5 sm:px-8">
        <Mark size={24} />
        <span className="text-[17px] leading-none font-semibold tracking-[-0.03em] text-fg-1">Clearlook</span>
        <span className="text-fg-4" aria-hidden>
          /
        </span>
        <span className="truncate text-md text-fg-3">{project.name}</span>
        <span className="flex-1" />
        <button onClick={() => navigate(`/p/${project.id}/web`)} aria-label="Close setup" title="Close setup" className="press hit flex size-9 items-center justify-center rounded-full text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1">
          <X className="size-[18px]" strokeWidth={1.75} />
        </button>
      </header>
      <div className={center ? 'flex flex-1 items-center justify-center px-4 pb-16' : 'flex-1'}>{children}</div>
    </div>
  )
}

/** one centred card, like the sign-in screens: an illustration, the title, then the choice */
function Centered({ project, art, title, help, children }: { project: Project; art: ArtKey; title: string; help: string; children: ReactNode }) {
  return (
    <SetupFrame project={project} center>
      <div className="w-full max-w-[460px]">
        <div className="rounded-[18px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1">
          <div className="rounded-[14px] bg-raised px-6 pt-7 pb-6 shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)] sm:px-8">
            <Art k={art} />
            <h1 className="mt-4 text-center text-xl leading-7 font-semibold tracking-[-0.02em] text-balance text-fg-1">{title}</h1>
            <p className="mx-auto mt-1.5 max-w-[340px] text-center text-md leading-[22px] text-pretty text-fg-3">{help}</p>
            <div className="mt-7">{children}</div>
          </div>
        </div>
      </div>
    </SetupFrame>
  )
}

/** events received so far, checked every 3 seconds */
export function useEventCount(pid: number) {
  const [seen, setSeen] = useState(0)
  useEffect(() => {
    let live = true
    const look = async () => {
      try {
        const r = await api<{ results: { total: number }[][] }>(`/api/projects/${pid}/query`, { kind: 'event_names' })
        if (live) setSeen(r.results[0]?.reduce((a, b) => a + Number(b.total), 0) ?? 0)
      } catch {
        /* keep waiting */
      }
    }
    look()
    const t = setInterval(() => document.visibilityState === 'visible' && look(), 3000)
    return () => ((live = false), clearInterval(t))
  }, [pid])
  return seen
}

/** shown instead of an analytics page while a project has never received an event */
export function SetupCard({ project, page }: { project: Project; page: string }) {
  const [making, setMaking] = useState(false)
  const sample = async () => {
    setMaking(true)
    try {
      const r = await api<{ project_id: number }>(`/api/orgs/${project.orgId}/demo`, {})
      location.assign(`/p/${r.project_id}/${page}`)
    } catch {
      setMaking(false)
    }
  }
  return (
    <div className={`${COLUMN} flex min-h-[calc(100dvh-64px)] flex-col pt-8 pb-16`}>
      <EmptyState art="satellite" title="Waiting for your first visit" body="Connect your site and this page fills in on its own. It takes about two minutes.">
        <div className="flex flex-wrap justify-center gap-2">
          <Button variant="primary" onClick={() => navigate(`/p/${project.id}/connect`)}>
            Connect your site
          </Button>
          <Button variant="ghost" disabled={making} onClick={sample}>
            {making ? 'Opening sample data' : 'Explore sample data'}
          </Button>
        </div>
      </EmptyState>
    </div>
  )
}

/** "Skip for now" until a place is connected, then "Open Web" */
function OpenWeb({ project, version }: { project: Project; version: number }) {
  const d = useResource<{ destinations: unknown[] }>(`/api/projects/${project.id}/destinations?v=${version}`)
  const any = (d.data?.destinations.length ?? 0) > 0
  return (
    <Button variant={any ? 'primary' : 'ghost'} onClick={() => navigate(`/p/${project.id}/web`)}>
      {any ? 'Open Web' : 'Skip for now'}
    </Button>
  )
}
