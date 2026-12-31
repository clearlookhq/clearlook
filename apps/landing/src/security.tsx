import { createRoot } from 'react-dom/client'
import { Footer, Nav } from './Home'
import './landing.css'
import './card'

/* clearlook.dev/security: how to report a problem (RFC 9116 points here), and what is true today
 * about how data is kept. Only facts that hold now; the full trust centre comes later. */

const TARGETS: [string, string][] = [
  ['We acknowledge your report', 'Within 2 working days'],
  ['We confirm and rate it', 'Within 5 working days'],
  ['Critical issues fixed', 'Within 7 days'],
  ['High issues fixed', 'Within 30 days'],
]

const TODAY: [string, string][] = [
  ['Where data lives', 'On a server in Iowa, United States (Google Cloud, us-central1). Backups are encrypted and kept with Cloudflare.'],
  ['Visitor IP addresses', 'Used once to find a country, then dropped. Never stored.'],
  ['Cookies', 'The tracking script sets none.'],
  ['In transit', 'HTTPS on every connection.'],
  ['Backups', 'Encrypted on the server before upload, with a key that is not kept with them.'],
  ['Sign in', 'Passkeys, email codes or single sign on.'],
]

function Security() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance sm:text-[64px]">Security</h1>
        <p className="mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">Report a problem: security@clearlook.dev</p>
        <div className="mt-6 text-[17px] leading-[1.75] text-pretty text-fg-2 [&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-6)] [&_a]:underline-offset-[3px] [&_li]:mt-2 [&_p]:mt-5 [&_ul]:mt-5 [&_ul]:list-disc [&_ul]:pl-6">
          <p>Clearlook runs a script on other people's websites and keeps their visitors' data, so we treat a security report as the most important email we get.</p>
          <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em] text-fg-1">Report a vulnerability</h2>
          <p>Email <a href="mailto:security@clearlook.dev">security@clearlook.dev</a> with what you found, how to reproduce it and what an attacker could do with it. Please don't post it publicly, and give us a fair time to fix it first.</p>
          <dl className="mt-6 flex flex-col divide-y divide-[var(--neutral-4)] border-y border-[var(--neutral-4)]">
            {TARGETS.map(([k, v]) => (
              <div key={k} className="grid gap-1 py-3 sm:grid-cols-[1fr_200px] sm:gap-6">
                <dt className="text-[16px] text-fg-1">{k}</dt>
                <dd className="text-[16px] text-fg-3 tabular-nums">{v}</dd>
              </div>
            ))}
          </dl>
          <p>Every fixed vulnerability is published as an advisory, and the person who found it is credited unless they ask not to be.</p>
          <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em] text-fg-1">Safe harbour</h2>
          <p>Good faith research is welcome, and we won't take legal action against you for it. Good faith means:</p>
          <ul>
            <li>testing only accounts and sites you own or may test;</li>
            <li>not reading, keeping or changing other people's data beyond what shows the problem, and deleting what you got;</li>
            <li>no load testing, spam or tricking people;</li>
            <li>stopping and telling us as soon as you find something.</li>
          </ul>
          <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em] text-fg-1">Scope</h2>
          <p>The tracking script, app.clearlook.dev, clearlook.dev, the self-hosted program and its images, the npm packages and the AI connection (MCP). Scanner output with no shown impact, self XSS and attacks that need a compromised device are out of scope.</p>
          <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em] text-fg-1">How your data is kept today</h2>
          <dl className="mt-6 flex flex-col divide-y divide-[var(--neutral-4)] border-y border-[var(--neutral-4)]">
            {TODAY.map(([k, v]) => (
              <div key={k} className="grid gap-1 py-3 sm:grid-cols-[200px_1fr] sm:gap-6">
                <dt className="text-[16px] font-medium text-fg-1">{k}</dt>
                <dd className="text-[16px] text-pretty text-fg-3">{v}</dd>
              </div>
            ))}
          </dl>
          <p>More in the <a href="/privacy">privacy policy</a> and the list of <a href="/legal/subprocessors">sub-processors</a>.</p>
        </div>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<Security />)
