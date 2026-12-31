import { useEffect, useRef, useState } from 'react'
import { LOOK, tones } from './Poster'
import { BAND, SURFACE } from './Verdict'
import { host, shotUrl, type From, type Issue, type Marks, type Report } from './types'

/* ─────────────────────────────────────────────────────────
 * WHERE IT IS, ON A PICTURE OF THE PAGE
 *   Spotted     in a problem's dialog: the page cut to the spot, with a
 *               box round the words
 *   OnThePage   the whole page on a phone, a number on each problem.
 *               Point at a row and the page goes there; press it to open
 *   Only what Google's page test gave a position for is marked. The rest
 *   has its quote (internal/diagnosis/pins.go)
 * ───────────────────────────────────────────────────────── */

const ring = (stage: Issue['stage']) => tones(LOOK[stage].hue).mark

function Boxes({ marks, stage, n, on = true }: { marks: Marks; stage: Issue['stage']; n?: number; on?: boolean }) {
  return marks.boxes.map((b, i) => (
    <span key={i} aria-hidden className="absolute rounded-[5px] transition-opacity duration-200" style={{ left: `${b.x}%`, top: `${b.y}%`, width: `${b.w}%`, height: `${b.h}%`, opacity: on ? 1 : 0.4, boxShadow: `0 0 0 2px ${ring(stage)}, 0 0 0 5px oklch(from ${ring(stage)} l c h / 0.18)` }}>
      {n != null && i === 0 && (
        <span className="absolute -top-2.5 -left-1 flex size-[22px] items-center justify-center rounded-full text-[12px] leading-none font-semibold text-white tabular-nums" style={{ background: 'var(--neutral-12)', color: 'var(--neutral-1)' }}>
          {n}
        </span>
      )}
    </span>
  ))
}

export function Spotted({ issue, projectId, width = 264, height = 226 }: { issue: Issue; projectId: From; width?: number; height?: number }) {
  const m = issue.marks!
  const tall = width * m.tall
  const b = m.boxes[0]
  const size = (tall * b.h) / 100
  // a tall thing is shown from its top, a small one in the middle
  const top = Math.max(0, Math.min(tall - height, (tall * b.y) / 100 - (size > height * 0.7 ? 34 : (height - size) / 2)))
  return (
    <div className="relative overflow-hidden rounded-t-[14px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]" style={{ width, height }}>
      <div className="absolute inset-x-0" style={{ top: -top, height: tall }}>
        <img alt={`The page on a phone, at “${b.t.slice(0, 60)}”`} src={shotUrl(projectId, m.path)} className="block h-full w-full" />
        <Boxes marks={m} stage={issue.stage} />
      </div>
    </div>
  )
}

export function OnThePage({ issues, rep, projectId, onOpen }: { issues: Issue[]; rep: Report; projectId: From; onOpen: (id: string) => void }) {
  const path = issues.find((i) => i.marks)?.marks?.path
  const list = issues.filter((i) => i.marks?.path === path)
  const [at, setAt] = useState<string | null>(null)
  const page = useRef<HTMLDivElement>(null)
  const go = (i: Issue) => {
    setAt(i.id)
    const el = page.current
    if (el) el.scrollTo({ top: (el.scrollWidth * i.marks!.tall * i.marks!.boxes[0].y) / 100 - 70, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }
  useEffect(() => {
    if (list[0] && page.current) page.current.scrollTop = Math.max(0, (page.current.scrollWidth * list[0].marks!.tall * list[0].marks!.boxes[0].y) / 100 - 70)
  }, [list[0]?.id]) // eslint-disable-line react-hooks/exhaustive-deps
  if (list.length < 2 || !path) return null // one is shown in its own dialog
  return (
    <section aria-label="Where it is on the page" className={`${BAND} mt-6`}>
      <div className="px-4 pt-3 pb-2.5">
        <h2 className="text-md font-medium text-fg-1">Where it is on the page</h2>
        <p className="mt-0.5 text-sm text-pretty text-fg-3">
          {host(rep.site)}
          {path === '/' ? '' : path} on a phone.
        </p>
      </div>
      <div className={`${SURFACE} grid items-center gap-x-8 gap-y-2 overflow-hidden p-1 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]`}>
        <div className="flex justify-center overflow-hidden rounded-[6px] bg-[var(--neutral-3)] px-4 pt-6">
          <div ref={page} tabIndex={0} role="group" aria-label="The page. Scroll to see all of it" className="relative h-[430px] w-[272px] overflow-y-auto overscroll-contain rounded-t-[18px] bg-raised shadow-[0_0_0_1px_var(--neutral-6),0_18px_40px_-24px_oklch(from_var(--shadow-ink)_l_c_h/0.5)] [scrollbar-width:none] focus-visible:outline-2 focus-visible:outline-[var(--accent)]">
            <div className="relative" style={{ aspectRatio: `1 / ${list[0].marks!.tall}` }}>
              <img alt={`${host(rep.site)} on a phone`} src={shotUrl(projectId, path)} className="block h-full w-full" />
              {list.map((i, n) => (
                <Boxes key={i.id} marks={i.marks!} stage={i.stage} n={n + 1} on={!at || at === i.id} />
              ))}
            </div>
          </div>
        </div>
        <ul className="py-2 pr-1">
          {list.map((i, n) => (
            <li key={i.id}>
              <button type="button" onClick={() => onOpen(i.id)} onPointerEnter={(e) => e.pointerType === 'mouse' && go(i)} onFocus={() => go(i)} onPointerLeave={() => setAt(null)} onBlur={() => setAt(null)} className="flex min-h-12 w-full items-center gap-3 rounded-[10px] px-4 py-2.5 text-left transition-[background-color] duration-150 hover-fine:bg-[var(--neutral-2)]">
                <span className="flex size-[24px] shrink-0 items-center justify-center rounded-full bg-[var(--neutral-12)] text-sm font-semibold text-[var(--neutral-1)] tabular-nums">{n + 1}</span>
                <span className="min-w-0 text-md text-pretty text-fg-1">{i.title}</span>
              </button>
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}
