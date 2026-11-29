import { motion } from 'motion/react'
import { FileText, Globe2, Megaphone, Monitor, MousePointerClick, X } from 'lucide-react'
import type { Filter } from '@platform/query'
import { countryName } from '../lib/geo'

/* ─────────────────────────────────────────────────────────
 * FILTER CHIP (label style)
 * Each kind of filter has its own colour family and icon, from
 * our OKLCH scales: soft fill (step 3), a border one shade darker
 * (step 7), text at step 11, a lit top and a shaded bottom edge
 * so it sits slightly raised. Its × removes it.
 * ───────────────────────────────────────────────────────── */

const KIND: Record<string, { label: string; hue: 'blue' | 'violet' | 'green' | 'orange' | 'yellow'; icon: React.ReactNode }> = {
  country_code: { label: 'Country', hue: 'blue', icon: <Globe2 /> },
  region_code: { label: 'Region', hue: 'blue', icon: <Globe2 /> },
  city: { label: 'City', hue: 'blue', icon: <Globe2 /> },
  device_type: { label: 'Device', hue: 'violet', icon: <Monitor /> },
  browser: { label: 'Browser', hue: 'violet', icon: <Monitor /> },
  os: { label: 'OS', hue: 'violet', icon: <Monitor /> },
  channel: { label: 'Channel', hue: 'green', icon: <Megaphone /> },
  referrer_domain: { label: 'Referrer', hue: 'green', icon: <Megaphone /> },
  utm_source: { label: 'UTM source', hue: 'green', icon: <Megaphone /> },
  utm_medium: { label: 'UTM medium', hue: 'green', icon: <Megaphone /> },
  utm_campaign: { label: 'Campaign', hue: 'green', icon: <Megaphone /> },
  pathname: { label: 'Page', hue: 'orange', icon: <FileText /> },
  host: { label: 'Hostname', hue: 'orange', icon: <FileText /> },
  event: { label: 'Event', hue: 'yellow', icon: <MousePointerClick /> },
}

export function FilterChip({ f, onRemove, size = 'md', plain = false }: { f: Filter; onRemove: () => void; size?: 'sm' | 'md'; /** white with a blue ring, for coloured backgrounds like the dock band */ plain?: boolean }) {
  const k = KIND[f.dimension] ?? { label: f.dimension, hue: 'green' as const, icon: <Megaphone /> }
  const h = k.hue
  const value = f.dimension === 'country_code' ? countryName(f.value) : f.value
  return (
    <motion.span
      layout
      initial={{ opacity: 0, scale: 0.9, filter: 'blur(2px)' }}
      animate={{ opacity: 1, scale: 1, filter: 'blur(0px)' }}
      exit={{ opacity: 0, scale: 0.92, transition: { duration: 0.12 } }}
      transition={{ duration: 0.3, ease: [0.32, 0.72, 0, 1] }}
      title={`${k.label} is ${value}`}
      className={
        size === 'md'
          ? 'inline-flex h-8 items-center gap-1.5 rounded-[9px] pr-1 pl-2.5 text-base [&_svg]:size-[15px]'
          : 'inline-flex h-7 items-center gap-1.5 rounded-[8px] pr-0.5 pl-2 text-sm [&_svg]:size-[14px]'
      }
      style={
        plain
          ? {
              background: 'var(--raised)',
              color: 'var(--fg-1)',
              boxShadow: '0 0 0 1px color-mix(in oklab, var(--accent) 30%, var(--raised)), 0 1px 2px oklch(from var(--shadow-ink) l c h / 0.08)',
            }
          : {
              background: `var(--${h}-3)`,
              color: `var(--${h}-11)`,
              boxShadow: `inset 0 0 0 1px var(--${h}-7), inset 0 1px 0 var(--edge-hi), inset 0 -1.5px 0 var(--${h}-5), 0 1px 2px oklch(from var(--${h}-9) l c h / 0.14)`,
            }
      }
    >
      <span className={plain ? 'flex shrink-0 text-accent-text [&_svg]:stroke-[1.75]' : 'flex shrink-0 [&_svg]:stroke-[1.75]'}>{k.icon}</span>
      <span className="max-w-[180px] truncate font-medium">{value}</span>
      <button
        aria-label={`Remove filter ${k.label} ${value}`}
        onClick={onRemove}
        className={plain ? 'hit press flex size-6 items-center justify-center rounded-[6px] text-fg-3 transition-colors hover-fine:text-fg-1' : 'hit press flex size-6 items-center justify-center rounded-[6px] opacity-60 transition-opacity hover-fine:opacity-100'}
        style={{ ['--tw-bg' as string]: `var(--${h}-4)` }}
      >
        <X className="size-3.5" strokeWidth={2.25} />
      </button>
    </motion.span>
  )
}
