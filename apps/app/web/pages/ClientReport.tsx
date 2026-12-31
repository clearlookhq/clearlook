import { useCallback, useEffect, useState } from 'react'
import { Printer } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { api, type ApiError } from '../lib/api'
import { EmptyState } from '../components/EmptyState'
import { Loading } from '../components/Loading'
import { Areas, CopyAll, Small, WhatWeRead, type Spot } from '../components/diagnosis/Deep'
import { AIAccess } from '../components/diagnosis/Evidence'
import { Cards, FixCard, FixDialog } from '../components/diagnosis/Fixes'
import { First } from '../components/diagnosis/Goal'
import { VerdictPanel } from '../components/diagnosis/Verdict'
import { Paper } from '../components/diagnosis/Paper'
import { day, host, seenAs, small, SOURCE, type Report } from '../components/diagnosis/types'

/* ─────────────────────────────────────────────────────────
 * A REPORT SOMEONE SENT THEIR CLIENT (/client/{token})
 *   No sign-in, no search engines, and the sender's name at the top
 *   in place of ours. Prints as a document with the steps of every fix.
 * ───────────────────────────────────────────────────────── */

type Sent = { by: string; view: { state: 'none' | 'checking' | 'ok' | 'refused'; host: string; report?: Report; refused?: { message: string } } }

export function ClientReport({ token }: { token: string }) {
  const [d, setD] = useState<Sent | null>(null)
  const [err, setErr] = useState<ApiError | null>(null)
  const load = useCallback(() => {
    api<Sent>(`/api/client/${encodeURIComponent(token)}`).then(setD, setErr)
  }, [token])
  useEffect(load, [load])
  const waiting = d?.view.state === 'checking'
  useEffect(() => {
    if (!waiting) return
    const t = setInterval(load, 4000)
    return () => clearInterval(t)
  }, [waiting, load])
  const rep = d?.view.report
  useEffect(() => {
    if (d && rep) document.title = `${host(rep.site)}${d.by ? `, from ${d.by}` : ''}`
  }, [d, rep])
  if (err) return <Alone title="This link is turned off" body={err.message} />
  if (!d || waiting) return <Loading size="screen" label={waiting ? `Reading ${d?.view.host}` : 'Opening the report'} />
  if (!rep) return <Alone title="There is no report here now" body={d.view.refused?.message ?? 'Reports are kept for 30 days. Ask the person who sent this to check the site again.'} />
  return <Sheet rep={rep} by={d.by} from={`/api/client/${encodeURIComponent(token)}`} />
}

const Alone = ({ title, body }: { title: string; body: string }) => (
  <div className="flex min-h-dvh items-center justify-center bg-raised">
    <EmptyState art="notfound" title={title} body={body} />
  </div>
)

function Sheet({ rep: whole, by, from }: { rep: Report; by: string; from: string }) {
  // this page stands alone and is the sender's: the checks are theirs, and nothing here sells ours
  SOURCE.clearlook_check = 'Seen on the site'
  const kind = whole.goal?.sure ? whole.goal.kind : ''
  const full = seenAs(whole, kind)
  const rep = full.verdict.next && full.verdict.next.kind !== 'fix' ? { ...full, verdict: { ...full.verdict, next: undefined } } : full
  const [at, setAt] = useState<string | null>(null)
  const [spot, setSpot] = useState<Spot | null>(null)
  const open = rep.issues.filter((i) => !small(i))
  const maybe = rep.possible.filter((i) => !small(i))
  const little = [...rep.issues, ...rep.possible].filter(small)
  const card = (i: Report['issues'][number], rank?: number, wide = false) => <FixCard key={i.id} wide={wide} issue={i} rep={rep} projectId={from} rank={rank} onOpen={() => setAt(i.id)} />
  return (
    <div className="min-h-dvh bg-panel print:min-h-0 print:bg-white">
      <Paper rep={rep} host={host(rep.site)} by={by} most={12} />
      <main className="mx-auto max-w-[1060px] px-4 pt-8 pb-20 sm:px-8 print:hidden">
        <header className="mb-6 flex flex-wrap items-end justify-between gap-4">
          <div className="min-w-0">
            {by && <p className="text-md font-medium text-fg-2">{by}</p>}
            <h1 className="text-[28px] leading-9 font-semibold tracking-[-0.025em] break-words text-fg-1">{host(rep.site)}</h1>
            <p className="mt-0.5 text-md text-fg-3">What a visitor sees, read on {day(rep.ran_at)}</p>
          </div>
          <Button onClick={() => window.print()} leading={<Printer aria-hidden />}>
            Print or save as PDF
          </Button>
        </header>
        <VerdictPanel rep={rep} projectId={from} canEdit={false} onWrong={() => {}} onNext={() => setAt(rep.verdict.next?.issue ?? rep.verdict.cause ?? null)} />
        {rep.goal && <First goal={rep.goal} kind={kind} />}
        {open.length > 0 && (
          <Cards title="Fix these first" help="In the order they matter." action={<CopyAll rep={rep} issues={open} />}>
            {open.map((i, k) => card(i, k + 1, open.length === 1))}
          </Cards>
        )}
        {maybe.length > 0 && (
          <Cards title="Maybe" help="Seen, but nobody can be sure they cost visitors.">
            {maybe.map((i) => card(i, undefined, maybe.length === 1))}
          </Cards>
        )}
        <Areas areas={rep.areas?.[kind] ?? rep.areas?.['']} issues={[...open, ...maybe, ...little]} onOpen={setAt} />
        <Small issues={little} onOpen={setAt} />
        <AIAccess rep={rep} />
        <WhatWeRead rep={rep} issues={[...rep.issues, ...rep.possible]} spot={spot} />
      </main>
      <FixDialog issue={[...rep.issues, ...rep.possible].find((i) => i.id === at) ?? null} possible={rep.possible.some((i) => i.id === at)} rep={rep} projectId={from} onClose={() => setAt(null)} onChanged={() => {}} canEdit={false} onSpot={setSpot} />
    </div>
  )
}
