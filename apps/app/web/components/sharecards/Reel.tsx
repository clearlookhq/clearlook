import { useEffect, useRef } from 'react'
import { ChevronLeft, ChevronRight, Plus, X } from 'lucide-react'
import { cn } from '@platform/ui/components/cn'
import { Scene, type SceneData } from './Scene'
import { dim, type Size } from './SizePick'

/* ─────────────────────────────────────────────────────────
 * A SET'S PICTURES
 *   reel     every picture, small and in order, under the one looked at. The cross takes one out;
 *            it stays in its place as an empty frame with a plus, to put it back
 *   names    a list's own names (countries, pages…), each one a tap to leave out
 * ───────────────────────────────────────────────────────── */

export type Picture = { kind: string; color: string; alt: string; scene: SceneData }
export type Offer = { id: string; label: string; on: boolean; fixed?: boolean; names?: string[] }

const SHOW = { site: true, link: true, caption: '' }

export function Reel({ pictures, offers, at, size, ink, onAt, onTake }: { pictures: Picture[]; offers: Offer[]; at: number; size: Size; ink: (p: Picture) => Record<string, string>; onAt: (kind: string) => void; onTake: (id: string, on: boolean) => void }) {
  // on a phone only the one looked at can be taken out: a tap on another just looks at it
  const row = useRef<HTMLDivElement>(null)
  const now = pictures[at]?.kind
  useEffect(() => {
    const el = row.current?.querySelector<HTMLElement>('[aria-current="true"]')
    const box = row.current
    if (el && box) box.scrollTo({ left: el.offsetLeft - (box.clientWidth - el.clientWidth) / 2, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }, [now])
  const z = dim(size)
  const h = 72
  const w = Math.round((h * z.w) / z.h)
  return (
    <div
      ref={row}
      role="group"
      aria-label="Pictures in this set"
      className="relative [scrollbar-width:thin] flex gap-2 overflow-x-auto px-1 pt-2 pb-1.5"
      onKeyDown={(e) => {
        const d = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0
        const p = d && pictures[at + d]
        if (!p) return
        e.preventDefault()
        onAt(p.kind)
        row.current?.querySelector<HTMLElement>(`[data-kind="${p.kind}"]`)?.focus()
      }}
    >
      {offers.map((o) => {
        const p = pictures.find((x) => x.kind === o.id)
        if (!p)
          return o.on ? null : (
            <button key={o.id} type="button" onClick={() => (onTake(o.id, true), onAt(o.id))} aria-label={`Put back ${o.label}`} title={`Put back ${o.label}`} className="press flex shrink-0 items-center justify-center rounded-[8px] border-[1.5px] border-dashed border-[var(--neutral-6)] text-fg-4 transition-colors duration-150 hover-fine:border-[var(--neutral-8)] hover-fine:text-fg-2" style={{ width: Math.max(w, 40), height: h }}>
              <Plus className="size-4" aria-hidden />
            </button>
          )
        const on = p.kind === now
        return (
          <div key={o.id} className="group relative shrink-0">
            <button type="button" data-kind={o.id} aria-current={on} aria-label={o.label} title={o.label} onClick={() => onAt(o.id)} className={cn('press block overflow-hidden rounded-[8px] transition-shadow duration-150 outline-none focus-visible:shadow-[0_0_0_2px_var(--raised),0_0_0_4px_var(--focus)]', on ? 'shadow-[0_0_0_2px_var(--raised),0_0_0_3.5px_var(--fg-1)]' : 'shadow-[0_0_0_1px_oklch(0_0_0/0.07)]')} style={{ width: w, height: h }}>
              <Scene scene={p.scene} inks={ink(p)} show={SHOW} label="" className="pointer-events-none size-full" />
            </button>
            {!o.fixed && pictures.length > 2 && (
              <button type="button" onClick={() => (on && onAt(pictures[at - 1]?.kind ?? ''), onTake(o.id, false))} aria-label={`Take out ${o.label}`} title="Take out" className={cn('hit absolute -top-1.5 -right-1.5 flex size-5 items-center justify-center rounded-full bg-[var(--fg-1)] text-[var(--raised)] shadow-[0_0_0_2px_var(--raised)] transition-opacity duration-150 group-hover:opacity-100 focus-visible:opacity-100', on ? 'opacity-100' : 'opacity-0 [@media(pointer:coarse)]:hidden')}>
                <X className="size-3" strokeWidth={2.5} aria-hidden />
              </button>
            )}
          </div>
        )
      })}
    </div>
  )
}

/** what a list may say: everyone who sees the card sees these names */
export function Names({ offer, without, onTake }: { offer: Offer; without: string[]; onTake: (id: string, on: boolean) => void }) {
  return (
    <div className="flex flex-col gap-2.5 py-3">
      <span className="text-md text-fg-1">{offer.label}</span>
      <div role="group" aria-label={offer.label} className="flex flex-wrap gap-1.5">
        {offer.names!.map((n) => {
          const id = `${offer.id}:${n}`
          const on = !without.includes(id)
          return (
            <button key={n} type="button" aria-pressed={on} onClick={() => onTake(id, !on)} className={cn('press flex h-8 max-w-full items-center rounded-full px-3 text-sm transition-[background-color,color,box-shadow] duration-150 [@media(pointer:coarse)]:h-11', on ? 'bg-[var(--neutral-4)] text-fg-1' : 'text-fg-4 line-through shadow-[inset_0_0_0_1px_var(--neutral-5)]')}>
              <span className="truncate">{n === '/' ? 'Home page' : n}</span>
            </button>
          )
        })}
      </div>
    </div>
  )
}

export function Pager({ n, of, onChange }: { n: number; of: number; onChange: (n: number) => void }) {
  const side = 'press flex size-9 items-center justify-center rounded-[10px] bg-raised text-fg-2 shadow-control disabled:opacity-40 hover-fine:bg-hover [@media(pointer:coarse)]:size-11'
  return (
    <div className="flex items-center justify-center gap-3">
      <button type="button" aria-label="Picture before" disabled={n === 0} onClick={() => onChange(n - 1)} className={side}><ChevronLeft className="size-4" aria-hidden /></button>
      <span className="tabular min-w-14 text-center text-sm text-fg-3" aria-live="polite">{n + 1} of {of}</span>
      <button type="button" aria-label="Next picture" disabled={n === of - 1} onClick={() => onChange(n + 1)} className={side}><ChevronRight className="size-4" aria-hidden /></button>
    </div>
  )
}
