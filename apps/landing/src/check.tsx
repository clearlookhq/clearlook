import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { Check, ChevronDown, Copy, FileDown, Globe, Link2, RefreshCw } from 'lucide-react'
import { siWhatsapp, siX } from 'simple-icons'
import { Button, buttonClass, Spinner } from '@platform/ui/components/primitives'
import { ActionMenu } from '@platform/ui/components/product'
import { Mark } from '../../app/web/Mark'
import { Block } from '../../app/web/components/Block'
import { Dialog } from '../../app/web/components/Dialog'
import { CopyField } from '../../app/web/components/CopyField'
import { selfTrack } from '../../app/web/lib/selftrack'
import { API, did, opened, source } from './did'
import { ago } from '../../app/web/lib/time'
import { AIAccess, BotsSee, CheckBoard } from '../../app/web/components/diagnosis/Evidence'
import { Cards, FixCard, FixDialog } from '../../app/web/components/diagnosis/Fixes'
import { LogoTile, LOOK, PLAIN, Poster, Scene } from '../../app/web/components/diagnosis/Poster'
import { BAND, SURFACE, VerdictPanel } from '../../app/web/components/diagnosis/Verdict'
import { Areas, CopyAll, Small, WhatWeRead, type Spot } from '../../app/web/components/diagnosis/Deep'
import { seenAs, small, type Report } from '../../app/web/components/diagnosis/types'
import { Paper } from '../../app/web/components/diagnosis/Paper'
import { Footer, Nav } from './Home'
import { SinceLast, WebKnows } from '../../app/web/components/diagnosis/Around'
import { First, KindLine } from '../../app/web/components/diagnosis/Goal'
import { kindOf, AskAround, LookUp, useKind } from './Goal'
import { Outside } from './Outside'
import { OnThePage } from '../../app/web/components/diagnosis/Marked'
import { Rival } from './Rival'
import './landing.css'
import './card'

/* ─────────────────────────────────────────────────────────
 * CLEARLOOK.DEV/CHECK (Diagnosis PRD, phase 2)
 *   ask       one field, no email, no account. Under it, the three
 *             things it looks at, drawn
 *   wait      what is being looked at now, as it happens
 *   report    the answer, then the site's own title, link, words and
 *             visitors as we got them, then the fixes
 *   share     a link, X, LinkedIn, WhatsApp, or one printed page
 *   end       one honest line and the way in
 *   address   /check/{domain}, so a report can be sent to someone
 * ───────────────────────────────────────────────────────── */

const APP = 'https://app.clearlook.dev'
const EASE = [0.32, 0.72, 0, 1] as const
const PAGE = 'mx-auto w-full max-w-[1120px] px-4 sm:px-8'

type View = { state: 'none' | 'checking' | 'ok' | 'refused'; host: string; steps?: string[]; refused?: { code: string; message: string }; led_to?: string; fresh: boolean; report?: Report; says?: string }
type Problem = { code: string; message: string }
type Conf = { on: boolean; site_key: string; lookup?: boolean }
const settings = (): Promise<Conf> => fetch(API + '/api/check').then((r) => r.json())

async function call(path: string, body?: unknown): Promise<View> {
  let res: Response
  try {
    res = await fetch(API + path, body ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : undefined)
  } catch {
    throw { code: 'unreachable', message: "We couldn't reach Clearlook. Check your connection, then try again." } satisfies Problem
  }
  const out = await res.json().catch(() => null)
  if (!res.ok || !out) throw (out?.message ? out : { code: 'failed', message: 'Something went wrong on our side. Try again.' }) as Problem
  return out
}

/* ── Cloudflare's test that someone is a person: loaded when the field is touched, shown only if it must ask ── */

type Turnstile = { render: (el: HTMLElement, o: Record<string, unknown>) => string; remove: (id: string) => void }
let script: Promise<Turnstile> | null = null
const turnstile = () =>
  (script ??= new Promise((ok, no) => {
    const s = document.createElement('script')
    s.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
    s.onload = () => ok((window as unknown as { turnstile: Turnstile }).turnstile)
    s.onerror = () => ((script = null), no(new Error('turnstile')))
    document.head.append(s)
  }))

/** a token, or why not. onAsk: Cloudflare wants its box ticked, so it has to be in sight */
async function person(key: string, box: HTMLElement, onAsk: (on: boolean) => void): Promise<string> {
  let id = ''
  let t: Turnstile | null = null
  let timer = 0
  try {
    return await new Promise<string>((ok, no) => {
      const wait = (ms: number) => (clearTimeout(timer), (timer = window.setTimeout(() => no(new Error('slow')), ms)))
      wait(20_000)
      turnstile()
        .then((x) => {
          t = x
          id = x.render(box, {
            sitekey: key,
            action: 'check',
            theme: 'light',
            appearance: 'interaction-only',
            callback: ok,
            'before-interactive-callback': () => (wait(180_000), onAsk(true)),
            'after-interactive-callback': () => (wait(20_000), onAsk(false)),
            'timeout-callback': () => no(new Error('not ticked')),
            'unsupported-callback': () => no(new Error('unsupported')),
            'error-callback': (code: string) => (no(new Error(String(code))), true),
          })
        })
        .catch(no)
    })
  } finally {
    clearTimeout(timer)
    onAsk(false)
    if (id) (t as Turnstile | null)?.remove(id)
  }
}

type Gate = { state: 'idle' | 'looking' | 'ask' | 'ok' | 'failed'; token: string }

/** the same test, started as soon as someone is at the field, so most people have passed before they press.
 *  key: null while we don't know it yet, '' when there is nothing to pass */
function useGate(key: string | null, on: boolean) {
  const box = useRef<HTMLDivElement>(null)
  const [gate, setGate] = useState<Gate>({ state: 'idle', token: '' })
  const [turn, setTurn] = useState(0)
  // once the box is out it stays where it is, ticked or not
  const [out, setOut] = useState(false)
  useEffect(() => {
    if (!key || !on) return
    let id = ''
    let t: Turnstile | null = null
    let gone = false
    const to = (state: Gate['state'], token = '') => !gone && setGate({ state, token })
    const slow = setTimeout(() => to('failed'), 25_000)
    to('looking')
    setOut(false)
    turnstile()
      .then((x) => {
        if (gone || !box.current) return
        t = x
        id = x.render(box.current, {
          sitekey: key,
          action: 'check',
          theme: 'light',
          appearance: 'interaction-only',
          callback: (token: string) => (clearTimeout(slow), to('ok', token)),
          'before-interactive-callback': () => (clearTimeout(slow), setOut(true), to('ask')),
          // it lasts five minutes, then Cloudflare asks again by itself
          'expired-callback': () => to('looking'),
          'timeout-callback': () => to('ask'),
          'unsupported-callback': () => to('failed'),
          'error-callback': () => (clearTimeout(slow), to('failed'), setTimeout(() => (id && t?.remove(id), (id = '')), 0), true),
        })
      })
      .catch(() => (clearTimeout(slow), to('failed')))
    return () => {
      gone = true
      clearTimeout(slow)
      if (id) t?.remove(id)
    }
  }, [key, on, turn])
  return { box, gate, out: out && gate.state !== 'failed', pass: key === '' || gate.state === 'ok', again: () => setTurn((n) => n + 1) }
}

/** /check/example.com → example.com */
const fromAddress = () => decodeURIComponent(location.pathname.replace(/^\/check\/?/, '').replace(/\/+$/, ''))

function App() {
  const [host, setHost] = useState(fromAddress)
  const [typed, setTyped] = useState(fromAddress)
  const [v, setV] = useState<View | null>(null)
  const [err, setErr] = useState<Problem | null>(null)
  const [busy, setBusy] = useState(false)
  const [conf, setConf] = useState<Conf | null>(null)
  const [ask, setAsk] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const mine = useRef(new Set<string>()) // the sites this person checked; any other report came from a link
  const told = useRef(new Set<string>())

  useEffect(opened, [])
  useEffect(() => {
    if (v?.state !== 'ok' || told.current.has(v.host)) return
    told.current.add(v.host)
    did('read', mine.current.has(v.host) ? 'own' : 'link')
  }, [v])
  useEffect(() => {
    settings()
      .then(setConf)
      .catch(() => setConf({ on: true, site_key: '' })) // pressing the button then says what is wrong
  }, [])
  useEffect(() => {
    const back = () => (setHost(fromAddress()), setTyped(fromAddress()), setV(null), setErr(null))
    addEventListener('popstate', back)
    return () => removeEventListener('popstate', back)
  }, [])

  // the report for this address, then again every second and a half while it is being made
  const read = useCallback(() => {
    call(`/api/check/${encodeURIComponent(host)}`)
      .then((x) => (setV(x), setErr(null)))
      .catch((e: Problem) => setErr(e))
  }, [host])
  useEffect(() => {
    if (host) read()
  }, [host, read])
  useEffect(() => {
    if (v?.state !== 'checking') return
    const t = setInterval(read, 1500)
    return () => clearInterval(t)
  }, [v?.state, read])
  useEffect(() => {
    document.title = v?.state === 'ok' && v.says ? `${v.host}: ${v.says}` : host ? `Check ${host} · Clearlook` : 'Free website check · Clearlook'
  }, [v, host])

  // the field under a report is for another site
  const done = v?.state === 'ok'
  useEffect(() => {
    if (done) setTyped('')
  }, [done, host])

  const start = async (url: string, anew = false, token = '') => {
    if (!url.trim() || busy) return
    setBusy(true)
    setErr(null)
    try {
      // pressed before the page knew whether to ask: ask now
      const key = (conf ?? (await settings().catch(() => null)))?.site_key
      if (key && !token && box.current) {
        token = await person(key, box.current, setAsk).catch(() => {
          throw { code: 'person', message: "Cloudflare couldn't confirm you're a person. Press the button to try again." } satisfies Problem
        })
      }
      const x = await call('/api/check', { url, token, again: anew, from: source })
      selfTrack('public_check', { kept: x.state === 'ok' })
      mine.current.add(x.host)
      if (x.host !== host) history.pushState(null, '', `/check/${x.host}`)
      setHost(x.host)
      setTyped(x.host)
      setV(x)
      scrollTo({ top: 0 })
    } catch (e) {
      setErr(e as Problem)
    } finally {
      setBusy(false)
    }
  }
  const refused = err ?? (v?.state === 'refused' ? v.refused : null)
  const form = (big: boolean, note?: string) => <Ask big={big} value={typed} onChange={setTyped} busy={busy} siteKey={conf ? (conf.site_key ?? '') : null} onSubmit={(token) => start(typed, false, token)} note={note} error={big ? refused?.message : undefined} />
  const raw = v?.state === 'ok' ? v.report : undefined
  const [kind, setKind] = useKind(raw)
  const rep = useMemo(() => raw && seenAs(raw, kind), [raw, kind])
  const view = v?.state === 'checking' ? 'wait' : rep ? 'report' : 'ask'
  return (
    <>
      <div className="min-h-dvh bg-panel text-fg-1 antialiased print:hidden">
        <Nav light />
        <main className={`${PAGE} pt-24 pb-28 sm:pt-28`}>
          {view === 'ask' && (
            <section className="pt-8 sm:pt-14">
              <h1 className="mx-auto max-w-[760px] text-center text-[40px] leading-[1.05] font-semibold tracking-[-0.035em] text-balance sm:text-[60px]">Can people find your website?</h1>
              <p className="mx-auto mt-5 max-w-[520px] text-center text-[17px] leading-[1.55] text-balance text-fg-2">See what Google and ChatGPT see, and what to fix first.</p>
              <div className="mx-auto mt-9 max-w-[560px]">
                {form(true, host && v?.state === 'none' ? `Nobody has checked ${host} lately.` : conf && !conf.on ? 'The public check opens soon.' : 'Free. No email, no account.')}
              </div>
              <Looks />
            </section>
          )}
          {view === 'wait' && v && <Wait v={v} />}
          {view === 'report' && rep && v && (
            <>
              <header className="flex flex-wrap items-end justify-between gap-x-6 gap-y-4 pb-6">
                <div className="min-w-0">
                  <h1 className="text-[26px] leading-8 font-semibold tracking-[-0.025em] break-words text-fg-1">{v.host}</h1>
                  <p className="mt-0.5 text-md text-fg-3">
                    {v.led_to && `It leads to ${v.led_to}. `}Checked {ago(rep.ran_at)}.{rep.saw && ` ${rep.saw.pages} ${rep.saw.pages === 1 ? 'page' : 'pages'} opened, ${rep.saw.crawlers} crawlers tried, ${rep.saw.seconds} seconds.`}
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <Button onClick={() => start(v.host, true)} disabled={busy} leading={<RefreshCw aria-hidden className={busy ? 'animate-spin motion-reduce:animate-none' : ''} />}>
                    Check again
                  </Button>
                  {!rep.quiet && <Share v={v} />}
                </div>
              </header>
              {refused && <p role="alert" className="mb-4 text-md text-danger-text">{refused.message}</p>}
              <Result lookup={!!conf?.lookup} v={v} rep={rep} kind={kind} onKind={setKind} onRetry={() => start(v.host, true)} onGone={setV} again={form(false)} />
            </>
          )}
          {/* on a report the button may be anywhere on the page, so the box comes to it */}
          {view === 'report' && (
            <div className={`fixed inset-x-4 bottom-6 z-50 mx-auto flex w-fit max-w-full flex-col items-center gap-3 rounded-[16px] bg-raised ${ask ? 'p-4 shadow-[0_0_0_1px_var(--neutral-6),0_24px_48px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.4)]' : ''}`}>
              {ask && <p role="status" className="text-md text-fg-1">Tick the box so we know you're a person.</p>}
              <div ref={box} />
            </div>
          )}
        </main>
        <Footer />
      </div>
      {rep && v && <Paper rep={rep} host={v.host} footer={<><Mark size={16} /> Made with Clearlook. Check any site free at clearlook.dev/check</>} />}
    </>
  )
}

function Ask({ big, value, onChange, onSubmit, siteKey, busy, note, error }: { big: boolean; value: string; onChange: (v: string) => void; onSubmit: (token: string) => void; siteKey: string | null; busy: boolean; note?: string; error?: string }) {
  const [here, setHere] = useState(false)
  const { box, gate, out, pass, again } = useGate(siteKey, here)
  // a token works once: after an answer that kept us here, get another
  const was = useRef(busy)
  useEffect(() => {
    if (was.current && !busy && gate.state === 'ok') again()
    was.current = busy
  }, [busy]) // eslint-disable-line react-hooks/exhaustive-deps
  const say =
    gate.state === 'failed' ? (
      <span className="text-danger-text">
        Cloudflare couldn't confirm you're a person.{' '}
        <button type="button" onClick={again} className="font-medium underline underline-offset-2">
          Try again
        </button>
      </span>
    ) : error ? (
      <span className="text-danger-text">{error}</span>
    ) : gate.state === 'ask' ? (
      'Tick the box, then press the button.'
    ) : (
      note
    )
  return (
    <div className={big ? '' : 'w-full max-w-[440px]'}>
      <form
        onSubmit={(e: FormEvent) => (e.preventDefault(), pass && onSubmit(gate.token))}
        className={`flex items-center gap-2 bg-raised shadow-[0_0_0_1px_var(--neutral-6),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.05),0_16px_32px_-20px_oklch(from_var(--shadow-ink)_l_c_h/0.3)] transition-shadow duration-150 focus-within:shadow-[0_0_0_2px_var(--accent)] ${big ? 'rounded-[16px] p-2 pl-4' : 'rounded-[12px] p-1.5 pl-3.5'}`}
      >
        <Globe aria-hidden className="size-5 shrink-0 text-fg-4" strokeWidth={1.75} />
        <input
          value={value}
          onChange={(e) => (setHere(true), onChange(e.target.value))}
          onFocus={() => setHere(true)}
          aria-label="Website address"
          placeholder="yoursite.com"
          inputMode="url"
          autoComplete="url"
          autoCapitalize="off"
          spellCheck={false}
          maxLength={2000}
          autoFocus={big && typeof matchMedia === 'function' && matchMedia('(hover: hover)').matches}
          className={`min-w-0 flex-1 bg-transparent text-fg-1 outline-none placeholder:text-fg-4 ${big ? 'h-11 text-[18px]' : 'h-9 text-[16px]'}`}
        />
        <Button type="submit" variant="primary" size={big ? 'lg' : 'md'} disabled={busy || !pass || !value.trim()}>
          {busy ? 'Starting' : big ? 'Check my site' : 'Check'}
        </Button>
      </form>
      <div ref={box} className={`flex justify-center ${out ? 'mt-4' : ''}`} />
      <p className={`text-center text-md text-balance text-fg-3 ${big ? 'mt-4 min-h-6' : say ? 'mt-3' : ''}`} role="status">
        {say}
      </p>
    </div>
  )
}

/* ── the three things it looks at, on a made-up bakery ── */

const BAKERY = {
  site: 'https://adasbakery.com',
  bots: [{ path: '/', words: 0, empty: true, shot: false, page: { words: 0, text: '', title: "Ada's Bakery: fresh bread in Yaba", description: 'Sourdough, agege bread and cakes, baked every morning.', h1: ["Ada's Bakery"], og: null } }],
  access: [
    ['Google', 'allowed'],
    ['OpenAI', 'blocked_host'],
    ['Perplexity', 'blocked_host'],
  ].map(([operator, status]) => ({ name: operator, label: operator, operator, purpose: 'search', status, why: '' })),
} as unknown as Report
const LOOKS = [
  { id: 'A6', look: LOOK.found, title: 'What bots read', text: 'Some sites look full to people and arrive empty to Google.' },
  { id: 'A7', look: LOOK.stayed, title: 'Who gets in', text: 'Hosts often turn ChatGPT away without telling you.' },
  { id: 'C3', look: LOOK.clicked, title: 'How your link looks', text: 'A bare link in a chat gets fewer taps.' },
]

function Looks() {
  return (
    <div className={`${BAND} mt-14 sm:mt-20`}>
      <div className="grid gap-1 lg:grid-cols-3">
        {LOOKS.map((x) => (
          <article key={x.id} className={`${SURFACE} overflow-hidden`}>
            <Poster {...x.look} className="m-1 flex h-[248px] items-center justify-center rounded-[6px]">
              <div aria-hidden className="scale-[0.86]">
                <Scene rep={BAKERY} projectId="" issue={{ id: x.id, pages: ['/'] }} />
              </div>
            </Poster>
            <div className="px-5 pt-3 pb-5">
              <h2 className="text-lg font-semibold tracking-[-0.01em] text-fg-1">{x.title}</h2>
              <p className="mt-1 text-md text-pretty text-fg-2">{x.text}</p>
            </div>
          </article>
        ))}
      </div>
    </div>
  )
}

/* ── while it looks ── */

const WHO = ['Google', 'OpenAI', 'Anthropic', 'Perplexity', 'Microsoft', 'Apple']

function Wait({ v }: { v: View }) {
  const still = useReducedMotion()
  const steps = v.steps ?? []
  return (
    <section className={`${BAND} mx-auto mt-6 max-w-[920px] sm:mt-12`} role="status" aria-live="polite">
      <div className={`${SURFACE} grid overflow-hidden md:grid-cols-2`}>
        <div className="order-last px-6 py-7 sm:px-8 sm:py-9 md:order-first">
          <h1 className="text-[26px] leading-8 font-semibold tracking-[-0.025em] text-balance break-words text-fg-1">Looking at {v.host}</h1>
          <p className="mt-1.5 text-md text-fg-3">About a minute. One page a second, so we never slow it down.</p>
          <ul className="mt-6 flex min-h-[232px] flex-col gap-2.5">
            <AnimatePresence initial={false}>
              {(steps.length ? steps : ['Waiting for a turn']).map((x) => x.split('\t')).map(([s, found], i, all) => (
                <motion.li key={s} className="flex items-center gap-2.5 text-md" initial={{ opacity: 0, y: 6, filter: 'blur(3px)' }} animate={{ opacity: 1, y: 0, filter: 'blur(0px)' }} transition={{ duration: 0.35, ease: EASE }}>
                  {i < all.length - 1 ? <Check className="size-4 shrink-0 text-positive-text" aria-hidden /> : <span className="flex size-4 shrink-0 items-center justify-center"><Spinner size={16} /></span>}
                  <span className={i < all.length - 1 && !found ? 'text-fg-3' : 'text-fg-1'}>{s}</span>
                  {found && <span className="ml-auto pl-3 text-right whitespace-nowrap text-fg-3 tabular-nums">{found}</span>}
                </motion.li>
              ))}
            </AnimatePresence>
          </ul>
        </div>
        <Poster {...PLAIN} className="m-1 flex min-h-[250px] flex-col items-center justify-center gap-8 rounded-[6px] px-6">
          <div aria-hidden className="flex items-center gap-2 rounded-full bg-raised py-2 pr-4 pl-3 text-md font-medium text-fg-1 shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]">
            <Globe className="size-4 text-fg-3" strokeWidth={1.75} /> <span className="max-w-[240px] truncate">{v.host}</span>
          </div>
          <div aria-hidden className="grid grid-cols-3 gap-4">
            {WHO.map((o, i) => (
              <motion.span key={o} animate={still ? undefined : { y: [0, -5, 0] }} transition={{ duration: 2.4, delay: i * 0.2, repeat: Infinity, ease: 'easeInOut' }}>
                <LogoTile r={{ operator: o, state: 'in' }} size={54} />
              </motion.span>
            ))}
          </div>
        </Poster>
      </div>
    </section>
  )
}

/* ── the report ── */

const install = (host: string) => `${APP}/signup?site=${encodeURIComponent(host)}`

function Private({ open, onClose, host, onGone }: { open: boolean; onClose: () => void; host: string; onGone: (v: View) => void }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const look = async () => {
    setBusy(true)
    setErr('')
    try {
      onGone(await call(`/api/check/${host}/private`, {}))
    } catch (e) {
      setErr((e as Problem).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="Keep this report private"
      help={`Add these two lines to ${host}/robots.txt.`}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" onClick={look} disabled={busy}>
            {busy ? 'Reading robots.txt' : 'I added them'}
          </Button>
        </>
      }
    >
      <CopyField label="In robots.txt" text={'User-agent: Clearlook-Check\nDisallow: /'} />
      {err && <p role="alert" className="pt-3 text-md text-danger-text">{err}</p>}
      <p className="pt-3 pb-1 text-md text-pretty text-fg-2">
        On Clearlook already? Press Hide it at the end of Diagnosis. Or write to{' '}
        <a className="underline underline-offset-2" href="mailto:hello@clearlook.dev">
          hello@clearlook.dev
        </a>
        .
      </p>
    </Dialog>
  )
}

function Result({ v, rep, kind, onKind, onRetry, onGone, again, lookup }: { lookup: boolean; v: View; rep: Report; kind: string; onKind: (k: string) => void; onRetry: () => void; onGone: (v: View) => void; again: ReactNode }) {
  const [at, setAt] = useState<string | null>(null)
  const [all, setAll] = useState(false)
  const [yours, setYours] = useState(false)
  const [bots, setBots] = useState(false)
  const [spot, setSpot] = useState<Spot | null>(null)
  const [aside, put] = useAside(v.host)
  const shots = `${API}/api/check/${v.host}`
  // what someone called wrong or intended is out of their way, here and only here
  const every = [...rep.issues, ...rep.possible].filter((i) => !aside.includes(i.id))
  const open = rep.issues.filter((i) => every.includes(i) && !small(i))
  const doubts = rep.possible.filter((i) => every.includes(i) && !small(i))
  const shown = all ? open : open.slice(0, 3)
  const maybes = open.length > 0 && open.length + doubts.length <= 3 ? doubts : []
  const said = (said: 'wrong' | 'intentional' | 'helped') => {
    if (!at) return
    call(`/api/check/${v.host}/said`, { finding: at, said }).catch(() => {}) // a word of thanks isn't worth an error
    if (said !== 'helped') put([...aside, at])
  }
  const card = (i: Report['issues'][number], rank?: number, wide = false) => <FixCard key={i.id} wide={wide} issue={i} rep={rep} projectId={shots} rank={rank} onOpen={() => setAt(i.id)} />
  const seen = rep.verdict.state !== 'unreachable' && rep.verdict.state !== 'blocked_check'
  return (
    <div className="flex flex-col">
      <SinceLast since={rep.since} />
      {rep.goal && <KindLine goal={rep.goal} kind={kind} onKind={onKind} onWants={(t) => {
        const k = kindOf(rep, t)
        if (!k) return "We couldn't tell what kind of site that is. Choose the closest one from the list."
        onKind(k)
      }} />}
      {rep.quiet && <p className="mb-3 px-1 text-lg text-pretty text-fg-2">For a site like this we only look at the technical side.</p>}
      <VerdictPanel rep={rep} projectId={shots} canEdit={false} onWrong={() => {}} onNext={() => (rep.verdict.next?.kind === 'retry' ? onRetry() : rep.verdict.next?.kind === 'install' ? (did('install', 'answer', { from: 'answer' }), (location.href = install(v.host))) : setAt(rep.verdict.cause ?? null))} />
      {rep.goal && <First goal={rep.goal} kind={kind} />}
      {open.length > 0 && (
        <Cards
          title="Fix these first"
          help={open.length > 3 && !all ? `The three that matter most of ${open.length}.` : undefined}
          action={
            <span className="flex flex-wrap items-center gap-2">
              <CopyAll rep={rep} issues={open} onUse={() => did('prompt', 'all', { tool: 'all' })} />
              {open.length > 3 && (
                <Button size="sm" onClick={() => setAll(!all)}>
                  {all ? 'Show three' : `Show all ${open.length}`}
                </Button>
              )}
            </span>
          }
        >
          {shown.map((i, k) => card(i, k + 1, shown.length + maybes.length === 1))}
          {maybes.map((i) => card(i))}
        </Cards>
      )}
      {doubts.length > maybes.length && !(doubts.length === 1 && doubts[0].id === rep.verdict.cause) && (
        <Cards title="Maybe" help="We saw these, but can't be sure they cost visitors.">
          {doubts.map((i) => card(i, undefined, doubts.length === 1))}
        </Cards>
      )}
      {seen && <OnThePage issues={every} rep={rep} projectId={shots} onOpen={setAt} />}
      {seen && <Areas areas={rep.areas?.[kind] ?? rep.areas?.['']} issues={every} onOpen={setAt} />}
      <Small issues={every.filter(small)} onOpen={setAt} />
      {seen && <Outside rep={rep} onFix={setAt} />}
      {seen && !rep.quiet && <Rival key={v.host} host={v.host} kind={kind} api={API} />}
      {seen && lookup && <LookUp host={v.host} api={API} />}
      {seen && <WebKnows web={rep.web} />}
      {seen && <AskAround host={v.host} kind={kind} />}
      {seen && (
        <div className="mt-6 flex justify-center">
          <Button aria-expanded={bots} onClick={() => (!bots && did('technical'), setBots(!bots))} trailing={<ChevronDown className={`transition-transform duration-200 ${bots ? 'rotate-180' : ''}`} />}>
            {bots ? 'Hide the technical checks' : 'Show the technical checks'}
          </Button>
        </div>
      )}
      {seen && bots && (
        <>
          {(rep.bots ?? []).length > 1 && <BotsSee rep={rep} projectId={shots} />}
          <AIAccess rep={rep} />
          <Seen rep={rep} />
        </>
      )}
      {seen && <WhatWeRead rep={rep} issues={every} spot={spot} />}

      {/* the one honest line, and the way in */}
      <section aria-label="See the rest" className={`${BAND} mt-6`}>
        <div className={`${SURFACE} grid overflow-hidden lg:grid-cols-[minmax(0,1fr)_minmax(0,420px)]`}>
          <div className="px-6 py-8 sm:px-8 sm:py-10">
            <h2 className="max-w-[460px] text-[26px] leading-8 font-semibold tracking-[-0.025em] text-balance text-fg-1">What we can't measure from outside</h2>
            <p className="mt-2.5 max-w-[420px] text-lg leading-6 text-pretty text-fg-2">{rep.script ? 'This site already uses Clearlook. If it is yours, the rest is in your account.' : 'Install Clearlook to see what real visitors do. It is free, and one line of code.'}</p>
            <div className="mt-6 flex flex-wrap items-center gap-3">
              <a href={rep.script ? APP : install(v.host)} onClick={() => did('install', 'end', { from: 'end' })} className={buttonClass({ variant: 'primary', size: 'lg' })}>
                {rep.script ? 'Open Clearlook' : 'See my real visitors'}
              </a>
              <Button size="lg" variant="ghost" onClick={() => setYours(true)}>
                Keep this report private
              </Button>
            </div>
          </div>
          <Poster {...LOOK.converted} className="m-1 flex min-h-[200px] items-center justify-center rounded-[6px] px-5 py-7 max-lg:order-first">
            <ul className="flex w-full max-w-[300px] flex-col gap-2.5">
              {['Which channel brings buyers', 'Where people give up', 'How fast it is for them', 'Whether your fix worked'].map((t) => (
                <li key={t} className="flex items-center gap-3 rounded-[12px] bg-raised px-3.5 py-3 text-md font-medium text-fg-1 shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]">
                  <Check aria-hidden className="size-4 shrink-0 text-positive-text" strokeWidth={2.5} /> {t}
                </li>
              ))}
            </ul>
          </Poster>
        </div>
      </section>
      <div className="mt-10 flex flex-col items-center gap-3">
        <p className="text-md text-fg-2">Check another site</p>
        {again}
      </div>

      <FixDialog issue={[...rep.issues, ...rep.possible].find((i) => i.id === at) ?? null} possible={rep.possible.some((i) => i.id === at)} rep={rep} projectId={shots} onClose={() => setAt(null)} onChanged={() => {}} canEdit={false} onPrompt={(tool) => did('prompt', tool, { tool })} onSpot={setSpot} onSaid={said} />
      <Private open={yours} onClose={() => setYours(false)} host={v.host} onGone={onGone} />
    </div>
  )
}

/** findings this person put aside on this site, remembered in this browser only */
function useAside(host: string) {
  const key = `clearlook-check-aside:${host}`
  const [ids, setIds] = useState<string[]>(() => {
    try {
      return JSON.parse(localStorage.getItem(key) ?? '[]')
    } catch {
      return []
    }
  })
  return [ids, (x: string[]) => {
    setIds(x)
    try {
      localStorage.setItem(key, JSON.stringify(x))
    } catch {
      /* a private window: until it is closed, then */
    }
  }] as const
}

/** the checks we could make from outside; the rest need the owner and would only be grey squares */
function Seen({ rep }: { rep: Report }) {
  const known = rep.checks.filter((c) => c.status !== 'unknown')
  if (!known.length) return null
  return (
    <Block title="Every check" help="Press a square to see what we saw.">
      <CheckBoard checks={known} />
    </Block>
  )
}

const brand = (d: string) => (
  <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden>
    <path d={d} />
  </svg>
)
const LINKEDIN = 'M20.45 20.45h-3.56v-5.57c0-1.33-.02-3.04-1.85-3.04-1.85 0-2.14 1.45-2.14 2.94v5.67H9.35V9h3.41v1.56h.05c.48-.9 1.64-1.85 3.37-1.85 3.6 0 4.27 2.37 4.27 5.46zM5.34 7.43a2.06 2.06 0 1 1 0-4.13 2.06 2.06 0 0 1 0 4.13M7.12 20.45H3.56V9h3.56zM22.22 0H1.77C.79 0 0 .77 0 1.73v20.54C0 23.23.79 24 1.77 24h20.45c.98 0 1.78-.77 1.78-1.73V1.73C24 .77 23.2 0 22.22 0'

function Share({ v }: { v: View }) {
  const [done, setDone] = useState(false)
  const url = `https://clearlook.dev/check/${v.host}`
  const say = `${v.host}: ${v.says}`
  const to = (how: string, href: string) => () => (did('shared', how, { how }), open(href, '_blank', 'noopener'))
  return (
    <ActionMenu
      label="Share this report"
      text={done ? 'Link copied' : 'Share'}
      icon={done ? <Check aria-hidden /> : <Link2 aria-hidden />}
      actions={[
        { id: 'copy', label: 'Copy link', icon: <Copy />, run: () => (navigator.clipboard?.writeText(url), did('shared', 'link', { how: 'link' }), setDone(true), setTimeout(() => setDone(false), 1800)) },
        { id: 'whatsapp', label: 'WhatsApp', icon: brand(siWhatsapp.path), run: to('whatsapp', `https://wa.me/?text=${encodeURIComponent(`${say} ${url}`)}`) },
        { id: 'x', label: 'X', icon: brand(siX.path), run: to('x', `https://x.com/intent/post?text=${encodeURIComponent(say)}&url=${encodeURIComponent(url)}`) },
        { id: 'linkedin', label: 'LinkedIn', icon: brand(LINKEDIN), run: to('linkedin', `https://www.linkedin.com/sharing/share-offsite/?url=${encodeURIComponent(url)}`) },
        { id: 'pdf', label: 'Save as PDF', icon: <FileDown />, run: () => (did('shared', 'pdf', { how: 'pdf' }), setTimeout(() => print(), 150)) },
      ]}
    />
  )
}

createRoot(document.getElementById('root')!).render(<App />)
