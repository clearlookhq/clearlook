import { useEffect, useState, type ReactNode } from 'react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { ArrowLeft, ArrowUpRight, Check, Globe2, KeyRound } from 'lucide-react'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { CopyButton } from '@platform/ui/components/product'
import { api, patch, useResource, type ApiError, type Project } from '../lib/api'
import { navigate } from '../lib/router'
import { Field, RadioCard } from './Dialog'
import { FormError } from './ErrorNote'

/* ─────────────────────────────────────────────────────────
 * "YOUR OWN CLOUDFLARE" SETUP (PRD section 4, YC-8)
 * Laid out like the first-run onboarding (pages/Onboarding.tsx):
 *
 *   left    one step at a time under a progress bar of five parts;
 *           Back at the bottom left, the step's action at the right
 *   right   a soft grey stage with the real screen of the step, drawn
 *           small and crisp, showing what happens there:
 *             1 before   the three things, each marked Ready as you tick it
 *             2 deploy   Cloudflare's deploy form; the cursor presses
 *                        Create and deploy, the build runs, it goes live
 *             3 connect  your collector's own page; the cursor presses
 *                        Connect to Clearlook (shows Connected once real)
 *             4 install  your site's index.html; the script line slides
 *                        into <head>, then the first page view (real)
 *             5 replays  the Record sessions switch, as you set it
 *
 *   motion  steps cross: 12px and a blur, 0.36s iOS curve. Scenes play
 *           once over ~2.4s on entering a step and loop slowly after a
 *           pause; reduced motion shows each scene's end state, still.
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const

export const COLLECTOR_REPO = 'https://github.com/clearlookhq/collector'
const DEPLOY_URL = `https://deploy.workers.cloudflare.com/?url=${COLLECTOR_REPO}`
// Cloudflare's token template: Account Analytics read only, made on the account, not the person
const TOKEN_URL =
  'https://dash.cloudflare.com/?to=/:account/api-tokens&name=Clearlook%20collector&permissionGroupKeys=' +
  encodeURIComponent(JSON.stringify([{ key: 'account_analytics', type: 'read' }]))

export type Collector = { connected: boolean; url?: string; reachable?: boolean; health?: { version?: string; read_token?: boolean } }

/** which project a collector's "Connect to Clearlook" button belongs to, kept while the steps run */
export const PENDING_KEY = 'cf.pending_project'
const remember = (pid: number) => {
  try {
    localStorage.setItem(PENDING_KEY, String(pid))
  } catch {
    /* fine: the connect page asks which site */
  }
}

/* ── screen 1: where should the data live? ── */

type Home = 'cloudflare' | 'hosted' | 'self'

export function DataHome({ onPick }: { onPick: (h: Home) => void }) {
  const [pick, setPick] = useState<Home>('cloudflare')
  return (
    <div className="flex flex-col gap-2.5">
      <RadioCard on={pick === 'cloudflare'} onClick={() => setPick('cloudflare')} onDoubleClick={() => onPick('cloudflare')} title="Your own Cloudflare" detail="Free forever. Web analytics stay in your Cloudflare account. About 3 minutes." />
      <RadioCard on={pick === 'hosted'} onClick={() => setPick('hosted')} onDoubleClick={() => onPick('hosted')} title="Clearlook hosted" detail="Everything, ready now. Free up to 100,000 events a month." />
      <RadioCard on={pick === 'self'} onClick={() => setPick('self')} onDoubleClick={() => onPick('self')} title="Self-host" detail="Everything, no limits. On Railway or your own server." />
      <p className="mt-1 min-h-[40px] text-sm text-pretty text-fg-3">{pick === 'cloudflare' ? 'Funnels, people, replays, flags and errors still run on Clearlook, within the free limits.' : pick === 'hosted' ? 'Add one script and your numbers show up in about two minutes.' : 'You run the server; we give you the guide.'}</p>
      <div className="mt-4">
        <Button variant="primary" size="lg" className="w-full" onClick={() => onPick(pick)}>
          Continue
        </Button>
      </div>
    </div>
  )
}

/* ── screens 2 to 6 ── */

const TITLES: [string, string][] = [
  ['Before you start', 'Three free things. Tick each one once you have it.'],
  ['Deploy the collector', 'One click puts it in your Cloudflare account.'],
  ['Connect it to Clearlook', 'Your collector’s page fills this in when you press Connect to Clearlook.'],
  ['Add the script to your site', 'Paste it into the <head> of every page.'],
  ['Session replays', 'Optional. You can turn them on later.'],
]

export function CloudflareSetup({ project, writeKey, step, onStep }: { project: Project; writeKey: string; step: number; onStep: (n: number) => void }) {
  const col = useResource<Collector>(`/api/projects/${project.id}/collector`)
  useEffect(() => remember(project.id), [project.id])
  const connected = !!col.data?.connected
  const q = new URLSearchParams(location.search)
  // a connected collector means the steps before it are done
  const at = connected && step < 3 ? 4 : Math.min(Math.max(step, 1), 5)
  const [dir, setDir] = useState(1)
  const go = (n: number) => (setDir(n > at ? 1 : -1), onStep(n))

  const [ticks, setTicks] = useStored<boolean[]>('cf.ticks', [false, false, false])
  const [url, setUrl] = useState(q.get('url') ?? '')
  const [code, setCode] = useState(q.get('code') ?? '')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const seen = useCollectorViews(project.id, connected)
  const [replays, setReplays] = useState(false)

  const connect = async () => {
    setBusy(true)
    setErr(null)
    try {
      await api(`/api/projects/${project.id}/collector`, { url, code })
      col.reload()
      go(4)
    } catch (x) {
      setErr(x as ApiError)
    } finally {
      setBusy(false)
    }
  }
  const turnReplays = async (v: boolean) => {
    setErr(null)
    try {
      await patch(`/api/projects/${project.id}/replay-settings`, { enabled: v })
      setReplays(v)
    } catch (x) {
      setErr(x as ApiError)
    }
  }

  const action: { label: string; ok: boolean; run: () => void; skip?: { label: string; run: () => void } } =
    at === 1
      ? { label: 'Continue', ok: ticks.every(Boolean), run: () => go(2) }
      : at === 2
        ? { label: 'I’ve deployed it', ok: true, run: () => go(3) }
        : at === 3
          ? connected
            ? { label: 'Continue', ok: true, run: () => go(4) }
            : { label: busy ? 'Connecting' : 'Connect', ok: !busy && !!url.trim() && !!code.trim(), run: connect }
          : at === 4
            ? { label: 'Continue', ok: seen > 0, run: () => go(5), skip: seen > 0 ? undefined : { label: 'Skip for now', run: () => go(5) } }
            : { label: 'Open Web', ok: true, run: () => navigate(`/p/${project.id}/web`) }

  const collectorHost = (col.data?.url ?? url).replace(/^https?:\/\//, '') || 'clearlook-collector.you.workers.dev'

  return (
    <div className="flex min-h-[calc(100dvh-64px)] items-center justify-center px-4 pt-2 pb-14">
      {/* one card, as on the sign-in screens: the step on the left, its screen on the right */}
      <div className="w-full max-w-[1000px] rounded-[20px] bg-[color-mix(in_oklab,var(--neutral-3)_65%,var(--panel))] p-1">
        <div className="grid min-h-[600px] overflow-hidden rounded-[16px] bg-raised shadow-[0_0_0_1px_var(--neutral-5),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.04)] lg:grid-cols-[440px_minmax(0,1fr)]">
          {/* the step */}
          <div className="flex flex-col px-8 pt-7 pb-8 sm:px-10">
            <div className="flex h-8 items-center gap-2">
              <button
                onClick={() => (at > 1 && !(connected && at === 4) ? go(at - 1) : navigate(`/p/${project.id}/connect`))}
                aria-label={at > 1 ? 'Back' : 'Other ways to connect'}
                title={at > 1 ? 'Back' : 'Other ways to connect'}
                className="press hit -ml-2 flex size-8 items-center justify-center rounded-[8px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1"
              >
                <ArrowLeft className="size-4" strokeWidth={1.75} />
              </button>
              <span className="text-sm text-fg-4 tabular-nums" aria-label={`Step ${at} of 5`}>
                {at} / 5
              </span>
            </div>
            <div className="relative mt-5 flex flex-1 flex-col">
              <AnimatePresence mode="wait" initial={false} custom={dir}>
                <motion.div
                  key={at}
                  custom={dir}
                  variants={{
                    in: (d: number) => ({ opacity: 0, x: 12 * d, filter: 'blur(4px)' }),
                    at: { opacity: 1, x: 0, filter: 'blur(0px)' },
                    out: (d: number) => ({ opacity: 0, x: -12 * d, filter: 'blur(4px)' }),
                  }}
                  initial="in"
                  animate="at"
                  exit="out"
                  transition={{ duration: 0.36, ease: EASE }}
                  className="flex flex-1 flex-col"
                >
                  <h1 className="text-xl leading-7 font-semibold tracking-[-0.02em] text-balance text-fg-1">{TITLES[at - 1][0]}</h1>
                  <p className="mt-1.5 text-md leading-[22px] text-pretty text-fg-3">{TITLES[at - 1][1]}</p>
                  <form className="mt-7 flex flex-1 flex-col" onSubmit={(e) => (e.preventDefault(), action.ok && action.run())} noValidate>
                    <div className="flex flex-col gap-5">
                      {at === 1 && (
                        <div className="flex flex-col gap-2">
                          <Have done={ticks[0]} onToggle={() => setTicks(flip(ticks, 0))} title="A Cloudflare account" link={{ href: 'https://dash.cloudflare.com/sign-up', label: 'Sign up' }} />
                          <Have done={ticks[1]} onToggle={() => setTicks(flip(ticks, 1))} title="A GitHub or GitLab account" link={{ href: 'https://github.com/signup', label: 'Sign up' }} />
                          <Have done={ticks[2]} onToggle={() => setTicks(flip(ticks, 2))} title="An analytics read token" detail="Reads analytics only. Clearlook never sees it." link={{ href: TOKEN_URL, label: 'Make one' }} />
                        </div>
                      )}
                      {at === 2 && (
                        <>
                          <a href={DEPLOY_URL} target="_blank" rel="noopener noreferrer" className={buttonClass({ size: 'lg', className: 'w-full gap-2' })}>
                            Deploy to Cloudflare
                            <ArrowUpRight className="size-4 text-fg-3" strokeWidth={1.75} />
                          </a>
                          <ol className="flex flex-col gap-3">
                            <Numbered n={1}>Connect GitHub. Keep the suggested names.</Numbered>
                            <Numbered n={2}>
                              Paste the token into <Code>CF_ANALYTICS_TOKEN</Code> and your account ID into <Code>CF_ACCOUNT_ID</Code>. The ID is on your account’s home page.
                            </Numbered>
                            <Numbered n={3}>Press Create and deploy. It takes a minute or two.</Numbered>
                          </ol>
                        </>
                      )}
                      {at === 3 &&
                        (connected ? (
                          <Done>Connected to {collectorHost}</Done>
                        ) : (
                          <>
                            <Field label="Collector address" description="Your new Worker, like clearlook-collector.you.workers.dev.">
                              <Input inputSize="lg" leading={<Globe2 />} value={url} onChange={(e) => setUrl(e.target.value)} placeholder="clearlook-collector.you.workers.dev" inputMode="url" autoComplete="off" spellCheck={false} autoCapitalize="off" />
                            </Field>
                            <Field label="Pairing code" description="Six words from the collector’s page. Works once, for 15 minutes.">
                              <Input inputSize="lg" leading={<KeyRound />} value={code} onChange={(e) => setCode(e.target.value)} placeholder="amber-river-otter-lark-pine-cove" autoComplete="off" spellCheck={false} autoCapitalize="off" />
                            </Field>
                          </>
                        ))}
                      {at === 4 && col.data?.url && <Install writeKey={writeKey} collector={col.data.url} seen={seen} />}
                      {at === 5 && (
                        <div className="rounded-[10px] bg-raised px-4 py-3.5 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
                          <Switch checked={replays} onChange={(e) => turnReplays(e.target.checked)} label="Record sessions" hint="Kept on Clearlook, free up to 1,000 a month. Text is hidden." />
                        </div>
                      )}
                      <FormError error={err} />
                    </div>
                    <span className="min-h-8 flex-1" />
                    <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!action.ok}>
                      {action.label}
                    </Button>
                    {action.skip ? (
                      <button type="button" onClick={action.skip.run} className="mx-auto mt-3 h-6 text-sm text-fg-3 transition-colors duration-150 hover-fine:text-fg-1">
                        {action.skip.label}
                      </button>
                    ) : (
                      <span className="mt-3 h-6" aria-hidden />
                    )}
                  </form>
                </motion.div>
              </AnimatePresence>
            </div>
          </div>

          {/* the step's screen, centred with room on every side */}
          <div aria-hidden className="relative hidden items-center justify-center overflow-hidden border-l border-[var(--neutral-4)] bg-[linear-gradient(160deg,var(--neutral-2),var(--neutral-3))] px-10 lg:flex">
            <AnimatePresence mode="wait" initial={false}>
              <motion.div
                key={at}
                initial={{ opacity: 0, x: 24, filter: 'blur(6px)' }}
                animate={{ opacity: 1, x: 0, filter: 'blur(0px)' }}
                exit={{ opacity: 0, x: -12, filter: 'blur(6px)', transition: { duration: 0.18 } }}
                transition={{ duration: 0.55, ease: EASE }}
                className="w-full max-w-[460px]"
              >
                {at === 1 && <SceneToken />}
                {at === 2 && <SceneDeploy host={collectorHost} />}
                {at === 3 && <SceneConnect host={collectorHost} connected={connected} />}
                {at === 4 && <SceneInstall host={collectorHost} seen={seen} />}
                {at === 5 && <SceneReplays on={replays} />}
              </motion.div>
            </AnimatePresence>
          </div>
        </div>
      </div>
    </div>
  )
}

/* ── left-side pieces ── */

function flip(a: boolean[], i: number) {
  return a.map((v, k) => (k === i ? !v : v))
}

function useStored<T>(key: string, initial: T): [T, (v: T) => void] {
  const [v, setV] = useState<T>(() => {
    try {
      const raw = localStorage.getItem(key)
      return raw === null ? initial : (JSON.parse(raw) as T)
    } catch {
      return initial
    }
  })
  return [
    v,
    (n: T) => {
      setV(n)
      try {
        localStorage.setItem(key, JSON.stringify(n))
      } catch {
        /* this visit only */
      }
    },
  ]
}

/** one thing to have: the row ticks; the link opens Cloudflare or GitHub */
function Have({ done, onToggle, title, detail, link }: { done: boolean; onToggle: () => void; title: string; detail?: string; link: { href: string; label: string } }) {
  return (
    <div className="flex items-center gap-3 rounded-[10px] bg-raised py-2.5 pr-2.5 pl-3 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      <button
        type="button"
        role="checkbox"
        aria-checked={done}
        aria-label={title}
        onClick={onToggle}
        className={`press hit flex size-5 shrink-0 items-center justify-center rounded-full transition-[background-color,box-shadow] duration-150 ${done ? 'bg-positive-soft text-positive-text' : 'shadow-[inset_0_0_0_1.5px_var(--neutral-7)] hover-fine:shadow-[inset_0_0_0_1.5px_var(--neutral-8)]'}`}
      >
        <AnimatePresence initial={false}>
          {done && (
            <motion.span initial={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }} animate={{ scale: 1, opacity: 1, filter: 'blur(0px)' }} exit={{ scale: 0.25, opacity: 0, filter: 'blur(4px)' }} transition={{ type: 'spring', duration: 0.3, bounce: 0 }} className="flex">
              <Check className="size-3" strokeWidth={3} />
            </motion.span>
          )}
        </AnimatePresence>
      </button>
      <span className="min-w-0 flex-1">
        <span className="block text-md text-fg-1">{title}</span>
        {detail && <span className="block text-sm text-fg-3">{detail}</span>}
      </span>
      <a href={link.href} target="_blank" rel="noopener noreferrer" className={buttonClass({ size: 'sm', variant: 'ghost', className: 'gap-1 text-fg-2' })}>
        {link.label}
        <ArrowUpRight className="size-3.5 text-fg-4" strokeWidth={1.75} />
      </a>
    </div>
  )
}

function Numbered({ n, children }: { n: number; children: ReactNode }) {
  return (
    <li className="flex gap-3 text-md text-pretty text-fg-2">
      <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-[var(--neutral-3)] text-xs text-fg-3 tabular-nums">{n}</span>
      <span className="min-w-0">{children}</span>
    </li>
  )
}

function Code({ children }: { children: ReactNode }) {
  return <code className="rounded-[5px] bg-[var(--neutral-3)] px-1 py-px font-mono text-[12.5px] text-fg-1">{children}</code>
}

function Done({ children }: { children: ReactNode }) {
  return (
    <div className="flex h-11 items-center gap-2.5 rounded-[10px] bg-raised px-3.5 text-md text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
      <span className="flex size-5 items-center justify-center rounded-full bg-positive-soft text-positive-text">
        <Check className="size-3" strokeWidth={3} />
      </span>
      <span className="min-w-0 truncate">{children}</span>
    </div>
  )
}

function Install({ writeKey, collector, seen }: { writeKey: string; collector: string; seen: number }) {
  // the script comes from Clearlook, pinned with its hash; data-host sends it to the collector
  const host = location.origin.replace(':5180', ':8100')
  const [pin, setPin] = useState<{ version: string; sri: string } | null>(null)
  useEffect(() => {
    fetch(`${host}/s/latest/integrity.json`)
      .then((r) => (r.ok ? r.json() : null))
      .then((m) => m?.version && m['w.js'] && setPin({ version: m.version, sri: m['w.js'] }))
      .catch(() => {})
  }, [host])
  const tag = pin
    ? `<script defer src="${host}/s/${pin.version}/w.js" integrity="${pin.sri}" crossorigin="anonymous" data-key="${writeKey}" data-host="${collector}"></script>`
    : `<script defer src="${host}/s/latest/w.js" data-key="${writeKey}" data-host="${collector}"></script>`
  const prompt = `Add this analytics script to the <head> of every page of this site (the root layout or index.html). Keep every attribute exactly as written. Do not add packages or other code.\n\n${tag}`
  return (
    <>
      <pre className="max-h-[132px] overflow-auto rounded-[10px] bg-raised p-3 font-mono text-[12px] leading-5 break-all whitespace-pre-wrap text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]">{tag}</pre>
      <div className="-mt-2 flex flex-wrap gap-2">
        <CopyButton text={tag} label="Copy script" size="sm" />
        <CopyButton text={prompt} label="Copy for your AI tool" size="sm" />
      </div>
      {seen > 0 ? (
        <Done>
          <span className="tabular-nums">{seen.toLocaleString()}</span>&nbsp;page {seen === 1 ? 'view' : 'views'} in your Cloudflare
        </Done>
      ) : (
        <div className="flex h-11 items-center gap-2.5 rounded-[10px] px-3.5 text-md text-fg-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
          <span className="relative flex size-5 items-center justify-center">
            <span className="absolute size-2.5 animate-ping rounded-full bg-accent opacity-30 motion-reduce:hidden" />
            <span className="size-1.5 rounded-full bg-accent" />
          </span>
          Waiting for your first visit
        </div>
      )}
    </>
  )
}

/** page views the collector has today (Cloudflare sites keep them there, not here) */
function useCollectorViews(pid: number, connected: boolean) {
  const [n, setN] = useState(0)
  useEffect(() => {
    if (!connected) return
    let live = true
    const look = async () => {
      const now = new Date()
      const from = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - 1)).toISOString()
      try {
        const r = await api<{ results: { pageviews: number }[][] }>(`/api/projects/${pid}/query`, { kind: 'web_overview', range: { from, to: new Date(Date.now() + 60_000).toISOString() } })
        if (live) setN(Number(r.results[0]?.[0]?.pageviews ?? 0))
      } catch {
        /* keep waiting */
      }
    }
    look()
    const t = setInterval(() => document.visibilityState === 'visible' && look(), 4000)
    return () => ((live = false), clearInterval(t))
  }, [pid, connected])
  return n
}

/* ─────────────────────────────────────────────────────────
 * THE SCENES: each step's real screen, small and crisp
 * ───────────────────────────────────────────────────────── */

/** a loop: 0 → n beats, each `ms` long, then a pause, again; still = the last beat */
function useBeat(n: number, ms = 700, rest = 2600) {
  const still = !!useReducedMotion()
  const [b, setB] = useState(still ? n : 0)
  useEffect(() => {
    if (still) return
    let i = 0
    let t: ReturnType<typeof setTimeout>
    const tick = () => {
      i = i >= n ? 0 : i + 1
      setB(i)
      t = setTimeout(tick, i === n ? rest : i === 0 ? 500 : ms)
    }
    t = setTimeout(tick, 500)
    return () => clearTimeout(t)
  }, [n, ms, rest, still])
  return b
}

/** a window: the crisp white card the scene lives in */
function Window({ title, icon, children }: { title: string; icon?: ReactNode; children: ReactNode }) {
  return (
    <div className="overflow-hidden rounded-[14px] bg-raised shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_1px_2px_oklch(0_0_0/0.04),0_24px_48px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]">
      <div className="flex h-9 items-center gap-2 border-b border-[var(--neutral-4)] px-3.5">
        <span className="flex gap-1.5" aria-hidden>
          {[0, 1, 2].map((i) => (
            <span key={i} className="size-[9px] rounded-full bg-[var(--neutral-5)]" />
          ))}
        </span>
        <span className="ml-1.5 flex min-w-0 items-center gap-1.5 truncate text-[12px] text-fg-3">
          {icon}
          {title}
        </span>
      </div>
      {children}
    </div>
  )
}

/** the macOS pointer, as in the reference */
function Pointer({ x, y, press }: { x: number; y: number; press?: boolean }) {
  return (
    <motion.svg
      width="17"
      height="22"
      viewBox="0 0 17 22"
      className="pointer-events-none absolute top-0 left-0 z-20 drop-shadow-[0_2px_3px_oklch(0_0_0/0.28)]"
      initial={false}
      animate={{ x, y, scale: press ? 0.9 : 1 }}
      transition={{ type: 'spring', duration: 0.7, bounce: 0.1 }}
    >
      <path d="M1.5 1.5 L1.5 17.2 L5.6 13.4 L8.4 20 L11.2 18.8 L8.5 12.4 L14.2 12.4 Z" fill="black" stroke="white" strokeWidth="1.4" strokeLinejoin="round" />
    </motion.svg>
  )
}


function SceneToken() {
  // 0 rest · 1 pointer to the button · 2 press · 3 the token, copied
  const b = useBeat(3, 850)
  return (
    <div className="relative">
      <Window title="dash.cloudflare.com · API tokens" icon={<span className="size-2.5 rounded-[3px] bg-[oklch(0.72_0.17_55)]" />}>
        <div className="p-5">
          <p className="text-[14px] font-medium text-fg-1">Create custom token</p>
          <span className="mt-3 block text-[11.5px] text-fg-3">Token name</span>
          <span className="mt-1 flex h-8 items-center rounded-[8px] px-2.5 text-[12.5px] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]">Clearlook collector</span>
          <span className="mt-3 block text-[11.5px] text-fg-3">Permissions</span>
          <div className="mt-1 grid grid-cols-[0.8fr_1.4fr_0.8fr] gap-2">
            {['Account', 'Account Analytics', 'Read'].map((v) => (
              <span key={v} className="flex h-8 items-center rounded-[8px] px-2.5 text-[12.5px] text-fg-1 shadow-[inset_0_0_0_1px_var(--neutral-6)]">
                {v}
              </span>
            ))}
          </div>
          <div className="mt-4 flex h-9 items-center">
            <AnimatePresence mode="wait" initial={false}>
              {b === 3 ? (
                <motion.div key="t" initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0 }} transition={{ duration: 0.3, ease: EASE }} className="flex w-full items-center gap-2">
                  <span className="flex h-8 flex-1 items-center rounded-[8px] bg-[var(--neutral-2)] px-2.5 font-mono text-[12px] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-5)]">Hk3v••••••••••••••••••Qe7</span>
                  <span className="flex h-8 items-center gap-1 rounded-[8px] bg-positive-soft px-2.5 text-[12px] text-positive-text">
                    <Check className="size-3.5" strokeWidth={2.5} />
                    Copied
                  </span>
                </motion.div>
              ) : (
                <motion.span key="b" animate={{ scale: b === 2 ? 0.96 : 1 }} transition={{ duration: 0.12 }} className="flex h-8 items-center rounded-[8px] bg-[oklch(0.62_0.17_45)] px-3 text-[12.5px] font-medium text-white shadow-[inset_0_1px_0_oklch(1_0_0/0.2)]">
                  Create Token
                </motion.span>
              )}
            </AnimatePresence>
          </div>
        </div>
      </Window>
      <Pointer x={b === 0 ? 300 : b === 3 ? 260 : 70} y={b === 0 ? 300 : b === 3 ? 290 : 238} press={b === 2} />
    </div>
  )
}

function SceneDeploy({ host }: { host: string }) {
  // 0 rest · 1 pointer to the button · 2 press · 3 building · 4 live
  const b = useBeat(4, 800)
  return (
    <div className="relative">
      <Window title="deploy.workers.cloudflare.com" icon={<span className="size-2.5 rounded-[3px] bg-[oklch(0.72_0.17_55)]" />}>
        <div className="flex flex-col gap-3 p-4">
          {[
            ['CF_ANALYTICS_TOKEN', '••••••••••••••••••'],
            ['CF_ACCOUNT_ID', '8c1f••••••••••••2a'],
          ].map(([k, v]) => (
            <div key={k}>
              <span className="block font-mono text-[11px] text-fg-3">{k}</span>
              <span className="mt-1 flex h-8 items-center rounded-[8px] bg-raised px-2.5 font-mono text-[12px] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-6)]">{v}</span>
            </div>
          ))}
          <div className="mt-1 flex items-center gap-3">
            <motion.span animate={{ scale: b === 2 ? 0.96 : 1 }} transition={{ duration: 0.12 }} className="flex h-8 items-center rounded-[8px] bg-[oklch(0.62_0.17_45)] px-3 text-[12.5px] font-medium text-white shadow-[inset_0_1px_0_oklch(1_0_0/0.2)]">
              Create and deploy
            </motion.span>
            <AnimatePresence mode="wait" initial={false}>
              {b >= 3 && (
                <motion.span key={b >= 4 ? 'live' : 'build'} initial={{ opacity: 0, x: -4 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0 }} transition={{ duration: 0.25, ease: EASE }} className="flex items-center gap-1.5 text-[12px] text-fg-3">
                  {b >= 4 ? (
                    <>
                      <span className="size-1.5 rounded-full bg-positive" />
                      Live
                    </>
                  ) : (
                    <>
                      <span className="size-3 animate-spin rounded-full border-[1.5px] border-[var(--neutral-6)] border-t-fg-3 motion-reduce:animate-none" />
                      Building
                    </>
                  )}
                </motion.span>
              )}
            </AnimatePresence>
          </div>
        </div>
        <div className="flex h-10 items-center gap-2 border-t border-[var(--neutral-4)] bg-[var(--neutral-1)] px-4">
          <span className={`size-1.5 rounded-full transition-colors duration-300 ${b >= 4 ? 'bg-positive' : 'bg-[var(--neutral-5)]'}`} />
          <span className={`truncate font-mono text-[11.5px] transition-colors duration-300 ${b >= 4 ? 'text-fg-2' : 'text-fg-4'}`}>{host}</span>
        </div>
      </Window>
      <Pointer x={b === 0 ? 300 : b >= 3 ? 220 : 92} y={b === 0 ? 230 : b >= 3 ? 210 : 178} press={b === 2} />
    </div>
  )
}

function SceneConnect({ host, connected }: { host: string; connected: boolean }) {
  // 0 rest · 1 pointer to Connect · 2 press · 3 connected
  const b = useBeat(3, 800)
  const done = connected || b === 3
  return (
    <div className="relative">
      <Window title={host}>
        <div className="p-5">
          <p className="font-mono text-[10.5px] tracking-[0.06em] text-fg-4 uppercase">{done ? 'Connected' : 'Step 4 of 5'}</p>
          <p className="mt-1.5 text-[15px] font-medium tracking-[-0.01em] text-fg-1">{done ? 'This collector is connected' : 'Connect to Clearlook'}</p>
          <p className="mt-1 text-[12.5px] leading-[18px] text-fg-3">{done ? 'Page views stay in your Cloudflare account.' : 'Your collector is running in your own Cloudflare account.'}</p>
          <AnimatePresence mode="wait" initial={false}>
            {done ? (
              <motion.span key="ok" initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0 }} transition={{ duration: 0.3, ease: EASE }} className="mt-4 flex h-8 w-fit items-center gap-1.5 rounded-[8px] bg-positive-soft px-3 text-[12.5px] text-positive-text">
                <Check className="size-3.5" strokeWidth={2.5} />
                Connected to Clearlook
              </motion.span>
            ) : (
              <motion.span key="btn" animate={{ scale: b === 2 ? 0.96 : 1 }} transition={{ duration: 0.12 }} className="mt-4 flex h-8 w-fit items-center rounded-[8px] bg-accent px-3 text-[12.5px] font-medium text-fg-on-solid shadow-[inset_0_1px_0_oklch(1_0_0/0.2)]">
                Connect to Clearlook
              </motion.span>
            )}
          </AnimatePresence>
          {!done && <p className="mt-4 rounded-[8px] bg-[var(--neutral-2)] px-3 py-2 font-mono text-[12px] text-fg-2 shadow-[inset_0_0_0_1px_var(--neutral-4)]">amber-river-otter-lark-pine-cove</p>}
        </div>
      </Window>
      {!connected && <Pointer x={b === 0 ? 300 : b === 3 ? 230 : 96} y={b === 0 ? 220 : b === 3 ? 200 : 132} press={b === 2} />}
    </div>
  )
}

function SceneInstall({ host, seen }: { host: string; seen: number }) {
  // 0 rest · 1 the line opens · 2 it lands · 3 a page view (or the real count)
  const b = useBeat(3, 750)
  const shown = b >= 1
  const lines: [ReactNode, number][] = [
    [<><Tag>&lt;head&gt;</Tag></>, 0],
    [<><Tag>&lt;meta</Tag> <Attr>charset</Attr>=<Str>"utf-8"</Str><Tag>&gt;</Tag></>, 1],
    [<><Tag>&lt;title&gt;</Tag>Your site<Tag>&lt;/title&gt;</Tag></>, 1],
  ]
  return (
    <div className="relative">
      <Window title="index.html">
        <div className="py-3 font-mono text-[12px] leading-[22px]">
          {lines.map(([l, ind], i) => (
            <div key={i} className="flex">
              <span className="w-9 shrink-0 pr-3 text-right text-fg-4 tabular-nums">{i + 1}</span>
              <span className="text-fg-2" style={{ paddingLeft: ind * 16 }}>
                {l}
              </span>
            </div>
          ))}
          <motion.div initial={false} animate={{ height: shown ? 22 : 0, opacity: shown ? 1 : 0 }} transition={{ duration: 0.45, ease: EASE }} className="overflow-hidden">
            <div className={`flex transition-colors duration-700 ${b === 1 || b === 2 ? 'bg-accent-soft' : ''}`}>
              <span className="w-9 shrink-0 pr-3 text-right text-fg-4 tabular-nums">4</span>
              <span className="truncate pl-4 text-fg-2">
                <Tag>&lt;script</Tag> <Attr>data-host</Attr>=<Str>"{host.split('.')[0]}…"</Str> <Attr>defer</Attr><Tag>&gt;</Tag>
              </span>
            </div>
          </motion.div>
          <div className="flex">
            <span className="w-9 shrink-0 pr-3 text-right text-fg-4 tabular-nums">{shown ? 5 : 4}</span>
            <span className="text-fg-2">
              <Tag>&lt;/head&gt;</Tag>
            </span>
          </div>
        </div>
      </Window>
      <AnimatePresence>
        {(seen > 0 || b === 3) && (
          <motion.div
            initial={{ opacity: 0, y: 8, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: 4, transition: { duration: 0.15 } }}
            transition={{ type: 'spring', duration: 0.4, bounce: 0 }}
            className="absolute -right-3 -bottom-5 flex items-center gap-2.5 rounded-[12px] bg-raised py-2 pr-3.5 pl-2.5 shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_12px_28px_-10px_oklch(from_var(--shadow-ink)_l_c_h/0.3)]"
          >
            <span className="flex size-7 items-center justify-center rounded-full bg-positive-soft text-positive-text">
              <Check className="size-3.5" strokeWidth={2.5} />
            </span>
            <span>
              <span className="block text-[12.5px] text-fg-1">{seen > 0 ? `${seen.toLocaleString()} page ${seen === 1 ? 'view' : 'views'}` : 'First page view'}</span>
              <span className="block text-[11.5px] text-fg-3">In your Cloudflare</span>
            </span>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

const Tag = ({ children }: { children: ReactNode }) => <span className="text-[oklch(0.55_0.13_255)]">{children}</span>
const Attr = ({ children }: { children: ReactNode }) => <span className="text-[oklch(0.55_0.12_300)]">{children}</span>
const Str = ({ children }: { children: ReactNode }) => <span className="text-[oklch(0.55_0.11_150)]">{children}</span>

function SceneReplays({ on }: { on: boolean }) {
  return (
    <Window title="Clearlook · Settings">
      <div className="flex items-center gap-3 px-4 py-4">
        <span className="min-w-0 flex-1">
          <span className="block text-[13px] text-fg-1">Record sessions</span>
          <span className="block text-[12px] text-fg-3">Free up to 1,000 a month. Text is hidden.</span>
        </span>
        <span className={`relative h-[22px] w-[38px] shrink-0 rounded-full transition-colors duration-200 ${on ? 'bg-accent' : 'bg-[var(--neutral-6)]'}`}>
          <motion.span initial={false} animate={{ x: on ? 18 : 2 }} transition={{ type: 'spring', duration: 0.3, bounce: 0 }} className="absolute top-[2px] left-0 size-[18px] rounded-full bg-white shadow-[0_1px_2px_oklch(0_0_0/0.2)]" />
        </span>
      </div>
      <div className="flex items-center gap-2 border-t border-[var(--neutral-4)] bg-[var(--neutral-1)] px-4 py-2.5 text-[12px] text-fg-3">
        <span className={`size-1.5 rounded-full ${on ? 'animate-pulse bg-danger motion-reduce:animate-none' : 'bg-[var(--neutral-5)]'}`} />
        {on ? 'Recording new visits' : 'Off'}
      </div>
    </Window>
  )
}
