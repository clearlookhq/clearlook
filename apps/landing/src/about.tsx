import { createRoot } from 'react-dom/client'
import { Footer, Nav } from './Home'
import './landing.css'
import './card'

/* clearlook.dev/about: who builds Clearlook. Only facts the founder gave; the same names and
 * links are in the page's structured data (scripts/pages.mjs, /about). */

const LINKEDIN = 'https://www.linkedin.com/in/john-orevba-36a6b4199/'
const X = 'https://x.com/orevbajohn_'

type Row = [string, React.ReactNode]

const TEAM: Row[] = [
  ['Founding team', 'Orevba John Tony, founder.'],
  ['Leadership', 'Orevba John Tony runs the company and makes its product decisions.'],
  ['Staff', 'None yet. Clearlook is designed and built by its founder.'],
]

const COMPANY: Row[] = [
  ['What it makes', 'Clearlook: web and product analytics, error tracking, uptime checks and links for websites and mobile apps.'],
  ['Where it runs', <>The site at clearlook.dev and the app at <a href="https://app.clearlook.dev">app.clearlook.dev</a>, with SDKs for Android, iOS, Flutter and React Native.</>],
  ['Contact', <a href="mailto:hello@clearlook.dev">hello@clearlook.dev</a>],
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

function Founder() {
  return (
    <section aria-label="Founder" className="mt-10 grid gap-6 rounded-[24px] bg-[var(--neutral-2)] p-3 sm:grid-cols-[200px_1fr] sm:items-center sm:gap-8">
      <img
        src="/team/john-orevba.jpg"
        alt="Orevba John Tony, founder of Clearlook"
        width={400}
        height={500}
        className="aspect-[4/5] w-full rounded-[12px] object-cover outline outline-1 -outline-offset-1 outline-black/10 sm:w-[200px]"
      />
      <div className="px-2 pb-3 sm:px-0 sm:pb-0">
        <div className="font-mono text-[12px] tracking-[0.06em] text-fg-3 uppercase">Founder</div>
        <div className="mt-2 text-[26px] leading-[1.2] font-medium tracking-[-0.02em] text-fg-1">Orevba John Tony</div>
        <p className="mt-3 text-[16px] leading-[1.6] text-pretty text-fg-3">Designs and builds Clearlook: the product, the web app, the mobile SDKs and the servers it runs on.</p>
        <div className="mt-5 flex flex-wrap gap-2">
          {[
            ['LinkedIn', LINKEDIN],
            ['X', X],
            ['Email', 'mailto:hello@clearlook.dev'],
          ].map(([k, href]) => (
            <a
              key={k}
              href={href}
              target={href.startsWith('http') ? '_blank' : undefined}
              rel={href.startsWith('http') ? 'me noreferrer' : undefined}
              className="inline-flex h-10 items-center rounded-full bg-panel px-4 text-[15px] text-fg-1 shadow-[0_0_0_1px_var(--neutral-5)] transition-[background-color] hover:bg-[var(--neutral-3)] active:scale-[0.96]"
            >
              {k}
            </a>
          ))}
        </div>
      </div>
    </section>
  )
}

function About() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance sm:text-[64px]">About</h1>
        <p className="mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">Who builds Clearlook</p>
        <p className="mt-6 text-[17px] leading-[1.75] text-pretty text-fg-2">Clearlook shows people how their website and mobile app are doing: visitors, errors, revenue and uptime, in one free tool. It is built by one person.</p>
        <Founder />
        <div className="text-[17px] leading-[1.75] text-pretty text-fg-2 [&_a]:text-fg-1 [&_a]:underline [&_a]:decoration-[var(--neutral-6)] [&_a]:underline-offset-[3px]">
          <H2>The team</H2>
          <Table rows={TEAM} />
          <H2>The company</H2>
          <Table rows={COMPANY} />
        </div>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<About />)
