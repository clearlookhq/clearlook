import { useEffect, useState, type ReactNode } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { Activity, Bug, Check, Clapperboard, Globe2, HardDrive, Link2 } from 'lucide-react'
import { LineChart } from '../../app/web/components/LineChart'
import { DotMatrix } from './dotmatrix'
import { Spark } from '../../app/web/components/MiniCharts'
import { still } from './smooth'

/* ─────────────────────────────────────────────────────────
 * THE STORIES IN "LIGHT, PRIVATE, AND YOURS" (Firecrawl's way)
 *   Each scene fills the whole panel: no floating windows, no
 *   coloured stage. It plays one short story when it opens: counts
 *   climb, text unscrambles into its value, checks tick in turn.
 *   Our type, hairlines and blue; still with reduced motion.
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
const GLYPHS = 'abcdef0123456789#%&*+=-:'

/** text that scrambles, then settles into its value, a little after `at` ms */
function Scramble({ text, at = 0, ms = 700 }: { text: string; at?: number; ms?: number }) {
  const [out, setOut] = useState(still ? text : '')
  useEffect(() => {
    if (still) return
    let raf = 0
    const t0 = performance.now() + at
    const tick = (now: number) => {
      const p = (now - t0) / ms
      if (p < 0) {
        setOut('')
      } else {
        const fixed = Math.floor(Math.min(1, p) * text.length)
        setOut(text.slice(0, fixed) + [...text.slice(fixed)].map((ch) => (ch === ' ' ? ' ' : GLYPHS[Math.floor(Math.random() * GLYPHS.length)])).join(''))
        if (p >= 1) return setOut(text)
      }
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [text, at, ms])
  return <span className="tabular-nums">{out || ' '}</span>
}

/** a number that climbs to its value */
function Count({ to, at = 0, ms = 900, fmt = (n: number) => Math.round(n).toLocaleString() }: { to: number; at?: number; ms?: number; fmt?: (n: number) => string }) {
  const [v, setV] = useState(still ? to : 0)
  useEffect(() => {
    if (still) return
    let raf = 0
    const t0 = performance.now() + at
    const tick = (now: number) => {
      const p = Math.max(0, Math.min(1, (now - t0) / ms))
      setV(to * (1 - Math.pow(1 - p, 3)))
      if (p < 1) raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [to, at, ms])
  return <span className="tabular-nums">{fmt(v)}</span>
}

const Rise = ({ at, children, className = '' }: { at: number; children: ReactNode; className?: string }) => (
  <motion.div initial={still ? false : { opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.45, delay: at / 1000, ease: EASE }} className={className}>
    {children}
  </motion.div>
)

function Head({ children }: { children: ReactNode }) {
  return <div className="flex items-center gap-2.5 text-md text-fg-1"><DotMatrix variant="scan" size={13} />{children}</div>
}

/** label on the left, the value settling on the right, rows split by hairlines */
function Rows({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <div className="mt-6 flex flex-col divide-y divide-[var(--neutral-4)]">
      {rows.map(([k, v], i) => (
        <Rise key={k} at={150 + i * 120} className="flex items-center justify-between py-3 text-md">
          <span className="text-fg-3">{k}</span>
          <span className="text-fg-1">{v}</span>
        </Rise>
      ))}
    </div>
  )
}

/* 1. the script: the page is heavy, Clearlook is not */
export function ScriptStory() {
  return (
    <div className="grid h-full gap-8 p-8 md:grid-cols-[minmax(0,1fr)_240px]">
      <div>
        <Head>Loading example.com…</Head>
        <Rows rows={[
          ['Page weight', <><Count to={695} /> KB</>],
          ['Requests', <Count to={38} at={150} />],
          ['Clearlook script', <span className="font-medium text-[var(--accent)]"><Scramble text="2 KB" at={900} /></span>],
          ['Loads', <Scramble text="after the page" at={1100} />],
          ['Cookies set', <Scramble text="0" at={1300} ms={400} />],
        ]} />
      </div>
      <div className="hidden flex-col gap-2 border-l border-[var(--neutral-4)] pl-6 font-mono text-[12px] md:flex">
        {[['hero.jpg', 342], ['app.js', 214], ['fonts.woff2', 96], ['styles.css', 41], ['w.js', 2]].map(([n, kb], i) => (
          <Rise key={n as string} at={200 + i * 160}>
            <div className="flex justify-between"><span className={n === 'w.js' ? 'text-[var(--accent)]' : 'text-fg-2'}>{n}</span><span className="text-fg-4">{kb} KB</span></div>
            <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-[var(--neutral-3)]">
              <motion.div className={`h-full rounded-full ${n === 'w.js' ? 'bg-[var(--accent)]' : 'bg-[var(--neutral-7)]'}`} initial={still ? false : { width: 0 }} animate={{ width: `${Math.max(3, ((kb as number) / 342) * 100)}%` }} transition={{ duration: 0.7, delay: 0.3 + i * 0.16, ease: EASE }} />
            </div>
          </Rise>
        ))}
      </div>
    </div>
  )
}

/* 2. no cookies: the same person, a new id each day */
export function CookieStory() {
  const days = [['Monday', 'a3f9 e1c2 07c2'], ['Tuesday', '5e1b 9a40 c88a'], ['Wednesday', '9d40 2b77 31fe'], ['Thursday', 'c7a2 6f15 e019']]
  return (
    <div className="h-full p-8">
      <Head>Counting one visitor on example.com…</Head>
      <div className="mt-6 flex flex-col divide-y divide-[var(--neutral-4)]">
        {days.map(([d, id], i) => (
          <Rise key={d} at={150 + i * 250} className="flex items-center justify-between py-3 text-md">
            <span className="text-fg-3">{d}</span>
            <span className="font-mono text-[12.5px] text-fg-1"><Scramble text={id} at={300 + i * 250} /></span>
          </Rise>
        ))}
      </div>
      <Rise at={1400} className="mt-6 flex flex-wrap gap-2">
        {['Cookies from Clearlook: none', 'Network address: never stored', 'Ids: new every day'].map((t) => (
          <span key={t} className="rounded-[7px] bg-[var(--neutral-2)] px-2 py-1 text-sm text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-4)]">{t}</span>
        ))}
      </Rise>
    </div>
  )
}

/* 3. one program, five tools */
export function ServeStory() {
  const tools = ['Analytics', 'Errors', 'Uptime', 'Replays', 'Links']
  return (
    <div className="flex h-full flex-col p-8">
      <div className="text-sm text-fg-3">Terminal</div>
      <div className="flex flex-1 flex-col items-center justify-center text-center">
        <div className="flex flex-wrap justify-center gap-1.5">
          {tools.map((t, i) => (
            <Rise key={t} at={100 + i * 90}>
              <span className="rounded-[6px] bg-[color-mix(in_oklab,var(--accent)_9%,transparent)] px-2 py-0.5 font-mono text-[11.5px] text-[var(--accent)]">{t}</span>
            </Rise>
          ))}
        </div>
        <Rise at={650} className="mt-6 flex items-center gap-2 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-2 font-mono text-[13px] shadow-[inset_0_0_0_1px_var(--neutral-4)]">
          <span className="text-[var(--accent)]">$</span><span className="text-fg-1"><Scramble text="clearlook serve" at={700} ms={600} /></span>
        </Rise>
        <Rise at={1400} className="mt-5 max-w-[340px] font-mono text-[12px] leading-[20px] text-fg-3">
          One program gives you all five, on a $5 server, your laptop or your own cloud.
        </Rise>
      </div>
    </div>
  )
}

/* 4. your own copy: the setup ticks through */
export function CopyStory() {
  const steps: [string, string][] = [
    ['Google Drive connected', 'drive.file only: it sees the files it makes'],
    ['First copy written', '1,204 rows · events.parquet'],
    ['Manifest written', 'so a half copy is never read'],
    ['Next copy', 'in 6 hours, then every 6 hours'],
  ]
  return (
    <div className="h-full p-8">
      <div className="text-sm text-fg-3">Settings · Your copy</div>
      <Rise at={100} className="mt-4 rounded-[10px] bg-[var(--neutral-2)] px-3.5 py-2.5 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-4)]">Google Drive · Clearlook data copy</Rise>
      <div className="mt-4 flex flex-col divide-y divide-[var(--neutral-4)]">
        {steps.map(([t, sub], i) => (
          <Rise key={t} at={350 + i * 380} className="flex items-start gap-3 py-3">
            <motion.span initial={still ? false : { scale: 0.25, opacity: 0, filter: 'blur(4px)' }} animate={{ scale: 1, opacity: 1, filter: 'blur(0px)' }} transition={{ type: 'spring', duration: 0.3, bounce: 0, delay: (500 + i * 380) / 1000 }}
              className="mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full bg-positive text-white"><Check className="size-2.5" strokeWidth={3.5} /></motion.span>
            <div className="min-w-0">
              <div className="text-md text-fg-1">{t}</div>
              <div className="text-sm text-fg-3">{sub}</div>
            </div>
          </Rise>
        ))}
      </div>
    </div>
  )
}

/* 5. open source: the real rule, read line by line */
export function SourceStory() {
  const lines = [
    '// AI assistants that send people on',
    'aiRe = regexp.MustCompile(`(chatgpt\\.com|claude\\.ai|',
    '  perplexity\\.ai|gemini\\.google\\.com)`)',
    '',
    'case aiRe.MatchString(ref) || aiRe.MatchString(src):',
    '  return "AI Assistants"',
  ]
  return (
    <div className="flex h-full flex-col p-8">
      <div className="flex items-center justify-between text-sm text-fg-3"><span className="font-mono">internal/capture/enrich.go</span><span>AGPL-3.0</span></div>
      <div className="mt-6 flex flex-col font-mono text-[12.5px] leading-[26px]">
        {lines.map((l, i) => (
          <div key={i} className="flex gap-4">
            <span className="w-5 text-right text-fg-4">{56 + i}</span>
            <span className={`whitespace-pre ${i === 0 ? 'text-fg-4' : i === 5 ? 'text-[var(--accent)]' : 'text-fg-1'}`}>{l && <Scramble text={l} at={150 + i * 220} ms={500} />}</span>
          </div>
        ))}
      </div>
      <Rise at={1700} className="mt-auto pt-6 text-sm text-fg-3">The rule that counts AI traffic, open like every other line.</Rise>
    </div>
  )
}

/* 6. imports: PostHog's history resolves into place */
export function ImportStory() {
  return (
    <div className="grid h-full gap-8 p-8 md:grid-cols-[minmax(0,1fr)_220px]">
      <div>
        <Head>Importing from PostHog…</Head>
        <Rows rows={[
          ['Events', <Scramble text="1,240,312" at={300} />],
          ['People', <Scramble text="48,201" at={500} />],
          ['Pages', <Scramble text="1,108" at={700} />],
          ['History from', <Scramble text="March 2023" at={900} />],
          ['Comparisons', <span className="text-[var(--accent)]"><Scramble text="ready" at={1200} /></span>],
        ]} />
      </div>
      <div className="hidden flex-col gap-3 border-l border-[var(--neutral-4)] pl-6 md:flex">
        {[['PostHog', 'events, people, pages'], ['Plausible', 'pageviews and sources']].map(([n, s], i) => (
          <Rise key={n} at={200 + i * 200}>
            <div className="text-md text-fg-1">{n}</div>
            <div className="text-sm text-fg-3">{s}</div>
          </Rise>
        ))}
      </div>
    </div>
  )
}

/* ── usage stories (sample: the 2 KB script) ──────────────
 * A real moment of use, in the hero's window style: a shop's site
 * with its speed score; someone pastes Clearlook's one line; the
 * score does not move; the 2 KB file loads after the page; then
 * Clearlook's live card lights up with our own sparkline.
 * Beats loop while the card is on screen.
 * ───────────────────────────────────────────────────────── */

function useBeats(n: number, ms: number) {
  const [b, setB] = useState(still ? n : 0)
  useEffect(() => {
    if (still) return
    const t = setInterval(() => setB((v) => (v >= n + 2 ? 0 : v + 1)), ms)
    return () => clearInterval(t)
  }, [n, ms])
  return Math.min(b, n)
}

/** the frosted ring our dialogs and the hero windows wear */
function Ring({ children, className = '' }: { children: ReactNode; className?: string }) {
  return (
    <div className={`rounded-[18px] bg-[color-mix(in_oklab,var(--raised)_55%,transparent)] p-1.5 shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_24px_56px_-20px_oklch(0.3_0.06_258/0.3)] backdrop-blur-xl ${className}`}>
      <div className="overflow-hidden rounded-[13px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]">{children}</div>
    </div>
  )
}

const SNIPPET = '<script defer src="https://app.clearlook.dev/s/latest/w.js"></script>'

export function ScriptUse() {
  const b = useBeats(4, 1500) // 1 paste · 2 typed · 3 loads after · 4 live
  return (
    <div className="relative h-full w-full">
      {/* the shop */}
      <Ring className="absolute top-2 right-6 left-0">
        <div className="flex items-center gap-2.5 border-b border-[var(--neutral-4)] px-3.5 py-2.5">
          <span className="flex gap-1.5" aria-hidden>{['#ff5f57', '#febc2e', '#28c840'].map((x) => <span key={x} className="size-2.5 rounded-full" style={{ background: x }} />)}</span>
          <span className="mx-auto rounded-[6px] bg-[var(--neutral-2)] px-3 py-0.5 text-sm text-fg-3">northwind.shop</span>
          <span className="flex items-center gap-1 rounded-[6px] bg-[color-mix(in_oklab,var(--positive)_12%,transparent)] px-1.5 py-0.5 text-sm font-medium text-positive-text tabular-nums">Speed 100</span>
        </div>
        <div className="grid grid-cols-3 gap-3 p-4" aria-hidden>
          <div className="col-span-3 h-16 rounded-[10px] bg-[linear-gradient(120deg,var(--neutral-3),var(--neutral-2))]" />
          {[0, 1, 2].map((i) => (
            <div key={i} className="flex flex-col gap-1.5">
              <div className="h-14 rounded-[8px] bg-[var(--neutral-3)]" />
              <div className="h-2 w-3/4 rounded-full bg-[var(--neutral-4)]" />
              <div className="h-2 w-1/3 rounded-full bg-[var(--neutral-4)]" />
            </div>
          ))}
        </div>
      </Ring>

      {/* the one line, pasted into the head */}
      <motion.div className="absolute top-[236px] left-2 w-[330px]" initial={false} animate={b >= 1 ? { opacity: 1, y: 0, filter: 'blur(0px)' } : { opacity: 0, y: 10, filter: 'blur(4px)' }} transition={{ duration: 0.45, ease: EASE }}>
        <Ring>
          <div className="px-3.5 pt-2.5 text-sm text-fg-3">Pasted into &lt;head&gt;</div>
          <div className="px-3.5 pt-1.5 pb-3 font-mono text-[11.5px] leading-[18px] break-all text-fg-1">
            {b >= 2 ? SNIPPET : SNIPPET.slice(0, Math.floor(SNIPPET.length * 0.4))}
            {b < 2 && <span className="ml-px inline-block h-3 w-[6px] translate-y-[2px] animate-[blink_1s_steps(1)_infinite] bg-fg-1" />}
          </div>
          <motion.div className="flex items-center justify-between border-t border-[var(--neutral-4)] px-3.5 py-2 text-sm" initial={false} animate={{ opacity: b >= 3 ? 1 : 0 }} transition={{ duration: 0.3 }}>
            <span className="text-fg-3"><span className="font-medium text-[var(--accent)] tabular-nums">w.js · 2 KB</span> · loads after the page</span>
          </motion.div>
        </Ring>
      </motion.div>

      {/* Clearlook lights up */}
      <motion.div className="absolute right-0 bottom-0 w-[250px]" initial={false} animate={b >= 4 ? { opacity: 1, y: 0, scale: 1, filter: 'blur(0px)' } : { opacity: 0, y: 12, scale: 0.97, filter: 'blur(4px)' }} transition={{ duration: 0.5, ease: EASE }}>
        <Ring>
          <div className="px-3.5 py-3">
            <div className="flex items-center justify-between text-sm text-fg-3">
              <span>Clearlook · northwind.shop</span>
              <span className="flex items-center gap-1 text-positive-text"><span className="size-1.5 animate-pulse rounded-full bg-positive" /> Live</span>
            </div>
            <div className="mt-1 text-xl font-medium text-fg-1 tabular-nums">24 <span className="text-md font-normal text-fg-3">people here now</span></div>
            <div className="mt-2"><Spark values={[2, 4, 3, 6, 8, 7, 11, 14, 12, 17, 21, 24]} height={36} /></div>
          </div>
        </Ring>
      </motion.div>
    </div>
  )
}

/* ── the other five usage stories, same pattern as ScriptUse ── */

const Bar = ({ url, right }: { url: string; right?: ReactNode }) => (
  <div className="flex items-center gap-2.5 border-b border-[var(--neutral-4)] px-3.5 py-2.5">
    <span className="flex gap-1.5" aria-hidden>{['#ff5f57', '#febc2e', '#28c840'].map((x) => <span key={x} className="size-2.5 rounded-full" style={{ background: x }} />)}</span>
    <span className="mx-auto rounded-[6px] bg-[var(--neutral-2)] px-3 py-0.5 text-sm text-fg-3">{url}</span>
    {right ?? <span className="w-[46px]" />}
  </div>
)

const Shop = () => (
  <div className="grid grid-cols-3 gap-3 p-4" aria-hidden>
    <div className="col-span-3 h-12 rounded-[10px] bg-[linear-gradient(120deg,var(--neutral-3),var(--neutral-2))]" />
    {[0, 1, 2].map((i) => (
      <div key={i} className="flex flex-col gap-1.5">
        <div className="h-10 rounded-[8px] bg-[var(--neutral-3)]" />
        <div className="h-2 w-3/4 rounded-full bg-[var(--neutral-4)]" />
      </div>
    ))}
  </div>
)

const show = (on: boolean, y = 10) => ({ initial: false as const, animate: on ? { opacity: 1, y: 0, filter: 'blur(0px)' } : { opacity: 0, y, filter: 'blur(4px)' }, transition: { duration: 0.45, ease: EASE } })

function Live({ title, big, sub, values }: { title: string; big: ReactNode; sub: string; values: number[] }) {
  return (
    <Ring>
      <div className="px-3.5 py-3">
        <div className="flex items-center justify-between text-sm text-fg-3">
          <span className="truncate">{title}</span>
          <span className="flex items-center gap-1 text-positive-text"><span className="size-1.5 animate-pulse rounded-full bg-positive" /> Live</span>
        </div>
        <div className="mt-1 text-xl font-medium text-fg-1 tabular-nums">{big} <span className="text-md font-normal text-fg-3">{sub}</span></div>
        <div className="mt-2"><Spark values={values} height={34} /></div>
      </div>
    </Ring>
  )
}

/* No cookies: the shop sets its own, Clearlook sets none, and the visit still counts */
export function CookieUse() {
  const b = useBeats(4, 1500)
  const rows: [string, string, boolean][] = [['cart_id', 'northwind.shop', false], ['session', 'northwind.shop', false], ['Clearlook', 'none', true]]
  return (
    <div className="relative h-full w-full">
      <Ring className="absolute top-2 right-6 left-0"><Bar url="northwind.shop" /><Shop /></Ring>
      <motion.div className="absolute top-[200px] left-2 w-[290px]" {...show(b >= 1)}>
        <Ring>
          <div className="px-3.5 pt-2.5 pb-1 text-sm text-fg-3">Developer tools · Cookies</div>
          <div className="px-3.5 pb-2.5">
            {rows.map(([n, v, ours], i) => (
              <motion.div key={n} className="flex items-center justify-between border-t border-[var(--neutral-4)] py-1.5 font-mono text-[11.5px] first:border-0" initial={false} animate={{ opacity: b >= (ours ? 2 : 1) ? 1 : 0 }} transition={{ duration: 0.3, delay: ours ? 0 : i * 0.15 }}>
                <span className={ours ? 'font-medium text-[var(--accent)]' : 'text-fg-1'}>{n}</span>
                <span className={ours ? 'font-medium text-[var(--accent)]' : 'text-fg-3'}>{v}</span>
              </motion.div>
            ))}
          </div>
          <motion.div className="border-t border-[var(--neutral-4)] px-3.5 py-2 text-sm text-fg-3" initial={false} animate={{ opacity: b >= 3 ? 1 : 0 }}>No cookie banner needed for Clearlook</motion.div>
        </Ring>
      </motion.div>
      <motion.div className="absolute right-0 bottom-0 w-[215px]" {...show(b >= 4, 12)}>
        <Live title="Clearlook · northwind.shop" big="1" sub="visit counted, Lagos" values={[1, 2, 2, 3, 3, 4, 5, 5, 6, 7, 7, 8]} />
      </motion.div>
    </div>
  )
}

/* One program: a $5 server starts it, and every tool is there */
const BOOTL = ['platform 0.1.0, tiny mode', 'open  https://stats.northwind.shop', 'ready']
export function ServeUse() {
  const b = useBeats(4, 1400)
  const tools: [ReactNode, string][] = [[<Globe2 key="w" />, 'Web'], [<Clapperboard key="r" />, 'Replays'], [<Bug key="e" />, 'Errors'], [<Activity key="u" />, 'Uptime'], [<Link2 key="l" />, 'Links']]
  return (
    <div className="relative h-full w-full">
      <div className="absolute top-2 right-10 left-0 overflow-hidden rounded-[18px] bg-[oklch(0.3_0.02_258/0.4)] p-1.5 shadow-[0_24px_56px_-20px_oklch(0.3_0.06_258/0.35)] backdrop-blur-xl">
        <div className="rounded-[13px] bg-[oklch(0.18_0.012_258)] font-mono text-[12px] leading-[22px] text-white/85 shadow-[0_0_0_1px_oklch(1_0_0/0.06)]">
          <div className="flex items-center gap-2.5 px-3.5 py-2.5 text-white/40"><span className="flex gap-1.5">{['#ff5f57', '#febc2e', '#28c840'].map((x) => <span key={x} className="size-2.5 rounded-full" style={{ background: x }} />)}</span>root@5-dollar-server</div>
          <div className="min-h-[150px] px-4 pb-4">
            <div><span className="text-[oklch(0.78_0.12_250)]">$</span> {b >= 1 ? 'clearlook serve' : 'clearlook se'}{b < 1 && <span className="ml-px inline-block h-3.5 w-[7px] translate-y-[3px] animate-[blink_1s_steps(1)_infinite] bg-white/80" />}</div>
            {BOOTL.map((l, i) => (
              <motion.div key={l} initial={false} animate={{ opacity: b >= 2 ? 1 : 0 }} transition={{ duration: 0.3, delay: i * 0.25 }} className={i === 2 ? 'text-[oklch(0.78_0.14_150)]' : 'text-white/55'}>{l}</motion.div>
            ))}
          </div>
        </div>
      </div>
      <motion.div className="absolute right-0 bottom-0 w-[300px]" {...show(b >= 3, 12)}>
        <Ring>
          <Bar url="stats.northwind.shop" />
          <div className="flex flex-col gap-0.5 p-2.5">
            {tools.map(([icon, name], i) => (
              <motion.span key={name} initial={false} animate={{ opacity: b >= 4 || i === 0 ? 1 : 0.35 }} transition={{ duration: 0.3, delay: i * 0.08 }}
                className={`flex items-center gap-2.5 rounded-[8px] px-2.5 py-1.5 text-md [&_svg]:size-4 ${i === 0 ? 'bg-[var(--neutral-3)] text-fg-1' : 'text-fg-2 [&_svg]:text-fg-4'}`}>
                {icon}{name}
              </motion.span>
            ))}
          </div>
        </Ring>
      </motion.div>
    </div>
  )
}

/* Your own copy: connect Drive, and the copy lands in it */
const FILES = ['events 2026-11-24 00h.parquet', 'events 2026-11-23 18h.parquet', 'manifest.json']
export function CopyUse() {
  const b = useBeats(4, 1500)
  return (
    <div className="relative h-full w-full">
      <Ring className="absolute top-2 right-6 left-0">
        <Bar url="app.clearlook.dev · Your copy" />
        <div className="flex items-center gap-3 px-4 py-4">
          <span className="flex size-10 items-center justify-center rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-5)]"><HardDrive className="size-5 text-[#1a73e8]" /></span>
          <div className="min-w-0 flex-1">
            <div className="text-md font-medium text-fg-1">Google Drive</div>
            <div className="text-sm text-fg-3">Recommended for your site. Uses your free 15 GB.</div>
          </div>
          {b >= 1 ? (
            <span className="flex items-center gap-1 rounded-[6px] bg-[color-mix(in_oklab,var(--positive)_12%,transparent)] px-1.5 py-0.5 text-sm text-positive-text"><Check className="size-3.5" /> Connected</span>
          ) : (
            <span className="btn-solid btn-accent rounded-[6px] px-3 py-1 text-sm">Connect</span>
          )}
        </div>
        <motion.div className="border-t border-[var(--neutral-4)] px-4 py-2.5 text-sm text-fg-3" initial={false} animate={{ opacity: b >= 2 ? 1 : 0 }}>Copying every 6 hours · last copy just now</motion.div>
      </Ring>
      <motion.div className="absolute right-0 bottom-0 w-[340px]" {...show(b >= 2, 12)}>
        <Ring>
          <div className="flex items-center gap-2 border-b border-[var(--neutral-4)] px-3.5 py-2.5 text-sm text-fg-3"><HardDrive className="size-3.5 text-[#1a73e8]" /> My Drive › Clearlook data copy</div>
          <div className="px-3.5 py-1.5">
            {FILES.map((f, i) => (
              <motion.div key={f} className="flex items-center justify-between py-1.5 text-sm" initial={false} animate={{ opacity: b >= (i === 0 ? 4 : 3) ? 1 : 0 }} transition={{ duration: 0.35, delay: i * 0.12 }}>
                <span className="truncate text-fg-1">{f}</span>
                <span className="text-fg-4">{i === 0 && b >= 4 ? 'now' : '6h ago'}</span>
              </motion.div>
            ))}
          </div>
        </Ring>
      </motion.div>
    </div>
  )
}

/* Open source: the code, its licence, built and run by you */
export function SourceUse() {
  const b = useBeats(4, 1400)
  const tree = ['cmd/platform', 'internal/capture', 'internal/query', 'apps/app', 'LICENSE']
  return (
    <div className="relative h-full w-full">
      <Ring className="absolute top-2 right-6 left-0">
        <Bar url="clearlook · source" />
        <div className="grid grid-cols-[150px_1fr]">
          <div className="border-r border-[var(--neutral-4)] p-2.5">
            {tree.map((t) => (
              <div key={t} className={`rounded-[6px] px-2 py-1 font-mono text-[11.5px] ${t === 'LICENSE' && b >= 1 ? 'bg-[color-mix(in_oklab,var(--accent)_10%,transparent)] text-[var(--accent)]' : 'text-fg-2'}`}>{t}</div>
            ))}
          </div>
          <div className="p-3.5 font-mono text-[11.5px] leading-[20px] text-fg-2">
            {b >= 1 ? (
              <>
                <div className="font-medium text-fg-1">GNU AFFERO GENERAL PUBLIC LICENSE</div>
                <div>Version 3</div>
                <div className="mt-2 text-fg-3">Read it, run it, change it.</div>
                <div className="text-fg-3">Every feature, no paid tier.</div>
              </>
            ) : (
              <div className="text-fg-4">Select a file</div>
            )}
          </div>
        </div>
      </Ring>
      <motion.div className="absolute top-[236px] left-2 w-[310px]" {...show(b >= 2)}>
        <div className="overflow-hidden rounded-[18px] bg-[oklch(0.3_0.02_258/0.4)] p-1.5 backdrop-blur-xl">
          <div className="rounded-[13px] bg-[oklch(0.18_0.012_258)] px-3.5 py-3 font-mono text-[11.5px] leading-[20px] text-white/80">
            <div><span className="text-[oklch(0.78_0.12_250)]">$</span> go build ./cmd/platform</div>
            <motion.div initial={false} animate={{ opacity: b >= 3 ? 1 : 0 }}><span className="text-[oklch(0.78_0.12_250)]">$</span> clearlook serve</motion.div>
            <motion.div initial={false} animate={{ opacity: b >= 3 ? 1 : 0 }} className="text-[oklch(0.78_0.14_150)]">ready on your machine</motion.div>
          </div>
        </div>
      </motion.div>
      <motion.div className="absolute right-0 bottom-0 w-[240px]" {...show(b >= 4, 12)}>
        <Live title="Your own Clearlook" big="Running" sub="" values={[1, 1, 2, 2, 3, 3, 4, 5, 5, 6, 7, 8]} />
      </motion.div>
    </div>
  )
}

/* Bring your history: the upload, told like a native app
 *   A  a fanned stack of export files waits on a plain white card
 *   B  a cursor brings plausible-export.zip in; the stack opens to take it
 *   C  the stack becomes a folder; files drop in one by one behind its front,
 *      the count on the folder climbs, "Importing" with our loader
 *   D  done, a check and the total; then again
 * Paper, folds and folder are drawn here, in our blue; the folder wears our mark. */

function Sheet({ badge = 'CSV', tilt = 0, x = 0, y = 0, z = 0, scale = 1, shade = false }: { badge?: string; tilt?: number; x?: number; y?: number; z?: number; scale?: number; shade?: boolean }) {
  return (
    <svg viewBox="0 0 84 104" width={84 * scale} height={104 * scale} className="absolute top-1/2 left-1/2" style={{ transform: `translate(-50%, -50%) translate(${x}px, ${y}px) rotate(${tilt}deg)`, zIndex: z, filter: 'drop-shadow(0 6px 10px oklch(0.3 0.03 258 / 0.12)) drop-shadow(0 1px 1px oklch(0.3 0.03 258 / 0.08))' }} aria-hidden>
      <path d="M8 1h50l25 25v69a8 8 0 0 1-8 8H8a8 8 0 0 1-8-8V9a8 8 0 0 1 8-8z" fill={shade ? '#f4f6fa' : '#fff'} stroke="#e3e7ee" />
      <path d="M58 1v17a8 8 0 0 0 8 8h17" fill="#eef1f6" stroke="#e3e7ee" />
      <rect x="12" y="16" width="26" height="3" rx="1.5" fill="#e3e7ee" />
      <rect x="12" y="24" width="18" height="3" rx="1.5" fill="#e3e7ee" />
      {/* a little table, the export's rows */}
      {[0, 1, 2].map((r) => [0, 1, 2].map((c) => <rect key={`${r}${c}`} x={36 + c * 12} y={50 + r * 9} width="10" height="7" rx="1.5" fill={r === 0 ? '#c9d6f5' : '#e8edf7'} />))}
      <rect x="10" y="62" width="30" height="22" rx="5" fill="var(--accent)" />
      <text x="25" y="77" textAnchor="middle" fontSize="10" fontWeight="600" fill="#fff" fontFamily="ui-monospace, monospace">{badge}</text>
    </svg>
  )
}

function Folder({ count, part }: { count?: ReactNode; part: 'back' | 'front' }) {
  const front = part === 'front'
  return (
    <div className="absolute top-1/2 left-1/2 h-[118px] w-[160px] -translate-x-1/2 -translate-y-[38%]" aria-hidden>
      {/* back panel with its tab on the right */}
      {!front && <svg viewBox="0 0 160 118" className="absolute inset-0 size-full">
        <defs>
          <linearGradient id="fb" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="color-mix(in oklab, var(--accent) 62%, white)" /><stop offset="1" stopColor="color-mix(in oklab, var(--accent) 80%, white)" /></linearGradient>
        </defs>
        <path d="M10 14h98l6-8h36a10 10 0 0 1 10 10v92a10 10 0 0 1-10 10H10A10 10 0 0 1 0 108V24a10 10 0 0 1 10-10z" fill="url(#fb)" />
        <rect x="124" y="9" width="12" height="2" rx="1" fill="#fff" opacity=".7" />
        <rect x="139" y="9" width="7" height="2" rx="1" fill="#fff" opacity=".7" />
        <rect x="16" y="22" width="128" height="40" rx="5" fill="#fff" />
      </svg>}
      {/* the front, frosted, with our mark and the count */}
      {front && (
        <div className="absolute inset-x-0 top-[34px] bottom-0 overflow-hidden rounded-[10px] bg-[linear-gradient(175deg,color-mix(in_oklab,var(--accent)_55%,white),color-mix(in_oklab,var(--accent)_82%,white))] shadow-[inset_0_1px_0_oklch(1_0_0/0.45),0_12px_26px_-12px_color-mix(in_oklab,var(--accent)_60%,transparent)] backdrop-blur-[6px]">
          <div className="absolute bottom-3 left-3 flex items-center gap-2">
            <span className="flex size-7 items-center justify-center rounded-full bg-white/25"><svg viewBox="0 0 20 20" className="size-4 text-white"><rect x="2.5" y="5" width="15" height="10" rx="5" fill="none" stroke="currentColor" strokeWidth="2.4" /><circle cx="12.5" cy="10" r="1.6" fill="currentColor" /></svg></span>
            <span className="text-left leading-tight"><span className="block text-[11px] font-medium text-white">Imported</span><span className="block text-[11px] text-white/80 tabular-nums">{count} pageviews</span></span>
          </div>
        </div>
      )}
    </div>
  )
}

export function ImportUse() {
  // 0 waiting · 1 dragging in · 2 importing · 3 done · 4 the folder opens into the dashboard
  const [b, setB] = useState(still ? 4 : 0)
  const [drop, setDrop] = useState(0) // which falling file
  useEffect(() => {
    if (still) return
    const seq = [1800, 1500, 4600, 1600, 4200]
    let k = 0
    let t: ReturnType<typeof setTimeout>
    const next = () => {
      k = (k + 1) % 5
      setB(k)
      t = setTimeout(next, seq[k])
    }
    t = setTimeout(next, seq[0])
    return () => clearTimeout(t)
  }, [])
  useEffect(() => {
    if (b !== 2) return
    const t = setInterval(() => setDrop((d) => d + 1), 900)
    return () => clearInterval(t)
  }, [b])
  const spread = b === 1
  return (
    <div className="flex h-full w-full items-center justify-center">
      {/* no card: the files, the folder and the words sit straight on the stage */}
      <div className="relative h-[340px] w-[380px]">
        {/* the picture */}
        <div className="absolute inset-x-0 top-0 h-[220px]">
          {b <= 1 && (
            <motion.div className="absolute inset-0" initial={false} animate={{ opacity: 1 }}>
              <motion.div className="absolute inset-0" animate={{ rotate: spread ? -14 : -7, x: spread ? -26 : -10 }} transition={{ duration: 0.5, ease: EASE }}><Sheet badge="JSON" shade /></motion.div>
              <motion.div className="absolute inset-0" animate={{ rotate: spread ? 14 : 7, x: spread ? 26 : 10 }} transition={{ duration: 0.5, ease: EASE }}><Sheet badge="ZIP" shade /></motion.div>
              <div className="absolute inset-0"><Sheet badge="CSV" z={1} /></div>
            </motion.div>
          )}
          {(b === 2 || b === 3) && (
            <motion.div className="absolute inset-0" initial={{ opacity: 0, scale: 0.9, y: 8 }} animate={{ opacity: 1, scale: 1, y: 0 }} exit={{ opacity: 0 }} transition={{ duration: 0.45, ease: EASE }}>
              <Folder part="back" />
              {/* a file falls in behind the front, again and again */}
              {b === 2 && (
                <motion.div key={drop} className="absolute inset-0" initial={{ y: -96, rotate: -80, opacity: 0 }} animate={{ y: [-96, -70, 6], rotate: [-80, -88, -90], opacity: [0, 1, 1] }} transition={{ duration: 0.85, times: [0, 0.35, 1], ease: [0.45, 0, 0.55, 1] }}>
                  <Sheet badge="CSV" scale={0.78} />
                </motion.div>
              )}
              <motion.div layoutId="import-morph" className="absolute inset-0" transition={{ duration: 0.7, ease: EASE }}><Folder part="front" count={b === 3 ? '412,038' : <Count to={412038} ms={4400} />} /></motion.div>
            </motion.div>
          )}
        </div>

        {/* the words */}
        <motion.div className="absolute inset-x-0 bottom-0 flex h-[120px] flex-col items-center px-6 text-center" initial={false} animate={{ opacity: b === 4 ? 0 : 1 }} transition={{ duration: 0.3 }}>
          <AnimatePresenceSwap k={b <= 1 ? 'wait' : b === 2 ? 'busy' : 'done'}>
            {b <= 1 ? (
              <>
                <div className="text-md font-medium text-fg-1">Import your history</div>
                <div className="mt-1 max-w-[280px] text-sm text-pretty text-fg-3">Drag in your Plausible or PostHog export, or <span className="text-[var(--accent)]">choose a file</span>.</div>
              </>
            ) : b === 2 ? (
              <div className="flex items-center gap-2 text-md font-medium text-fg-1"><DotMatrix variant="orbit" size={13} /> Importing</div>
            ) : (
              <>
                <div className="flex items-center gap-1.5 text-md font-medium text-fg-1"><Check className="size-4 text-positive-text" /> 412,038 pageviews imported</div>
                <div className="mt-1 text-sm text-fg-3">March 2023 to today, in every comparison.</div>
              </>
            )}
          </AnimatePresenceSwap>
        </motion.div>

        {/* the folder opens out into the dashboard, last year already in the chart */}
        {b === 4 && (
          <motion.div layoutId="import-morph" className="absolute inset-x-0 top-[-10px] z-[2] overflow-hidden rounded-[16px] bg-raised shadow-[0_0_0_1px_oklch(0.3_0.03_258/0.08),0_30px_60px_-28px_oklch(0.3_0.06_240/0.4)]" transition={{ duration: 0.7, ease: EASE }}>
            <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.4, delay: 0.45 }}>
              <div className="flex items-center gap-2 border-b border-[var(--neutral-4)] px-4 py-2.5">
                <svg viewBox="0 0 20 20" className="size-4 rounded-[4px] bg-fg-1 p-[3px] text-panel"><rect x="2.5" y="5" width="15" height="10" rx="5" fill="none" stroke="currentColor" strokeWidth="2.4" /><circle cx="12.5" cy="10" r="1.6" fill="currentColor" /></svg>
                <span className="text-sm font-medium text-fg-1">northwind.shop</span>
                <span className="ml-auto rounded-[6px] bg-[var(--neutral-2)] px-1.5 py-0.5 text-[11px] text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-4)]">Last 12 months · vs year before</span>
              </div>
              <div className="grid grid-cols-3 gap-px bg-[var(--neutral-4)]">
                {[['Visitors', '48,912', '+38%'], ['Pageviews', '412,038', '+31%'], ['Bounce rate', '41%', '-4%']].map(([k, v, d]) => (
                  <div key={k} className="bg-raised px-3.5 py-2.5">
                    <div className="text-[11px] text-fg-3">{k}</div>
                    <div className="mt-0.5 flex items-baseline gap-1.5"><span className="text-lg font-medium text-fg-1 tabular-nums">{v}</span><span className="text-[11px] text-positive-text tabular-nums">{d}</span></div>
                  </div>
                ))}
              </div>
              <div className="px-3 pt-2 pb-1">
                <LineChart labels={['Dec', 'Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov']} series={[2900, 3100, 3050, 3400, 3700, 3650, 4020, 4300, 4150, 4600, 4880, 5210]} compare={[2100, 2300, 2250, 2400, 2600, 2550, 2800, 2950, 2900, 3150, 3300, 3480]} format={(n) => n.toLocaleString()} height={150} name="Visitors" />
              </div>
              <div className="flex items-center gap-4 px-4 pb-3 text-[11px] text-fg-3">
                <span className="flex items-center gap-1.5"><span className="h-0.5 w-3 rounded-full bg-[var(--accent)]" /> This year</span>
                <span className="flex items-center gap-1.5"><span className="h-0 w-3 border-t border-dashed border-fg-4" /> Imported, year before</span>
              </div>
            </motion.div>
          </motion.div>
        )}

        {/* the export, brought in by the cursor */}
        <motion.div className="pointer-events-none absolute top-[64px] left-1/2" initial={false}
          animate={b === 1 ? { x: 40, y: 18, opacity: 1, scale: 1 } : b === 0 ? { x: 170, y: 70, opacity: 0, scale: 1 } : { x: 0, y: 30, opacity: 0, scale: 0.7 }}
          transition={{ duration: b === 1 ? 1.1 : 0.3, ease: EASE }}>
          <div className="relative h-[96px] w-[78px]"><Sheet badge="ZIP" scale={0.82} /></div>
          <span className="absolute top-[92px] left-6 rounded-[4px] bg-[var(--accent)] px-1.5 py-0.5 text-[10px] whitespace-nowrap text-white shadow-[0_4px_10px_-4px_color-mix(in_oklab,var(--accent)_70%,transparent)]">plausible-export.zip</span>
          <svg viewBox="0 0 20 20" className="absolute top-[70px] left-[58px] size-5 drop-shadow-[0_2px_4px_oklch(0_0_0/0.25)]"><path d="M3 2l13 7.6-5.9 1.4-2.6 5.6z" fill="var(--fg-1)" stroke="white" strokeWidth="1.4" strokeLinejoin="round" /></svg>
        </motion.div>
      </div>
    </div>
  )
}

function AnimatePresenceSwap({ k, children }: { k: string; children: ReactNode }) {
  return (
    <AnimatePresence mode="wait" initial={false}>
      <motion.div key={k} className="flex flex-col items-center" initial={{ opacity: 0, y: 4, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, y: -4, filter: 'blur(3px)' }} transition={{ duration: 0.3, ease: EASE }}>
        {children}
      </motion.div>
    </AnimatePresence>
  )
}
