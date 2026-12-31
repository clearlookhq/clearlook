import { useState } from 'react'
import { createRoot } from 'react-dom/client'
import { Footer, Nav } from './Home'
import './landing.css'
import './card'

/* clearlook.dev/self-host: run your own Clearlook, said plainly, with the commands that work today
 * (get.clearlook.dev, the public image on ghcr.io, and the one-click templates in the repo). */

const REPO = 'https://github.com/clearlookhq/clearlook'
const INSTALL = 'curl -fsSL https://get.clearlook.dev | sudo PLATFORM_DOMAIN=stats.example.com sh'
const DOCKER = 'docker run -d --name clearlook --restart unless-stopped \\\n  -p 80:80 -p 443:443 -v clearlook:/data \\\n  -e PLATFORM_DOMAIN=stats.example.com \\\n  ghcr.io/clearlookhq/clearlook'

const STEPS: [string, string][] = [
  ['Point a name at your server', 'Add an A record, for example stats.example.com, with your server’s address. Ports 80 and 443 need to reach it.'],
  ['Run the install', 'One command downloads the latest release, sets it up as a service and gets an HTTPS certificate for your name.'],
  ['Open the setup link', 'The install prints a one-time link. Open it to make the first account, then add your site.'],
]

const NEEDS: [string, string][] = [
  ['A Linux server', 'A $5 one is enough to start: 1 CPU, 1 GB of memory, 20 GB of disk.'],
  ['One program', 'Analytics, errors, uptime, replays and links run as a single program, with its data in one folder.'],
  ['Your domain', 'Point a name at the server and it gets its own HTTPS certificate.'],
  ['Nothing else', 'No database server, no queue, no containers needed.'],
]

const HOSTS: [string, string][] = [
  ['Render', `${REPO}/tree/main/deploy/render`],
  ['Railway', `${REPO}/tree/main/deploy/railway`],
  ['Fly.io', `${REPO}/tree/main/deploy/fly`],
  ['Coolify', `${REPO}/tree/main/deploy/coolify`],
  ['Docker Compose', `${REPO}/blob/main/deploy/compose.yaml`],
]

/** our own funnel (admin spec AD-0): which way people choose to self-host */
function clicked(host: string) {
  try {
    const w = window as unknown as { clearlookq?: { push: (...a: unknown[]) => unknown } }
    ;(w.clearlookq ?? (w.clearlookq = [] as unknown[] as { push: (...a: unknown[]) => unknown })).push(['capture', 'self_host_clicked', { host }])
  } catch {
    /* never in the way */
  }
}

/** a command with a copy button that says when it copied */
function Command({ label, text }: { label: string; text: string }) {
  const [done, setDone] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text.replace(/\\\n\s*/g, ''))
      clicked(label === 'Docker' ? 'docker' : 'install script')
      setDone(true)
      setTimeout(() => setDone(false), 1600)
    } catch {
      /* the text is there to select by hand */
    }
  }
  return (
    <div className="mt-4 overflow-hidden rounded-[12px] bg-[oklch(0.19_0.02_258)] text-white shadow-[0_0_0_1px_oklch(0_0_0/0.08),0_8px_24px_-12px_oklch(0.2_0.05_258/0.4)]">
      <div className="flex h-10 items-center justify-between pr-1.5 pl-4 shadow-[inset_0_-1px_0_oklch(1_0_0/0.08)]">
        <span className="text-[13px] text-white/60">{label}</span>
        <button onClick={copy} className="h-7 rounded-[7px] px-2.5 text-[13px] text-white/80 transition-[background-color,color,scale] duration-150 hover:bg-white/10 hover:text-white active:scale-[0.96]" aria-live="polite">
          {done ? 'Copied' : 'Copy'}
        </button>
      </div>
      <pre className="overflow-x-auto px-4 py-3.5 font-mono text-[13.5px] leading-[1.7] whitespace-pre">
        <code>{text}</code>
      </pre>
    </div>
  )
}

function SelfHost() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <h1 className="text-[44px] leading-[1.05] font-medium tracking-[-0.035em] text-balance sm:text-[64px]">Self-host Clearlook</h1>
        <p className="mt-8 font-mono text-[13px] tracking-[0.06em] text-fg-3 uppercase">Free and open source</p>
        <div className="mt-6 text-[17px] leading-[1.75] text-pretty text-fg-2">
          <p>Clearlook runs on a server you own, as one program. Your events, replays and errors stay on that server, and you choose who can see them.</p>
        </div>

        <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em]">Install in one line</h2>
        <p className="mt-2 text-[16px] text-pretty text-fg-3">On a Linux server with systemd. Put your own name in place of stats.example.com, or leave it out to finish in the browser on port 8000.</p>
        <Command label="Terminal" text={INSTALL} />
        <ol className="mt-6 flex flex-col divide-y divide-[var(--neutral-4)] border-y border-[var(--neutral-4)]">
          {STEPS.map(([k, v], i) => (
            <li key={k} className="grid grid-cols-[28px_1fr] gap-3 py-4">
              <span className="tabular flex size-6 items-center justify-center rounded-full bg-[var(--neutral-3)] text-[13px] font-medium text-fg-2">{i + 1}</span>
              <span>
                <span className="block text-[16px] font-medium">{k}</span>
                <span className="mt-0.5 block text-[16px] text-pretty text-fg-3">{v}</span>
              </span>
            </li>
          ))}
        </ol>

        <h2 className="mt-12 text-[22px] leading-[1.3] tracking-[-0.015em]">Or run the container</h2>
        <p className="mt-2 text-[16px] text-pretty text-fg-3">The same program as an image. Everything it keeps lives in the clearlook volume: back that up and you have everything.</p>
        <Command label="Docker" text={DOCKER} />
        <p className="mt-5 text-[16px] text-pretty text-fg-3">
          Ready-made setups:{' '}
          {HOSTS.map(([name, href], i) => (
            <span key={name}>
              <a href={href} onClick={() => clicked(name)} className="text-fg-1 underline decoration-[var(--neutral-6)] underline-offset-4 hover:decoration-fg-1">
                {name}
              </a>
              {i < HOSTS.length - 1 ? ', ' : '.'}
            </span>
          ))}
        </p>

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
          <a href={`${REPO}/releases`} className="btn-solid btn-accent inline-flex h-9 items-center rounded-[8px] px-3.5 text-md">
            See the releases
          </a>
          <a href="https://app.clearlook.dev/signup" className="btn-paper inline-flex h-9 items-center rounded-[8px] px-3.5 text-md">
            Use the hosted version
          </a>
        </div>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<SelfHost />)
