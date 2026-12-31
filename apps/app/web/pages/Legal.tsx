import { createContext, useContext, type ReactNode } from 'react'
import { Mark } from '../Mark'

/* ─────────────────────────────────────────────────────────
 * LEGAL PAGES (PRD 34.4.7, 34.4.8)
 *   the shared free instance's terms, privacy notice, DPA,
 *   sub-processors and acceptable use, in plain words.
 *   Who runs it, the contact and the region come from the
 *   server's start settings. Not legal advice: the operator
 *   has these reviewed by counsel before sign-ups open.
 *   A self-hosted install has no such terms: its owner sets them.
 * ───────────────────────────────────────────────────────── */

export const LEGAL_VERSION = '2026-11-30'

export type LegalInfo = { shared: boolean; operator: string; contact: string; region: string; address?: string; privacy?: string }

const DOCS = [
  { id: 'terms', label: 'Terms' },
  { id: 'privacy', label: 'Privacy' },
  { id: 'dpa', label: 'Data processing' },
  { id: 'subprocessors', label: 'Sub-processors' },
  { id: 'acceptable-use', label: 'Acceptable use' },
] as const

type DocId = (typeof DOCS)[number]['id']

/** site: the documents alone, set large for clearlook.dev (Linear's legal pages); the site draws its own nav and footer */
const Site = createContext(false)
export const LEGAL_DOCS = DOCS

export function LegalPage({ doc, info, site = false }: { doc: string; info: LegalInfo; site?: boolean }) {
  const id = (DOCS.some((d) => d.id === doc) ? doc : 'terms') as DocId
  const op = info.operator || 'the person who runs this server'
  const Op = info.operator || 'The person who runs this server'
  const contact = info.contact ? <a href={`mailto:${info.contact}`}>{info.contact}</a> : 'the contact on this server'
  const who = info.address ? `${op}, ${info.address}` : op
  const privacy = info.privacy ? <a href={`mailto:${info.privacy}`}>{info.privacy}</a> : contact
  return (
    <Site.Provider value={site}>
    <div className={site ? '' : 'min-h-dvh bg-raised'}>
      <div className={site ? '' : 'mx-auto max-w-[680px] px-4 pt-10 pb-20 sm:px-8'}>
        {!site && <a href="/" className="inline-flex" aria-label="Home">
          <Mark size={28} />
        </a>}
        {!site && <nav aria-label="Legal pages" className="mt-6 flex flex-wrap gap-1">
          {DOCS.map((d) => (
            <a
              key={d.id}
              href={`/legal/${d.id}`}
              aria-current={d.id === id ? 'page' : undefined}
              className={`rounded-full px-3 py-1 text-sm ${d.id === id ? 'bg-raised text-fg-1 shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(0_0_0/0.06)]' : 'text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1'}`}
            >
              {d.label}
            </a>
          ))}
        </nav>}
        {!info.shared ? (
          <Doc title="This install is self-hosted">
            <p>{Op} runs this server on their own. They set its terms and decide how it handles data. Ask them for their terms and privacy notice.</p>
            <p>The pages here are for the shared free server.</p>
          </Doc>
        ) : id === 'terms' ? (
          <Doc title="Terms of service">
            <p>These terms are an agreement between you and {who} ("Clearlook", "we") for using clearlook.dev and app.clearlook.dev ("the service"). By creating an account or using the service, you agree to them. If you use Clearlook for an organisation, you confirm you can agree on its behalf.</p>
            <H>1. The service</H>
            <p>Clearlook gives you website and product analytics, session replays, heatmaps, error tracking, uptime monitoring, status pages, security checks, short links and alerts. The hosted service is free. It is also open source software you can run yourself under its own licence (AGPL-3.0); these terms cover only the hosted service.</p>
            <H>2. Your account</H>
            <ul>
              <li>You must be at least 18 and give a real email address.</li>
              <li>Keep your sign-in secure. You're responsible for what happens in your account.</li>
              <li>New accounts may be placed on a waitlist before they're approved.</li>
            </ul>
            <H>3. Free use and limits</H>
            <p>The hosted service is free, with fair limits so it stays free for everyone. Each site currently includes 100,000 events a month, plus limits on replays, stored history, emails and links that are shown in the app. If you go over, we may sample or pause data collection, and we'll tell you before deleting anything. We may change these limits, giving notice in the app.</p>
            <H>4. Your data</H>
            <p>You own the data you and your visitors send to Clearlook. You give us permission to store and process it only to run the service for you, as described in the <a href="/privacy">Privacy policy</a>. You can export it, keep your own copy, or delete it at any time.</p>
            <H>5. Your responsibilities</H>
            <p>When you track a website with Clearlook, you're responsible for:</p>
            <ul>
              <li>having the right to track that site;</li>
              <li>telling your visitors, and getting their consent where the law requires it;</li>
              <li>not sending sensitive personal data, such as health information, payment card numbers or passwords, in events, error reports or replays.</li>
            </ul>
            <H>6. Acceptable use</H>
            <p>You must not use Clearlook to:</p>
            <ul>
              <li>break the law or other people's rights, or track people in ways they would not reasonably expect;</li>
              <li>send spam, phishing, malware or deceptive redirects through short links;</li>
              <li>attack, overload or probe the service or other people's systems, including with uptime checks;</li>
              <li>create accounts in bulk, get around limits, or resell the hosted service;</li>
              <li>upload content that is illegal, hateful or exploits anyone.</li>
            </ul>
            <p>We may disable links, checks or accounts that break these rules, usually after a warning unless the harm is serious or urgent.</p>
            <H>7. Connected services</H>
            <p>If you connect other services, such as Slack, GitHub, Linear, Google Drive, AI apps or your own storage, your use of them is governed by their terms. You're responsible for what you send to them.</p>
            <H>8. Availability and changes</H>
            <p>We work to keep Clearlook running, but it's a free service provided without a guaranteed uptime. We may change, add or remove features. If we decide to shut down the hosted service, we'll give at least 30 days' notice so you can export your data or move to a self-hosted copy.</p>
            <H>9. Ending your use</H>
            <p>You can delete your account at any time in Settings. We may suspend or close accounts that break these terms. When an account is closed, its data is deleted as described in the <a href="/privacy">Privacy policy</a>.</p>
            <H>10. No warranty</H>
            <p>The service is provided "as is" and "as available", without warranties of any kind, as far as the law allows. We don't promise that the data is complete or error free, or that the service will meet every need.</p>
            <H>11. Limitation of liability</H>
            <p>As far as the law allows, Clearlook isn't liable for indirect or consequential losses, such as lost profits, revenue or data. Because the service is free, our total liability for any claim is limited to 100 US dollars. Nothing in these terms limits liability that can't be limited by law.</p>
            <H>12. Changes to these terms</H>
            <p>If we change these terms in a way that matters, we'll tell you by email or in the app at least 14 days before the change takes effect. If you keep using Clearlook after that, you accept the new terms.</p>
            <H>13. Law and disputes</H>
            <p>These terms are governed by the laws of the Federal Republic of Nigeria. We'll first try to settle any dispute informally by email. If that fails, the courts of Lagos State, Nigeria will decide, unless the law where you live gives you the right to go to your local courts.</p>
            <H>14. Contact</H>
            <p>{who}. Email: {contact}</p>
          </Doc>
        ) : id === 'privacy' ? (
          <Doc title="Privacy policy">
            <section aria-labelledby="google-data">
              <h2 id="google-data" className="mt-8 text-md font-medium text-fg-1">How Clearlook uses Google user data</h2>
              <p><b>What we access.</b> If you sign in with Google: your email address, your name and your Google account ID. If you choose to connect Google Drive: only the files Clearlook creates there (the <code>drive.file</code> permission), plus the connected account's email address and free space. Nothing else from your Google account.</p>
              <p><b>How we use it.</b> To create your Clearlook account and sign you in, and, if you connect Drive, to save your own copy of your Clearlook data there and read it back for you. Nothing else.</p>
              <p><b>Sharing.</b> We don't sell Google user data or share it with anyone. We don't use it for advertising, and we don't use it to train AI models or to generate images or other AI content.</p>
              <p><b>Storage and protection.</b> It is stored on our server on Google Cloud in Iowa, United States. It is encrypted in transit (HTTPS) and at rest; the Drive sign-in token is also sealed with a key kept apart from the data, and backups are encrypted.</p>
              <p><b>Retention and deletion.</b> We keep it until you delete your account. To delete your account, email <a href="mailto:privacy@clearlook.dev">privacy@clearlook.dev</a> from the address you sign in with; it goes from the live service within 30 days and from backups within a further 30 days. You can disconnect Drive at any time in Settings, and remove Clearlook's access to your Google account at <a href="https://myaccount.google.com/permissions">myaccount.google.com/permissions</a>.</p>
              <p><b>Limited Use.</b> Clearlook's use and transfer to any other app of information received from Google APIs will adhere to the <a href="https://developers.google.com/terms/api-services-user-data-policy">Google API Services User Data Policy</a>, including the Limited Use requirements.</p>
            </section>
            <p>Clearlook is a free, open source app for website analytics, error tracking, uptime monitoring and short links, run by {who} ("Clearlook", "we"). This policy explains what we collect when you use clearlook.dev and app.clearlook.dev, why, and what you can do about it.</p>
            <p>There are two kinds of people in this policy:</p>
            <ul>
              <li><b>You, our user.</b> You create an account and add your websites.</li>
              <li><b>Your visitors.</b> They visit the websites you track with Clearlook.</li>
            </ul>
            <H>1. Information about you</H>
            <ul>
              <li><b>Account details:</b> your email address, your name if you add one, and how you sign in (sign-in codes, a password, passkeys or Google).</li>
              <li><b>If you sign in with Google:</b> your Google account's email address, name and account ID. We ask Google for nothing else.</li>
              <li><b>If you connect Vercel:</b> an access token for the projects you choose, kept encrypted, and the Vercel team and project names you link.</li>
              <li><b>Sign-in sessions:</b> the device, browser, IP address and approximate location of each signed-in session, so you can see and end them in Settings, and of failed sign-in attempts, to stop people guessing passwords.</li>
              <li><b>Your settings:</b> your projects, websites, alerts, links, dashboards and the services you connect.</li>
              <li><b>How you get started:</b> which first steps you have taken (signing up, adding a site, its first visit, turning on another product, inviting someone, connecting an alert), measured with Clearlook itself under a number instead of your name or email, so we can see where people get stuck.</li>
              <li><b>Messages:</b> if you email us, we keep the conversation so we can help.</li>
            </ul>
            <p>We use this to run your account, sign you in, send the emails you ask for (sign-in codes and alerts), keep the service secure, and answer you. The legal basis is our agreement with you (the <a href="/terms">Terms of service</a>) and, for security, our legitimate interest in protecting the service.</p>
            <H>2. Information about your visitors</H>
            <p>When you add Clearlook to your website, it collects:</p>
            <ul>
              <li>the pages visited, the referring site, and campaign tags in the link;</li>
              <li>an approximate country, region and city, worked out from the IP address. The IP address is then discarded and not stored;</li>
              <li>the device type, browser and operating system;</li>
              <li>events you choose to send, and the details you attach to them, such as a sign up or a purchase;</li>
              <li>clicks on your Clearlook short links: when, the approximate country, the device and browser, the referring site and the link's campaign tags;</li>
              <li>if you connect a payment provider: each payment's amount, currency and status, and a one-way hashed customer reference, linked to the visit that brought it;</li>
              <li>if you turn them on: <b>session replays</b> (clicks, scrolls and page changes, with text, inputs and images hidden in the visitor's browser before anything is sent), <b>heatmaps</b> and <b>error reports</b>.</li>
            </ul>
            <p>The analytics script sets no cookies on your visitors' devices.</p>
            <p>For this information, <b>you are the controller and Clearlook is your processor.</b> We process it only to provide the service to you, under your instructions (see the <a href="/legal/dpa">data processing agreement</a>). You are responsible for having a lawful basis to collect it and for telling your visitors, for example in your own privacy policy. Don't send us sensitive data, such as health information, payment card numbers or passwords, in events or error reports.</p>
            <H>3. Cookies on our own sites</H>
            <p>app.clearlook.dev uses one essential cookie to keep you signed in. We don't use advertising or tracking cookies. We measure clearlook.dev, our docs and the app with Clearlook itself, which sets no cookies, and we leave our own team's visits out.</p>
            <H>4. Who we share data with</H>
            <p>We don't sell data, and we don't use your data or your visitors' data for advertising. We use these service providers to run Clearlook:</p>
            <Providers />
            <p>Other services receive data only when <b>you</b> connect them, and then only what is needed for what you set up:</p>
            <ul>
              <li><b>Alerts:</b> Slack, Discord, Microsoft Teams, Google Chat, Telegram, ntfy or your own webhook.</li>
              <li><b>Tickets:</b> GitHub or Linear.</li>
              <li><b>Payments:</b> Paystack, Stripe, Lemon Squeezy, Paddle, Polar or Flutterwave, when you connect them so revenue can be credited to the visit that brought it. We receive payment details from them; we send them nothing about your visitors.</li>
              <li><b>AI:</b> AI apps you connect through Clearlook's AI connection (MCP), such as Claude, ChatGPT or Cursor, on your own account. When you ask them about your data, what they read goes to that provider under your agreement with them. Clearlook has no AI of its own and holds no AI keys for you.</li>
              <li><b>Your own copy:</b> your Google Drive, your storage bucket or your own server.</li>
            </ul>
            <p>We may also disclose data if the law requires it, or to protect the rights and safety of our users or the public.</p>
            <H>5. Google Drive</H>
            <p>If you connect Google Drive to keep your own copy of your data, Clearlook asks only for the <code>drive.file</code> permission. That lets it create files in your Drive and see only the files it created, nothing else. We use this access only to save and read your Clearlook copy. Clearlook's use and transfer to any other app of information received from Google APIs will adhere to the <a href="https://developers.google.com/terms/api-services-user-data-policy">Google API Services User Data Policy</a>, including the Limited Use requirements. You can disconnect at any time in Settings or in your <a href="https://myaccount.google.com/permissions">Google Account</a>.</p>
            <ul>
              <li><b>What we do with it.</b> Every 6 hours we write your sites' data into a folder called "Clearlook data copy", and read those same files back when you ask for exact numbers from old periods. We also read your Google account's email address, to show which account is connected, and its free space, to warn you before it fills.</li>
              <li><b>What we keep.</b> An encrypted sign-in token, the account's email address and the IDs of the files we made. Nothing from the rest of your Drive.</li>
              <li><b>Who sees it.</b> No one else. Google user data is never sold, shared, used for ads or used to train any model.</li>
            </ul>
            <H>6. How long we keep data</H>
            <ul>
              <li><b>Visitor data:</b> on the shared service we keep full detail for 30 days and daily summaries for 13 months, unless you delete it sooner. Your own copy, if you keep one, holds everything for as long as you choose.</li>
              <li><b>Your account:</b> we keep it until you delete it.</li>
              <li><b>When you delete a project or your account:</b> the data goes from the live service within 30 days and from backups within a further 30 days.</li>
            </ul>
            <H>7. Where data is stored</H>
            <p>The service runs in the United States, on Google Cloud in Iowa. Encrypted backups and session replays are stored with Cloudflare in Western Europe. If you or your visitors are in the European Union, the United Kingdom, Nigeria or elsewhere, data is transferred to the United States. For these transfers we rely on safeguards the law recognises, such as the European Commission's standard contractual clauses in our providers' data processing terms. If your data must stay in a particular region, keep your web analytics in your own Cloudflare account, or run Clearlook on your own server in the region you choose.</p>
            <H>8. Security</H>
            <p>All connections use HTTPS. Sign-in supports passkeys and single sign-on. Stored keys for services you connect are encrypted, and access to the servers is restricted. No system is perfectly secure; if a breach affects your data, we will tell you and the authorities as the law requires.</p>
            <H>9. Your rights</H>
            <p>Depending on where you live, including under Nigeria's Data Protection Act and the EU's GDPR, you can ask us to:</p>
            <ul>
              <li>show you, correct, export or delete the data we hold about you;</li>
              <li>restrict or object to how we use it.</li>
            </ul>
            <p>You can do most of this yourself in Settings, including exporting data and erasing a person. For anything else, email {privacy}. We reply within 30 days. <b>Visitors of a site that uses Clearlook</b> should contact that site's owner first; we'll help them answer.</p>
            <p>You can also complain to your data protection authority, such as the Nigeria Data Protection Commission, or the authority in your EU country.</p>
            <H>10. Children</H>
            <p>Clearlook isn't meant for anyone under 18, and we don't knowingly collect their account details.</p>
            <H>11. Self-hosted Clearlook</H>
            <p>If you run Clearlook on your own server, this policy doesn't apply to that copy. Whoever runs it is responsible for the data.</p>
            <H>12. Changes</H>
            <p>If we change this policy in a way that matters, we'll email you or show a notice in the app before it takes effect.</p>
            <H>13. Contact</H>
            <p>{who}. Email: {privacy}</p>
          </Doc>
        ) : id === 'dpa' ? (
          <Doc title="Data processing agreement">
            <p>You agree to this when you sign up. Your team is the controller of the data your sites send; {op} is the processor.</p>
            <H>What and why</H>
            <p>We store and analyse what your sites, apps and monitors send, only to show it to your team and to run the features you turn on. This lasts while your team's account exists.</p>
            <H>Kinds of data</H>
            <ul>
              <li>Page views and events, with a visitor id that changes every day. In the default mode, the network address is used only to make that id and is never stored.</li>
              <li>Error reports and what your code attaches to them.</li>
              <li>User ids and properties, only if you send them.</li>
              <li>Uptime results and short-link clicks.</li>
            </ul>
            <p>The people concerned are your sites' visitors and your products' users.</p>
            <H>Our promises</H>
            <ul>
              <li>We act only on your instructions, which are your settings in the product.</li>
              <li>Everyone who can reach the server keeps the data confidential.</li>
              <li>Data travels over HTTPS; secrets you give us (keys, webhook addresses) are encrypted; backups are encrypted with a key kept off the server.</li>
              <li>We look at your data only to fix a problem you report or to deal with abuse.</li>
              <li>We use only the <a href="/legal/subprocessors">listed sub-processors</a>, and tell you 30 days before adding one. If you object, you can export and leave.</li>
              <li>We help you answer the people in your data: the product can export and erase one person's data.</li>
              <li>If your data is exposed, we tell your team's owners without delay, and within 48 hours of confirming it.</li>
              <li>We delete your data within 30 days of your team closing its account.</li>
              <li>We never use your data to train any model.</li>
            </ul>
            <H>Contact</H>
            <p>Write to {contact}.</p>
          </Doc>
        ) : id === 'subprocessors' ? (
          <Doc title="Sub-processors">
            <p>These companies help run the shared server. We email every team owner 30 days before adding one.</p>
            <table>
              <thead>
                <tr>
                  <th>Company</th>
                  <th>What for</th>
                  <th>Where</th>
                </tr>
              </thead>
              <tbody>
                {PROVIDERS.map(([n, what, where]) => (
                  <tr key={n}>
                    <td>{n}</td>
                    <td>{what}</td>
                    <td>{where}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </Doc>
        ) : (
          <Doc title="Acceptable use">
            <p>The shared server hosts many teams' data and links, so a few things are not allowed.</p>
            <ul>
              <li>No phishing, malware or scam links, and no status pages used to fool people.</li>
              <li>No illegal content anywhere you can publish.</li>
              <li>Uptime checks and security checks only on sites you run. No using them to load or scan someone else's site.</li>
              <li>No more than one free team to get around the limits.</li>
              <li>No tracking that breaks the law where your visitors are.</li>
            </ul>
            <H>Reporting abuse</H>
            <p>
              Use the report link on any short-link warning page or status page, or write to {contact}. We take down a link or page within 24 hours of a valid report, and suspend teams that do it again.
            </p>
          </Doc>
        )}
        {!site && <p className="mt-12 text-sm text-fg-4">Last updated {new Date(LEGAL_VERSION + 'T12:00:00Z').toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric' })}</p>}
      </div>
    </div>
    </Site.Provider>
  )
}

function Doc({ title, children }: { title: string; children: ReactNode }) {
  if (useContext(Site))
    return (
      <article className="text-[17px] leading-[1.75] text-pretty text-fg-2 [&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-6)] [&_a]:underline-offset-[3px] [&_b]:font-medium [&_b]:text-fg-1 [&_h2]:mt-12 [&_h2]:text-[22px] [&_h2]:leading-[1.3] [&_h2]:tracking-[-0.015em] [&_li]:mt-2 [&_p]:mt-5 [&_table]:mt-6 [&_table]:w-full [&_table]:text-[15px] [&_td]:border-t [&_td]:border-[var(--neutral-4)] [&_td]:py-3 [&_td]:pr-4 [&_td]:align-top [&_th]:pb-3 [&_th]:pr-4 [&_th]:text-left [&_th]:font-medium [&_th]:text-fg-1 [&_ul]:mt-5 [&_ul]:list-disc [&_ul]:pl-6">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance text-fg-1 sm:text-[64px]">{title}</h1>
        <p className="!mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">Effective date: {new Date(LEGAL_VERSION + 'T12:00:00Z').toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric' })}</p>
        <div className="mt-6">{children}</div>
      </article>
    )
  return (
    <article className="legal mt-8 text-md leading-6 text-pretty text-fg-2 [&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-7)] [&_a]:underline-offset-2 [&_li]:mt-1.5 [&_p]:mt-3 [&_table]:mt-4 [&_table]:w-full [&_table]:text-sm [&_td]:border-t [&_td]:border-line [&_td]:py-2 [&_td]:pr-3 [&_td]:align-top [&_th]:pb-2 [&_th]:pr-3 [&_th]:text-left [&_th]:font-medium [&_th]:text-fg-1 [&_ul]:mt-3 [&_ul]:list-disc [&_ul]:pl-5">
      <h1 className="text-xl leading-7 font-medium tracking-[-0.01em] text-balance text-fg-1">{title}</h1>
      {children}
    </article>
  )
}

/* the providers that run the shared server, on the privacy policy and the sub-processor list alike */
const PROVIDERS: [string, string, string][] = [
  ['Google Cloud', 'Hosting the app and its database', 'Iowa, United States'],
  ['Cloudflare', 'Network proxy and domain name service (all traffic passes through Cloudflare), encrypted backups and session replay storage', 'Global network; backups and session replays in Western Europe'],
  ['Resend', 'Sending sign-in codes and alert emails', 'United States'],
  ['Brevo', 'Backup email sender: sign-in codes and alert emails when Resend is unavailable or past its daily limit', 'European Union (France)'],
]

function Providers() {
  return (
    <table>
      <thead>
        <tr>
          <th>Provider</th>
          <th>What for</th>
          <th>Where</th>
        </tr>
      </thead>
      <tbody>
        {PROVIDERS.map(([n, what, where]) => (
          <tr key={n}>
            <td>{n}</td>
            <td>{what}</td>
            <td>{where}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

const H = ({ children }: { children: ReactNode }) => <h2 className="mt-8 text-md font-medium text-fg-1">{children}</h2>
