import { createRoot } from 'react-dom/client'
import { Footer, Nav } from './Home'
import './landing.css'

/* clearlook.dev/self-host: what running your own Clearlook takes, said plainly. The public release
 * (and with it the one-line install) is not out yet, so the page says so instead of a command that fails. */

const NEEDS: [string, string][] = [
  ['A Linux server', 'A $5 one is enough to start: 1 CPU, 1 GB of memory, 20 GB of disk.'],
  ['One program', 'Analytics, errors, uptime, replays and links run as a single program, with its data in one folder.'],
  ['Your domain', 'Point a name at the server and it gets its own HTTPS certificate.'],
  ['Nothing else', 'No database server, no queue, no containers needed.'],
]

function SelfHost() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance sm:text-[64px]">Self-host Clearlook</h1>
        <p className="mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">Opens with the first public release</p>
        <div className="mt-6 text-[17px] leading-[1.75] text-pretty text-fg-2">
          <p>Clearlook is built to run on a server you own, as one program. The one-line install comes with the first public release. Until then, use the free hosted version and keep a copy of every event in your own Google Drive, R2 bucket or server.</p>
        </div>
        <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em]">What it takes</h2>
        <dl className="mt-5 flex flex-col divide-y divide-[var(--neutral-4)] border-y border-[var(--neutral-4)]">
          {NEEDS.map(([k, v]) => (
            <div key={k} className="grid gap-1 py-4 sm:grid-cols-[180px_1fr] sm:gap-6">
              <dt className="text-[16px] font-medium">{k}</dt>
              <dd className="text-[16px] text-pretty text-fg-3">{v}</dd>
            </div>
          ))}
        </dl>
        <div className="mt-10 flex flex-wrap gap-2.5">
          <a href="https://app.clearlook.dev/signup" className="btn-solid btn-accent inline-flex h-9 items-center rounded-[8px] px-3.5 text-md">Start free instead</a>
          <a href="mailto:hello@clearlook.dev?subject=Self-hosting" className="btn-paper inline-flex h-9 items-center rounded-[8px] px-3.5 text-md">Tell me when it is out</a>
        </div>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<SelfHost />)
