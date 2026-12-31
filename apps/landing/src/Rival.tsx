import { Fragment, useState, type FormEvent } from 'react'
import { Globe } from 'lucide-react'
import { Button, Spinner } from '@platform/ui/components/primitives'
import { Cell, ROW } from '../../app/web/components/diagnosis/Site'
import { LOOK, Poster } from '../../app/web/components/diagnosis/Poster'
import { BAND, SURFACE } from '../../app/web/components/diagnosis/Verdict'
import { did } from './did'

/* ─────────────────────────────────────────────────────────
 * BESIDE ONE COMPETITOR
 *   A visitor opens both sites. Name the other one, and see what each
 *   homepage shows: what only they have, what only this one has, then
 *   every row. No marks and no winner.
 * ───────────────────────────────────────────────────────── */

type Side = { host: string; state: 'ok' | 'refused' | 'unread'; opening?: string; has: Record<string, boolean>; elsewhere?: string[] }
type Both = { you: Side; them: Side; rows: Record<string, string[]> }

export function Rival({ host, kind, api }: { host: string; kind: string; api: string }) {
  const [url, setUrl] = useState('')
  const [both, setBoth] = useState<Both | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const go = async (e: FormEvent) => {
    e.preventDefault()
    if (!url.trim() || busy) return
    setBusy(true)
    setErr('')
    did('compared', '', { kind })
    try {
      const r = await fetch(`${api}/api/check/${host}/beside`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ url }) })
      const x = await r.json()
      if (!r.ok) setErr(x.message ?? "That didn't work. Try again.")
      else if (x.them.state === 'refused') setErr(`${x.them.host} asks not to be read, so we don't. Try another one.`)
      else if (x.them.state !== 'ok') setErr(`We couldn't read ${x.them.host}. Try another one.`)
      else setBoth(x)
    } catch {
      setErr("We couldn't reach Clearlook. Check your connection, then try again.")
    } finally {
      setBusy(false)
    }
  }
  return (
    <section aria-label="Beside a competitor" className={`${BAND} mt-6`}>
      <div className="flex flex-wrap items-center justify-between gap-3 px-4 pt-3 pb-2.5">
        <div className="min-w-0 flex-1 basis-[240px]">
          <h2 className="text-md font-medium text-fg-1">{both ? `${both.you.host} beside ${both.them.host}` : 'How does it look beside a competitor?'}</h2>
          <p className="mt-0.5 text-sm text-pretty text-fg-3">{both ? "Homepages only. An empty ring means we didn't see it. Parts a script adds later can be missed." : 'People often open both. Name one, and see what each homepage shows.'}</p>
        </div>
        <form onSubmit={go} className="flex w-full items-center gap-1.5 rounded-[12px] bg-raised p-1 pl-3 shadow-[inset_0_0_0_1px_var(--neutral-6)] focus-within:shadow-[inset_0_0_0_1px_var(--accent)] sm:w-[320px]">
          <Globe aria-hidden className="size-4 shrink-0 text-fg-4" />
          <input value={url} onChange={(e) => setUrl(e.target.value)} aria-label="A competitor's address" placeholder="theirsite.com" inputMode="url" autoCapitalize="off" autoCorrect="off" spellCheck={false} className="h-8 min-w-0 flex-1 bg-transparent text-[16px] text-fg-1 outline-none placeholder:text-fg-4 sm:text-md" />
          <Button type="submit" size="sm" disabled={busy || !url.trim()}>
            {busy ? (
              <>
                <Spinner size={12} /> Reading
              </>
            ) : (
              'Compare'
            )}
          </Button>
        </form>
      </div>
      {err && <p role="alert" className="px-4 pb-2.5 text-sm text-pretty text-danger-text">{err}</p>}
      {both && <Table both={both} kind={kind} />}
    </section>
  )
}

function Table({ both: { you, them, rows: all }, kind }: { both: Both; kind: string }) {
  if (you.state !== 'ok')
    return <p className={`${SURFACE} px-5 py-4 text-md text-pretty text-fg-2`}>We read too little of {you.host} to compare it.</p>
  const rows = all[kind] ?? all['']
  const on = new Set(you.elsewhere ?? [])
  const theirs = rows.filter((id) => them.has[id] && you.has[id] === false && !on.has(id))
  const yours = rows.filter((id) => you.has[id] && them.has[id] === false)
  const seen = [
    { look: LOOK.stayed, title: 'Seen only on theirs', ids: theirs },
    { look: LOOK.converted, title: 'Seen only here', ids: yours },
  ].filter((x) => x.ids.length)
  return (
    <div className={`${SURFACE} overflow-hidden`}>
      <div className={`m-1 grid gap-1 ${seen.length > 1 ? 'sm:grid-cols-2' : ''}`}>
        {seen.map((x) => (
          <Poster key={x.title} {...x.look} className="flex min-h-[112px] flex-col justify-center gap-1.5 rounded-[6px] px-5 py-4">
            <h3 className="text-md">{x.title}</h3>
            <ul className="text-[19px] leading-[26px] font-medium tracking-[-0.015em] text-pretty text-fg-1">
              {x.ids.map((id) => (
                <li key={id}>{ROW[id]?.[0]}</li>
              ))}
            </ul>
          </Poster>
        ))}
        {!seen.length && (
          <Poster {...LOOK.converted} className="flex min-h-[96px] items-center rounded-[6px] px-5 py-4">
            <p className="text-[19px] leading-[26px] font-medium tracking-[-0.015em] text-pretty">Nothing on theirs that we didn't see here too.</p>
          </Poster>
        )}
      </div>
      <table className="w-full table-fixed border-collapse text-md">
        <thead>
          <tr>
            <th className="w-[40%]" />
            {[you, them].map((p, i) => (
              <th key={p.host} scope="col" className={`px-1.5 pt-4 pb-2.5 text-center align-bottom text-[12px] leading-4 sm:text-sm ${i ? 'font-normal text-fg-3' : 'font-medium text-fg-1'}`}>
                <span className="block break-words">
                  {p.host.split('.').map((x, n) => (n ? <Fragment key={n}><wbr />.{x}</Fragment> : x))}
                </span>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((id) => (
            <tr key={id} className="border-t border-[var(--neutral-4)]">
              <th scope="row" className="py-2.5 pr-2 pl-5 text-left font-normal text-fg-1">
                {ROW[id]?.[0]}
              </th>
              <td className="bg-[var(--neutral-2)] px-2 py-2.5 text-center">{on.has(id) ? <span className="text-sm text-fg-2">On another page</span> : <Cell has={you.has[id]} />}</td>
              <td className="px-2 py-2.5">
                <Cell has={them.has[id]} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
