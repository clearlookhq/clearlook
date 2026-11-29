import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ArrowUpRight, Check, Globe2, Mail, RotateCw, Download } from 'lucide-react'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Input } from '@platform/ui/components/controls'
import { CopyButton, PillSelect } from '@platform/ui/components/product'
import { Segmented } from '@platform/ui/components/navigation'
import { api, type ApiError } from '../lib/api'
import { PALETTE } from './WebTile'

/* ─────────────────────────────────────────────────────────
 * CONNECT YOUR SITE
 *
 *   address   type the site; the server opens it and says what it
 *             is built with, and whether our script is on it
 *   ways      Steps        two or three for that platform, with a
 *                          button that opens the right settings page
 *             AI tool      one prompt for Claude Code, Cursor, Codex
 *                          (first for sites made of code)
 *             Developer    a message to send whoever builds the site
 *   status    rechecks the site every 10s for 5 minutes, then every
 *             minute for an hour (PRD 34.5.5), and counts events; the
 *             row says where things are in plain words
 *   blockers  the site's security policy, a consent banner, or page
 *             views from another site: each with what to do
 * ───────────────────────────────────────────────────────── */

type Platform = 'wordpress' | 'shopify' | 'webflow' | 'framer' | 'wix' | 'squarespace' | 'ghost' | 'gtm' | 'nextjs' | 'nuxt' | 'astro' | 'spa' | 'html'
type Result = {
  url: string
  host: string
  reachable: boolean
  error?: string
  platform: Platform
  gtm: boolean
  cloudflare: boolean
  installed: boolean
  other_key: boolean
  blocked?: ('script' | 'connect')[]
  consent?: string
  hosts?: { host: string; views: number }[]
}
type Way = 'steps' | 'ai' | 'dev'

const CODE: Platform[] = ['nextjs', 'nuxt', 'astro', 'spa', 'html']
const NAMES: Record<Platform, string> = {
  wordpress: 'WordPress',
  shopify: 'Shopify',
  webflow: 'Webflow',
  framer: 'Framer',
  wix: 'Wix',
  squarespace: 'Squarespace',
  ghost: 'Ghost',
  gtm: 'Google Tag Manager',
  nextjs: 'Next.js',
  nuxt: 'Nuxt',
  astro: 'Astro',
  spa: 'React or Vite',
  html: 'Code',
}

/** the few steps for each platform; {open} is the settings page the button opens */
function guide(p: Platform, origin: string): { open?: { label: string; href: string }; download?: { label: string; href: string }; steps: ReactNode[]; note?: string } {
  switch (p) {
    case 'wordpress':
      return {
        // our own plugin: no code, it connects itself (PRD 34.3)
        download: { label: 'Download the plugin', href: '/downloads/wordpress.zip' },
        open: { label: 'Open WordPress', href: `${origin}/wp-admin/plugin-install.php?tab=upload` },
        steps: ['Download the plugin.', <>In WordPress, open <b>Plugins</b>, then <b>Add New</b>, then <b>Upload</b>. Pick the file and activate it.</>, <>Open <b>Settings</b>, then <b>Analytics</b>, and click <b>Connect</b>.</>],
      }
    case 'shopify':
      return {
        open: { label: 'Open Shopify', href: `${origin}/admin/themes` },
        steps: [<>On your theme, open the menu and pick <b>Edit code</b>.</>, <>Open <b>theme.liquid</b> and paste just above <code>&lt;/head&gt;</code>.</>, 'Save.'],
      }
    case 'webflow':
      return {
        open: { label: 'Open Webflow', href: 'https://webflow.com/dashboard' },
        steps: [<>Open <b>Site settings</b>, then <b>Custom code</b>.</>, <>Paste into <b>Head code</b> and save.</>, 'Publish the site.'],
      }
    case 'framer':
      return {
        open: { label: 'Open Framer', href: 'https://framer.com/projects' },
        steps: [<>In your project, open <b>Site settings</b>, then <b>General</b>.</>, <>Under <b>Custom code</b>, paste into the end of the head.</>, 'Publish.'],
      }
    case 'wix':
      return {
        open: { label: 'Open Wix', href: 'https://manage.wix.com/account/sites' },
        steps: [<>Open <b>Settings</b>, then <b>Custom code</b>.</>, <>Pick <b>Add custom code</b>, paste, choose all pages and the head.</>, 'Apply.'],
      }
    case 'squarespace':
      return {
        open: { label: 'Open Squarespace', href: 'https://account.squarespace.com' },
        steps: [<>Search the menu for <b>Code injection</b>.</>, <>Paste into <b>Header</b> and save.</>],
        note: 'Code injection needs a Core plan or higher.',
      }
    case 'ghost':
      return {
        open: { label: 'Open Ghost', href: `${origin}/ghost/#/settings/code-injection` },
        steps: [<>Open <b>Code injection</b>.</>, <>Paste into <b>Site header</b> and save.</>],
      }
    case 'gtm':
      return {
        open: { label: 'Open Tag Manager', href: 'https://tagmanager.google.com' },
        steps: [<>Add a new tag of type <b>Custom HTML</b> and paste.</>, <>Trigger it on <b>All Pages</b>.</>, <>Press <b>Submit</b> to publish.</>],
      }
    case 'nextjs':
      return { steps: [<>Open <code>app/layout.tsx</code>, or <code>pages/_document.tsx</code>.</>, <>Paste inside <code>&lt;head&gt;</code>.</>, 'Deploy.'] }
    case 'nuxt':
      return { steps: [<>Add it to <code>app.head.script</code> in <code>nuxt.config</code>, or paste into your layout.</>, 'Deploy.'] }
    default:
      return { steps: [<>Open <code>index.html</code>, or the layout every page shares.</>, <>Paste inside <code>&lt;head&gt;</code>.</>, 'Deploy.'] }
  }
}

const aiPrompt = (snippet: string, p: Platform) =>
  `Add this analytics script to every page of this site. Put it in the <head> of the root layout${
    p === 'nextjs' ? ' (app/layout.tsx, or pages/_document.tsx)' : p === 'nuxt' ? ' (nuxt.config app.head.script)' : ' or index.html'
  }. Keep defer, integrity, crossorigin and data-key exactly as written. Do not add packages or other code.\n\n${snippet}`

const devMessage = (snippet: string, host: string) =>
  `Hi, could you add this script to the <head> of every page${host ? ` on ${host}` : ''}? It is our analytics: 2 KB, no cookies.\n\n${snippet}\n\nThanks!`

export function ConnectSite({ projectId, writeKey, seen, collector }: { projectId: number; writeKey: string; seen: number; /** a Cloudflare site: the script sends to its collector */ collector?: string }) {
  const host = location.origin.replace(':5180', ':8100')
  // one exact version pinned with its hash (security PRD 3.1): the browser refuses the file if a
  // byte changes. The default; the auto-updating tag stays one click away.
  // a project with live feature flags adds data-flags: the script then loads them at startup
  const [flags, setFlags] = useState(false)
  useEffect(() => {
    api<{ flags?: boolean }>(`/api/projects/${projectId}/connect`).then((r) => setFlags(!!r.flags), () => {})
  }, [projectId])
  const fl = (flags ? ' data-flags="true"' : '') + (collector ? ` data-host="${collector}"` : '')
  const latestTag = `<script defer src="${host}/s/latest/w.js" data-key="${writeKey}"${fl}></script>`
  const [pin, setPin] = useState<{ version: string; sri: string } | null>(null)
  useEffect(() => {
    fetch(`${host}/s/latest/integrity.json`)
      .then((r) => (r.ok ? r.json() : null))
      .then((m) => m?.version && m['w.js'] && setPin({ version: m.version, sri: m['w.js'] }))
      .catch(() => {})
  }, [host])
  const snippet = pin ? `<script defer src="${host}/s/${pin.version}/w.js" integrity="${pin.sri}" crossorigin="anonymous" data-key="${writeKey}"${fl}></script>` : latestTag
  // a site still running an older pinned version: say so, with the newer tag ready to copy
  const [versions, setVersions] = useState<{ latest: string; update_available: boolean; seen: { version: string; behind: boolean }[] } | null>(null)
  useEffect(() => {
    api<{ latest: string; update_available: boolean; seen: { version: string; behind: boolean }[] }>(`/api/projects/${projectId}/script-version`).then(setVersions, () => {})
  }, [projectId])
  const old = versions?.update_available ? versions.seen.filter((x) => x.behind).map((x) => x.version) : []
  const [address, setAddress] = useState('')
  const [res, setRes] = useState<Result | null>(null)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const [platform, setPlatform] = useState<Platform | null>(null)
  const [way, setWay] = useState<Way>('steps')
  const since = useRef(0)

  // start from the saved address
  useEffect(() => {
    api<{ site_url: string }>(`/api/projects/${projectId}/connect`)
      .then((r) => r.site_url && setAddress(r.site_url.replace(/^https?:\/\//, '').replace(/\/$/, '')))
      .catch(() => {})
  }, [projectId])
  // a site added a moment ago (the first-site screen): look at once, no click needed
  const looked = useRef(false)
  useEffect(() => {
    if (address && !looked.current && !res) {
      looked.current = true
      check()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [address])

  const check = async (quiet = false) => {
    if (!address.trim()) return
    if (!quiet) (setBusy(true), setErr(null))
    try {
      const r = await api<Result>(`/api/projects/${projectId}/connect/check`, { url: address })
      setRes((was) => {
        if (!quiet || !was) {
          const p: Platform = r.gtm && !CODE.includes(r.platform) ? r.platform : r.gtm && r.platform === 'html' ? 'gtm' : r.platform
          setPlatform(p)
          setWay(CODE.includes(p) ? 'ai' : 'steps')
          since.current = Date.now()
        }
        return r
      })
    } catch (e) {
      if (!quiet) setErr((e as ApiError).message ?? 'That did not work.')
    } finally {
      if (!quiet) setBusy(false)
    }
  }

  // keep looking until data arrives: every 10s for 5 minutes, then every minute for an hour
  const last = useRef(0)
  useEffect(() => {
    if (!res || seen) return
    const t = setInterval(() => {
      const age = Date.now() - since.current
      if (document.visibilityState !== 'visible' || age > 60 * 60_000) return
      if (age > 5 * 60_000 && Date.now() - last.current < 60_000) return
      last.current = Date.now()
      check(true)
    }, 10_000)
    return () => clearInterval(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [!!res, seen, address])

  const p = platform ?? 'html'
  const origin = res ? new URL(res.url).origin : ''
  const g = guide(p, origin)
  const ways: { id: Way; label: string }[] = CODE.includes(p)
    ? [
        { id: 'ai', label: 'AI tool' },
        { id: 'steps', label: 'By hand' },
        { id: 'dev', label: 'Developer' },
      ]
    : [
        { id: 'steps', label: 'Steps' },
        { id: 'ai', label: 'AI tool' },
        { id: 'dev', label: 'Developer' },
      ]

  return (
    <div className="flex flex-col gap-3">
      {old.length > 0 && versions && (
        <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-[10px] bg-[color-mix(in_oklab,var(--accent)_8%,transparent)] px-3.5 py-2.5 text-md text-fg-1 shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--accent)_25%,transparent)]">
          <span className="min-w-0 flex-1 text-pretty">
            Your site uses script {old.join(' and ')}. Version {versions.latest} is out: swap in the tag below, or keep yours, which keeps working.
          </span>
          <CopyButton text={snippet} label="Copy the latest tag" size="sm" />
        </div>
      )}
      {/* not a form: this sits inside the onboarding step's own form */}
      <div
        role="group"
        className="flex gap-2"
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            e.preventDefault()
            e.stopPropagation()
            check()
          }
        }}
      >
        <Input inputSize="lg" className="flex-1" leading={<Globe2 />} value={address} onChange={(e) => setAddress(e.target.value)} placeholder="yoursite.com" inputMode="url" autoCapitalize="none" spellCheck={false} aria-label="Your site's address" autoFocus />
        <Button type="button" size="lg" disabled={!address.trim() || busy} onClick={() => check()} className="min-w-[88px]">
          {busy ? 'Looking' : res ? 'Look again' : 'Look'}
        </Button>
      </div>
      {err && <p className="text-sm text-negative-text">{err}</p>}

      <AnimatePresence initial={false}>
        {res && (
          <motion.div
            initial={{ opacity: 0, y: 6, filter: 'blur(4px)' }}
            animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }}
            transition={{ duration: 0.3, ease: [0.32, 0.72, 0, 1] }}
            className="flex flex-col gap-3"
          >
            <div className="rounded-[14px] bg-raised p-1 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
              <div className="flex items-center gap-2 px-3 pt-2 pb-2.5">
                <div className="min-w-0 flex-1 text-md text-fg-3">
                  {res.reachable ? (
                    <>
                      <span className="text-fg-1">{res.host}</span> is built with
                    </>
                  ) : (
                    <span className="text-fg-3">We could not open it. Pick what it is built with.</span>
                  )}
                </div>
                <PillSelect
                  label="Built with"
                  size="sm"
                  align="end"
                  value={p}
                  options={(Object.keys(NAMES) as Platform[]).map((id) => ({ id, label: NAMES[id] }))}
                  onChange={(v) => (setPlatform(v), setWay(CODE.includes(v) ? 'ai' : 'steps'))}
                />
              </div>
              <div className="rounded-[10px] bg-[var(--neutral-2)] p-3">
                <Segmented items={ways} value={way} onChange={(v) => setWay(v as Way)} className="mb-3 w-full [&>button]:flex-1 [&>button]:justify-center" />
                {way === 'steps' && (
                  <div className="flex flex-col gap-3">
                    <ol className="flex flex-col gap-2.5">
                      {g.steps.map((s, i) => (
                        <li key={i} className="flex gap-2.5 text-md leading-5 text-fg-2 [&_b]:font-medium [&_b]:text-fg-1 [&_code]:rounded-[4px] [&_code]:bg-pressed [&_code]:px-1 [&_code]:font-mono [&_code]:text-[12px]">
                          <span className="mt-px flex size-[18px] shrink-0 items-center justify-center rounded-full bg-pressed text-[11px] font-medium text-fg-2 tabular-nums">{i + 1}</span>
                          <span className="text-pretty">{s}</span>
                        </li>
                      ))}
                    </ol>
                    {g.note && <p className="text-sm text-fg-4">{g.note}</p>}
                    <div className="flex flex-wrap items-center gap-2">
                      {g.download ? (
                        <a href={g.download.href} download className={buttonClass({ variant: 'primary', leading: true })}>
                          <Download className="size-4" /> {g.download.label}
                        </a>
                      ) : (
                        <>
                          <CopyButton text={snippet} label="Copy script" />
                          {pin && <CopyButton text={latestTag} label="Copy the auto-updating tag" />}
                        </>
                      )}
                      {g.open && (
                        <a href={g.open.href} target="_blank" rel="noopener noreferrer" className={buttonClass()}>
                          {g.open.label} <ArrowUpRight className="size-4 text-fg-3" />
                        </a>
                      )}
                    </div>
                  </div>
                )}
                {way === 'ai' && <AiSetup projectId={projectId} fallback={aiPrompt(snippet, p)} direct={!!collector} />}
                {way === 'dev' && (
                  <div className="flex flex-col gap-3">
                    <DevEmail projectId={projectId} />
                    <p className="text-md leading-5 text-fg-2">Or copy the message and send it your way.</p>
                    <Snippet text={devMessage(snippet, res.host)} />
                    <div className="flex flex-wrap gap-2">
                      <CopyButton text={devMessage(snippet, res.host)} label="Copy message" />
                      <a
                        href={`mailto:?subject=${encodeURIComponent(`Analytics script for ${res.host}`)}&body=${encodeURIComponent(devMessage(snippet, res.host))}`}
                        className={buttonClass()}
                      >
                        <Mail className="size-4 text-fg-3" /> Email it
                      </a>
                    </div>
                  </div>
                )}
              </div>
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      {res && !seen && <Blockers res={res} ours={host} />}
      <Status seen={seen} res={res} busy={busy} onCheck={() => check()} />
    </div>
  )
}

/** "Set up with AI" (PRD 41.5): one line that points the AI tool at this install's SKILL.md, with a
 *  code that puts it in this project for 30 minutes. A fresh code is made every 25 minutes while
 *  the step is open; without one (no editor rights, an old server) the snippet prompt stands in. */
function AiSetup({ projectId, fallback, direct }: { projectId: number; fallback: string; /** a Cloudflare site: the snippet itself, with its collector address */ direct?: boolean }) {
  const [prompt, setPrompt] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    if (direct) return setFailed(true)
    let live = true
    const make = () =>
      api<{ prompt: string }>(`/api/projects/${projectId}/setup-code`, {})
        .then((r) => live && (setPrompt(r.prompt), setFailed(false)))
        .catch(() => live && setFailed(true))
    make()
    const t = setInterval(make, 25 * 60_000)
    return () => ((live = false), clearInterval(t))
  }, [projectId, direct])
  const text = failed ? fallback : prompt
  return (
    <div className="flex flex-col gap-3">
      <p className="text-md leading-5 text-fg-2">Let your AI tool set this up. Paste this into Claude Code, Cursor or Codex, open in your site's project.</p>
      {text ? <Snippet text={text} /> : <div className="h-[46px] animate-pulse rounded-[8px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-5)] motion-reduce:animate-none" />}
      <div className="flex flex-wrap items-center gap-3">
        {text && <CopyButton text={text} label="Copy prompt" />}
        {!failed && !direct && <span className="text-sm text-fg-3">The code in it works for 30 minutes.</span>}
      </div>
    </div>
  )
}

export function Snippet({ text }: { text: string }) {
  return <pre className="max-h-[132px] overflow-auto rounded-[8px] bg-raised p-3 font-mono text-[12px] leading-5 whitespace-pre-wrap text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">{text}</pre>
}

function Status({ seen, res, busy, onCheck }: { seen: number; res: Result | null; busy: boolean; onCheck: () => void }) {
  const [title, body] = seen
    ? [`${seen.toLocaleString()} ${seen === 1 ? 'event' : 'events'} received`, 'Your site is connected.']
    : res?.installed
      ? ['Found on your site', 'Open it once and the first visit shows up here.']
      : res?.other_key
        ? ['Another key is on your site', 'It belongs to a different project. Swap in this one.']
        : res
          ? ['Not on your site yet', 'We keep looking while you add it.']
          : ['Waiting for your site', 'Type its address above to see the quickest way in.']
  const tone = seen || res?.installed ? 'var(--positive)' : res?.other_key ? PALETTE[5] : PALETTE[1]
  return (
    <div className="flex items-center gap-3 rounded-[12px] bg-raised px-3.5 py-3 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      {seen ? (
        <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-positive-soft text-positive-text">
          <Check className="size-4" strokeWidth={2.5} />
        </span>
      ) : (
        <span className="relative flex size-7 shrink-0 items-center justify-center">
          <span className="absolute size-3 animate-ping rounded-full opacity-30 motion-reduce:hidden" style={{ background: tone }} />
          <span className="size-2 rounded-full" style={{ background: tone }} />
        </span>
      )}
      <div className="min-w-0 flex-1 text-md">
        <div className="text-fg-1">{title}</div>
        <div className="text-sm text-pretty text-fg-3">{body}</div>
      </div>
      {res && !seen && (
        res.installed ? (
          <a href={res.url} target="_blank" rel="noopener noreferrer" className={buttonClass({ size: 'sm' })}>
            Open <ArrowUpRight className="size-3.5 text-fg-3" />
          </a>
        ) : (
          <button type="button" onClick={onCheck} disabled={busy} aria-label="Check again" className="press flex size-8 shrink-0 items-center justify-center rounded-full text-fg-3 hover-fine:bg-pressed hover-fine:text-fg-1">
            <RotateCw className="size-4" />
          </button>
        )
      )}
    </div>
  )
}

/** what would stop the script working, in plain words, each with the fix */
function Blockers({ res, ours }: { res: Result; ours: string }) {
  const notes: ReactNode[] = []
  const site = res.host.replace(/^www\./, '')
  if (res.blocked?.length)
    notes.push(
      <>
        Your site's security settings (Content-Security-Policy) {res.blocked.includes('script') ? 'block the script' : 'stop the script sending data'}. Add <code>{new URL(ours).host}</code> to{' '}
        {res.blocked.map((b) => `${b}-src`).join(' and ')}.
      </>,
    )
  if (res.consent)
    notes.push(
      <>
        {res.consent} on your site may hold the script until visitors agree. Our script sets no cookies, so you can mark it as allowed without consent, or leave it and count only people who agree.
      </>,
    )
  const others = (res.hosts ?? []).filter((h) => h.host.replace(/^www\./, '') !== site)
  if (others.length && !(res.hosts ?? []).some((h) => h.host.replace(/^www\./, '') === site))
    notes.push(
      <>
        Page views are coming from <b>{others[0].host}</b>, not {res.host}. If that is a copy of your site, fine; if not, check the address you typed.
      </>,
    )
  if (!notes.length) return null
  return (
    <div className="flex flex-col gap-2 rounded-[12px] bg-[color-mix(in_oklab,var(--warning)_10%,var(--raised))] px-3.5 py-3 text-md text-fg-2 shadow-[inset_0_0_0_1px_color-mix(in_oklab,var(--warning)_30%,transparent)] [&_b]:font-medium [&_b]:text-fg-1 [&_code]:rounded-[4px] [&_code]:bg-raised [&_code]:px-1 [&_code]:font-mono [&_code]:text-[12px]">
      {notes.map((n, i) => (
        <p key={i} className="text-pretty">
          {n}
        </p>
      ))}
    </div>
  )
}

/** "Send to my developer": one email with the script, npm, the error DSN and a no-login check link */
function DevEmail({ projectId }: { projectId: number }) {
  const [to, setTo] = useState('')
  const [state, setState] = useState<'idle' | 'busy' | 'sent'>('idle')
  const [err, setErr] = useState('')
  const sendIt = async () => {
    setState('busy')
    setErr('')
    try {
      await api(`/api/projects/${projectId}/connect/send`, { to })
      setState('sent')
    } catch (e) {
      setErr((e as ApiError).message)
      setState('idle')
    }
  }
  if (state === 'sent')
    return (
      <p className="flex items-center gap-2 text-md text-fg-2">
        <Check className="size-4 text-positive-text" /> Sent to {to}. It has a link they can use to check it works.
      </p>
    )
  return (
    <div
      role="group"
      className="flex flex-col gap-2"
      onKeyDown={(e) => {
        if (e.key === 'Enter') {
          e.preventDefault()
          e.stopPropagation()
          if (to.includes('@')) sendIt()
        }
      }}
    >
      <div className="flex gap-2">
        <Input className="flex-1" type="email" leading={<Mail />} value={to} onChange={(e) => setTo(e.target.value)} placeholder="developer@example.com" aria-label="Your developer's email" />
        <Button type="button" disabled={!to.includes('@') || state === 'busy'} onClick={sendIt}>
          {state === 'busy' ? 'Sending' : 'Send'}
        </Button>
      </div>
      {err && <p className="text-sm text-negative-text">{err}</p>}
    </div>
  )
}
