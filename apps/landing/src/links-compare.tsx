import { useState } from 'react'
import { motion } from 'motion/react'
import { EASE } from './parts'
import { DotNumber } from './links-parts'
import { Btn, Cell, Cells, Dark, Hero, LINE, Railed, Row, Ticks } from './links-kit'

/* clearlook.dev/compare/deep-links: what it costs to open the right screen after an install, on
 * your own domain, at each Firebase Dynamic Links replacement, laid out like a pricing page
 * (Laravel Cloud's columns and calculator, ClickUp's dark featured plan). Read from each vendor's
 * own pricing page on PRICES_CHECKED; anything a page didn't say is left as unsaid, never guessed.
 * Adjust's page refused us, so it is left out until read by hand. */

export const PRICES_CHECKED = '16 December 2026'

type Mark = 'yes' | 'no' | 'part' | 'unsaid'

type Vendor = {
  name: string
  /** monthly price of the cheapest plan with deferred deep links on your own domain; null = no public price */
  own: number | null
  /** the same, when their subdomain is fine */
  theirs: number | null
  unit: string
  note: string
  self: Mark
  url: string
  us?: boolean
}

const VENDORS: Vendor[] = [
  { name: 'Clearlook', own: 0, theirs: 0, unit: 'Unlimited links', note: 'Fair use on our server is 250,000 taps a month per project. Self-host for no limit.', self: 'yes', url: '/pricing', us: true },
  { name: 'ChottuLink', own: 0, theirs: 0, unit: 'Free to 25K monthly users', note: 'Then $19 a month to 100K users.', self: 'unsaid', url: 'https://www.chottulink.com/pricing.html' },
  { name: 'Linkrunner', own: 0, theirs: 0, unit: 'Free to 25K installs a month', note: 'Then $0.012 per attributed install.', self: 'part', url: 'https://linkrunner.io/pricing' },
  { name: 'Flinku', own: 12, theirs: 0, unit: 'Free to 10K clicks a month', note: 'Your own domain from Indie, $12 a month.', self: 'no', url: 'https://flinku.dev/pricing' },
  { name: 'Smler', own: 19, theirs: 0, unit: 'Free to 25K installs a month', note: 'Your own domain from Builder, $19 a month.', self: 'unsaid', url: 'https://app.smler.io/pricing' },
  { name: 'Dub', own: 30, theirs: 30, unit: 'Deep links from Pro', note: '$27 a month billed yearly. Deferred linking not stated on the page.', self: 'yes', url: 'https://dub.co/pricing' },
  { name: 'Airbridge', own: 40, theirs: 40, unit: 'Core, from $40 a month', note: 'Plus $0.0001 per data point. 14 day trial.', self: 'no', url: 'https://www.airbridge.io/pricing' },
  { name: 'Bitly', own: 199, theirs: 199, unit: 'Mobile deep links from Premium', note: 'Deferred linking not stated on the page.', self: 'no', url: 'https://bitly.com/pages/pricing' },
  { name: 'AppsFlyer', own: null, theirs: null, unit: 'Deferred deep links from Standard', note: 'Custom price, request a demo. The free plan leaves them out.', self: 'no', url: 'https://www.appsflyer.com/pricing/deep-linking/' },
  { name: 'Branch', own: null, theirs: null, unit: 'No prices published', note: 'A free trial on Basics, then request a demo.', self: 'no', url: 'https://www.branch.io/pricing/' },
]

/* ── the plan columns: us, featured dark, then the three other free tiers ── */

const PLANS: { name: string; badge: string; price: string; per: string; cta: [string, string]; ticks: string[]; featured?: boolean }[] = [
  {
    name: 'Clearlook',
    badge: 'Open source',
    price: '$0',
    per: 'per month, unlimited links',
    cta: ['Start free', 'https://app.clearlook.dev/signup'],
    featured: true,
    ticks: ['Opens the right screen after an install', 'Your own domain, or yourapp.clearlook.link', 'Imports your Google export', 'Firebase method names and REST calls', 'Run it on your own server, no limits', '250,000 taps a month on ours'],
  },
  {
    name: 'ChottuLink',
    badge: 'Free tier',
    price: '$0',
    per: 'to 25K monthly users',
    cta: ['Their pricing', 'https://www.chottulink.com/pricing.html'],
    ticks: ['Opens the right screen after an install', 'Your own domain', 'Unlimited links and clicks', 'Then $19 a month to 100K users'],
  },
  {
    name: 'Linkrunner',
    badge: 'Free tier',
    price: '$0',
    per: 'to 25K installs a month',
    cta: ['Their pricing', 'https://linkrunner.io/pricing'],
    ticks: ['Opens the right screen after an install', 'Your own domain', 'Install attribution', 'Then $0.012 per attributed install'],
  },
  {
    name: 'Smler',
    badge: 'Free tier',
    price: '$0',
    per: 'to 25K installs a month',
    cta: ['Their pricing', 'https://app.smler.io/pricing'],
    ticks: ['Opens the right screen after an install', 'Their smler.link name only', 'Your own domain from $19 a month', 'Then $1.50 per 1K installs past the plan'],
  },
]

function Plans() {
  return (
    <div className={`grid border-t ${LINE} md:grid-cols-2 xl:grid-cols-4`}>
      {PLANS.map((p, i) => (
        <div key={p.name} className={`flex flex-col p-3 ${i > 0 ? `max-md:border-t ${LINE}` : ''} ${i % 2 ? `md:border-l ${LINE}` : ''} ${i === 2 ? `md:max-xl:border-t xl:border-l ${LINE}` : ''} ${i === 3 ? `md:max-xl:border-t ${LINE}` : ''}`}>
          <div className={`flex flex-1 flex-col rounded-[10px] px-5 pt-6 pb-7 ${p.featured ? 'bg-[oklch(0.19_0.02_258)] text-white shadow-[0_24px_50px_-24px_oklch(0.2_0.06_258/0.7)]' : ''}`}>
            <div className="flex items-center justify-between gap-2">
              <span className="text-[18px] font-medium">{p.name}</span>
              <span className={`rounded-[4px] px-1.5 py-0.5 text-[11.5px] ${p.featured ? 'bg-[oklch(1_0_0/0.12)] text-white' : 'bg-[var(--neutral-3)] text-fg-2'}`}>{p.badge}</span>
            </div>
            <div className="mt-6 flex h-[49px] items-end">
              {p.featured ? (
                <span className="flex items-end gap-2">
                  <span className="text-[28px] leading-none font-medium text-[oklch(1_0_0/0.6)]">$</span>
                  <DotNumber value={0} digits={1} pitch={7} on="oklch(0.86 0.1 245)" off="oklch(1 0 0 / 0.08)" />
                </span>
              ) : (
                <span className="text-[40px] leading-none font-medium tracking-[-0.03em] text-fg-1">{p.price}</span>
              )}
            </div>
            <p className={`mt-3 text-[14px] ${p.featured ? 'text-[oklch(1_0_0/0.6)]' : 'text-fg-3'}`}>{p.per}</p>
            <div className="mt-6 [&>*]:w-full [&>*]:justify-center">
              <Btn href={p.cta[1]} kind={p.featured ? 'white' : 'line'}>
                {p.cta[0]}
              </Btn>
            </div>
            <div className="mt-7">
              <Ticks items={p.ticks} tone={p.featured ? 'white' : 'fg'} />
            </div>
          </div>
        </div>
      ))}
    </div>
  )
}

/* ── the calculator: your setup on the left, the month's price at each on the right ── */

const MAX = 199
// a square root scale, so $12 and $40 still read as different bars next to $199
const width = (v: number) => (v === 0 ? 0 : 6 + 94 * Math.sqrt(v / MAX))

function Toggle({ on, set, label, sub }: { on: boolean; set: (v: boolean) => void; label: string; sub: string }) {
  return (
    <button onClick={() => set(!on)} role="switch" aria-checked={on} className={`flex w-full items-start gap-4 border-t ${LINE} py-5 text-left first:border-t-0`}>
      <span className={`relative mt-0.5 h-6 w-10 shrink-0 rounded-full transition-colors duration-200 ${on ? 'bg-[oklch(0.2_0.02_258)]' : 'bg-[var(--neutral-5)]'}`}>
        <span className={`absolute top-0.5 left-0.5 size-5 rounded-full bg-white shadow-sm transition-transform duration-200 ${on ? 'translate-x-4' : ''}`} />
      </span>
      <span>
        <span className="block text-[15px] font-medium text-fg-1">{label}</span>
        <span className="mt-0.5 block text-[14px] leading-[1.5] text-fg-3">{sub}</span>
      </span>
    </button>
  )
}

function Calculator() {
  const [own, setOwn] = useState(true)
  const [self, setSelf] = useState(false)
  const fits = (v: Vendor) => !self || v.self === 'yes'
  const price = (v: Vendor) => (own ? v.own : v.theirs)
  const rows = [...VENDORS].sort((a, b) => (a.us ? -1 : b.us ? 1 : Number(fits(b)) - Number(fits(a)) || (price(a) ?? 1e9) - (price(b) ?? 1e9)))
  const best = rows.filter((v) => fits(v) && price(v) === 0).map((v) => v.name)
  return (
    <div className="grid lg:grid-cols-[minmax(0,340px)_1fr]">
      <div className={`flex flex-col justify-between gap-10 px-6 py-8 sm:px-10 lg:border-r ${LINE} max-lg:border-b`}>
        <div>
          <p className="font-mono text-[11.5px] tracking-[0.08em] text-fg-4 uppercase">Your setup</p>
          <div className="mt-3">
            <Toggle on={own} set={setOwn} label="On my own domain" sub="Like go.yourapp.com, so links keep your name." />
            <Toggle on={self} set={setSelf} label="On my own server" sub="You run it, so no one can shut it down on you." />
          </div>
        </div>
        <div>
          <p className="font-mono text-[11.5px] tracking-[0.08em] text-fg-4 uppercase">Free for this setup</p>
          <p className="mt-3 text-[22px] leading-[1.3] font-medium tracking-[-0.02em] text-fg-1">{best.join(', ')}</p>
        </div>
      </div>
      <ul className="min-w-0 px-6 py-4 sm:px-10">
        {rows.map((v) => {
          const p = price(v)
          const ok = fits(v)
          return (
            <motion.li layout transition={{ duration: 0.45, ease: EASE }} key={v.name} className={`grid items-center gap-x-5 gap-y-1 border-t ${LINE} py-3 first:border-t-0 md:grid-cols-[110px_1fr_190px] ${ok ? '' : 'opacity-40'}`}>
              <span className={`text-[14.5px] font-medium ${v.us ? 'text-[var(--accent)]' : 'text-fg-1'}`}>{v.name}</span>
              <span className="relative flex h-7 items-center">
                {!ok ? (
                  <span className="text-[13px] text-fg-3">{v.self === 'part' ? 'Enterprise plan only' : v.self === 'unsaid' ? 'Not offered on their pages' : 'Not offered'}</span>
                ) : p === null ? (
                  <span className="flex h-full w-full items-center rounded-[4px] bg-[repeating-linear-gradient(135deg,var(--neutral-3)_0_6px,transparent_6px_12px)] px-3 text-[13px] text-fg-3">Ask sales</span>
                ) : p === 0 ? (
                  <span className="flex items-center gap-2 text-[14px] font-medium text-[oklch(0.5_0.13_150)]">
                    <span className="size-2 rounded-full bg-[oklch(0.62_0.15_150)]" />
                    Free
                  </span>
                ) : (
                  <motion.span
                    className="flex h-full items-center justify-end rounded-[4px] bg-[oklch(0.2_0.02_258)] pr-2.5 text-[12.5px] font-medium text-white tabular-nums"
                    animate={{ width: `${width(p)}%` }}
                    initial={false}
                    transition={{ duration: 0.5, ease: EASE }}
                  >
                    ${p}
                  </motion.span>
                )}
              </span>
              <span className="text-[12.5px] leading-[1.45] text-fg-3">
                <span className="text-fg-2">{v.unit}.</span> {v.note}
              </span>
            </motion.li>
          )
        })}
      </ul>
    </div>
  )
}

/* ── side by side ── */

const FEATS: [string, Record<string, [Mark, string?]>][] = [
  ['Deferred deep links free', { Clearlook: ['yes', 'iPhone: opt in'], ChottuLink: ['yes'], Linkrunner: ['yes'], Smler: ['yes'], Dub: ['no', 'from $30'], Branch: ['unsaid'] }],
  ['Your own domain free', { Clearlook: ['yes'], ChottuLink: ['yes'], Linkrunner: ['yes'], Smler: ['no', 'from $19'], Dub: ['yes'], Branch: ['unsaid'] }],
  ['Run it on your own server', { Clearlook: ['yes'], ChottuLink: ['unsaid'], Linkrunner: ['part', 'Enterprise'], Smler: ['unsaid'], Dub: ['yes'], Branch: ['no'] }],
  ['Imports your Google export', { Clearlook: ['yes'], ChottuLink: ['unsaid'], Linkrunner: ['unsaid'], Smler: ['unsaid'], Dub: ['part', 'CSV, by guide'], Branch: ['part', 'by guide'] }],
  ['Firebase SDK names and REST calls', { Clearlook: ['yes'], ChottuLink: ['unsaid'], Linkrunner: ['unsaid'], Smler: ['unsaid'], Dub: ['no'], Branch: ['no'] }],
  ['Campaign links (UTM, App Store tags)', { Clearlook: ['yes'], ChottuLink: ['unsaid'], Linkrunner: ['yes'], Smler: ['unsaid'], Dub: ['yes', 'UTM'], Branch: ['yes'] }],
  ['Paid ad attribution (Meta, Google, SKAN)', { Clearlook: ['no', 'planned'], ChottuLink: ['unsaid'], Linkrunner: ['yes'], Smler: ['unsaid'], Dub: ['no'], Branch: ['yes'] }],
]
const COLS = ['Clearlook', 'ChottuLink', 'Linkrunner', 'Smler', 'Dub', 'Branch']

function Dot({ c }: { c: Mark }) {
  const s = { yes: 'bg-[oklch(0.62_0.15_150)]', part: 'bg-[oklch(0.75_0.14_80)]', no: 'bg-[var(--neutral-5)]', unsaid: 'bg-transparent shadow-[inset_0_0_0_1.5px_var(--neutral-5)]' }[c]
  return <span aria-label={{ yes: 'Yes', part: 'Partly', no: 'No', unsaid: 'Not stated' }[c]} className={`inline-block size-2.5 rounded-full ${s}`} />
}

function Table() {
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[760px] table-fixed border-collapse text-[14px]">
        <colgroup>
          <col className="w-[240px]" />
          {COLS.map((c) => (
            <col key={c} />
          ))}
        </colgroup>
        <thead>
          <tr className={`border-b ${LINE}`}>
            <th className="px-6 py-4 text-left font-mono text-[11px] font-normal tracking-[0.08em] text-fg-4 uppercase sm:px-10">Feature</th>
            {COLS.map((c) => (
              <th key={c} className={`border-l ${LINE} px-3 py-4 text-center font-medium ${c === 'Clearlook' ? 'bg-[oklch(0.19_0.02_258)] text-white' : 'text-fg-2'}`}>
                {c}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {FEATS.map(([label, row]) => (
            <tr key={label} className={`border-b ${LINE}`}>
              <td className="px-6 py-4 text-fg-1 sm:px-10">{label}</td>
              {COLS.map((c) => {
                const [v, n] = row[c] ?? ['unsaid']
                return (
                  <td key={c} className={`border-l ${LINE} px-3 py-4 text-center ${c === 'Clearlook' ? 'bg-[oklch(0.97_0.015_255)]' : ''}`}>
                    <span className="flex flex-col items-center gap-1">
                      <Dot c={v} />
                      {n && <span className="text-[11.5px] leading-[1.3] text-fg-4">{n}</span>}
                    </span>
                  </td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
      <div className="flex flex-wrap gap-5 px-6 py-4 text-[12px] text-fg-3 sm:px-10">
        {(['yes', 'part', 'no', 'unsaid'] as Mark[]).map((c) => (
          <span key={c} className="flex items-center gap-1.5">
            <Dot c={c} />
            {{ yes: 'Yes', part: 'Partly', no: 'No', unsaid: 'Not stated on their pages' }[c]}
          </span>
        ))}
      </div>
    </div>
  )
}

const PICKS: [string, string][] = [
  ['Branch or AppsFlyer.', 'You run paid ads and need attribution across ad networks, fraud checks and a sales contact. That is their home ground, not ours.'],
  ['Linkrunner.', 'You need paid ad attribution today, with Meta, Google and SKAN, on a free tier with pay as you go after it.'],
  ['ChottuLink or Smler.', 'You want someone else to run everything, and 25,000 users or installs a month is plenty.'],
  ['Dub.', 'Your links are mostly for marketing on the web, and app opens are a small part of it.'],
]

export function DealCompare() {
  return (
    <Railed
      hero={
        <Hero kicker={`Firebase Dynamic Links alternatives · prices read ${PRICES_CHECKED}`} title="What app links cost after Firebase." rest="Firebase gave them away. Here is what each replacement charges for the same job, from each company's own pricing page.">
          <div className="flex flex-wrap gap-2">
            <Btn href="https://app.clearlook.dev/signup">Start free</Btn>
            <Btn href="/switch/firebase-dynamic-links" kind="line">
              How to switch
            </Btn>
          </div>
        </Hero>
      }
      top={<Plans />}
      side={[
        ['cost', 'What it costs you'],
        ['side', 'Side by side'],
        ['else', 'Pick something else'],
        ['sources', 'Sources'],
      ]}
    >
      <Row id="cost" title="What does a setup like yours cost?" rest="Ten replacements, one job: open the right screen after someone installs your app. Flip the switches to match your setup.">
        <Calculator />
      </Row>
      <Row id="side" title="Side by side." rest="An empty ring means their pages don't say, so we don't guess.">
        <Table />
      </Row>
      <Row id="else" title="When to pick something else." rest="Clearlook does app links, installs and analytics. If one of these sounds like you, look there first.">
        <Cells>
          <Cell lead={PICKS[0][0]} rest={PICKS[0][1]} />
          <Cell lead={PICKS[1][0]} rest={PICKS[1][1]} />
        </Cells>
        <div className={`border-t ${LINE}`}>
          <Cells>
            <Cell lead={PICKS[2][0]} rest={PICKS[2][1]} />
            <Cell lead={PICKS[3][0]} rest={PICKS[3][1]} />
          </Cells>
        </div>
      </Row>
      <Row id="sources" title="Sources." rest={<>Every price is from the company&apos;s own pricing page, read on {PRICES_CHECKED}, in US dollars, billed monthly. Adjust&apos;s page would not load for us, so it is left out. If something has changed, tell us at <a href="mailto:hello@clearlook.dev">hello@clearlook.dev</a> and we will fix it.</>}>
        <ul className="grid sm:grid-cols-2 xl:grid-cols-3">
          {VENDORS.filter((v) => !v.us).map((v) => (
            <li key={v.name} className={`flex items-baseline gap-3 border-b ${LINE} px-6 py-3.5 text-[14px] sm:px-10`}>
              <span className="w-24 shrink-0 text-fg-1">{v.name}</span>
              <a href={v.url} rel="nofollow noopener" target="_blank" className="truncate text-fg-3 underline decoration-[var(--neutral-6)] underline-offset-[3px] hover:text-fg-1">
                {v.url.replace(/^https:\/\/(www\.)?/, '')}
              </a>
            </li>
          ))}
        </ul>
      </Row>
      <Dark>
        <div className="grid items-center gap-10 px-6 py-20 sm:px-10 lg:grid-cols-[1fr_auto]">
          <h2 className="max-w-[600px] text-[34px] leading-[1.12] font-medium tracking-[-0.03em] text-balance">
            Moving off Firebase? <span className="text-[oklch(1_0_0/0.45)]">Same method names, your export imported in one go, about ten minutes.</span>
          </h2>
          <div className="flex flex-wrap gap-2">
            <Btn href="/switch/firebase-dynamic-links" kind="white">
              See how to switch
            </Btn>
          </div>
        </div>
      </Dark>
    </Railed>
  )
}
