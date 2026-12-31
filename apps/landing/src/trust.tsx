import { createRoot } from 'react-dom/client'
import { Footer, Nav } from './Home'
import './landing.css'
import './card'

/* clearlook.dev/trust (go-to-market PRD 6.5): the questions people ask before they put a script on a
 * live site. Only what is true of the free server today; each row is checked against the code. */

type Row = [string, string]

const WHERE: Row[] = [
  ['The app and its data', 'A server in Iowa, United States (Google Cloud, us-central1). Backups are encrypted and kept with Cloudflare.'],
  ['Backups', 'Encrypted on the server before they leave, then kept in Cloudflare R2. The key is not kept with them.'],
  ['Email', 'Sign-in codes and alerts are sent through Resend, in the United States, or through Brevo, in France, when Resend is unavailable. Only the address and the message go there.'],
  ['Your own copy', 'If you connect one (Google Drive, Cloudflare R2, Amazon S3, Backblaze B2), a copy of your data is written there too, in your account.'],
]

const COLLECTED: Row[] = [
  ['Page views', 'The page, where the visit came from, the campaign, the country, the browser, the operating system and the device type.'],
  ['Events you choose', 'Only the ones your site sends, like "Signed up", with the properties you give them.'],
  ['Errors', 'From any Sentry SDK pointed at Clearlook: the error, the stack trace and the release.'],
  ['Heatmaps', 'Where people click and how far they scroll, with the page drawn as plain boxes. Never the words on the page: a clicked button is named only by a label your site gives it (data-heat-label or aria-label).'],
  ['Replays', 'Off until you turn them on. Every piece of text and every input is masked by default; you unmask elements in your own code, never from a setting. On the free server, up to 1,000 new recordings a month per site, each kept 14 days.'],
  ['Uptime', 'The results of the checks you set up.'],
]

const NEVER: Row[] = [
  ['IP addresses', 'Used once to find a country, then dropped. Never stored.'],
  ['Cookies', 'The tracking script sets none. Without them, visits are counted without telling one person from another across days.'],
  ['Identifying people', 'Only after your site calls setConsent, which you tie to your own consent banner, and then only with the user id you pass.'],
  ['Selling or training', 'Your data is never sold, never used for advertising, and never used to train any model.'],
]

const KEPT: Row[] = [
  ['On the free server', 'Full detail for the last 30 days, and daily totals (visitors, pages, sources and the other charts) for 13 months. Connect your own copy and everything is kept there in full, for as long as you like, and read back when you ask about older days.'],
  ['Rules you set', 'Keep events only so many days, per project. Older data is deleted on a schedule.'],
  ['When you leave', 'Write to privacy@clearlook.dev and we delete your team and its data. Your own copy stays yours.'],
]

const DELETE: Row[] = [
  ['One person', 'Erase someone by their user id, device or email: their events, errors and recordings go, and their events and errors leave your own copy too. Project admins can do it, or a key with the erase permission.'],
  ['In bulk', 'Delete events that match a filter, with a preview first and a certificate after.'],
  ['On request', 'Write to privacy@clearlook.dev and we will do it for you.'],
]

const AI: Row[] = [
  ['What it can see', 'Only the projects you pick when you connect it. Read only, unless you also tick "Make changes".'],
  ['Changes', 'Every change asks you first and shows exactly what will change. Things an AI app created can be undone for 7 days.'],
  ['Replays', 'Not shared with AI apps unless you allow it separately.'],
  ['Our AI', 'There is none. Answers come from your own AI app, on your own account.'],
]

const SECURITY: Row[] = [
  ['The script', 'Every published version is kept and never changes. Pin one with its integrity hash, and the browser refuses it if one byte differs.'],
  ['Signing in', 'Passkeys, email codes, an authenticator app or single sign-on. A second step is optional and asked for once you set one up.'],
  ['Our servers', 'Web traffic reaches them only through Cloudflare; administration only over SSH with a key. Admin and account actions in Clearlook are written to a log that can only be added to, each entry chained to the one before.'],
  ['Reporting a problem', 'security@clearlook.dev. Targets and safe harbour are on the security page.'],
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

const H2 = ({ children }: { children: React.ReactNode }) => <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em] text-fg-1">{children}</h2>

function Trust() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance sm:text-[64px]">Trust</h1>
        <p className="mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">What happens to your data, in plain words</p>
        <div className="mt-6 text-[17px] leading-[1.75] text-pretty text-fg-2 [&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-6)] [&_a]:underline-offset-[3px] [&_p]:mt-5">
          <p>Putting a script on your live site means trusting it with your visitors. This page says what Clearlook keeps, where, for how long, and how to make it go away. It describes the free server at app.clearlook.dev; on <a href="/self-host">your own server</a>, all of it is yours to decide.</p>
          <H2>Where your data lives</H2>
          <Table rows={WHERE} />
          <H2>What is collected</H2>
          <Table rows={COLLECTED} />
          <H2>What is never collected or done</H2>
          <Table rows={NEVER} />
          <H2>How long it is kept</H2>
          <Table rows={KEPT} />
          <H2>Deleting data</H2>
          <Table rows={DELETE} />
          <H2>AI apps</H2>
          <Table rows={AI} />
          <H2>Security</H2>
          <Table rows={SECURITY} />
          <p>More on the <a href="/security">security page</a>, in the <a href="/privacy">privacy policy</a> and in the list of <a href="/legal/subprocessors">sub-processors</a>. The tracking script is open source under the MIT licence.</p>
          <H2>Contact</H2>
          <p>Privacy and deletion: <a href="mailto:privacy@clearlook.dev">privacy@clearlook.dev</a>. Security: <a href="mailto:security@clearlook.dev">security@clearlook.dev</a>. Anything else: <a href="mailto:hello@clearlook.dev">hello@clearlook.dev</a>.</p>
        </div>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<Trust />)
