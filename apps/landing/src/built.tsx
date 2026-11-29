import { useRef } from 'react'
import { motion, useInView } from 'motion/react'
import { ArrowRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { CookieUse, CopyUse, ImportUse, ScriptUse, ServeUse, SourceUse } from './builtscenes'
import { Fit, PAGE } from './fit'

/* ─────────────────────────────────────────────────────────
 * LIGHT, PRIVATE, AND YOURS: Clay's stacked cards, our way
 *   stack     six big cards, each sticky a little lower than the one
 *             before, so as you scroll the next slides up and settles
 *             over the last with its top edge still showing
 *   card      one white surface, one hairline, a small top shadow; left: our blue pill, a heading whose second line is
 *             our blue, a grey paragraph, a true fact in our mono chip
 *             and a quiet link; right: a grey stage on the Kit's dot
 *             grid... now a stage in the card's colour holding a product
 *             picture (builtscenes.tsx) that plays while it is on screen
 *   motion    the stacking is plain CSS sticky; the piece plays with
 *             the Kit's own motion; nothing moves with reduced motion
 * ───────────────────────────────────────────────────────── */

type Card = { tag: string; hue: number; title: string; accent: string; body: string; fact: string; Scene: () => ReactNode; cta: [string, string] }

const CARDS: Card[] = [
  { tag: '2 KB script', hue: 255, title: 'A script your site', accent: 'won’t even notice', body: 'Smaller than one icon on your page and loaded after everything else, so your pages stay exactly as fast as they were.', fact: '<script defer src="…/w.js">', Scene: ScriptUse, cta: ['Add it to your site', '#setup'] },
  { tag: 'No cookies', hue: 290, title: 'Count visitors', accent: 'without tracking them', body: 'The script sets no cookies. Each visitor gets an id that changes every day, and their network address is never stored.', fact: 'visitor id · new every day · IP never kept', Scene: CookieUse, cta: ['Read the privacy notice', '/privacy'] },
  { tag: 'One program', hue: 160, title: 'Run all of it', accent: 'on a $5 server', body: 'Analytics, errors, uptime, replays and links ship as one program. Run it on a small server, your laptop or your own cloud.', fact: '$ clearlook serve', Scene: ServeUse, cta: ['Self-host it', '/self-host'] },
  { tag: 'Your own copy', hue: 75, title: 'Keep every event', accent: 'in storage you own', body: 'Clearlook copies your raw data to your Google Drive, a Cloudflare R2 bucket or your own server, and reads it back when you ask.', fact: 'Parquet files · every 6 hours', Scene: CopyUse, cta: ['See where it can go', '#setup'] },
  { tag: 'Open source', hue: 25, title: 'Every line', accent: 'open to read', body: 'Read the code, run it yourself, change what you need. Nothing is hidden behind a paid tier.', fact: 'AGPL-3.0', Scene: SourceUse, cta: ['Start free', 'https://app.clearlook.dev/signup'] },
  { tag: 'Bring your history', hue: 215, title: 'Switch without', accent: 'losing your past', body: 'Import from Plausible, Google Analytics 4, PostHog, Mixpanel or Amplitude, so this month compares with last year from your first day here.', fact: 'Plausible · GA4 · PostHog · Mixpanel · Amplitude', Scene: ImportUse, cta: ['Start free', 'https://app.clearlook.dev/signup'] },
]

function StackCard({ c, i }: { c: Card; i: number }) {
  const ref = useRef<HTMLDivElement>(null)
  const seen = useInView(ref, { margin: '-30% 0px -30% 0px' })
  return (
    <div className="sticky" style={{ top: 96 + i * 16 }}>
      {/* one surface: a white card, one hairline, a small tight shadow on its top edge so it reads
          over the card below; stacked, each card shows as a single clean line. Solid from the first
          frame, so the card below never shows through */}
      <div ref={ref}>
        <div className="grid overflow-hidden rounded-[20px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_-6px_16px_-12px_oklch(from_var(--shadow-ink)_l_c_h/0.16)] lg:grid-cols-[minmax(0,1fr)_minmax(0,1.05fr)]">
          <div className="flex flex-col p-6 sm:p-11 lg:min-h-[560px]">
            <span className="self-start rounded-[7px] bg-[color-mix(in_oklab,var(--accent)_10%,transparent)] px-2 py-0.5 text-sm font-medium text-[var(--accent)]">{c.tag}</span>
            <h3 className="mt-6 text-[28px] leading-[1.1] font-medium tracking-[-0.03em] text-balance text-fg-1 sm:text-[34px]">
              {c.title}
              <br />
              <span className="text-[var(--accent)]">{c.accent}</span>
            </h3>
            <p className="mt-4 max-w-[420px] text-[16px] leading-[1.6] text-pretty text-fg-3">{c.body}</p>
            <div className="mt-auto flex flex-wrap items-center gap-x-5 gap-y-3 pt-8 sm:pt-10">
              <span className="inline-flex items-center rounded-[7px] bg-[var(--neutral-2)] px-2 py-1 font-mono text-[12px] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{c.fact}</span>
              <a href={c.cta[1]} className="group inline-flex items-center gap-1 text-md font-medium text-fg-1">
                {c.cta[0]}
                <ArrowRight className="size-4 transition-transform duration-200 ease-out group-hover:translate-x-0.5" />
              </a>
            </div>
          </div>
          {/* the card's colour lives on the stage; the product picture sits in it, its accents and
              shadow in the same colour; the Kit's dot grid fades out behind */}
          <div className="relative m-2 flex items-center justify-center overflow-hidden rounded-[14px] px-4 py-8 sm:px-6 sm:py-10 lg:min-h-[380px]" style={{ background: `linear-gradient(155deg, oklch(0.955 0.03 ${c.hue}), oklch(0.9 0.06 ${c.hue}))` }}>
            <div aria-hidden className="absolute inset-0 bg-[length:14px_14px] [mask-image:radial-gradient(ellipse_70%_70%_at_50%_50%,#000,transparent_80%)] opacity-60" style={{ backgroundImage: `radial-gradient(circle, oklch(0.75 0.08 ${c.hue}) 1px, transparent 1.3px)` }} />
            {/* the story sits straight on the stage, no box around it (Firecrawl's way); its hairlines
                take the stage's colour; it plays when the card comes in */}
            <Fit w={560} h={420} className="max-w-[600px]"><div className="relative h-[420px] w-full [&_.divide-y>*]:border-[oklch(0.82_0.05_var(--h))] [&_.border-l]:border-[oklch(0.82_0.05_var(--h))]" style={{ ['--h' as string]: c.hue }}>
              {seen && <c.Scene />}
            </div></Fit>
          </div>
        </div>
      </div>
    </div>
  )
}

export function Built() {
  return (
    <section id="built" className="scroll-mt-20 py-24 sm:py-32">
      <div className={PAGE}>
        {/* the page's statement: a pill, then one centred line, the point in ink and the rest grey */}
        <motion.div
          initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }}
          whileInView={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
          viewport={{ once: true, margin: '-80px' }}
          transition={{ duration: 0.6, ease: [0.32, 0.72, 0, 1] }}
          className="mb-16 flex flex-col items-center text-center"
        >
          <span className="rounded-[7px] bg-[color-mix(in_oklab,var(--accent)_10%,transparent)] px-2 py-0.5 text-sm font-medium text-[var(--accent)]">Built differently</span>
          <h2 className="mt-6 max-w-[820px] text-[28px] leading-[1.2] font-medium tracking-[-0.03em] text-balance text-fg-1 sm:text-[38px]">
            Light, private, and yours. <span className="text-fg-3">Small enough for any site, private from the first visit, and yours to keep or run.</span>
          </h2>
        </motion.div>
        <div className="flex flex-col gap-6">
          {CARDS.map((c, i) => (
            <StackCard key={c.tag} c={c} i={i} />
          ))}
        </div>
      </div>
    </section>
  )
}
