import { createRoot } from 'react-dom/client'
import { useState, type ReactNode } from 'react'
import { MotionConfig, motion, AnimatePresence } from 'motion/react'
import { ArrowRight, Check, X } from 'lucide-react'
import { Footer, Nav } from './Home'
import { Art, CopyLine, EASE } from './parts'
import { DotNumber, Morph, PhoneOne, useLeft, usePhoneStage } from './links-parts'
import { Btn, Cell, Cells, Dark, Hero, LINE, Railed, Row, Tabs } from './links-kit'
import { CHECKS, FAQ, HISTORY, PARTS, SAVE, SHUTDOWN } from './links-data'
import { DealCompare } from './links-compare'
import { Doctor } from './links-doctor'
import './landing.css'
import './card'

/* clearlook.dev/firebase-dynamic-links-shutdown, /switch/firebase-dynamic-links,
 * /compare/deep-links (Deep Links PRD DL-19) and /link-doctor (DL-39, links-doctor.tsx), on the railed page (links-kit.tsx). The shutdown
 * page is a status page: it quotes Google's FAQ with the dates we read it. */

const SIGNUP = 'https://app.clearlook.dev/signup'
const DOCS = 'https://docs.clearlook.dev'
const GREEN = 'oklch(0.62 0.15 150)'
const RED = 'oklch(0.62 0.2 25)'
const AMBER = 'oklch(0.75 0.14 80)'

/* ═════════════════════════════════════════════════════════
 *  1. THE SHUTDOWN STATUS PAGE
 * ═════════════════════════════════════════════════════════ */

/** the countdown as a row of four cells, each with a numbered mono label */
function CountRow() {
  const t = useLeft(SHUTDOWN)
  const cells: [string, number, number][] = t.past
    ? [['Days since', t.since, 3]]
    : [
        ['Days', t.d, t.d > 99 ? 3 : 2],
        ['Hours', t.h, 2],
        ['Minutes', t.m, 2],
        ['Seconds', t.s, 2],
      ]
  return (
    <div role="timer" aria-label={t.past ? `${t.since} days since the shutdown` : `${t.d} days, ${t.h} hours and ${t.m} minutes left`} className={`grid grid-cols-2 border-t ${LINE} md:grid-cols-4`}>
      {cells.map(([label, v, n], i) => (
        <div key={label} className={`flex flex-col gap-6 px-6 py-7 sm:px-10 ${i % 2 ? `border-l ${LINE}` : ''} ${i > 1 ? `border-t ${LINE} md:border-t-0` : ''} ${i === 2 ? `md:border-l ${LINE}` : ''}`}>
          <span className="font-mono text-[11.5px] tracking-[0.08em] text-fg-4 uppercase">
            <span className={i === 0 ? 'text-[var(--accent)]' : ''}>{String(i + 1).padStart(2, '0')}</span> {label}
          </span>
          <DotNumber value={v} digits={n} pitch={9} on={i === 0 ? 'var(--accent)' : 'var(--fg-1)'} off="var(--neutral-3)" />
        </div>
      ))}
    </div>
  )
}

/* the board: one row per part of the service, a day per bar from 1 December to 28 February */
const FIRST = Date.UTC(2026, 11, 1)
const DAYS = 90
const OFF = Math.round((Date.parse(SHUTDOWN) - FIRST) / 864e5)
const day = (i: number) => new Date(FIRST + i * 864e5).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })

function Board() {
  const today = Math.floor((Date.now() - FIRST) / 864e5)
  const [hover, setHover] = useState<{ row: number; i: number } | null>(null)
  return (
    <div className="px-6 py-8 sm:px-10">
      <div className="flex flex-wrap items-center justify-between gap-3 pb-5">
        <div className="flex items-center gap-2.5">
          <span className="relative flex size-2.5">
            <span className="absolute inset-0 animate-ping rounded-full opacity-60 motion-reduce:hidden" style={{ background: AMBER }} />
            <span className="relative size-2.5 rounded-full" style={{ background: AMBER }} />
          </span>
          <span className="text-[15px] font-medium text-fg-1">Firebase Dynamic Links</span>
          <span className="rounded-[4px] bg-[oklch(0.95_0.05_80)] px-1.5 py-0.5 font-mono text-[10.5px] tracking-[0.06em] text-[oklch(0.45_0.1_70)] uppercase">Shutting down</span>
        </div>
        <div className="flex items-center gap-4 text-[12px] text-fg-3">
          <span className="flex items-center gap-1.5"><i className="size-2 rounded-[2px] bg-[oklch(0.72_0.13_150)]" />Works</span>
          <span className="flex items-center gap-1.5"><i className="size-2 rounded-[2px] bg-[oklch(0.68_0.19_25)]" />Stops</span>
          <span className="flex items-center gap-1.5"><i className="size-2 rounded-[2px] bg-[oklch(0.8_0.12_80)]" />Partly</span>
        </div>
      </div>
      <div className="relative">
        {PARTS.map((p, row) => (
          <div key={p.name} className={`grid items-center gap-x-6 gap-y-2 border-t ${LINE} py-3 md:grid-cols-[180px_1fr]`}>
            <div>
              <div className="text-[14px] font-medium text-fg-1">{p.name}</div>
              <div className="mt-0.5 text-[12.5px] leading-[1.45] text-fg-3 md:hidden">{p.after}</div>
            </div>
            <div className="relative">
              <div className="flex h-7 gap-px sm:gap-[2px]" onMouseLeave={() => setHover(null)}>
                {Array.from({ length: DAYS }, (_, i) => {
                  const c = i < OFF ? 'oklch(0.72 0.13 150)' : p.tone === 'kept' ? 'oklch(0.8 0.12 80)' : 'oklch(0.68 0.19 25)'
                  return (
                    <span
                      key={i}
                      onMouseEnter={() => setHover({ row, i })}
                      className="h-full flex-1 rounded-[2px] transition-transform duration-150 hover:scale-y-110"
                      style={{ background: c, opacity: i > today ? 0.38 : 1 }}
                    />
                  )
                })}
              </div>
              <AnimatePresence>
                {hover?.row === row && (
                  <motion.div
                    initial={{ opacity: 0, y: 4 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0 }}
                    transition={{ duration: 0.15 }}
                    className="pointer-events-none absolute bottom-[calc(100%+8px)] z-10 w-max max-w-[260px] -translate-x-1/2 rounded-[6px] bg-[oklch(0.2_0.02_258)] px-3 py-2 text-[12px] leading-[1.45] text-white shadow-lg"
                    style={{ left: `${((hover.i + 0.5) / DAYS) * 100}%` }}
                  >
                    <span className="font-medium">{day(hover.i)}</span>
                    <span className="block text-[oklch(1_0_0/0.7)]">{hover.i < OFF ? 'Works, Google says' : p.after}</span>
                  </motion.div>
                )}
              </AnimatePresence>
            </div>
          </div>
        ))}
        {today >= 0 && today < DAYS && <Pin at={today} label="Today" color="var(--fg-1)" />}
        <Pin at={OFF} label="11 Jan" color={RED} />
      </div>
      <div className={`hidden grid-cols-[180px_1fr] gap-x-6 border-t ${LINE} pt-3 text-[11px] text-fg-4 md:grid`}>
        <span />
        <span className="flex justify-between font-mono">
          <span>1 Dec</span>
          <span>1 Jan</span>
          <span>1 Feb</span>
          <span>28 Feb</span>
        </span>
      </div>
    </div>
  )
}

/** a line down the board at day `at`; the bars start 180 px and a 24 px gap in */
function Pin({ at, label, color }: { at: number; label: string; color: string }) {
  return (
    <div aria-hidden className="pointer-events-none absolute top-0 bottom-0 hidden md:block" style={{ left: `calc(204px + (100% - 204px) * ${(at + 0.5) / DAYS})` }}>
      <div className="h-full w-px" style={{ background: color, opacity: 0.55 }} />
      <span className="absolute -top-2.5 left-1.5 rounded-[4px] px-1 font-mono text-[10.5px] whitespace-nowrap text-white" style={{ background: color }}>
        {label}
      </span>
    </div>
  )
}

function Endings() {
  const stage = usePhoneStage()
  return (
    <Cells>
      {(['bad', 'good'] as const).map((k) => (
        <Cell
          key={k}
          lead={k === 'bad' ? 'A Firebase link after 11 January.' : 'The same link on Clearlook.'}
          rest={k === 'bad' ? 'The tap lands on a 404 page, and the app never hears about it.' : 'The app opens on the jacket the friend shared, even if it was installed a minute ago.'}
          className="!pb-0"
        >
          <div className="relative mt-10 flex h-[380px] justify-center overflow-hidden [mask:linear-gradient(to_bottom,#000_70%,transparent)]">
            <PhoneOne kind={k} stage={stage} />
          </div>
        </Cell>
      ))}
    </Cells>
  )
}

function History() {
  return (
    <ol className="grid md:grid-cols-5">
      {HISTORY.map((h, i) => {
        const last = i === HISTORY.length - 1
        return (
          <li key={h.when} className={`relative px-6 py-8 sm:px-8 ${i > 0 ? `max-md:border-t md:border-l ${LINE}` : ''}`}>
            <span className="flex items-center gap-2 font-mono text-[11.5px] tracking-[0.06em] text-fg-4 uppercase">
              <span className="relative flex size-2">
                {last && <span className="absolute inset-0 animate-ping rounded-full opacity-50 motion-reduce:hidden" style={{ background: RED }} />}
                <span className="relative size-2 rounded-full" style={{ background: last ? RED : i === 3 ? AMBER : 'var(--neutral-6)' }} />
              </span>
              {h.when}
            </span>
            <span className={`mt-3 block text-[15px] leading-[1.5] ${last ? 'font-medium text-fg-1' : 'text-fg-2'}`}>{h.what}</span>
          </li>
        )
      })}
    </ol>
  )
}

function Checks() {
  return (
    <div className={`border-t ${LINE}`}>
      <div className={`grid grid-cols-[130px_1fr] gap-4 border-b ${LINE} px-6 py-3 font-mono text-[11px] tracking-[0.08em] text-fg-4 uppercase sm:grid-cols-[180px_1fr] sm:px-10`}>
        <span>Read on</span>
        <span>What Google&apos;s FAQ said</span>
      </div>
      {CHECKS.map((c, i) => (
        <div key={c.date} className={`grid grid-cols-[130px_1fr] gap-4 border-b ${LINE} px-6 py-5 last:border-b-0 sm:grid-cols-[180px_1fr] sm:px-10`}>
          <span className="flex items-start gap-2 text-[14px] text-fg-2">
            {i === 0 && <span className="mt-[7px] size-1.5 shrink-0 rounded-full" style={{ background: GREEN }} />}
            {c.date}
          </span>
          <span>
            <span className="block text-[15px] font-medium text-fg-1">{c.said}</span>
            <span className="mt-1 block text-[14px] leading-[1.55] text-fg-3">{c.note}</span>
          </span>
        </div>
      ))}
    </div>
  )
}

function SaveList({ items, can }: { items: string[][]; can: boolean }) {
  return (
    <ul className="mt-8 flex flex-col">
      {items.map(([t, b]) => (
        <li key={t} className={`flex gap-3 border-t ${LINE} py-4`}>
          <span className={`mt-0.5 grid size-5 shrink-0 place-items-center rounded-[5px] ${can ? 'bg-[oklch(0.94_0.06_150)] text-[oklch(0.45_0.12_150)]' : 'bg-[var(--neutral-3)] text-fg-3'}`}>{can ? <Check size={12} strokeWidth={2.5} /> : <X size={12} strokeWidth={2.5} />}</span>
          <span>
            <span className="block text-[15px] font-medium text-fg-1">{t}</span>
            <span className="block text-[14.5px] leading-[1.55] text-fg-3">{b}</span>
          </span>
        </li>
      ))}
    </ul>
  )
}

/** the import dialog's preview strip, as it looks in the app */
function ImportStrip({ dark = false }: { dark?: boolean }) {
  const cells: [string, number, string][] = [
    ['New', 1284, GREEN],
    ['Already here', 0, 'var(--neutral-6)'],
    ['Waiting', 3, AMBER],
    ['Failed', 0, 'var(--neutral-6)'],
  ]
  return (
    <div className={`w-full max-w-[440px] rounded-[10px] bg-raised p-4 text-fg-1 ${dark ? 'shadow-[0_30px_60px_-20px_oklch(0_0_0/0.6)]' : 'shadow-[0_0_0_1px_var(--neutral-4),0_20px_40px_-24px_oklch(0.3_0.05_258/0.35)]'}`}>
      <div className="flex items-center justify-between gap-3">
        <span className="text-[14px] font-medium">Import from Firebase</span>
        <span className="truncate font-mono text-[11px] text-fg-4">links-go.yourapp.com.csv</span>
      </div>
      <div className="mt-3 grid grid-cols-4 overflow-hidden rounded-[8px] shadow-[0_0_0_1px_var(--neutral-4)]">
        {cells.map(([l, n, c]) => (
          <div key={l} className="border-r border-[var(--neutral-4)] px-2.5 py-2 last:border-r-0">
            <div className="flex items-center gap-1.5 text-[11px] whitespace-nowrap text-fg-3">
              <i className="size-1.5 shrink-0 rounded-full" style={{ background: c }} />
              {l}
            </div>
            <div className="mt-0.5 text-[17px] font-medium tabular-nums">{n.toLocaleString('en-US')}</div>
          </div>
        ))}
      </div>
      <div className="mt-3 flex items-center gap-2 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2 font-mono text-[11px] text-fg-3">
        <span className="line-through decoration-fg-4">shop.page.link</span>
        <ArrowRight size={12} />
        <span className="text-fg-1">shop.clearlook.link</span>
      </div>
      <div className="mt-3 flex justify-end">
        <span className="inline-flex h-8 items-center rounded-[6px] bg-[var(--accent)] px-3 text-[13px] font-medium text-white">Import 1,284 links</span>
      </div>
    </div>
  )
}

const Ghost = ({ href, children }: { href: string; children: ReactNode }) => (
  <a href={href} className="inline-flex h-10 items-center rounded-[6px] px-4 text-[14.5px] font-medium text-white shadow-[inset_0_0_0_1px_oklch(1_0_0/0.2)] transition-[scale,background-color] duration-150 hover:bg-[oklch(1_0_0/0.06)] active:scale-[0.96]">
    {children}
  </a>
)

/** the close: a dark band, words left and a real piece right */
export function Close({ title, rest, children, piece }: { title: string; rest: string; children: ReactNode; piece: ReactNode }) {
  return (
    <Dark>
      <div className="grid items-center gap-12 px-6 py-20 sm:px-10 lg:grid-cols-[1fr_auto]">
        <div>
          <h2 className="max-w-[560px] text-[34px] leading-[1.12] font-medium tracking-[-0.03em] text-balance">
            {title} <span className="text-[oklch(1_0_0/0.45)]">{rest}</span>
          </h2>
          <div className="mt-8 flex flex-wrap gap-2">{children}</div>
        </div>
        {piece}
      </div>
    </Dark>
  )
}

function Shutdown() {
  const t = useLeft(SHUTDOWN)
  return (
    <Railed
      hero={
        <Hero
          kicker={`Firebase Dynamic Links status · read ${CHECKS[0].date}`}
          title={t.past ? 'Firebase Dynamic Links has shut down.' : 'Firebase Dynamic Links shuts down on 11 January 2027.'}
          rest="Every link on page.link and on custom domains answers 404, and apps stop getting the screen they were sent to."
        >
          <div className="flex flex-wrap gap-2">
            <Btn href="/switch/firebase-dynamic-links">Switch in ten minutes</Btn>
            <Btn href={FAQ} kind="line">
              Google&apos;s FAQ
            </Btn>
          </div>
        </Hero>
      }
      top={<CountRow />}
      side={[
        ['board', 'What stops'],
        ['endings', 'One tap, two endings'],
        ['date', 'The date'],
        ['save', 'What can be saved'],
      ]}
    >
      <Row id="board" title="What stops, part by part." rest="One bar per day. Hover a day to see what Google says happens to each part.">
        <Board />
      </Row>
      <Row id="endings" title="One tap, two endings." rest="The same tap in the same chat, a day after the shutdown.">
        <Endings />
      </Row>
      <Row id="date" title="The date has moved before." rest={<>Older Google pages and most guides still say 25 August 2025, and some vendors say links already fail, without a source. We quote the <a href={FAQ} rel="noopener" target="_blank">live FAQ</a> and the day we read it.</>}>
        <History />
        <Checks />
      </Row>
      <Row id="save" title="What can be saved." rest="Straight answers, so you can plan the week.">
        <Cells>
          <Cell lead="What you can save." rest="Most of it, if you move before the 11th.">
            <Art k="satellite" className="absolute top-8 right-8 hidden h-[56px] w-[72px] xl:block" pitch={2} />
            <SaveList items={SAVE.can} can />
          </Cell>
          <Cell lead="What nobody can save." rest="Not us, not anyone. Plan around these." className="bg-[var(--neutral-2)]">
            <Art k="broken" className="absolute top-8 right-8 hidden h-[56px] w-[72px] xl:block" pitch={2} />
            <SaveList items={SAVE.cant} can={false} />
          </Cell>
        </Cells>
      </Row>
      <Close title="Move before the 11th," rest="in about ten minutes. Same method names, the same REST body, your export in one go." piece={<ImportStrip dark />}>
        <Btn href="/switch/firebase-dynamic-links" kind="white">
          See how to switch
        </Btn>
        <Ghost href={SIGNUP}>Start free</Ghost>
      </Close>
    </Railed>
  )
}

/* ═════════════════════════════════════════════════════════
 *  2. THE SWITCH PAGE
 * ═════════════════════════════════════════════════════════ */

type Line = [' ' | '-' | '+', string]
const DIFFS: Record<string, { file: string; lines: Line[]; guide: string }> = {
  Flutter: {
    file: 'lib/main.dart',
    guide: '/app-links/flutter',
    lines: [
      ['-', "import 'package:firebase_dynamic_links/firebase_dynamic_links.dart';"],
      ['+', "import 'package:clearlook/clearlook.dart';"],
      [' ', ''],
      ['+', "await Clearlook.init('pk_live_...', const ClearlookOptions(linkDomains: ['go.yourapp.com']));"],
      ['-', 'final first = await FirebaseDynamicLinks.instance.getInitialLink();'],
      ['+', 'final first = await ClearlookLinks.instance.getInitialLink();'],
      ['-', 'if (first != null) router.go(first.link.path);'],
      ['+', 'if (first != null) router.go(first.path);'],
      ['-', 'FirebaseDynamicLinks.instance.onLink.listen((l) => router.go(l.link.path));'],
      ['+', 'ClearlookLinks.instance.onLink.listen((l) => router.go(l.path));'],
    ],
  },
  'React Native': {
    file: 'App.tsx',
    guide: '/app-links/react-native',
    lines: [
      ['-', "import dynamicLinks from '@react-native-firebase/dynamic-links'"],
      ['+', "import { Clearlook, ClearlookLinks } from '@clearlookhq/react-native'"],
      [' ', ''],
      ['+', "Clearlook.init('pk_live_...', { linkDomains: ['go.yourapp.com'] })"],
      ['-', 'const first = await dynamicLinks().getInitialLink()'],
      ['+', 'const first = await ClearlookLinks.getInitialLink()'],
      ['-', 'const stop = dynamicLinks().onLink((l) => open(l.url))'],
      ['+', 'const stop = ClearlookLinks.onLink((l) => open(l.path))'],
    ],
  },
  iOS: {
    file: 'App.swift',
    guide: '/app-links/ios',
    lines: [
      ['-', 'import FirebaseDynamicLinks'],
      ['+', 'import Clearlook'],
      [' ', ''],
      ['+', 'Clearlook.start(key: "pk_live_...", options: .init(linkDomains: ["go.yourapp.com"]))'],
      ['-', '.onOpenURL { url in DynamicLinks.dynamicLinks().handleUniversalLink(url) { l, _ in open(l) } }'],
      ['+', '.onOpenURL { url in ClearlookLinks.shared.handle(url) }'],
      ['+', 'let sub = ClearlookLinks.shared.onLink { link in router.go(link.path) }'],
    ],
  },
  Android: {
    file: 'MainActivity.kt',
    guide: '/app-links/android',
    lines: [
      ['-', 'import com.google.firebase.dynamiclinks.ktx.dynamicLinks'],
      ['+', 'import dev.clearlook.Clearlook'],
      [' ', ''],
      ['+', 'Clearlook.init(this, "pk_live_...", ClearlookOptions(linkDomains = listOf("go.yourapp.com")))'],
      ['-', 'Firebase.dynamicLinks.getDynamicLink(intent).addOnSuccessListener { it?.link?.let(::open) }'],
      ['+', 'ClearlookLinks.getInitialLink { link -> link?.let { navigate(it.path) } }'],
      ['+', 'ClearlookLinks.onLink { link -> navigate(link.path) }'],
    ],
  },
  'Your server': {
    file: 'make-link.sh',
    guide: '/deep-links#coming-from-firebase',
    lines: [
      ['-', "curl 'https://firebasedynamiclinks.googleapis.com/v1/shortLinks?key=AIza...' \\"],
      ['+', "curl 'https://app.clearlook.dev/v1/shortLinks?key=sk_live_...' \\"],
      [' ', "  -H 'Content-Type: application/json' \\"],
      [' ', "  -d '{\"longDynamicLink\": \"https://go.yourapp.com/?link=https://yourapp.com/p/42&apn=com.yourapp\"}'"],
    ],
  },
}

function Diff() {
  const names = Object.keys(DIFFS)
  const [pick, setPick] = useState(names[0])
  const d = DIFFS[pick]
  return (
    <div className="w-full min-w-0 overflow-hidden rounded-[10px] bg-[oklch(0.19_0.02_258)] shadow-[0_0_0_1px_oklch(0_0_0/0.3),0_30px_60px_-30px_oklch(0.2_0.08_258/0.6)]">
      <div className="flex items-center gap-1 overflow-x-auto border-b border-[oklch(1_0_0/0.08)] px-2 py-1.5" role="tablist">
        {names.map((n) => (
          <button
            key={n}
            role="tab"
            aria-selected={n === pick}
            onClick={() => setPick(n)}
            className={`h-7 shrink-0 rounded-[5px] px-2.5 text-[12.5px] transition-colors duration-150 ${n === pick ? 'bg-[oklch(1_0_0/0.1)] text-white' : 'text-[oklch(1_0_0/0.5)] hover:text-white'}`}
          >
            {n}
          </button>
        ))}
        <span className="ml-auto shrink-0 pr-2 font-mono text-[11px] text-[oklch(1_0_0/0.4)]">{d.file}</span>
      </div>
      <AnimatePresence mode="wait" initial={false}>
        <motion.pre key={pick} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -4 }} transition={{ duration: 0.2, ease: EASE }} className="overflow-x-auto py-3 font-mono text-[12px] leading-[1.75]">
          {d.lines.map(([k, s], i) => (
            <motion.div
              key={i}
              initial={{ opacity: 0, x: -6 }}
              animate={{ opacity: 1, x: 0 }}
              transition={{ delay: i * 0.035, duration: 0.25, ease: EASE }}
              className={`flex min-w-max pr-6 ${k === '+' ? 'bg-[oklch(0.62_0.15_150/0.12)]' : k === '-' ? 'bg-[oklch(0.62_0.2_25/0.12)]' : ''}`}
            >
              <span className={`w-8 shrink-0 text-center select-none ${k === '+' ? 'text-[oklch(0.75_0.14_150)]' : k === '-' ? 'text-[oklch(0.7_0.17_25)]' : 'text-[oklch(1_0_0/0.2)]'}`}>{k === ' ' ? '' : k === '-' ? '−' : '+'}</span>
              <span className={k === '-' ? 'text-[oklch(1_0_0/0.45)] line-through decoration-[oklch(0.7_0.17_25/0.5)]' : 'text-[oklch(1_0_0/0.85)]'}>{s || ' '}</span>
            </motion.div>
          ))}
        </motion.pre>
      </AnimatePresence>
      <div className="border-t border-[oklch(1_0_0/0.08)] px-4 py-2.5 text-[12.5px] text-[oklch(1_0_0/0.5)]">
        The whole guide:{' '}
        <a href={DOCS + d.guide} className="text-white underline decoration-[oklch(1_0_0/0.3)] underline-offset-[3px]">
          {pick}
        </a>
        . No code at all? <a href={DOCS + '/app-links/flutterflow'} className="text-white underline decoration-[oklch(1_0_0/0.3)] underline-offset-[3px]">FlutterFlow</a>
      </div>
    </div>
  )
}

/* the pieces each step shows: small, real looking parts of the app and of Google's export */

const Field = ({ label, value, note }: { label: string; value: string; note?: string }) => (
  <div className={`flex items-center justify-between gap-4 border-t ${LINE} px-4 py-3 first:border-t-0`}>
    <span className="text-[13px] text-fg-3">{label}</span>
    <span className="flex items-center gap-2 font-mono text-[12.5px] text-fg-1">
      {value}
      {note && <span className="rounded-[4px] bg-[oklch(0.94_0.06_150)] px-1.5 py-0.5 font-sans text-[10.5px] font-medium text-[oklch(0.42_0.12_150)]">{note}</span>}
    </span>
  </div>
)

function Panel({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="w-full max-w-[460px] overflow-hidden rounded-[10px] bg-raised shadow-[0_0_0_1px_var(--neutral-4),0_20px_40px_-24px_oklch(0.3_0.05_258/0.35)]">
      <div className={`border-b ${LINE} bg-[var(--neutral-2)] px-4 py-2.5 text-[13px] font-medium text-fg-1`}>{title}</div>
      {children}
    </div>
  )
}

const STEPS: { t: string; mins: number; lead: string; rest: string; piece: ReactNode }[] = [
  {
    t: 'Add your app',
    mins: 2,
    lead: 'Add your app.',
    rest: 'Sign up, open Links › Apps, enter the package name and bundle ID. You get a free name, or bring your own domain.',
    piece: (
      <Panel title="Links › Apps › Tandem">
        <Field label="Android package" value="com.tandem.shop" />
        <Field label="iOS bundle ID" value="com.tandem.shop" />
        <Field label="Team ID" value="8XK2Q4M7PL" />
        <Field label="Link domain" value="tandem.clearlook.link" note="free" />
      </Panel>
    ),
  },
  {
    t: 'Export from Google',
    mins: 1,
    lead: 'Ask Google for your links.',
    rest: 'In Google Takeout pick Firebase Dynamic Links and tick Advanced options. The file can take up to a day, so ask first.',
    piece: (
      <Panel title="Google Takeout">
        {['Firebase Dynamic Links', 'Advanced options: links made by the SDK and API', 'One CSV file per domain'].map((l) => (
          <div key={l} className={`flex items-center gap-3 border-t ${LINE} px-4 py-3 text-[13.5px] text-fg-1 first:border-t-0`}>
            <span className="grid size-4 place-items-center rounded-[4px] bg-[var(--accent)] text-white">
              <Check size={11} strokeWidth={3} />
            </span>
            {l}
          </div>
        ))}
        <div className={`border-t ${LINE} px-4 py-3 text-[12.5px] text-fg-3`}>Ready within a day, by email</div>
      </Panel>
    ),
  },
  {
    t: 'Rename the calls',
    mins: 4,
    lead: 'Rename the calls.',
    rest: 'Install the SDK and swap the Firebase names for ours. Same shapes: getInitialLink, onLink, createLink. Your server keeps its REST body.',
    piece: <Diff />,
  },
  {
    t: 'Bring your links',
    mins: 1,
    lead: 'Bring your links.',
    rest: 'Drop the export on Import from Firebase. It shows what moves before anything does, and links on your own domain keep their address.',
    piece: <ImportStrip />,
  },
  {
    t: 'Try it on a phone',
    mins: 2,
    lead: 'Try it on a phone.',
    rest: 'Press Test my setup, scan the test link, and the page says Opened the app when it works.',
    piece: (
      <Panel title="Test my setup">
        {[
          ['Android trusts tandem.clearlook.link', 'verified'],
          ['iPhone trusts tandem.clearlook.link', 'verified'],
          ['Test link tapped on an Android phone', 'Opened the app'],
          ['Test link tapped on an iPhone', 'Opened the app'],
        ].map(([l, v]) => (
          <div key={l} className={`flex items-center justify-between gap-4 border-t ${LINE} px-4 py-3 text-[13px] first:border-t-0`}>
            <span className="text-fg-2">{l}</span>
            <span className="flex shrink-0 items-center gap-1.5 font-medium text-[oklch(0.45_0.12_150)]">
              <i className="size-1.5 rounded-full" style={{ background: GREEN }} />
              {v}
            </span>
          </div>
        ))}
      </Panel>
    ),
  },
]

function Steps() {
  const [at, setAt] = useState(0)
  const s = STEPS[at]
  const done = STEPS.slice(0, at + 1).reduce((n, x) => n + x.mins, 0)
  return (
    <>
      <Tabs items={STEPS.map((x) => x.t)} at={at} onPick={setAt} />
      <div className={`grid border-t ${LINE} lg:grid-cols-[minmax(0,380px)_1fr]`}>
        <div className="flex flex-col justify-between gap-10 px-6 py-10 sm:px-10">
          <AnimatePresence mode="wait" initial={false}>
            <motion.p key={at} initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -6 }} transition={{ duration: 0.25, ease: EASE }} className="text-[17px] leading-[1.55]">
              <span className="font-medium text-fg-1">{s.lead}</span> <span className="text-fg-3">{s.rest}</span>
            </motion.p>
          </AnimatePresence>
          <div>
            <DotNumber value={done} digits={2} pitch={7} on="var(--fg-1)" off="var(--neutral-3)" />
            <p className="mt-3 font-mono text-[11.5px] tracking-[0.08em] text-fg-4 uppercase">Minutes in, of {STEPS.reduce((n, x) => n + x.mins, 0)}</p>
          </div>
        </div>
        <div className={`relative flex min-h-[440px] min-w-0 items-center justify-center bg-[var(--neutral-2)] bg-[radial-gradient(var(--neutral-4)_1px,transparent_1.2px)] bg-[length:16px_16px] px-6 py-12 sm:px-10 lg:border-l ${LINE} max-lg:border-t`}>
          <AnimatePresence mode="wait" initial={false}>
            <motion.div key={at} initial={{ opacity: 0, y: 10, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, y: -6 }} transition={{ duration: 0.3, ease: EASE }} className="flex w-full min-w-0 justify-center">
              {s.piece}
            </motion.div>
          </AnimatePresence>
        </div>
      </div>
    </>
  )
}

function Which() {
  const cards = [
    { from: 'yourapp.page.link/spring', to: 'yourapp.clearlook.link/spring', lead: 'Your links are on page.link.', rest: 'Google keeps that name, so those addresses end. Your links come over with a new address and the same path, and anything you share from today on works for good.', same: false },
    { from: 'go.yourapp.com/spring', to: 'go.yourapp.com/spring', lead: 'Your links are on your own domain.', rest: 'Point the domain at Clearlook and every link keeps its exact address. Printed QR codes, emails and posts keep working, and so do apps already installed.', same: true },
  ]
  return (
    <Cells>
      {cards.map((c) => (
        <Cell key={c.lead} lead={c.lead} rest={c.rest}>
          <div className="mt-8 overflow-hidden rounded-[8px] font-mono text-[13px] shadow-[0_0_0_1px_var(--neutral-4)]">
            <div className={`flex items-center gap-3 border-b ${LINE} bg-[var(--neutral-2)] px-4 py-3 text-fg-3`}>
              <span className="w-12 shrink-0 text-[10.5px] tracking-[0.08em] text-fg-4 uppercase">Before</span>
              <span className={`truncate ${c.same ? '' : 'line-through decoration-fg-4'}`}>{c.from}</span>
            </div>
            <div className="flex items-center gap-3 bg-raised px-4 py-3 text-fg-1">
              <span className="w-12 shrink-0 text-[10.5px] tracking-[0.08em] text-fg-4 uppercase">After</span>
              <span className="truncate">{c.to}</span>
              {c.same && <span className="ml-auto rounded-[4px] bg-[oklch(0.94_0.06_150)] px-1.5 py-0.5 font-sans text-[11px] font-medium text-[oklch(0.42_0.12_150)]">same</span>}
            </div>
          </div>
        </Cell>
      ))}
    </Cells>
  )
}

const PLEDGE =
  'If we ever shut down or change the hosted link service in a way that could break your links, we’ll tell you at least 12 months ahead by email and in your dashboard. Every link keeps working for that whole time, and you get a one-click export and a guide to run it on your own server. Because Clearlook is open source, links on your own domain can keep working on your own server for good.'

const PROMPT = 'Replace Firebase Dynamic Links in this app with Clearlook: follow https://docs.clearlook.dev/deep-links. Keep the same screens for the same links, show me the diff, and leave Firebase Auth email links alone.'

/** the hero's address box, after MindCloud's prompt box: the old address rewrites itself into ours */
function AddressBox() {
  return (
    <div className="w-full max-w-[560px] rounded-[12px] bg-raised p-1.5 shadow-[0_0_0_1px_var(--neutral-4),0_24px_50px_-28px_oklch(0.35_0.1_258/0.5)]">
      <div className={`flex items-center justify-between gap-3 rounded-[8px] border ${LINE} bg-[var(--neutral-1)] px-4 py-3.5 text-[14px] text-fg-1 sm:text-[17px]`}>
        <Morph from="tandem.page.link/spring" to="tandem.clearlook.link/spring" />
        <span className="grid size-8 shrink-0 place-items-center rounded-full bg-[var(--accent)] text-white">
          <ArrowRight size={15} />
        </span>
      </div>
    </div>
  )
}

function Switch() {
  const t = useLeft(SHUTDOWN)
  return (
    <Railed
      hero={
        <Hero
          kicker={
            <a href="/firebase-dynamic-links-shutdown" className="inline-flex items-center gap-2 hover:text-fg-1">
              <span className="size-1.5 rounded-full" style={{ background: RED }} />
              {t.past ? 'Firebase Dynamic Links has shut down' : `${t.d} days until Firebase Dynamic Links shuts down`}
            </a>
          }
          title="Switch from Firebase Dynamic Links."
          rest="Keep every app link working, in about ten minutes. Free, unlimited links, open source."
        >
          <AddressBox />
          <div className="mt-8 flex flex-wrap gap-2">
            <Btn href={SIGNUP}>Start free</Btn>
            <Btn href={DOCS + '/app-links/flutter'} kind="line">
              Read the Flutter guide
            </Btn>
          </div>
        </Hero>
      }
      top={<Steps />}
      side={[
        ['which', 'Which links you have'],
        ['agent', 'Let your agent do it'],
        ['promise', 'Our promise'],
      ]}
    >
      <Row id="which" title="First, which links do you have?" rest="It depends on where your links live today. Here is exactly what happens to each.">
        <Which />
      </Row>
      <Row id="agent" title="Or let your coding agent do it." rest="Paste this into Claude Code, Cursor or any coding agent. With our MCP tools it can import your links and test them too, asking you first.">
        <Cells>
          <Cell lead="One prompt." rest="It reads the guide, changes the code and shows you the diff.">
            <div className={`mt-8 rounded-[8px] border ${LINE} bg-[var(--neutral-2)] p-4`}>
              <p className="font-mono text-[12.5px] leading-[1.7] text-fg-1">{PROMPT}</p>
              <div className="mt-3 flex justify-end">
                <CopyLine text={PROMPT} label="Copy prompt" />
              </div>
            </div>
          </Cell>
          <Cell lead="Every action has a tool." rest="Importing your export, making links and checking the setup are MCP tools, so an agent can finish the move.">
            <div className="mt-8 flex flex-col gap-2 font-mono text-[12.5px]">
              {[
                ['import_links', '1,284 links'],
                ['create_deep_link', 'tandem.clearlook.link/~a1b2'],
                ['test_link_setup', 'Android and iPhone trust it'],
                ['explain_link', 'where each phone goes'],
              ].map(([x, v]) => (
                <div key={x} className={`flex items-center gap-3 rounded-[6px] border ${LINE} bg-raised px-3 py-2.5`}>
                  <Check size={13} className="shrink-0 text-[oklch(0.5_0.13_150)]" strokeWidth={2.5} />
                  <span className="text-fg-1">{x}</span>
                  <span className="ml-auto truncate text-fg-4">{v}</span>
                </div>
              ))}
            </div>
          </Cell>
        </Cells>
      </Row>
      <Dark id="promise">
        <div className="grid items-center gap-12 px-6 py-20 sm:px-10 lg:grid-cols-[1fr_200px]">
          <div>
            <p className="font-mono text-[12px] tracking-[0.1em] text-[oklch(1_0_0/0.45)] uppercase">Our promise</p>
            <p className="mt-6 text-[21px] leading-[1.5] tracking-[-0.01em] text-pretty text-[oklch(1_0_0/0.9)] sm:text-[24px]">“{PLEDGE}”</p>
            <div className="mt-10 flex flex-wrap gap-2">
              <Btn href={SIGNUP} kind="white">
                Start before the 11th
              </Btn>
              <Ghost href="/compare/deep-links">Compare prices</Ghost>
            </div>
          </div>
          <div className="flex flex-col items-start gap-3 lg:items-center">
            <DotNumber value={12} digits={2} pitch={14} on="oklch(0.86 0.1 245)" off="oklch(1 0 0 / 0.07)" />
            <span className="font-mono text-[11px] tracking-[0.12em] text-[oklch(1_0_0/0.45)] uppercase">months notice, at least</span>
          </div>
        </div>
      </Dark>
    </Railed>
  )
}

/* the address picks the page */
const path = location.pathname.replace(/\/+$/, '')
const page = path === '/switch/firebase-dynamic-links' ? <Switch /> : path === '/compare/deep-links' ? <DealCompare /> : path === '/link-doctor' ? <Doctor /> : <Shutdown />
document.title =
  path === '/switch/firebase-dynamic-links'
    ? 'Switch from Firebase Dynamic Links · Clearlook'
    : path === '/compare/deep-links'
      ? 'Firebase Dynamic Links alternatives compared · Clearlook'
      : path === '/link-doctor'
        ? 'Free link doctor · Clearlook'
        : 'Firebase Dynamic Links shutdown status · Clearlook'

createRoot(document.getElementById('root')!).render(
  <MotionConfig reducedMotion="user">
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      {page}
      <Footer />
    </div>
  </MotionConfig>,
)
