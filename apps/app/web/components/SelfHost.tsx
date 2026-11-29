import { useState, type ReactNode } from 'react'
import { AnimatePresence, motion } from 'motion/react'
import { ArrowLeft, ArrowUpRight, Cloud } from 'lucide-react'
import { siDigitalocean, siDocker, siFlydotio, siGooglecloud, siLinux, siRailway, siRender, type SimpleIcon } from 'simple-icons'
import { buttonClass } from '@platform/ui/components/primitives'
import { CopyButton } from '@platform/ui/components/product'
import { RadioCard } from './Dialog'

/* ─────────────────────────────────────────────────────────
 * SELF-HOST PICKER (PRD "Your own Cloudflare", self-host anywhere; YC-16 to YC-20)
 *
 *   list    where to run Clearlook: the one-click hosts, then the one-paste ones;
 *           each says roughly what it costs and how many clicks it takes
 *   detail  who you pay, the button (or the command to paste), and the few things
 *           you will do there; every path ends at the new install's owner screen
 *
 * The user pays their provider; Clearlook costs nothing. The templates live in deploy/.
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

/** a provider's own mark, in its colour (dark marks follow the text colour so they show in dark mode) */
function Logo({ icon }: { icon: SimpleIcon }) {
  const dark = ['0B0D0E', '000000', '24175B'].includes(icon.hex)
  return (
    <svg viewBox="0 0 24 24" className="size-[18px]" aria-hidden style={{ fill: dark ? 'currentColor' : `#${icon.hex}` }}>
      <path d={icon.path} />
    </svg>
  )
}
const AwsMark = () => <span className="text-[11px] font-bold tracking-[-0.02em] text-fg-1">aws</span>
const AzureMark = () => <Cloud className="text-[#0078D4]" fill="#0078D4" strokeWidth={0} />
const REPO = 'https://github.com/clearlookhq/clearlook'
const RAW = 'https://raw.githubusercontent.com/clearlookhq/clearlook/main'
const INSTALL = 'curl -fsSL https://get.clearlook.dev | sudo sh'

type Host = {
  id: string
  name: string
  icon: ReactNode
  cost: string
  clicks: string
  kind: 'click' | 'paste'
  aside?: string
  /** not yet tested end to end on a fresh account */
  beta?: boolean
  /** a button that opens the host with our template */
  open?: { label: string; href: string }
  /** something to paste: a command or a cloud-init */
  paste?: { label: string; text: string }
  steps: ReactNode[]
  note?: string
}

const CLOUD_INIT = `#cloud-config
package_update: true
packages: [curl]
runcmd:
  - [sh, -c, "curl -fsSL https://get.clearlook.dev | sh"]`

export const HOSTS: Host[] = [
  {
    id: 'railway',
    name: 'Railway',
    icon: <Logo icon={siRailway} />,
    cost: 'About $5 a month',
    clicks: 'Sign in, Deploy',
    kind: 'click',
    aside: 'Easiest',
    open: { label: 'Deploy on Railway', href: 'https://railway.com/deploy/clearlook' },
    steps: ['Sign in to Railway with GitHub or email.', 'Press Deploy. Keep the suggested settings.', 'Open the address Railway gives you.', 'Paste the setup code from Variables, `PLATFORM_SETUP_CODE`, to make your owner account.'],
    note: 'Railway’s Hobby plan is $5 a month and includes $5 of usage, with up to 5 GB of storage: plenty for small sites. Bigger sites: Railway Pro or your own server.',
  },
  {
    id: 'render',
    name: 'Render',
    icon: <Logo icon={siRender} />,
    cost: 'About $8 a month',
    clicks: 'Sign in, Approve',
    kind: 'click',
    open: { label: 'Deploy to Render', href: `https://render.com/deploy?repo=${REPO}` },
    steps: ['Sign in to Render.', 'Review the service and its disk, then press Apply.', 'Open the address Render gives you.', 'Paste the setup code from Environment, `PLATFORM_SETUP_CODE`.'],
    note: 'A disk needs a paid instance; Render’s free instances have none. Starter plus a 10 GB disk is about $8 a month.',
  },
  {
    id: 'aws',
    name: 'AWS',
    icon: <AwsMark />,
    cost: 'About $15 a month',
    clicks: 'Launch an instance, paste, Launch',
    kind: 'paste',
    beta: true,
    open: { label: 'Launch an EC2 instance', href: 'https://console.aws.amazon.com/ec2/home#LaunchInstances:' },
    paste: { label: 'Paste into Advanced details, User data', text: CLOUD_INIT },
    steps: [
      'Launch an instance: Ubuntu, 64-bit Arm, t4g.small is enough to start.',
      'Allow HTTP and HTTPS in Network settings, and open port `8000`.',
      'Under Advanced details, paste the script below into User data, then Launch.',
      'Open `http://its-ip:8000` after two minutes. The setup link is in Actions, Monitor and troubleshoot, Get system log.',
    ],
    note: 'A one-click AWS template is coming; this is the same install by hand.',
  },
  {
    id: 'azure',
    beta: true,
    name: 'Microsoft Azure',
    icon: <AzureMark />,
    cost: 'About $35 a month',
    clicks: 'Sign in, 2 fields, Create',
    kind: 'click',
    open: { label: 'Deploy to Azure', href: `https://portal.azure.com/#create/Microsoft.Template/uri/${encodeURIComponent(`${RAW}/deploy/azure/azuredeploy.json`)}` },
    steps: ['Sign in to Azure and pick a resource group.', 'Choose a server password, and a domain if you have one.', 'Press Review + create, then Create.', 'Open the address in Outputs. The setup link is in the VM’s serial log.'],
    note: 'A Standard_B2s Ubuntu server with a 30 GB disk and a fixed IP.',
  },
  {
    id: 'gcp',
    beta: true,
    name: 'Google Cloud',
    icon: <Logo icon={siGooglecloud} />,
    cost: 'About $16 a month',
    clicks: 'Sign in, 1 command',
    kind: 'click',
    open: { label: 'Open in Cloud Shell', href: `https://shell.cloud.google.com/cloudshell/editor?cloudshell_git_repo=${encodeURIComponent(REPO)}&show=terminal` },
    paste: { label: 'Then run', text: 'sh deploy/gcp/cloudshell.sh' },
    steps: ['Open Cloud Shell and sign in. It copies Clearlook’s setup files for you.', 'Run the command below in the terminal.', 'Open the address it prints when it finishes.', 'It also prints the command that shows your setup link.'],
    note: 'An e2-small server with a 30 GB disk and a fixed IP in your current project.',
  },
  {
    id: 'digitalocean',
    beta: true,
    name: 'DigitalOcean',
    icon: <Logo icon={siDigitalocean} />,
    cost: 'About $6 a month',
    clicks: 'Create, paste, Create',
    kind: 'paste',
    open: { label: 'Create a Droplet', href: 'https://cloud.digitalocean.com/droplets/new?image=ubuntu-24-04-x64&size=s-1vcpu-1gb' },
    paste: { label: 'Paste into Advanced options, Add initialization scripts', text: CLOUD_INIT },
    steps: ['Create a Droplet: Ubuntu, the $6 size is enough to start.', 'Under Advanced options, paste the script below.', 'Press Create Droplet and open `http://its-ip:8000` after two minutes.', 'The setup link: ssh in and run `journalctl -u platform | grep setup=`'],
  },
  {
    id: 'fly',
    beta: true,
    name: 'Fly.io',
    icon: <Logo icon={siFlydotio} />,
    cost: 'About $5 a month',
    clicks: 'Install their tool, 1 command',
    kind: 'paste',
    paste: {
      label: 'Run in an empty folder',
      text: `curl -fsSLO https://get.clearlook.dev/fly.toml && fly launch --copy-config --no-deploy && fly volumes create data --size 3 && fly secrets set PLATFORM_SETUP_CODE=$(openssl rand -hex 16) && fly deploy`,
    },
    steps: ['Install the fly tool and sign in (Fly needs a card on file).', 'Run the command below. Pick any app name when asked.', 'Open `https://your-app.fly.dev`.', 'Your setup code: `fly ssh console -C "printenv PLATFORM_SETUP_CODE"`.'],
  },
  {
    id: 'server',
    beta: true,
    name: 'Any Linux server',
    icon: <Logo icon={siLinux} />,
    cost: 'From $4 a month',
    clicks: '1 paste',
    kind: 'paste',
    aside: 'Hetzner, Contabo, Oracle, Vultr, a home server',
    paste: { label: 'Run on the server', text: INSTALL },
    steps: ['Get a Linux server with Ubuntu or Debian.', 'Run the command below. For HTTPS, add `PLATFORM_DOMAIN=stats.example.com` before `sh`.', 'It prints your one-time setup link. Open it to make your owner account.'],
    note: 'One binary, one service, one data folder in /var/lib/platform. 1 GB of memory is enough for most sites.',
  },
  {
    id: 'docker',
    beta: true,
    name: 'Docker or Coolify',
    icon: <Logo icon={siDocker} />,
    cost: 'Your own machine',
    clicks: 'Import, Deploy',
    kind: 'paste',
    aside: 'Dokploy, Portainer too',
    paste: { label: 'Run', text: 'curl -fsSLO https://get.clearlook.dev/compose.yaml && docker compose up -d' },
    steps: ['In Coolify, Dokploy or Portainer, import the compose file. Or run the command below.', 'Open the address, port 8000 without a domain.', 'The setup link: `docker compose logs platform | grep setup=`'],
  },
]

export function SelfHostPicker({ onBack }: { onBack: () => void }) {
  const [id, setId] = useState<string | null>(null)
  const host = HOSTS.find((h) => h.id === id)
  return (
    <AnimatePresence mode="wait" initial={false}>
      {host ? (
        <motion.div key={host.id} initial={{ opacity: 0, x: 12, filter: 'blur(4px)' }} animate={{ opacity: 1, x: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, x: -12, filter: 'blur(4px)' }} transition={{ duration: 0.32, ease: EASE }}>
          <HostDetail host={host} onBack={() => setId(null)} />
        </motion.div>
      ) : (
        <motion.div key="list" initial={{ opacity: 0, x: -12, filter: 'blur(4px)' }} animate={{ opacity: 1, x: 0, filter: 'blur(0px)' }} exit={{ opacity: 0, x: 12, filter: 'blur(4px)' }} transition={{ duration: 0.32, ease: EASE }}>
          <HostList onPick={setId} onBack={onBack} />
        </motion.div>
      )}
    </AnimatePresence>
  )
}

function Tile({ children }: { children: ReactNode }) {
  return (
    <span aria-hidden className="flex text-fg-2 [&_svg]:size-[18px] [&_svg]:stroke-[1.6]">
      {children}
    </span>
  )
}

/** `backticks` in a step read as code */
function withCode(s: string) {
  return s.split(/(`[^`]+`)/).map((part, i) =>
    part.startsWith('`') ? (
      <code key={i} className="rounded-[5px] bg-[var(--neutral-3)] px-1 py-px font-mono text-[12.5px] break-all text-fg-1">
        {part.slice(1, -1)}
      </code>
    ) : (
      part
    ),
  )
}

function HostList({ onPick, onBack }: { onPick: (id: string) => void; onBack: () => void }) {
  const group = (kind: Host['kind'], label: string) => (
    <div>
      <p className="mb-2 text-sm text-fg-4">{label}</p>
      <div className="flex flex-col gap-2">
        {HOSTS.filter((h) => h.kind === kind).map((h) => (
          <RadioCard
            key={h.id}
            on={false}
            icon={<Tile>{h.icon}</Tile>}
            title={
              <span className="flex items-center gap-1.5">
                {h.name}
                {h.beta && <span className="rounded-full bg-[var(--neutral-3)] px-1.5 py-px text-[11px] text-fg-3">Beta</span>}
              </span>
            }
            aside={h.cost}
            detail={h.aside ? `${h.clicks} · ${h.aside}` : h.clicks}
            onClick={() => onPick(h.id)}
          />
        ))}
      </div>
    </div>
  )
  return (
    <div className="flex flex-col gap-6">
      {group('click', 'One click')}
      {group('paste', 'One paste')}
      <button onClick={onBack} className="press mx-auto flex h-8 items-center gap-1.5 rounded-[8px] px-2 text-sm text-fg-3 hover-fine:text-fg-1">
        <ArrowLeft className="size-3.5" strokeWidth={1.75} /> Other ways to connect
      </button>
    </div>
  )
}

function HostDetail({ host, onBack }: { host: Host; onBack: () => void }) {
  return (
    <div className="flex flex-col">
      <div className="flex items-center gap-3">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-[10px] bg-[var(--neutral-2)] shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          <Tile>{host.icon}</Tile>
        </span>
        <span className="min-w-0">
          <span className="flex items-center gap-1.5 text-[15px] font-medium text-fg-1">
            {host.name}
            {host.beta && <span className="rounded-full bg-[var(--neutral-3)] px-1.5 py-px text-[11px] font-normal text-fg-3">Beta</span>}
          </span>
          <span className="block text-sm text-fg-3">
            {host.cost}, paid to {host.name.replace('Any Linux server', 'your provider').replace('Docker or Coolify', 'nobody')}. Clearlook is free.
          </span>
        </span>
      </div>
      <ol className="mt-6 flex flex-col gap-3">
        {host.steps.map((s, i) => (
          <li key={i} className="flex gap-3 text-md text-pretty text-fg-2">
            <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-xs text-fg-3 tabular-nums">{i + 1}</span>
            <span className="min-w-0">{typeof s === 'string' ? withCode(s) : s}</span>
          </li>
        ))}
      </ol>
      {host.paste && (
        <div className="mt-6">
          <p className="mb-2 text-sm text-fg-3">{host.paste.label}</p>
          <pre className="max-h-[160px] overflow-auto rounded-[10px] bg-[var(--neutral-2)] p-3 font-mono text-[12px] leading-5 break-all whitespace-pre-wrap text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{host.paste.text}</pre>
          <div className="mt-2">
            <CopyButton text={host.paste.text} label="Copy" size="sm" />
          </div>
        </div>
      )}
      {host.note && <p className="mt-5 text-sm text-pretty text-fg-4">{host.note}</p>}
      {host.beta && <p className="mt-3 text-sm text-pretty text-fg-4">Beta: this path hasn’t been tested on a fresh account yet. Tell us if a step doesn’t match what you see.</p>}
      <div className="mt-7 flex flex-col gap-2">
        {host.open && (
          <a href={host.open.href} target="_blank" rel="noopener noreferrer" className={buttonClass({ variant: 'primary', size: 'lg', className: 'w-full gap-2' })}>
            {host.open.label}
            <ArrowUpRight className="size-4" strokeWidth={1.75} />
          </a>
        )}
        <button onClick={onBack} className="press mx-auto flex h-8 items-center gap-1.5 rounded-[8px] px-2 text-sm text-fg-3 hover-fine:text-fg-1">
          <ArrowLeft className="size-3.5" strokeWidth={1.75} /> Other places
        </button>
      </div>
    </div>
  )
}
