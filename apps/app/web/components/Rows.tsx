import { motion } from 'motion/react'
import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'

/* Plain ranked rows inside a Card (AI agents, Search), and a code block with Copy. */

const EASE = [0.32, 0.72, 0, 1] as const

export function Rows<T>({ rows, cols, cells, empty }: { rows: T[]; cols: string[]; cells: (r: T) => React.ReactNode[]; empty: string }) {
  const grid = `grid gap-3 px-3.5 ${cols.length === 2 ? 'grid-cols-[minmax(0,1fr)_80px]' : cols.length === 3 ? 'grid-cols-[minmax(0,1fr)_80px_80px]' : cols.length === 4 ? 'grid-cols-[minmax(0,1fr)_76px_64px_70px]' : 'grid-cols-[minmax(0,1fr)_56px_84px_52px_64px] sm:grid-cols-[minmax(0,1fr)_64px_96px_60px_72px]'}`
  return (
    <>
      <div className={`${grid} border-b border-[var(--neutral-5)] py-2 text-xs text-fg-4`}>
        {cols.map((c, i) => (
          <span key={c} className={i ? 'text-right' : ''}>
            {c}
          </span>
        ))}
      </div>
      {!rows.length && <p className="px-3.5 py-4 text-sm text-pretty text-fg-3">{empty}</p>}
      <ul>
        {rows.map((r, i) => (
          <motion.li key={i} initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.25, ease: EASE, delay: Math.min(i, 10) * 0.02 }} className={`${grid} items-center border-b border-[var(--neutral-5)] py-2.5 text-md last:border-0`}>
            {cells(r).map((c, j) => (
              <span key={j} className={j ? 'tabular text-right text-fg-2' : 'min-w-0 truncate text-fg-1'}>
                {c}
              </span>
            ))}
          </motion.li>
        ))}
      </ul>
    </>
  )
}

export function CopyBlock({ text }: { text: string }) {
  const [done, setDone] = useState(false)
  return (
    <div className="relative">
      <pre className="max-h-[260px] overflow-auto rounded-[10px] bg-pressed p-3 font-mono text-[12px] leading-5 text-fg-1">{text}</pre>
      <Button
        size="sm"
        variant="secondary"
        className="absolute top-2 right-2"
        onClick={() => {
          navigator.clipboard?.writeText(text)
          setDone(true)
          setTimeout(() => setDone(false), 1500)
        }}
      >
        {done ? <Check className="size-4" aria-hidden /> : <Copy className="size-4" aria-hidden />} Copy
      </Button>
    </div>
  )
}

