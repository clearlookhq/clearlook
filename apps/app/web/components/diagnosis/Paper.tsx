import type { ReactNode } from 'react'
import { operatorName, readers } from './Poster'
import { day, small, type Report } from './types'

/** the printed page: one sheet of paper someone can send a client */
export function Paper({ rep, host, by, footer, most = 3 }: { rep: Report; host: string; /** whose report it is */ by?: string; footer?: ReactNode; /** problems on it */ most?: number }) {
  const who = readers(rep.access)
  const fixes = [...rep.issues, ...rep.possible].filter((i, _, all) => !small(i) || all.every(small)).slice(0, most)
  return (
    <div className="hidden bg-white text-[10.5pt] leading-[1.45] text-[oklch(0.25_0.02_255)] print:block">
      <style>{'@page { size: A4; margin: 14mm } @media print { html, body { background: white !important } * { print-color-adjust: exact; -webkit-print-color-adjust: exact } }'}</style>
      <header className="flex items-center justify-between border-b border-[oklch(0.88_0.005_255)] pb-3">
        <span className="text-[12pt] font-semibold">{host}</span>
        <span className="text-[9pt] text-[oklch(0.5_0.02_255)]">{by ? `${by}, ` : 'Seen from outside on '}{day(rep.ran_at)}</span>
      </header>
      <h1 className="mt-6 max-w-[150mm] text-[24pt] leading-[1.12] font-semibold tracking-[-0.025em] text-balance">{rep.verdict.title}</h1>
      <p className="mt-2 max-w-[140mm] text-[11.5pt]">{rep.issues.find((i) => i.id === rep.verdict.cause)?.text || rep.verdict.text}</p>
      {fixes.length > 0 && (
        <section className="mt-7">
          <h2 className="text-[9pt] text-[oklch(0.5_0.02_255)]">{rep.issues.length ? 'What to fix first' : 'Worth improving'}</h2>
          <ol className="mt-1">
            {fixes.map((i, k) => (
              <li key={i.id} className="grid break-inside-avoid grid-cols-[9mm_minmax(0,1fr)] border-b border-[oklch(0.92_0.004_255)] py-3">
                <span className="text-[16pt] leading-none font-semibold">{k + 1}</span>
                <div>
                  <h3 className="text-[12pt] leading-tight font-semibold">{i.title}</h3>
                  {most > 3 && <p className="mt-1 text-[oklch(0.4_0.02_255)]">{i.id === rep.verdict.cause ? i.why : i.text}</p>}
                  <ul className="mt-1 list-disc pl-4">
                    {(i.steps ?? []).slice(0, most > 3 || fixes.length < 3 ? 3 : 2).map((s) => (
                      <li key={s}>{s}</li>
                    ))}
                  </ul>
                </div>
              </li>
            ))}
          </ol>
        </section>
      )}
      <div className="mt-6 grid grid-cols-2 gap-8">
        {who.length > 0 && (
          <section>
            <h2 className="text-[9pt] text-[oklch(0.5_0.02_255)]">Who gets in</h2>
            <ul className="mt-1.5 grid grid-cols-2 gap-x-4 gap-y-1">
              {who.map((r) => (
                <li key={r.operator} className="flex justify-between">
                  <span>{operatorName(r.operator)}</span>
                  <span className={r.state === 'in' ? 'text-[oklch(0.5_0.12_155)]' : 'text-[oklch(0.52_0.19_25)]'}>{{ in: 'Yes', out: 'No', maybe: 'Maybe not' }[r.state]}</span>
                </li>
              ))}
            </ul>
          </section>
        )}
        {(rep.bots ?? []).length > 0 && (
          <section>
            <h2 className="text-[9pt] text-[oklch(0.5_0.02_255)]">Words bots can read</h2>
            <ul className="mt-1.5 flex flex-col gap-1">
              {rep.bots!.slice(0, 6).map((b) => (
                <li key={b.path} className="flex justify-between gap-4">
                  <span className="truncate">{b.path === '/' ? 'Homepage' : b.path}</span>
                  <span className={`tabular-nums ${b.empty ? 'text-[oklch(0.52_0.19_25)]' : ''}`}>{b.words.toLocaleString()}</span>
                </li>
              ))}
            </ul>
          </section>
        )}
      </div>
      {footer && <footer className="mt-8 flex items-center gap-2 text-[9pt] text-[oklch(0.5_0.02_255)]">{footer}</footer>}
    </div>
  )
}
