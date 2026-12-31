import { useState } from 'react'
import { ArrowUpRight } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { did } from './did'
import { BrandMark } from '../../app/web/components/diagnosis/Poster'
import { BAND, SURFACE } from '../../app/web/components/diagnosis/Verdict'
import { type Report } from '../../app/web/components/diagnosis/types'

/* ─────────────────────────────────────────────────────────
 * WOULD IT DO ITS JOB FOR THE PERSON WHO LANDS ON IT?
 *   kind    "We read this as a portfolio. Its job: get you hired."
 *           wrong? pick another, and the whole report answers for
 *           that one. Nothing is asked of the server: the check
 *           worked out every kind
 *   first   the three questions a visitor has, each with the
 *           site's own words for an answer
 *   ask     what others say: opens an assistant or Google with the
 *           question written
 * ───────────────────────────────────────────────────────── */

/** the kind we are sure of; unsure, none, and only what is true of any site is said */
export function useKind(rep?: Report) {
  const [picked, pick] = useState<{ of: string; kind: string } | null>(null)
  const of = rep ? rep.site + rep.ran_at : ''
  const read = rep?.goal?.sure ? rep.goal.kind : ''
  return [picked?.of === of ? picked.kind : read, (kind: string) => (did('kind', kind, { kind, read }), pick({ of, kind }))] as const
}

/** a goal in their own words, matched to the kind of site that does it. The server sent the words, narrow kinds first */
export function kindOf(rep: Report, goal: string) {
  const g = ` ${goal.toLowerCase().split(/[^\p{L}\p{N}-]+/u).join(' ')} `
  const order = ['prelaunch', 'event', 'nonprofit', 'app', 'local', 'store', 'software', 'portfolio', 'studio', 'blog', 'personal']
  return order.find((id) => rep.goal?.kinds.find((k) => k.id === id)?.words?.some((w) => g.includes(` ${w} `)))
}

type Found = { query: string; own: number; results: { title: string; url: string; host: string; text: string; own: boolean }[] }

/** what people find when they type the name. Asked when pressed, shown, and never kept (Brave's terms) */
export function LookUp({ host, api }: { host: string; api: string }) {
  const [f, setF] = useState<Found | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const ask = async () => {
    setBusy(true)
    setErr('')
    did('lookup')
    try {
      const r = await fetch(`${api}/api/check/${host}/lookup`)
      const x = await r.json()
      if (r.ok) setF(x)
      else setErr(x.message ?? "That didn't work. Try again.")
    } catch {
      setErr("We couldn't reach the server. Try again.")
    } finally {
      setBusy(false)
    }
  }
  return (
    <section aria-label="What people find when they look you up" className={`${BAND} mt-6`}>
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 pt-3 pb-2.5">
        <div className="min-w-0">
          <h2 className="text-md font-medium text-fg-1">{f ? (f.own === 1 ? `Looking for “${f.query}” finds this site first` : f.own ? `Looking for “${f.query}” finds this site at number ${f.own}` : `Looking for “${f.query}” doesn't find this site`) : 'What people find when they type your name'}</h2>
          <p className="mt-0.5 text-sm text-pretty text-fg-3">On Brave Search, not Google. {f ? (f.own === 0 && 'Not in the first six results.') : 'The first six results, as they are now.'}</p>
        </div>
        {!f && (
          <Button onClick={ask} disabled={busy}>
            {busy ? 'Looking' : 'Look it up'}
          </Button>
        )}
      </div>
      {err && <p role="alert" className="px-4 pb-2.5 text-sm text-danger-text">{err}</p>}
      {f && f.results.length > 0 && (
        <ol className={`${SURFACE} divide-y divide-[var(--neutral-4)]`}>
          {f.results.map((r, i) => (
            <li key={r.url}>
              <a href={r.url} target="_blank" rel="noopener noreferrer" className="grid grid-cols-[24px_minmax(0,1fr)_auto] items-baseline gap-x-3 px-5 py-3 hover-fine:bg-[var(--neutral-2)]">
                <span className="text-md text-fg-4 tabular-nums">{i + 1}</span>
                <span className="min-w-0">
                  <span className="block truncate text-md font-medium text-fg-1">{r.title}</span>
                  <span className="line-clamp-2 text-sm text-pretty text-fg-3">{r.text}</span>
                </span>
                <span className="text-sm text-fg-4">{r.own ? <span className="rounded-full bg-positive-soft px-2 py-0.5 font-medium text-positive-text">This site</span> : r.host}</span>
              </a>
            </li>
          ))}
        </ol>
      )}
    </section>
  )
}

export function AskAround({ host, kind = '' }: { host: string; kind?: string }) {
  const person = kind === 'portfolio' || kind === 'personal' || kind === 'linkhub'
  const q = encodeURIComponent(person ? `Who is behind ${host}? What do they do, and would you recommend them to someone hiring? Say so if you don't know.` : `Open ${host}. What does it do, who is it for, and would you recommend it to someone? Say so if you can't open it.`)
  const to = [
    ['OpenAI', 'ChatGPT', `https://chatgpt.com/?q=${q}`],
    ['Anthropic', 'Claude', `https://claude.ai/new?q=${q}`],
    ['Perplexity', 'Perplexity', `https://www.perplexity.ai/search?q=${q}`],
    ['Google', 'Pages Google lists', `https://www.google.com/search?q=${encodeURIComponent(`site:${host}`)}`],
  ]
  return (
    <section aria-label="Ask about this site" className={`${BAND} mt-6`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">What do they say about you?</h2>
        <p className="mt-0.5 text-sm text-pretty text-fg-3">Opens with the question written. You press send.</p>
      </div>
      <div className="grid gap-1 sm:grid-cols-2 lg:grid-cols-4">
        {to.map(([op, name, href]) => (
          <a key={op} href={href} target="_blank" rel="noopener noreferrer" onClick={() => did('asked_ai', op, { who: op })} className={`${SURFACE} flex min-h-14 items-center gap-3 px-4 text-md font-medium text-fg-1 transition-[background-color] duration-150 hover-fine:bg-[var(--neutral-2)]`}>
            <BrandMark operator={op} />
            <span className="min-w-0 flex-1">{name}</span>
            <ArrowUpRight aria-hidden className="size-4 text-fg-3" strokeWidth={1.75} />
          </a>
        ))}
      </div>
    </section>
  )
}
