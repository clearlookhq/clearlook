import { useEffect, useState, type ReactNode } from 'react'
import { PAGE } from './fit'
import { AnimatePresence, motion } from 'motion/react'
import { Check, ChevronRight, Copy, Ellipsis, RotateCcw, Search } from 'lucide-react'
import { siAndroid, siApple, siFlutter, siReact } from 'simple-icons'
import { Art } from './parts'
import { DotMatrix, type Variant } from './dotmatrix'
import { CHANNEL_LOGOS } from '../../app/web/components/ChannelLogos'
import { still } from './smooth'
import { enter } from './pre'

/* ─────────────────────────────────────────────────────────
 * 01 SETUP, AccessGrid's way, our style
 *   statement  one centred paragraph; the two phrases that matter
 *              in our accent, the rest in grey
 *   columns    three, split by hairlines: a Kit dot piece, a title, one
 *              sentence with a link, then a widget that moves
 *   widgets    the 13 website guides scrolling under a search box, the 4
 *              mobile SDKs as tiles under them ·
 *              the app's own alert channel logos reshuffling in a
 *              grid · a chat with Clearlook in a card, the dot matrix
 *              loader while it reads
 *   motion     the app's: rise 6px out of a 3px blur, the iOS curve
 *              (0.32, 0.72, 0, 1); everything still with reduced motion
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const APP = 'https://app.clearlook.dev'

/* ── 1. every install guide, scrolling under a search box ── */

const GUIDES: [string, string][] = [
  ['WordPress', 'Plugin'],
  ['Shopify', 'Theme'],
  ['Webflow', 'Custom code'],
  ['Framer', 'Custom code'],
  ['Wix', 'Custom code'],
  ['Squarespace', 'Code injection'],
  ['Ghost', 'Code injection'],
  ['Google Tag Manager', 'Tag'],
  ['Next.js', 'Script'],
  ['Nuxt', 'Script'],
  ['Astro', 'Script'],
  ['React or Vite', 'Script'],
  ['Any HTML site', 'Script'],
]

function Guides() {
  const rows = [...GUIDES, ...GUIDES]
  return (
    <div className="relative h-[232px] overflow-hidden" aria-label="The 13 website install guides">
      <div className={`flex flex-col ${still ? '' : 'animate-[guides_32s_linear_infinite]'}`}>
        {rows.map(([name, how], i) => (
          <div key={i} aria-hidden={i >= GUIDES.length} className="flex h-10 items-center justify-between gap-3 px-1">
            <span className="text-md text-fg-2">{name}</span>
            <span className="rounded-[6px] bg-[var(--neutral-2)] px-1.5 py-0.5 text-sm text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">{how}</span>
          </div>
        ))}
      </div>
      {/* the list fades into the page at both ends, the search box rides over the top */}
      <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 h-24 bg-[linear-gradient(to_bottom,var(--panel)_35%,transparent)]" />
      <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 h-24 bg-[linear-gradient(to_top,var(--panel),transparent)]" />
      <div aria-hidden className="absolute top-3 left-1/2 flex w-[220px] -translate-x-1/2 items-center gap-2 rounded-full bg-raised px-3.5 py-2 text-md text-fg-4 shadow-[0_0_0_1px_var(--neutral-5),0_6px_16px_-8px_oklch(from_var(--shadow-ink)_l_c_h/0.2)]">
        <Search className="size-4" /> Search platforms…
      </div>
    </div>
  )
}

/* ── 1b. the mobile SDKs: one tile each, opening its docs page ── */

const DOCS = 'https://docs.clearlook.dev'
const MOBILE: { name: string; pkg: string; path: string; href: string }[] = [
  { name: 'Flutter', pkg: 'pub.dev: clearlook', path: siFlutter.path, href: `${DOCS}/flutter` },
  { name: 'Android', pkg: 'Kotlin, Maven Central: dev.clearlook', path: siAndroid.path, href: `${DOCS}/android` },
  { name: 'iOS', pkg: 'Swift Package Manager', path: siApple.path, href: `${DOCS}/ios` },
  { name: 'React Native and Expo', pkg: 'npm: @clearlookhq/react-native', path: siReact.path, href: `${DOCS}/react-native` },
]

function MobileApps() {
  return (
    <div className="mt-2">
      <p className="px-1 font-mono text-[12px] tracking-[0.12em] text-fg-3 uppercase">Mobile apps</p>
      <ul className="mt-2">
        {MOBILE.map((m) => (
          <li key={m.name}>
            <a href={m.href} className="group -mx-1 flex min-h-10 flex-wrap items-center justify-between gap-x-3 gap-y-1 rounded-[8px] px-2 py-2 transition-colors duration-150 hover-fine:bg-hover">
              <span className="flex items-center gap-2 text-md text-fg-1">
                <svg viewBox="0 0 24 24" className="size-4 shrink-0 text-fg-3" fill="currentColor" aria-hidden>
                  <path d={m.path} />
                </svg>
                {m.name}
                <ChevronRight className="size-4 text-fg-4 transition-transform duration-200 group-hover:translate-x-0.5" />
              </span>
              <span className="rounded-[6px] bg-[var(--neutral-2)] px-1.5 py-0.5 font-mono text-[12px] text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">{m.pkg}</span>
            </a>
          </li>
        ))}
      </ul>
    </div>
  )
}

/* ── 2. where alerts go: the app's channel logos, reshuffling ── */

const CHANNELS: [keyof typeof CHANNEL_LOGOS, string][] = [
  ['slack_webhook', 'Slack'],
  ['email', 'Email'],
  ['push', 'Your phone'],
  ['discord', 'Discord'],
  ['teams', 'Teams'],
  ['google_chat', 'Google Chat'],
  ['telegram_bot', 'Telegram'],
  ['ntfy', 'ntfy'],
  ['webhook', 'Webhook'],
]

function Channels() {
  // six of the nine show; every tick one cell swaps for a channel that isn't on screen, so none shows twice
  const [shown, setShown] = useState(() => CHANNELS.slice(0, 6))
  useEffect(() => {
    if (still) return
    let cell = 0
    const t = setInterval(() => {
      setShown((now) => {
        const off = CHANNELS.filter(([k]) => !now.some(([s]) => s === k))
        const next = [...now]
        next[cell] = off[0]
        cell = (cell + 1) % next.length
        return next
      })
    }, 2200)
    return () => clearInterval(t)
  }, [])
  return (
    <div className="relative grid h-[300px] grid-cols-2 grid-rows-3 overflow-hidden" aria-label="The nine places alerts can go">
      {shown.map(([k, name], i) => (
        <div key={i} className={`relative flex items-center justify-center ${i % 2 === 0 ? 'border-r' : ''} ${i < 4 ? 'border-b' : ''} border-[var(--neutral-4)]`}>
          {/* one leaves, then the next rises in; the cells go one after another */}
          <AnimatePresence mode="wait" initial={false}>
            <motion.div
              key={k}
              initial={{ opacity: 0, y: 10, filter: 'blur(3px)' }}
              animate={{ opacity: 1, y: 0, filter: 'blur(0px)', transition: { duration: 0.4, ease: EASE } }}
              exit={{ opacity: 0, y: -8, filter: 'blur(3px)', transition: { duration: 0.22, ease: EASE } }}
              className="flex items-center gap-2.5"
            >
              <span className="flex size-8 items-center justify-center rounded-[9px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05)] [&_svg]:size-4">{CHANNEL_LOGOS[k]}</span>
              <span className="text-md text-fg-2">{name}</span>
            </motion.div>
          </AnimatePresence>
        </div>
      ))}
      <div aria-hidden className="pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-[linear-gradient(to_top,var(--panel),transparent)]" />
    </div>
  )
}

/* ── 3. ask from your AI: a chat app's transcript, straight on the page ──
 *   you      a grey bubble on the right, with the time
 *   Clearlook  plain text on the left; before it, a "thinking" line with the dot matrix
 *            loader naming the data it reads; after it, copy · retry · more
 *   loop     question, thinking, answer, then the next question; it starts again when full */

const Code = ({ children }: { children: ReactNode }) => <span className="rounded-[4px] bg-[var(--neutral-3)] px-1 font-mono text-[12.5px] text-fg-1">{children}</span>

type Turn = { q: string; at: string; reading: string; variant: Variant; a: ReactNode }

const TURNS: Turn[] = [
  { q: 'Did the new pricing page help?', at: '13:22', reading: 'Reading web_overview and funnels', variant: 'scan', a: <>Yes. Sign-ups that start on <Code>/pricing</Code> are up 24% on last week, and fewer people leave at the plan step.</> },
  { q: 'Anything broken today?', at: '13:23', reading: 'Reading errors and uptime', variant: 'orbit', a: <>One error on <Code>/signup</Code>, 412 times since 14:05. Uptime is 100%. There is a replay of the error.</> },
]

// beats per turn: 0 nothing · 1 question · 2 thinking · 3 answer
const BEATS = TURNS.length * 3

function Talk() {
  const [beat, setBeat] = useState(still ? BEATS : 0)
  const [round, setRound] = useState(0)
  useEffect(() => {
    if (still) return
    const t = setInterval(() => setBeat((b) => (b >= BEATS + 2 ? 0 : b + 1)), 1300)
    return () => clearInterval(t)
  }, [])
  // each new talk gets fresh keys, so its lines rise in again
  useEffect(() => {
    if (beat === 0) setRound((r) => r + 1)
  }, [beat])
  const rise = { initial: { opacity: 0, y: 6, filter: 'blur(3px)' }, animate: { opacity: 1, y: 0, filter: 'blur(0px)' }, transition: { duration: 0.4, ease: EASE } }
  return (
    <div aria-label="Asking Clearlook from an AI app">
        <div className="relative flex h-[300px] flex-col justify-end gap-3 overflow-hidden pb-1">
          <AnimatePresence initial={false}>
            {TURNS.flatMap((t, i) => {
              const b = beat - i * 3
              const out: ReactNode[] = []
              if (b >= 1) out.push(
                <motion.div key={`q${i}${round}`} layout {...rise} exit={{ opacity: 0 }} className="max-w-[86%] self-end rounded-[14px] rounded-br-[6px] bg-[var(--neutral-3)] px-3 py-2 text-md text-pretty text-fg-1">
                  {t.q}
                  <span className="mt-0.5 block text-right text-[11px] text-fg-4 tabular-nums">{t.at}</span>
                </motion.div>,
              )
              if (b >= 2) out.push(
                <motion.div key={`r${i}${round}`} layout {...rise} exit={{ opacity: 0 }} className="flex items-center gap-2 text-sm text-fg-3">
                  {b === 2 ? <DotMatrix variant={t.variant} size={12} /> : <Check className="size-3.5 text-fg-4" />}
                  <span className={b === 2 ? 'shimmer-text' : ''}>{b === 2 ? `${t.reading}…` : t.reading.replace('Reading', 'Read')}</span>
                </motion.div>,
              )
              if (b >= 3) out.push(
                <motion.div key={`a${i}${round}`} layout {...rise} exit={{ opacity: 0 }} className="flex flex-col gap-1.5">
                  <p className="text-md text-pretty text-fg-1">{t.a}</p>
                  <span className="flex gap-2.5 text-fg-4 [&_svg]:size-3.5" aria-hidden><Copy /><RotateCcw /><Ellipsis /></span>
                </motion.div>,
              )
              return out
            })}
          </AnimatePresence>
          {/* older lines fade into the page */}
          <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 h-20 bg-[linear-gradient(to_bottom,var(--panel),transparent)]" />
        </div>
    </div>
  )
}

/* ── the section ── */

function Column({ icon, title, body, link, href, children, first }: { icon: ReactNode; title: string; body: string; link: string; href: string; children: ReactNode; first?: boolean }) {
  return (
    <div className={`flex flex-col px-6 pt-10 sm:px-8 ${first ? '' : 'border-t border-[var(--neutral-4)] lg:border-t-0 lg:border-l'}`}>
      {icon}
      <h3 className="mt-5 text-md font-medium text-fg-1">{title}</h3>
      <p className="mt-2 text-md text-pretty text-fg-3">
        {body}{' '}
        <a href={href} className="group inline-flex items-center font-medium text-fg-1">
          {link}
          <ChevronRight className="size-4 text-fg-3 transition-transform duration-200 group-hover:translate-x-0.5" />
        </a>
      </p>
      <div className="mt-8 pb-8">{children}</div>
    </div>
  )
}

export function Groundwork() {
  return (
    <section id="setup" className="scroll-mt-20 py-24 sm:py-32">
      <div className={PAGE}>
        <motion.p
          initial={enter({ opacity: 0, y: 6, filter: 'blur(3px)' })}
          whileInView={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
          viewport={{ once: true, margin: '-80px' }}
          transition={{ duration: 0.6, ease: EASE }}
          className="mx-auto max-w-[860px] text-center text-[26px] leading-[1.25] font-medium tracking-[-0.025em] text-balance text-fg-3 sm:text-[34px]"
        >
          <span className="text-[var(--accent)]">We've done the setup work</span> for the way your site is built, the places you want alerts and the AI you already use,{' '}
          <span className="text-[var(--accent)]">so you don't have to.</span>
        </motion.p>
        <div className="mt-20 grid border-y border-[var(--neutral-4)] lg:grid-cols-3">
          <Column first icon={<Art k="addtile" className="h-[56px] w-[72px]" pitch={2} />} title="Live on any site or app in two minutes" body="Step-by-step guides for 13 website platforms and 4 mobile SDKs." link="Start free" href={`${APP}/signup`}>
            <Guides />
            <MobileApps />
          </Column>
          <Column icon={<Art k="satellite" className="h-[56px] w-[72px]" pitch={2} />} title="Alerts where you already are" body="Site down, an error spike or a traffic drop, sent to nine places." link="See alerts" href="#everything">
            <Channels />
          </Column>
          <Column icon={<Art k="search" className="h-[56px] w-[72px]" pitch={2} />} title="Answers from the AI you use" body="Ask in Claude, ChatGPT or Cursor. It reads only the projects you choose." link="Connect your AI" href="#ai">
            <Talk />
          </Column>
        </div>
      </div>
    </section>
  )
}
