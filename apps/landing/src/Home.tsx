import { useLayoutEffect, useRef, useState } from 'react'
import { motion } from 'motion/react'
import { ChevronDown, Menu, X } from 'lucide-react'
import { AnimatePresence } from 'motion/react'
import { PAGE } from './fit'
import { buttonClass } from '@platform/ui/components/primitives'
import { Mark } from '../../app/web/Mark'
import { EASE, Reveal } from './parts'
import { Groundwork } from './groundwork'
import { AISection } from './ai'
import { siAndroid, siApple, siClaude, siFlutter, siNextdotjs, siOpenai, siReact, siShopify, siWordpress } from 'simple-icons'
import { CELL, DotField, M, Tiles } from './hero'
import { Later } from './later'
import { shown } from './pre'
import { gsap, still } from './smooth'

/* ─────────────────────────────────────────────────────────
 * CLEARLOOK.DEV (copy: "Clearlook landing page copy", 24 Nov)
 *   order     nav · hero (night sky, grid, stacked lines, the setup
 *             card) · works with · 01 setup · 02 AI · built
 *             differently · 03 every tool · 04 who it's for · one app ·
 *             questions · call to action into the night footer
 *   look      terms.so's fall from night to paper and Firecrawl's
 *             hairline grid, in our blue; below it the app's own white
 *             surfaces, soft grey panels and Kit dot art
 *   pictures  live components from the app with a sample site
 *   motion    Framer: sections rise 8px out of a 2px blur once;
 *             GSAP + ScrollTrigger on Lenis: the app picture tilts
 *             flat as it rises, the sky drifts, the stats count up;
 *             with reduced motion everything shows its end state
 * ───────────────────────────────────────────────────────── */

// the heavy parts load after first paint (later.tsx): the app picture, the built scenes, every tool
const showcase = () => import('./showcase').then((m) => m.Showcase)
const built = () => import('./built').then((m) => m.Built)
const everything = () => import('./everything').then((m) => m.Everything)

const APP = 'https://app.clearlook.dev'
const SIGNUP = `${APP}/signup`

const wrap = PAGE

/* ── nav ── */

/** sits on the hero's night sky in white, and turns to the page's paper once the demo card reaches it */
export function Nav({ light = false }: { light?: boolean } = {}) {
  const [dark, setDark] = useState(!light)
  const [scrolled, setScrolled] = useState(false)
  const [open, setOpen] = useState(false)
  const top = 0
  useLayoutEffect(() => {
    // paper as soon as the white demo card reaches the nav
    const card = document.getElementById('hero-card')
    if (!card || light) return
    // dark over the hero sky and over any dark section the bar is crossing
    const on = () => {
      const over = [...document.querySelectorAll<HTMLElement>('[data-nav-dark]')].some((el) => {
        const r = el.getBoundingClientRect()
        return r.top <= 64 && r.bottom >= 32
      })
      setDark(card.getBoundingClientRect().top > 150 || over)
      setScrolled(scrollY > 8)
    }
    on()
    addEventListener('scroll', on, { passive: true })
    return () => removeEventListener('scroll', on)
  }, [])
  const links = [
    ['Product', '/#everything'],
    ['Setup', '/#setup'],
    ['AI', '/#ai'],
    ['Docs', 'https://docs.clearlook.dev'],
    ['Pricing', '/pricing'],
  ]
  return (
    <header
      style={top ? { top } : undefined}
      className={`fixed inset-x-0 top-0 z-30 transition-[background-color,box-shadow] duration-300 ${open ? 'bg-panel shadow-[0_1px_0_var(--neutral-4)]' : dark ? (scrolled ? 'bg-[oklch(0.17_0.045_258/0.6)] backdrop-blur-[10px]' : 'bg-transparent') : 'bg-[color-mix(in_oklab,var(--panel)_80%,transparent)] shadow-[0_1px_0_var(--neutral-4)] backdrop-blur-[10px]'}`}
    >
      <div className={`${wrap} flex h-16 items-center gap-6`}>
        <a href="/" className="flex items-center gap-2 rounded-[8px] outline-offset-4" aria-label="Clearlook home">
          <Mark size={24} />
          <span className={`text-[17px] leading-none font-semibold tracking-[-0.03em] transition-colors duration-300 ${dark && !open ? 'text-white' : 'text-fg-1'}`}>Clearlook</span>
          <span
            title="Clearlook is in public beta"
            className={`ml-0.5 inline-flex h-5 items-center rounded-[6px] px-1.5 text-[11px] leading-none font-medium transition-colors duration-300 ${dark && !open ? 'bg-white/12 text-white/80 shadow-[inset_0_0_0_1px_oklch(1_0_0/0.14)]' : 'bg-accent-soft text-accent-text'}`}
          >
            Beta
          </span>
        </a>
        <nav aria-label="Main" className="ml-auto hidden items-center gap-1 md:flex">
          {links.map(([l, h]) => (
            <a key={l} href={h} className={`rounded-[8px] px-2.5 py-1.5 text-md transition-colors duration-200 ${dark ? 'text-white/70 hover-fine:text-white' : 'text-fg-2 hover-fine:bg-hover hover-fine:text-fg-1'}`}>
              {l}
            </a>
          ))}
        </nav>
        <div className="ml-auto flex items-center gap-2 md:ml-2">
          <a href={APP} className={`max-sm:!hidden ${dark && !open ? 'rounded-[8px] px-3 py-1.5 text-md text-white hover-fine:bg-white/10' : buttonClass({ variant: 'ghost', size: 'md' })}`}>
            Sign in
          </a>
          <a
            href={SIGNUP}
            className={
              dark && !open ? 'press rounded-[8px] bg-white px-3.5 py-1.5 text-md font-medium text-[oklch(0.25_0.06_255)] shadow-[0_1px_2px_oklch(0_0_0/0.2)] hover-fine:bg-white/90' : buttonClass({ variant: 'primary', size: 'md' })
            }
          >
            Start free
          </a>
          <button
            type="button"
            aria-label={open ? 'Close menu' : 'Open menu'}
            aria-expanded={open}
            onClick={() => setOpen((o) => !o)}
            className={`press -mr-2 flex size-10 items-center justify-center rounded-[8px] md:hidden ${dark && !open ? 'text-white hover-fine:bg-white/10' : 'text-fg-1 hover-fine:bg-hover'}`}
          >
            {open ? <X className="size-5" /> : <Menu className="size-5" />}
          </button>
        </div>
      </div>
      <AnimatePresence>
        {open && (
          <motion.nav
            key="sheet"
            aria-label="Menu"
            initial={{ opacity: 0, y: -6 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -4 }}
            transition={{ duration: 0.2, ease: [0.32, 0.72, 0, 1] }}
            style={{ height: `calc(100dvh - ${64 + top}px)` }}
            className="overflow-y-auto bg-panel md:hidden"
          >
            <ul className={`${PAGE} flex flex-col pt-2`}>
              {[...links, ['Sign in', APP]].map(([l, h]) => (
                <li key={l} className="border-b border-[var(--neutral-4)]">
                  <a href={h} onClick={() => setOpen(false)} className="flex h-14 items-center text-[17px] text-fg-1">
                    {l}
                  </a>
                </li>
              ))}
            </ul>
          </motion.nav>
        )}
      </AnimatePresence>
    </header>
  )
}

/* ── hero ──
 *   sky       night blue at the top falling to a pale periwinkle (terms.so's fall, our blue)
 *   tiles     Firecrawl's grid of rounded tiles, the words in one merged tile (hero.tsx)
 *   dots      the Kit stipple as a field of traffic rolling under the words (DotField)
 *   words     terms.so's size and weight: four lines, three dim, the last one bright
 *   picture   the app in our modal ring with a Slack alert, a terminal and a replay
 *             around it (Attio), each drifting at its own pace as you scroll */

const LINES = ['See who visits.', 'Catch what breaks.', 'Know when it\u2019s down.']

function Hero() {
  const root = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    if (still) return
    const ctx = gsap.context(() => {
      // already on screen from the HTML: leave the words alone, bring in only what the copy left out
      if (shown) gsap.from('[data-tiles]', { opacity: 0, duration: 0.6, ease: 'power2.out' })
      else gsap.from('[data-line]', { opacity: 0, y: 14, filter: 'blur(6px)', duration: 0.8, stagger: 0.1, ease: 'power3.out', delay: 0.1 })
      if (!shown) gsap.from('[data-cta]', { opacity: 0, y: 8, duration: 0.6, ease: 'power3.out', delay: 0.55 })
      gsap.from('[data-dots]', { opacity: 0, duration: 1.4, delay: 0.4 })
      gsap.from('[data-win="main"]', { opacity: 0, y: 60, duration: 1, ease: 'power3.out', delay: 0.35 })
      gsap.from('[data-win="slack"], [data-win="replay"], [data-win="term"]', { opacity: 0, y: 40, duration: 0.9, stagger: 0.12, ease: 'power3.out', delay: 0.7 })
      // the side windows move at their own pace as you scroll, so the picture has depth
      const pace: Record<string, number> = { slack: -70, replay: -40, term: -110 }
      Object.entries(pace).forEach(([k, y]) => {
        gsap.to(`[data-win="${k}"]`, { y, ease: 'none', scrollTrigger: { trigger: '[data-win="main"]', start: 'top bottom', end: 'bottom top', scrub: true } })
      })
    }, root)
    return () => ctx.revert()
  }, [])
  return (
    <section ref={root} className="relative isolate overflow-hidden">
      <div
        aria-hidden
        className="absolute inset-0 -z-10 bg-[linear-gradient(to_bottom,oklch(0.17_0.045_258)_0px,oklch(0.22_0.07_258)_380px,oklch(0.38_0.15_257)_640px,oklch(0.72_0.1_258)_860px,oklch(0.9_0.04_262)_1080px,oklch(0.93_0.03_262)_82%,var(--panel)_100%)]"
      />
      <div data-pre-drop className="contents">
        <Tiles />
      </div>
      <div className="relative mx-auto w-full" style={{ maxWidth: (M.c1 - M.c0 + 1) * CELL }}>
        <div className="flex flex-col justify-center px-10 sm:px-14" style={{ marginTop: M.r0 * CELL, height: (M.r1 - M.r0 + 1) * CELL }}>
          <div>
            <h1 className="text-[36px] leading-[1.04] font-medium tracking-[-0.045em] text-balance sm:text-[48px] lg:text-[56px]">
              <span data-line className="mb-5 block font-mono text-[13px] leading-none font-normal tracking-[0.06em] text-white/60 uppercase">
                Clearlook
              </span>
              {LINES.map((l) => (
                <span key={l} data-line className="block text-[oklch(0.7_0.04_258/0.55)]">
                  {l}
                </span>
              ))}
              <span data-line className="block text-white">
                See your site and app clearly.
              </span>
            </h1>
            <div data-cta className="mt-8 flex flex-wrap items-center gap-2">
              <a href={SIGNUP} className="press inline-flex h-9 items-center rounded-[8px] bg-white px-3.5 text-md font-medium text-[oklch(0.22_0.06_258)] shadow-[0_1px_2px_oklch(0_0_0/0.25)] hover-fine:bg-white/90">
                Start free
              </a>
              <a href="/self-host" className="press inline-flex h-9 items-center rounded-[8px] bg-white/10 px-3.5 text-md font-medium text-white shadow-[inset_0_0_0_1px_oklch(1_0_0/0.12)] hover-fine:bg-white/15">
                Self-host it
              </a>
              <span className="ml-2 hidden text-sm text-white/50 sm:inline">No card. No usage bills. Open source.</span>
            </div>
          </div>
        </div>
      </div>
      <div
        data-dots
        data-pre-drop
        className="pointer-events-none absolute inset-x-0 [mask-image:linear-gradient(to_bottom,#000_60%,transparent),linear-gradient(to_right,transparent,#000_8%,#000_92%,transparent)] [mask-composite:intersect]"
        style={{ top: (M.r1 + 1) * CELL - 150 }}
      >
        <DotField height={380} />
      </div>
      <div id="hero-card" className={`${wrap} relative mt-[72px] pb-24 sm:mt-[88px]`}>
        <Later id="showcase" load={showcase} />
      </div>
    </section>
  )
}

/* ── works with: ClickUp's row. A mono label, then the tools' own marks in one quiet grey,
 *    spread evenly. Simple Icons (CC0) for the marks; no pills, nothing moving. ── */

const STACK = [siWordpress, siShopify, siNextdotjs, siFlutter, siApple, siAndroid, siReact, siClaude, siOpenai]
const NAMES: Record<string, string> = { OpenAI: 'ChatGPT', 'Next.js': 'Next.js', Apple: 'iOS', React: 'React Native' }

function WorksWith() {
  return (
    <section aria-label="Works with" className="py-14 sm:py-16">
      <div className={`${wrap} flex flex-col items-center gap-8 lg:flex-row lg:gap-12`}>
        <p className="shrink-0 font-mono text-[12px] tracking-[0.12em] text-fg-3 uppercase">Works with your stack</p>
        <ul className="flex w-full flex-wrap items-center justify-center gap-x-7 gap-y-5 sm:gap-x-10 lg:justify-between">
          {STACK.map((i) => (
            <li key={i.slug} className="flex items-center justify-center gap-2 text-fg-3">
              <svg viewBox="0 0 24 24" className="size-[22px] shrink-0" fill="currentColor" aria-hidden>
                <path d={i.path} />
              </svg>
              <span className="text-[17px] font-semibold tracking-[-0.02em] whitespace-nowrap">{NAMES[i.title] ?? i.title}</span>
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}

/* ── call to action: the hero's sky again, rising from paper into night ── */

function Cta() {
  // the hero again, turned toward the night: the same grid of tiles, type, buttons and dots
  return (
    <section data-nav-dark className="relative isolate overflow-hidden" style={{ minHeight: 8 * CELL }}>
      <div aria-hidden className="absolute inset-0 -z-10 bg-[linear-gradient(to_bottom,var(--panel)_0%,oklch(0.9_0.04_262)_8%,oklch(0.6_0.13_256)_22%,oklch(0.3_0.1_258)_40%,oklch(0.2_0.06_258)_60%,oklch(0.17_0.045_258)_100%)]" />
      <div data-pre-drop className="contents">
        <Tiles fadeTop />
      </div>
      <div className="relative mx-auto w-full" style={{ maxWidth: (M.c1 - M.c0 + 1) * CELL }}>
        <Reveal>
          {/* Attio's close: two centred lines and two quiet buttons, on our tiles */}
          <div className="flex flex-col items-center justify-center px-10 text-center sm:px-14" style={{ marginTop: M.r0 * CELL, height: (M.r1 - M.r0 + 1) * CELL }}>
            <h2 className="text-[38px] leading-[1.06] font-medium tracking-[-0.04em] text-balance text-white sm:text-[52px]">
              See your site clearly,
              <br />
              starting today.
            </h2>
            <p className="mt-4 text-[16px] text-white/55">Free to use. Free to self-host.</p>
            <div className="mt-8 flex flex-wrap items-center justify-center gap-2.5">
              <a href={SIGNUP} className="press inline-flex h-9 items-center rounded-[8px] bg-white px-3.5 text-md font-medium text-[oklch(0.22_0.06_258)] shadow-[0_1px_2px_oklch(0_0_0/0.25)] hover-fine:bg-white/90">
                Start free
              </a>
              <a href="/self-host" className="press inline-flex h-9 items-center rounded-[8px] bg-white/10 px-3.5 text-md font-medium text-white shadow-[inset_0_0_0_1px_oklch(1_0_0/0.14)] hover-fine:bg-white/15">
                Self-host it
              </a>
            </div>
          </div>
        </Reveal>
      </div>
      <div data-pre-drop className="pointer-events-none relative -mt-24 [mask-image:linear-gradient(to_bottom,#000_60%,transparent),linear-gradient(to_right,transparent,#000_8%,#000_92%,transparent)] [mask-composite:intersect]">
        <DotField height={260} />
      </div>
    </section>
  )
}

/* ── questions ── */

const FAQ: { group: string; items: [string, string][] }[] = [
  {
    group: 'General',
    items: [
      ['What is Clearlook?', 'A free, open-source app that shows how your website is doing: who visits, what they do, what breaks, whether it is up, and which links bring people in.'],
      ['Is it really free?', 'Yes. There are no usage bills. The hosted version includes 100,000 events a month for each team. You can also self-host it with no limits.'],
      ['Do I need a developer?', 'No. Type your site’s address and follow the steps for your platform, or paste one prompt into your AI tool and it adds Clearlook for you.'],
    ],
  },
  {
    group: 'Privacy and your data',
    items: [
      ['Does Clearlook use cookies?', 'The analytics script sets no cookies. Visitors are counted with an id that changes every day, and their network address is never stored.'],
      ['Who owns my data?', 'You do. Export it anytime, keep a copy in your own Google Drive, R2 bucket or server, or run Clearlook yourself.'],
      ['What does replay record?', 'Clicks, scrolls and page changes. Text, inputs and images are hidden in the visitor’s browser before anything is sent.'],
      ['Why does Clearlook ask for Google Drive access?', 'Only to save your own copy of your data, if you choose Google Drive for it. It can see only the files it creates, nothing else in your Drive.'],
    ],
  },
  {
    group: 'Setup and switching',
    items: [
      ['Can I bring my history?', 'Yes. Import it from Plausible, Google Analytics 4, PostHog, Mixpanel or Amplitude. Code that sends to PostHog or Plausible can also send to Clearlook by changing one address.'],
      ['I use Sentry. Do I have to change my code?', 'No. Clearlook accepts Sentry’s open-source SDKs. Change one address and your errors arrive here.'],
      ['Can I self-host?', 'Yes. Clearlook is one program. Run it on a small server, a laptop or your own cloud.'],
    ],
  },
  {
    group: 'AI',
    items: [
      ['Which AI apps can I connect?', 'Claude, Claude Code, ChatGPT, Cursor, VS Code, Codex, Gemini CLI, and any app that supports MCP.'],
      [
        'Can the AI change my settings or data?',
        'Only if you allow it. By default it only reads, from the projects you pick. If you tick Make changes when you connect it, each change asks you first and shows what will change, and what it made can be undone for 7 days. You can disconnect it at once.',
      ],
    ],
  },
]

/* MindCloud's FAQ: two columns inside the page's frame (hairlines at both edges and down the middle);
 * the heading large on the left, one open list on the right, no boxes; one answer open at a time */
const QUESTIONS = FAQ.flatMap((g) => g.items)

function Question({ q, a, open, onToggle }: { q: string; a: string; open: boolean; onToggle: () => void }) {
  return (
    <div className="border-b border-[var(--neutral-4)]">
      <button type="button" onClick={onToggle} aria-expanded={open} className="group flex w-full items-start justify-between gap-8 py-6 text-left text-[17px] leading-[1.45] font-medium tracking-[-0.01em] text-fg-1">
        <span className="transition-colors duration-150 group-hover:text-fg-2">{q}</span>
        <ChevronDown className={`mt-[3px] size-[18px] shrink-0 text-fg-2 transition-transform duration-300 ease-[cubic-bezier(0.32,0.72,0,1)] ${open ? 'rotate-180' : ''}`} strokeWidth={1.75} />
      </button>
      <motion.div initial={false} animate={{ height: open ? 'auto' : 0, opacity: open ? 1 : 0 }} transition={{ duration: 0.35, ease: EASE }} className="overflow-hidden">
        <p className="pr-10 pb-7 text-[16px] leading-[1.75] text-pretty text-fg-3">{a}</p>
      </motion.div>
    </div>
  )
}

function Questions() {
  const [open, setOpen] = useState(0)
  return (
    <section id="questions" className="scroll-mt-20">
      <div className={PAGE}>
        <div className="relative grid border border-[var(--neutral-4)] lg:grid-cols-2">
          <span aria-hidden className="pointer-events-none absolute inset-y-0 left-1/2 hidden w-px bg-[var(--neutral-4)] lg:block" />
          <Reveal className="px-6 pt-20 pb-6 sm:px-12 lg:px-[min(7vw,128px)] lg:py-32">
            <h2 className="text-[36px] leading-[1.08] font-medium tracking-[-0.035em] text-balance text-fg-1 sm:text-[48px]">Frequently asked questions</h2>
            <p className="mt-6 max-w-[440px] text-[17px] leading-[1.6] text-pretty text-fg-3">What Clearlook is, what it costs, and what happens to your visitors&rsquo; data.</p>
            <p className="mt-8 text-[15px] text-fg-3">
              Something else?{' '}
              <a href="mailto:hello@clearlook.dev" className="text-fg-1 underline decoration-[var(--neutral-6)] underline-offset-[3px] hover-fine:decoration-fg-3">
                hello@clearlook.dev
              </a>
            </p>
          </Reveal>
          <Reveal className="px-6 pb-20 sm:px-12 lg:px-[min(7vw,128px)] lg:py-[104px]">
            <div className="flex flex-col">
              {QUESTIONS.map(([q, a], i) => (
                <Question key={q} q={q} a={a} open={open === i} onToggle={() => setOpen(open === i ? -1 : i)} />
              ))}
            </div>
          </Reveal>
        </div>
      </div>
    </section>
  )
}

/* ── footer ── */

export function Footer() {
  const cols: [string, [string, string][]][] = [
    [
      'Product',
      [
        ['Free website check', '/check'],
        ['Web analytics', '/#everything'],
        ['Product analytics', '/#everything'],
        ['Replays', '/#everything'],
        ['Errors', '/#everything'],
        ['Uptime', '/#everything'],
        ['Security', '/#everything'],
        ['Links', '/#everything'],
        // unpublished until the Deep Links PRD is built (scripts/pages.mjs SHOW_LINK_PAGES)
        ...(import.meta.env.DEV || import.meta.env.VITE_SHOW_LINK_PAGES === '1' ? ([['Firebase links switch', '/switch/firebase-dynamic-links']] as [string, string][]) : []),
        ['Alerts', '/#everything'],
      ],
    ],
    [
      'Get started',
      [
        ['Start free', SIGNUP],
        ['Sign in', APP],
        ['Docs', 'https://docs.clearlook.dev'],
        ['Quickstart', 'https://docs.clearlook.dev/quickstart'],
        ['Install guides', '/#setup'],
        ['AI connection', '/#ai'],
        ['Self-hosting', '/self-host'],
      ],
    ],
    [
      'Company',
      [
        ['About', '/about'],
        ['Contact', 'mailto:hello@clearlook.dev'],
        ['Questions', '/#questions'],
        ['Pricing', '/pricing'],
        ['Compare', '/compare'],
        ['Trust', '/trust'],
        ['Security', '/security'],
      ],
    ],
    [
      'Legal',
      [
        ['Privacy', '/privacy'],
        ['Terms', '/terms'],
        ['Data processing', '/legal/dpa'],
        ['Sub-processors', '/legal/subprocessors'],
        ['Acceptable use', '/legal/acceptable-use'],
      ],
    ],
  ]
  return (
    <footer className="bg-[oklch(0.17_0.045_258)] pt-6 pb-10 text-white">
      <div className={`${wrap} grid gap-10 lg:grid-cols-[minmax(0,1fr)_minmax(0,2fr)]`}>
        <div>
          <a href="/" className="flex items-center gap-2" aria-label="Clearlook home">
            <Mark size={24} />
            <span className="text-[17px] leading-none font-semibold tracking-[-0.03em] text-white">Clearlook</span>
          </a>
          <p className="mt-3 text-md text-white/55">See your site clearly.</p>
        </div>
        <div className="grid grid-cols-2 gap-8 sm:grid-cols-4">
          {cols.map(([h, links]) => (
            <div key={h}>
              <h3 className="text-sm text-white/45">{h}</h3>
              <ul className="mt-3 flex flex-col gap-2">
                {links.map(([l, href]) => (
                  <li key={l}>
                    <a href={href} className="text-md text-white/75 hover-fine:text-white">
                      {l}
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </div>
      <div className={`${wrap} mt-12 flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-white/10 pt-6 text-sm text-white/45`}>
        <a href="/privacy" className="hover-fine:text-white">
          Privacy
        </a>
        <a href="/terms" className="hover-fine:text-white">
          Terms
        </a>
        <a href="mailto:hello@clearlook.dev?subject=Abuse%20report" className="hover-fine:text-white">
          Report abuse
        </a>
        <span className="ml-auto">© 2026 Clearlook</span>
      </div>
    </footer>
  )
}

/** what Clearlook is, in plain words, first in the page's HTML: Google's sign-in review and any
 *  reader that only looks at the start of the HTML see it before anything else. On screen it is
 *  moved to the very end (order-last), a quiet line under the footer in the footer's colour. */
function About() {
  return (
    <div id="about" className="order-last -mt-4 bg-[oklch(0.17_0.045_258)] pb-10 text-white/40">
      <p className={`${wrap} text-sm text-pretty`}>
        Clearlook is a free, open source app for website and mobile app analytics, error tracking and uptime monitoring. Sign in with Google is used only to create your account. Clearlook uses Google APIs only for sign-in and to save your own data copy to Google Drive. It does not generate images or other AI content from Google data.{' '}
        <a href="/privacy" className="text-white/80 underline decoration-white/30 underline-offset-[3px] hover-fine:text-white">
          Privacy
        </a>
        {' · '}
        <a href="/terms" className="text-white/80 underline decoration-white/30 underline-offset-[3px] hover-fine:text-white">
          Terms
        </a>
      </p>
    </div>
  )
}

export function Home() {
  return (
    <div className="flex min-h-dvh flex-col bg-panel text-fg-1 antialiased">
      <About />
      <Nav />
      <main>
        <Hero />
        <WorksWith />
        <Groundwork />
        <AISection />
        <Later id="built" load={built} />
        <Later id="everything" load={everything} />
        <Questions />
        <Cta />
      </main>
      <Footer />
    </div>
  )
}
