import { createRoot } from 'react-dom/client'
import { Footer, Nav } from './Home'
import './landing.css'
import './card'

/* clearlook.dev/pricing and /limits (Databuddy PRD GR-1; per-site caps from "Your own Cloudflare" PRD 7.2): every price, limit and "what happens when" question,
 * answered on the page, with no "contact us". The same facts are in /pricing.json for AI tools.
 * Each row is what the free server does today; change it here and in public/pricing.json together. */

type Row = [string, string]

const FREE: Row[] = [
  ['Price', 'Free. No card, no trial, no paid plan. Everything below is included.'],
  ['Product events', '100,000 a month per site: custom events, identify calls, link clicks, server logs, and page views of a site hosted here.'],
  ['Replays', '1,000 new recordings a month per site, each kept 14 days. Off until you turn them on.'],
  ['Errors', '10,000 a month per site.'],
  ['Uptime checks', '5 per site, each checked as often as every 5 minutes.'],
  ['Feature flags', 'Unlimited, worked out in the visitor\'s browser.'],
  ['Experiments', 'Up to 10 running at once per site, with results refreshed every 6 hours.'],
  ['AI', 'Bring your own key or AI app; there is no AI bill from us.'],
  ['Sites', 'Up to 3 per team.'],
  ['Status pages', 'Up to 3 per team.'],
  ['Short links', 'Up to 1,000 per team.'],
  ['Teammates', 'Up to 10 people per team.'],
]

const CLOUDFLARE: Row[] = [
  ['Web analytics', 'Page views, visitors, sources, pages, countries, devices and goals are collected and kept in your own free Cloudflare account, so our caps never apply to them.'],
  ['Everything else', 'Custom events and identify calls are passed on to our server, so funnels, people, replays, flags, experiments, errors and uptime work as usual, within the caps above.'],
]

const LIMIT: Row[] = [
  ['At 80%', 'A banner in the app and an email: "Use your own Cloudflare or self-host for unlimited." Each cap is counted on its own, per site.'],
  ['At 100%', 'That feature stops keeping detail for the site and goes on counting daily totals for 7 days. We email the team owner.'],
  ['After those 7 days', 'That feature pauses for the site until the 1st of next month, when counting starts again. Nothing you have already collected is deleted, and the dashboards keep working.'],
  ['If you need more', 'Use your own Cloudflare for web analytics, or run Clearlook on your own server, where there are no limits. There is no bill and no upgrade to buy.'],
  ['When the server is full', 'If our disk or intake is under strain, new sites hosted here join a short waitlist and we email you when yours is ready. Sites on your own Cloudflare never wait.'],
]

const KEPT: Row[] = [
  ['Full detail', 'Every event, for 30 days.'],
  ['Daily totals', 'Visitors, pages, sources and the other charts, for 13 months.'],
  ['Errors', '90 days for projects made from now on; you can set your own.'],
  ['Server logs', '14 days.'],
  ['Replays', '14 days.'],
  ['Your own copy', 'If you connect Google Drive, Cloudflare R2, Amazon S3 or Backblaze B2, everything is kept there in full, for as long as you like, and read back when you ask about older days.'],
]

const AI: Row[] = [
  ['Cost', 'Nothing from us. Clearlook has no AI of its own to pay for.'],
  ['How', 'Connect your own AI app (Claude, ChatGPT, Cursor and others) through MCP, on your own account. It reads your numbers; changes need your yes.'],
]

const SELF: Row[] = [
  ['Price', 'Free, with no limits on events, sites, people or history.'],
  ['What it is', 'One program. Run it on a small server, a laptop or your own cloud.'],
  ['How', 'One line on any Linux server: curl -fsSL https://get.clearlook.dev | sudo sh. Or one click on Railway, Render and others; see the self-host page.'],
]

const WHERE: Row[] = [
  ['The app and its data', 'A server in Iowa, United States (Google Cloud). Backups are encrypted and kept with Cloudflare.'],
  ['Deleting', 'Erase one person, delete events in bulk, or ask us to delete your team and its data. See the trust page.'],
]

function Table({ rows }: { rows: Row[] }) {
  return (
    <dl className="mt-6 flex flex-col divide-y divide-[var(--neutral-4)] border-y border-[var(--neutral-4)]">
      {rows.map(([k, v]) => (
        <div key={k} className="grid gap-1 py-3 sm:grid-cols-[200px_1fr] sm:gap-6">
          <dt className="text-[16px] font-medium text-fg-1">{k}</dt>
          <dd className="text-[16px] text-pretty text-fg-3">{v}</dd>
        </div>
      ))}
    </dl>
  )
}

const H2 = ({ children, id }: { children: React.ReactNode; id?: string }) => (
  <h2 id={id} className="mt-12 scroll-mt-28 text-[22px] leading-[1.3] tracking-[-0.015em] text-fg-1">
    {children}
  </h2>
)

function Pricing() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance sm:text-[64px]">Pricing</h1>
        <p className="mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">Free, with every limit written down</p>
        <div className="mt-6 text-[17px] leading-[1.75] text-pretty text-fg-2 [&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-6)] [&_a]:underline-offset-[3px] [&_p]:mt-5">
          <p>Clearlook is free on our server and free to run on yours. This page answers what you get, what happens at each limit and how long your data is kept, so there is nothing to ask before you start. The same facts are at <a href="/pricing.json">/pricing.json</a> for AI tools.</p>
          <H2>On the free server</H2>
          <Table rows={FREE} />
          <H2 id="cloudflare">With your own Cloudflare</H2>
          <Table rows={CLOUDFLARE} />
          <H2 id="limits">When a site reaches a cap</H2>
          <Table rows={LIMIT} />
          <H2>How long data is kept</H2>
          <Table rows={KEPT} />
          <H2>AI</H2>
          <Table rows={AI} />
          <H2>On your own server</H2>
          <Table rows={SELF} />
          <H2>Where it lives</H2>
          <Table rows={WHERE} />
          <p>More on the <a href="/trust">trust page</a>. Questions: <a href="mailto:hello@clearlook.dev">hello@clearlook.dev</a>.</p>
        </div>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<Pricing />)
