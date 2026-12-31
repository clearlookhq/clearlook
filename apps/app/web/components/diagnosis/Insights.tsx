import { useState } from 'react'
import { motion, useReducedMotion } from 'motion/react'
import { Play } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import { navigate } from '../../lib/router'
import { Cards } from './Fixes'
import { LOOK, Poster, type Look } from './Poster'
import { EASE, SURFACE } from './Verdict'
import type { Insight } from './types'

/* ─────────────────────────────────────────────────────────
 * WHAT YOUR VISITORS SHOWED US
 * Only a site with Clearlook on it has these. One card each, the
 * picture first, and always two real numbers:
 *   of       a hundred people, the share in question standing out
 *   beside   two bars, drawn to the same scale
 *   A card leads to the place in Clearlook where it can be seen.
 * ───────────────────────────────────────────────────────── */

const STAGE: Record<string, Look> = { P1: LOOK.stayed, P2: LOOK.clicked, P3: LOOK.clicked, P4: LOOK.found, P5: LOOK.found, P6: LOOK.stayed, P7: LOOK.converted, P8: LOOK.stayed, P9: LOOK.found, P10: LOOK.found, P11: LOOK.converted, P12: LOOK.converted, P13: LOOK.stayed }
const SEE: Record<string, string> = { heatmaps: 'See the heatmap', errors: 'See the errors', search: 'See your searches', uptime: 'See uptime', web: 'See your visits', replays: 'See replays' }

const num = (x: number, unit?: string) => (unit === 's' ? `${x.toFixed(1)} s` : unit === '%' ? `${x < 10 ? Math.round(x * 10) / 10 : Math.round(x)}%` : Math.round(x).toLocaleString())

/** a person: a head and shoulders, ten across */
function People({ share }: { share: number }) {
  const still = useReducedMotion()
  const n = share <= 0 ? 0 : Math.min(50, Math.max(1, Math.round(share * 50)))
  return (
    <svg viewBox="0 0 250 96" className="w-full" aria-hidden>
      {Array.from({ length: 50 }, (_, i) => {
        const x = Math.floor(i / 5) * 25 + 12.5
        const y = (i % 5) * 19 + 3
        const on = i < n
        return (
          <motion.g key={i} fill={on ? 'var(--p-mark)' : 'var(--p-rest)'} initial={still ? false : { opacity: 0 }} animate={{ opacity: on ? 1 : 0.6 }} transition={{ duration: 0.25, delay: 0.1 + i * 0.008, ease: EASE }}>
            <circle cx={x} cy={y + 3} r="3" />
            <path d={`M${x - 5} ${y + 14}a5 6 0 0 1 10 0z`} />
          </motion.g>
        )
      })}
    </svg>
  )
}

function Bars({ i }: { i: Insight }) {
  const still = useReducedMotion()
  const top = Math.max(i.a, i.b, 1e-9)
  return (
    <div className="flex w-full flex-col gap-3">
      {[{ v: i.a, name: i.a_name, c: 'var(--p-mark)' }, { v: i.b, name: i.b_name, c: 'var(--p-rest)' }].map((r) => (
        <div key={r.name}>
          <p className="flex items-baseline justify-between gap-3 text-md">
            <span className="min-w-0 truncate">{r.name}</span>
            <span className="font-semibold tabular-nums">{num(r.v, i.unit)}</span>
          </p>
          <motion.div className="mt-1.5 h-3.5 min-w-1 origin-left rounded-[4px]" style={{ background: r.c, width: `${Math.max(1.5, (r.v / top) * 100)}%` }} initial={still ? false : { scaleX: 0 }} animate={{ scaleX: 1 }} transition={{ duration: 0.5, delay: 0.15, ease: EASE }} />
        </div>
      ))}
    </div>
  )
}

function Card({ i, projectId, onFix }: { i: Insight; projectId: number; onFix?: () => void }) {
  const watch = i.replays?.[0]
  const go = () => navigate(`/p/${projectId}/${watch ? `replays/${watch}` : `${i.go ?? 'web'}${i.go_to ?? ''}`}`)
  return (
    <article aria-label={i.title} className={`${SURFACE} flex flex-col overflow-hidden`}>
      <Poster {...STAGE[i.id]} className="m-1 flex h-[168px] flex-col justify-center rounded-[6px] px-6">
        {i.shape === 'beside' ? (
          <Bars i={i} />
        ) : (
          <>
            <People share={i.a / Math.max(i.b, 1)} />
            <p className="mt-3 text-md">
              <span className="font-semibold tabular-nums">{num(i.a)}</span> {i.a_name}, of <span className="font-semibold tabular-nums">{num(i.b)}</span> {i.b_name}
            </p>
          </>
        )}
      </Poster>
      <div className="flex flex-1 flex-col px-4 pt-3 pb-4">
        <h3 className="text-lg leading-6 font-semibold tracking-[-0.01em] text-balance break-words text-fg-1">{i.title}</h3>
        <p className="mt-1.5 text-md text-pretty break-words text-fg-2">{i.text}</p>
        <div className="mt-auto flex flex-wrap items-center gap-2 pt-4">
          <Button size="sm" onClick={go} leading={watch ? <Play aria-hidden /> : undefined}>
            {watch ? 'Watch one' : (SEE[i.go ?? 'web'] ?? 'See it')}
          </Button>
          {onFix && (
            <Button size="sm" variant="ghost" onClick={onFix}>
              How to fix it
            </Button>
          )}
        </div>
      </div>
    </article>
  )
}

export function Insights({ list, projectId, canOpen, onOpen }: { list?: Insight[]; projectId: number; /** is this finding on the page? */ canOpen: (id: string) => boolean; onOpen: (id: string) => void }) {
  const [all, setAll] = useState(false)
  if (!list?.length) return null
  const shown = all ? list : list.slice(0, 3)
  return (
    <Cards
      title="What your visitors showed us"
      help="The last 28 days, from real visits."
      action={
        list.length > 3 && (
          <Button size="sm" onClick={() => setAll(!all)}>
            {all ? 'Show three' : `Show all ${list.length}`}
          </Button>
        )
      }
    >
      {shown.map((i) => (
        <Card key={i.id} i={i} projectId={projectId} onFix={i.issue && canOpen(i.issue) ? () => onOpen(i.issue!) : undefined} />
      ))}
    </Cards>
  )
}
