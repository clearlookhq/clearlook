import { createRoot } from 'react-dom/client'
import type { ReactNode } from 'react'
import { Footer, Nav } from './Home'
import { CHECKED, CLEARLOOK, FEATURES, RIVALS, type Facts, type Feature, type Rival } from './compare-data'
import './landing.css'
import './card'

/* clearlook.dev/compare, /compare/{slug} and /switch/{slug} (Databuddy PRD GR-2): one page per
 * competitor, the same 760 px column as the pricing page. Facts about them are dated and linked;
 * "Pick them instead if" says plainly when they are the better fit. */

const LINK = '[&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-6)] [&_a]:underline-offset-[3px]'

const H2 = ({ children, id }: { children: ReactNode; id?: string }) => (
  <h2 id={id} className="mt-14 scroll-mt-28 text-[22px] leading-[1.3] tracking-[-0.015em] text-fg-1">
    {children}
  </h2>
)

function Shell({ title, kicker, children }: { title: string; kicker: string; children: ReactNode }) {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance sm:text-[60px]">{title}</h1>
        <p className="mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">{kicker}</p>
        <div className={`mt-6 text-[17px] leading-[1.75] text-pretty text-fg-2 ${LINK} [&_p]:mt-5`}>{children}</div>
      </main>
      <Footer />
    </div>
  )
}

const ROWS: [keyof Omit<Facts, 'features'>, string][] = [
  ['start', 'To start'],
  ['over', 'Past a limit'],
  ['kept', 'Data kept'],
  ['selfHost', 'Self-host'],
  ['cookies', 'Cookies'],
  ['where', 'Where data lives'],
]

/** two columns of facts, labelled on the left; on a phone each row stacks */
function Glance({ r }: { r: Rival }) {
  return (
    <div className="mt-6 border-y border-[var(--neutral-4)]">
      <div className="hidden grid-cols-[150px_1fr_1fr] gap-6 border-b border-[var(--neutral-4)] py-3 text-[14px] font-medium text-fg-3 sm:grid">
        <span />
        <span>Clearlook</span>
        <span>{r.name}</span>
      </div>
      {ROWS.map(([k, label]) => (
        <div key={k} className="grid gap-2 border-b border-[var(--neutral-4)] py-3.5 last:border-b-0 sm:grid-cols-[150px_1fr_1fr] sm:gap-6">
          <span className="text-[15px] font-medium text-fg-1">{label}</span>
          <span className="text-[15px] leading-[1.6] text-fg-2">
            <span className="mr-1.5 text-fg-4 sm:hidden">Clearlook:</span>
            {CLEARLOOK[k]}
          </span>
          <span className="text-[15px] leading-[1.6] text-fg-2">
            <span className="mr-1.5 text-fg-4 sm:hidden">{r.name}:</span>
            {r.facts[k]}
          </span>
        </div>
      ))}
    </div>
  )
}

function Mark({ f }: { f: Feature }) {
  const word = { yes: 'Yes', no: 'No', part: 'Partly' }[f.mark]
  const tone = { yes: 'text-fg-1', no: 'text-fg-4', part: 'text-fg-2' }[f.mark]
  const dot = { yes: 'bg-[oklch(0.62_0.15_150)]', no: 'bg-[var(--neutral-5)]', part: 'bg-[oklch(0.75_0.14_80)]' }[f.mark]
  return (
    <span className={`flex items-baseline gap-2 text-[15px] ${tone}`}>
      <span aria-hidden className={`size-2 shrink-0 translate-y-[-1px] rounded-full ${dot}`} />
      <span>
        {word}
        {f.note && <span className="text-fg-4">, {f.note}</span>}
      </span>
    </span>
  )
}

function Features({ r }: { r: Rival }) {
  return (
    <div className="mt-6 border-y border-[var(--neutral-4)]">
      <div className="grid grid-cols-[1.1fr_1fr_1fr] gap-4 border-b border-[var(--neutral-4)] py-3 text-[14px] font-medium text-fg-3">
        <span />
        <span>Clearlook</span>
        <span>{r.name}</span>
      </div>
      {FEATURES.map(([id, label]) => (
        <div key={id} className="grid grid-cols-[1.1fr_1fr_1fr] gap-4 border-b border-[var(--neutral-4)] py-3 last:border-b-0">
          <span className="text-[15px] text-fg-1">{label}</span>
          <Mark f={CLEARLOOK.features[id]} />
          <Mark f={r.facts.features[id]} />
        </div>
      ))}
    </div>
  )
}

function Picks({ title, items, tone }: { title: string; items: string[]; tone: 'them' | 'us' }) {
  return (
    <div className={`rounded-[16px] p-5 ${tone === 'them' ? 'bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-4)]' : 'bg-raised shadow-[0_0_0_1px_var(--neutral-4),0_6px_20px_oklch(0_0_0/0.04)]'}`}>
      <div className="text-[15px] font-medium text-fg-1">{title}</div>
      <ul className="mt-3 flex flex-col gap-2">
        {items.map((x) => (
          <li key={x} className="flex gap-2.5 text-[15px] leading-[1.6] text-fg-2">
            <span aria-hidden className="mt-[9px] size-1.5 shrink-0 rounded-full bg-fg-4" />
            {x}
          </li>
        ))}
      </ul>
    </div>
  )
}

function Sources({ r }: { r: Rival }) {
  return (
    <>
      <H2 id="sources">Sources</H2>
      <p>
        Every fact about {r.name} on this page comes from its own pages, read on {CHECKED}. We check them every month. If something has changed, tell us at <a href="mailto:hello@clearlook.dev">hello@clearlook.dev</a> and we will fix it.
      </p>
      <ul className="mt-4 flex flex-col gap-1.5 text-[15px]">
        {r.sources.map((s) => (
          <li key={s.url} className="flex flex-wrap gap-x-2">
            <a href={s.url} rel="nofollow noopener" target="_blank" className="break-all">
              {s.url.replace(/^https:\/\/(www\.)?/, '')}
            </a>
            <span className="text-fg-4">{s.what}</span>
          </li>
        ))}
      </ul>
    </>
  )
}

function Compare({ r }: { r: Rival }) {
  return (
    <Shell title={`Clearlook vs ${r.name}`} kicker={`Checked ${CHECKED}, sources below`}>
      <p>
        {r.name}: {r.short.charAt(0).toLowerCase() + r.short.slice(1)} Clearlook: free web and product analytics with replays, errors, uptime, flags, experiments and revenue by source, on our server, your Cloudflare or your own server. Here is how they differ, and when {r.name} is the better choice.
      </p>
      <H2>At a glance</H2>
      <Glance r={r} />
      <H2>What each one does</H2>
      <Features r={r} />
      <H2>Which to pick</H2>
      <div className="mt-6 grid gap-3 sm:grid-cols-2">
        <Picks tone="them" title={`Pick ${r.name} instead if`} items={r.insteadIf} />
        <Picks tone="us" title="Pick Clearlook if" items={r.clearlookIf} />
      </div>
      <p>
        Moving over? <a href={`/switch/${r.slug}`}>Switch from {r.name}</a> takes a few minutes, and you can run both side by side first.
      </p>
      <Sources r={r} />
    </Shell>
  )
}

function Switch({ r }: { r: Rival }) {
  const steps: [string, ReactNode][] = [
    ['Sign up and add your site', <>Make a free account at <a href="https://app.clearlook.dev/signup">app.clearlook.dev</a>, add your site and copy its write key.</>],
    r.switching.keepCode
      ? ['Keep your code, change where it sends', r.switching.keepCode]
      : ['Add the Clearlook script', <>Paste the one line from Settings into your site, next to {r.name}. Both run side by side.</>],
    ['See what you send today', <>In your app&apos;s folder, run <code className="font-mono text-[14px]">platform scan</code>. It reads your code on your machine, lists every {r.name} call and suggests a tracking plan you can apply in one step. See <a href="https://docs.clearlook.dev/scan">the scan guide</a>.</>],
    ['Bring your history', r.switching.history],
    ['Run both for a week', 'Compare the numbers. They will not match exactly, since each tool counts visits and bots its own way, but the shape should.'],
    [`Remove ${r.name}`, `When you are happy, take ${r.name}’s script out. Your Clearlook data stays where it is.`],
  ]
  return (
    <Shell title={`Switch from ${r.name}`} kicker={`To Clearlook, checked ${CHECKED}`}>
      <p>
        Moving from {r.name} to Clearlook is free, and nothing about {r.name} needs to stop until you are sure. Here is how, and what does not come over.
      </p>
      <ol className="mt-8 flex flex-col">
        {steps.map(([t, body], i) => (
          <li key={t} className="grid grid-cols-[32px_1fr] gap-3 border-t border-[var(--neutral-4)] py-5 last:border-b">
            <span className="font-mono text-[14px] text-fg-4">{String(i + 1).padStart(2, '0')}</span>
            <span>
              <span className="block text-[16px] font-medium text-fg-1">{t}</span>
              <span className="mt-1 block text-[16px] leading-[1.65] text-fg-2">{body}</span>
            </span>
          </li>
        ))}
      </ol>
      <H2>What does not come over</H2>
      <ul className="mt-4 flex flex-col gap-2">
        {r.switching.notCarried.map((x) => (
          <li key={x} className="flex gap-2.5 text-[16px] text-fg-2">
            <span aria-hidden className="mt-[10px] size-1.5 shrink-0 rounded-full bg-fg-4" />
            {x}
          </li>
        ))}
      </ul>
      <H2>Or ask your coding agent</H2>
      <p>Paste this into Claude Code, Cursor or any coding agent:</p>
      <pre className="mt-4 overflow-x-auto rounded-[12px] bg-[var(--neutral-2)] p-4 font-mono text-[13px] leading-[1.6] whitespace-pre-wrap text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-4)]">
        {`Switch this app's analytics from ${r.name} to Clearlook: follow https://docs.clearlook.dev/switching. Keep ${r.name} running alongside for now, show me the diff, then check that events arrive in Clearlook.`}
      </pre>
      <p>
        Not sure yet? See <a href={`/compare/${r.slug}`}>Clearlook vs {r.name}</a>, including when {r.name} is the better pick.
      </p>
    </Shell>
  )
}

function Index() {
  return (
    <Shell title="Compare" kicker={`Checked ${CHECKED}`}>
      <p>How Clearlook compares with the tools people usually weigh it against, from each tool&apos;s own pages, with sources and the date we checked. Each page says when the other tool is the better fit.</p>
      <ul className="mt-8 flex flex-col border-t border-[var(--neutral-4)]">
        {RIVALS.map((r) => (
          <li key={r.slug} className="grid gap-1 border-b border-[var(--neutral-4)] py-4 sm:grid-cols-[200px_1fr_auto] sm:items-baseline sm:gap-6">
            <a href={`/compare/${r.slug}`} className="text-[17px] font-medium">Clearlook vs {r.name}</a>
            <span className="text-[15px] text-fg-3">{r.short}</span>
            <a href={`/switch/${r.slug}`} className="text-[15px]">Switch</a>
          </li>
        ))}
      </ul>
    </Shell>
  )
}

// the address picks the page: /compare, /compare/{slug}, /switch/{slug}
const [, kind, slug] = location.pathname.replace(/\/+$/, '').split('/')
const rival = RIVALS.find((x) => x.slug === slug)
const page = rival ? (kind === 'switch' ? <Switch r={rival} /> : <Compare r={rival} />) : <Index />
document.title = rival ? (kind === 'switch' ? `Switch from ${rival.name} · Clearlook` : `Clearlook vs ${rival.name} · Clearlook`) : 'Compare · Clearlook'
createRoot(document.getElementById('root')!).render(page)
