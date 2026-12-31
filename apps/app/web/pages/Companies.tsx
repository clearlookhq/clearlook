import { useState } from 'react'
import { Building2, Settings2 } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { CopyMark, useCopy } from '@platform/ui/components/product'
import { Switch } from '@platform/ui/components/controls'
import { PillTabs } from '@platform/ui/components/patterns'
import { put, useResource, type ApiError, type Project } from '../lib/api'
import { flag } from '../lib/geo'
import { Dialog } from '../components/Dialog'
import { EmptyState } from '../components/EmptyState'
import { ErrorNote, FormError } from '../components/ErrorNote'
import { Loading } from '../components/Loading'
import { rowIcon } from '../components/SourceIcon'
import { ago } from '../lib/time'

/* ─────────────────────────────────────────────────────────
 * ORGANISATIONS (see who visits, phase 3: company view)
 *   off      every site starts here; an admin turns it on and
 *            copies the line for their privacy notice
 *   on       organisations whose own network a visit came from:
 *            pages they read, where they first came from, when
 *   kept     the organisation's name only, never the address;
 *            home, mobile and cloud networks are never named;
 *            Europe (EU, EEA, UK, Switzerland) stays out unless
 *            the site turns it on too
 * ───────────────────────────────────────────────────────── */

const PANEL = 'bg-panel shadow-[0_0_0_1px_var(--neutral-6),inset_0_1px_0_var(--edge-hi),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.07),0_2px_6px_-2px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]'
const BAND = 'rounded-[10px] bg-[var(--neutral-3)] p-[3px]'

type Org = { name: string; visitors: number; visits: number; pages: number; country: string; source: string; last: string; top: string[] }
type List = { organisations: Org[]; days: number; on: boolean; eu: boolean; ready: boolean; credit: string }
type Settings = { on: boolean; eu: boolean; ready: boolean; credit: string }

const NOTICE =
  'When you visit from the network of a company, school or public body, we note the name of that organisation (for example "Acme Ltd"), worked out from the network you use. We do not keep your IP address, and visits from home internet and mobile networks are never named. We use this to understand which organisations are interested in what we do.'

const DAYS = [
  { id: '7', label: '7 days' },
  { id: '30', label: '30 days' },
  { id: '90', label: '90 days' },
] as const

export function CompaniesTab({ project }: { project: Project }) {
  const [days, setDays] = useState<'7' | '30' | '90'>('30')
  const base = `/api/projects/${project.id}/companies`
  const r = useResource<List>(`${base}?days=${days}`)
  const [setup, setSetup] = useState(false)
  const admin = project.role === 'admin'

  if (r.error && !r.data) return <ErrorNote error={r.error} onRetry={r.reload} />
  if (!r.data) return <Loading label="Loading organisations" />
  const d = r.data
  const footnote = (
    <p className="px-3 pt-2 pb-1.5 text-xs text-fg-4">
      Only the organisation's name is kept, never the address. Home, mobile and cloud networks are left out{d.eu ? '' : ', and so are visitors in Europe'}. {d.credit}.
    </p>
  )

  return (
    <div className="flex flex-col gap-4">
      {!d.on ? (
        <div className={BAND}>
          <div className={`flex flex-col items-center rounded-[7px] pb-6 ${PANEL}`}>
            <EmptyState
              art="org"
              size="inline"
              title="See which organisations visit"
              body="When someone reads your site from a company, school or public body's own network, its name shows here with the pages they read. Off until you turn it on."
            >
              {admin ? (
                <Button variant="primary" onClick={() => setSetup(true)}>
                  Turn on
                </Button>
              ) : (
                <p className="text-sm text-fg-3">Ask an admin to turn it on.</p>
              )}
            </EmptyState>
          </div>
          <p className="px-3 pt-2 pb-1.5 text-xs text-fg-4">Only an organisation's name is ever kept, never the address. Home, mobile and cloud networks are never named.</p>
        </div>
      ) : (
        <section aria-label="Organisations" className={`${BAND} pt-0`}>
          <header className="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-2 py-1.5 pr-2 pl-[12px]">
            <h2 className="text-sm font-medium text-fg-2">
              Organisations <span className="tabular text-fg-4">{d.organisations.length.toLocaleString()}</span>
            </h2>
            <span className="flex-1" />
            <PillTabs items={[...DAYS]} value={days} onChange={(v) => setDays(v)} />
            {admin && (
              <Button size="sm" variant="ghost" leading={<Settings2 />} onClick={() => setSetup(true)}>
                Settings
              </Button>
            )}
          </header>
          <div className={`overflow-hidden rounded-[7px] ${PANEL}`}>
            {d.organisations.length === 0 ? (
              <EmptyState
                art="org"
                size="inline"
                title={d.ready ? 'No organisations yet' : 'Getting the network list ready'}
                body={
                  d.ready
                    ? 'Most people browse from home or a phone, so only visits from a company, school or public body’s own network are named. They show here as they come.'
                    : 'The list of networks downloads once, which takes a minute or two. New visits are named after that.'
                }
              />
            ) : (
              <>
                <div className="hidden h-9 items-center gap-3 border-b border-[var(--neutral-5)] px-3.5 text-xs text-fg-4 md:flex">
                  <span className="w-[260px]">Organisation</span>
                  <span className="flex-1">Pages they read most</span>
                  <span className="w-[150px]">Came from</span>
                  <span className="w-[64px] text-right">People</span>
                  <span className="w-[52px] text-right">Pages</span>
                  <span className="w-[112px] text-right">Last visit</span>
                </div>
                <ul>
                  {d.organisations.map((o) => (
                    <li key={o.name} className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-[var(--neutral-5)] px-3.5 py-2.5 last:border-0 md:h-[56px] md:flex-nowrap md:py-0">
                      <span className="flex w-full min-w-0 items-center gap-2.5 md:w-[260px]">
                        <span aria-hidden className="flex size-7 shrink-0 items-center justify-center rounded-[7px] bg-[var(--neutral-3)] text-fg-3 [&_svg]:size-4">
                          <Building2 />
                        </span>
                        <span className="min-w-0">
                          <span className="block truncate text-md text-fg-1" title={o.name}>
                            {o.name}
                          </span>
                          {o.country && (
                            <span className="block truncate text-xs text-fg-3">
                              {flag(o.country)} {o.visits === 1 ? '1 visit' : `${o.visits.toLocaleString()} visits`}
                            </span>
                          )}
                        </span>
                      </span>
                      <span className="min-w-0 basis-full truncate font-mono text-sm text-fg-2 md:flex-1 md:basis-0">{o.top.length ? o.top.join('  ·  ') : <span className="font-sans text-fg-4">No pages</span>}</span>
                      <span className="flex min-w-0 items-center gap-1.5 text-md text-fg-2 md:w-[150px]">
                        <span aria-hidden className="flex size-4 shrink-0 items-center justify-center [&_svg]:size-4">
                          {rowIcon('source', o.source)}
                        </span>
                        <span className="truncate">{o.source}</span>
                      </span>
                      <span className="tabular text-md text-fg-2 md:w-[64px] md:text-right">
                        {o.visitors.toLocaleString()}
                        <span className="text-fg-4 md:hidden">{o.visitors === 1 ? ' person' : ' people'}</span>
                      </span>
                      <span className="tabular text-md text-fg-2 md:w-[52px] md:text-right">
                        {o.pages.toLocaleString()}
                        <span className="text-fg-4 md:hidden">{o.pages === 1 ? ' page' : ' pages'}</span>
                      </span>
                      <span className="tabular ml-auto text-sm whitespace-nowrap text-fg-3 md:ml-0 md:w-[112px] md:text-right">{o.last ? ago(o.last) : ''}</span>
                    </li>
                  ))}
                </ul>
              </>
            )}
          </div>
          {footnote}
        </section>
      )}

      <SetupDialog
        open={setup}
        url={`${base}/settings`}
        on={d.on}
        eu={d.eu}
        onClose={() => setSetup(false)}
        onSaved={() => {
          setSetup(false)
          r.reload()
        }}
      />
    </div>
  )
}

function SetupDialog({ open, url, on, eu, onClose, onSaved }: { open: boolean; url: string; on: boolean; eu: boolean; onClose: () => void; onSaved: () => void }) {
  const [europe, setEurope] = useState(eu)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)
  const { done: copied, copy } = useCopy()
  const [seen, setSeen] = useState(open)
  if (open !== seen) {
    setSeen(open)
    if (open) {
      setEurope(eu)
      setError(null)
    }
  }
  const save = async (body: { on: boolean; eu: boolean }) => {
    setBusy(true)
    setError(null)
    try {
      await put<Settings>(url, body)
      onSaved()
    } catch (e) {
      setError(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      title={on ? 'Organisations' : 'Turn on organisations'}
      help="Names the company, school or public body whose network a visit came from. Only the name is kept."
      onClose={onClose}
      width={520}
      footer={
        <>
          {on && (
            <Button variant="danger" disabled={busy} onClick={() => save({ on: false, eu: false })}>
              Turn off
            </Button>
          )}
          <span className="flex-1" />
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button variant="primary" disabled={busy} onClick={() => save({ on: true, eu: europe })}>
            {on ? 'Save' : 'Turn on'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <label className="flex items-start gap-3">
          <span className="min-w-0 flex-1">
            <span className="block text-md text-fg-1">Include visitors in Europe</span>
            <span className="block text-sm text-fg-3">The EU, EEA, UK and Switzerland. Leave off unless your privacy notice and lawyer say it’s fine there.</span>
          </span>
          <Switch checked={europe} aria-label="Include visitors in Europe" onChange={(e) => setEurope(e.target.checked)} />
        </label>
        <div className="flex flex-col gap-2">
          <span className="text-md text-fg-1">Add this to your privacy notice</span>
          <button
            type="button"
            onClick={() => void copy(NOTICE)}
            className="group flex items-start gap-2 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2.5 text-left text-sm text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]"
            title="Copy"
          >
            <span className="flex-1">{NOTICE}</span>
            <CopyMark done={copied} className={`mt-0.5 size-3.5 text-fg-3 ${copied ? '' : 'opacity-60 group-hover:opacity-100'}`} />
          </button>
        </div>
        {on && <p className="text-xs text-fg-4">Turning it off stops new names. Names already kept stay with their visits until those visits age out.</p>}
        {error && <FormError error={error} />}
      </div>
    </Dialog>
  )
}
