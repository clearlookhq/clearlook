/* ─────────────────────────────────────────────────────────
 * @platform/web core (PRD 8.1 to 8.9)
 *
 * Rules this file keeps:
 *   - consent-free by default: no cookie, no storage, no device id
 *   - every public call is wrapped; nothing thrown here reaches the page
 *   - no remote code, ever; this bundle is the whole SDK
 *   - batches flush at 20 events, 2 s, or when the page hides
 *   - 429 / 503 retry with backoff and the same ids
 * ───────────────────────────────────────────────────────── */

declare const __VERSION__: string
declare const __REPLAY_SRI__: string
declare const __FLAGS_SRI__: string
const VERSION = typeof __VERSION__ === 'string' ? __VERSION__ : '0.0.0'
const REPLAY_SRI = typeof __REPLAY_SRI__ === 'string' ? __REPLAY_SRI__ : ''
const FLAGS_SRI = typeof __FLAGS_SRI__ === 'string' ? __FLAGS_SRI__ : ''

type Props = Record<string, unknown>
type Mode = 'consent_free' | 'identified'
type Event = { id: string; event: string; timestamp: string; device_id?: string; session_id?: string; user_id?: string; groups?: Record<string, string>; properties: Props }

export type Options = {
  /** write key, pk_live_… */
  key: string
  /** your instance, e.g. https://data.example.com (defaults to the script's origin) */
  host?: string
  /** record $pageview on load and on SPA route changes (default true) */
  pageviews?: boolean
  /** query parameters removed from URLs before sending */
  stripParams?: string[]
  /** called when the server rejects events or the key; never throws */
  onError?: (e: { code: string; message: string }) => void
  /** extra properties on every event */
  properties?: Props
  /** the deploy this page came from, like a commit SHA (VERCEL_GIT_COMMIT_SHA) or 1.4.2: sent on every
   *  event as $release, so Clearlook can say which deploy changed something (from 0.3.0) */
  release?: string
  /** a click on a link to another site sends "outbound_link" {url} (default off) */
  outbound?: boolean
  /** a click on a file link (pdf, zip, docx and the like, or <a download>) sends "file_download" {url, ext};
   *  true uses the usual extensions, a list replaces them (default off) */
  downloads?: boolean | string[]
  /** a submitted form sends "form_submit" {form}: the form's id, name or action, never what was typed (default off) */
  forms?: boolean
  /** contact taps and reading (from 0.4.0, default on): a WhatsApp, phone, SMS, email, Telegram, Messenger or
   *  DM link sends $contact {channel}, never the number or address; a form with an email, phone or
   *  message box is a "form" contact; each page sends $pageleave {$scroll_depth, $engaged_ms}. false turns both off. */
  contacts?: boolean
  /** session replay (PRD 11): on when the project turns it on, in identified mode only; false keeps it off
   *  here; an object adds unmask and block selectors and the like */
  replay?: false | ReplayCode
  /** feature flags (from 0.3.12): true when the project has active flags (the snippet's data-flags);
   *  the flags module and this visitor's rules load in parallel at startup, so variants are ready
   *  before first paint. Without it, flag() returns your fallback and nothing more loads. */
  flags?: boolean
  /** flag values rendered on your server, used until the rules arrive (no flicker on first paint) */
  flagsBootstrap?: Record<string, unknown>
}

/** what only code may set: unmasking lives in code or markup, never in remote config (SR-09) */
type ReplayCode = { unmask?: string[]; block?: string[]; urlParamAllowList?: string[]; console?: ('log' | 'info' | 'warn' | 'error')[]; workerUrl?: string; mutationLimit?: number }
/** the project's recording rules, from the server (SR-39) */
type ReplayRules = { enabled: boolean; sample_rate: number; min_duration_ms: number; url_block_list: string[]; url_triggers: string[] }

const DEFAULT_STRIP = ['token', 'access_token', 'auth', 'password', 'pass', 'email', 'code', 'state', 'session', 'key', 'secret', 'jwt']
const FLUSH_AT = 20
const FLUSH_MS = 2000
const SESSION_IDLE = 30 * 60_000

/* ── tiny helpers ───────────────────────────────────────── */

const hex = (n: number) => {
  const a = new Uint8Array(n)
  crypto.getRandomValues(a)
  return Array.from(a, (b) => b.toString(16).padStart(2, '0')).join('')
}

/** UUIDv7: 48-bit ms timestamp, version 7, variant 10, random rest */
export function uuidv7() {
  const t = Date.now().toString(16).padStart(12, '0')
  const r = hex(10)
  const variant = ((parseInt(r[3], 16) & 0x3) | 0x8).toString(16)
  return `${t.slice(0, 8)}-${t.slice(8)}-7${r.slice(0, 3)}-${variant}${r.slice(4, 7)}-${r.slice(7, 19)}`
}

function safe<A extends unknown[], R>(fn: (...a: A) => R, fallback?: R) {
  return (...a: A): R => {
    try {
      return fn(...a)
    } catch (e) {
      try {
        state?.opts.onError?.({ code: 'sdk_error', message: String((e as Error)?.message ?? e) })
      } catch {
        /* never rethrow */
      }
      return fallback as R
    }
  }
}

function cleanUrl(href: string, strip: string[]) {
  try {
    const u = new URL(href)
    for (const k of [...u.searchParams.keys()]) if (strip.includes(k.toLowerCase())) u.searchParams.delete(k)
    return u.toString()
  } catch {
    return href
  }
}

const store = {
  get(k: string) {
    try {
      return localStorage.getItem(k)
    } catch {
      return null
    }
  },
  set(k: string, v: string) {
    try {
      localStorage.setItem(k, v)
    } catch {
      /* private mode */
    }
  },
  clear() {
    try {
      for (const k of ['_pf_d', '_pf_s', '_pf_u']) localStorage.removeItem(k)
    } catch {
      /* ignore */
    }
  },
}

/* ── state ──────────────────────────────────────────────── */

type State = {
  opts: Required<Pick<Options, 'key' | 'host' | 'pageviews' | 'stripParams'>> & Options
  mode: Mode
  queue: Event[]
  timer: ReturnType<typeof setTimeout> | null
  backoff: number
  off?: boolean // the server is paused (incident switch): nothing more is sent from this page
  userId?: string
  groups: Record<string, string>
  lastPath?: string
  replay?: 'loading' | 'on' | 'off'
  /** what identify() and group() said, kept in memory only, for flag rules */
  traits: Props
  accountTraits: Props
}
let state: State | null = null

function identity() {
  if (!state || state.mode === 'consent_free') return {}
  let device = store.get('_pf_d')
  if (!device) store.set('_pf_d', (device = uuidv7()))
  const now = Date.now()
  let s = null as null | { id: string; last: number }
  try {
    s = JSON.parse(store.get('_pf_s') ?? 'null')
  } catch {
    s = null
  }
  if (!s || now - s.last > SESSION_IDLE) s = { id: uuidv7(), last: now }
  s.last = now
  store.set('_pf_s', JSON.stringify(s))
  return { device_id: device, session_id: s.id, user_id: state.userId ?? store.get('_pf_u') ?? undefined }
}

function base(): Props {
  const p: Props = {}
  try {
    p.$current_url = cleanUrl(location.href, state!.opts.stripParams)
    p.$pathname = location.pathname
    p.$host = location.host
    p.$title = document.title.slice(0, 200)
    p.$screen_width = screen.width
    p.$screen_height = screen.height
    p.$language = (navigator.language || '').slice(0, 20)
    try {
      p.$timezone = Intl.DateTimeFormat().resolvedOptions().timeZone
    } catch {
      /* no Intl */
    }
    p.$viewport_width = innerWidth
    const ref = document.referrer
    if (ref) p.$referrer = cleanUrl(ref, state!.opts.stripParams)
    if ((navigator as { globalPrivacyControl?: boolean }).globalPrivacyControl) p.$gpc = true
  } catch {
    /* non-browser */
  }
  return p
}

/* ── transport ──────────────────────────────────────────── */

function endpoint() {
  return `${state!.opts.host.replace(/\/$/, '')}/v1/b?key=${encodeURIComponent(state!.opts.key)}`
}

function schedule(ms = FLUSH_MS) {
  if (!state || state.timer) return
  state.timer = setTimeout(() => {
    if (state) state.timer = null
    flush()
  }, ms)
}

async function send(events: Event[], beacon: boolean) {
  const body = JSON.stringify({ sent_at: new Date().toISOString(), lib: { name: '@platform/web', version: VERSION }, events })
  if (beacon && navigator.sendBeacon && navigator.sendBeacon(endpoint(), new Blob([body], { type: 'text/plain' }))) return
  let res: Response
  try {
    // text/plain avoids a CORS preflight; keepalive lets it outlive the page
    res = await fetch(endpoint(), { method: 'POST', body, headers: { 'Content-Type': 'text/plain' }, keepalive: body.length < 60_000, credentials: 'omit' })
  } catch {
    return retry(events, 0)
  }
  // the server's incident switch (security PRD 9.2): collection is paused, so stop for this page
  if (res.status === 503) {
    const j = await res.clone().json().catch(() => ({}))
    if (j.code === 'intake_paused') return pause()
  }
  if (res.status === 429 || res.status === 503 || res.status >= 500) {
    return retry(events, Number(res.headers.get('Retry-After')) || 0)
  }
  state!.backoff = 0
  if (res.status !== 200) {
    const j = await res.json().catch(() => ({}))
    state!.opts.onError?.({ code: j.code ?? String(res.status), message: j.message ?? 'rejected' })
  }
}

function retry(events: Event[], after: number) {
  if (!state) return
  state.queue.unshift(...events.slice(0, 1000 - state.queue.length))
  state.backoff = Math.min(60_000, Math.max(1000, state.backoff * 2 || 1000))
  const wait = Math.max(after * 1000, state.backoff * (0.8 + Math.random() * 0.4))
  if (state.timer) clearTimeout(state.timer)
  state.timer = null
  schedule(wait)
}

/** the server said it is paused: drop what is queued, send nothing more on this page */
function pause() {
  if (!state) return
  state.off = true
  state.queue = []
  if (state.timer) clearTimeout(state.timer)
  state.timer = null
  safe(() => recorder()?.stop())()
}

const flush = safe((beacon: boolean = false) => {
  if (!state || state.off) return void (state && (state.queue = []))
  if (!state.queue.length) return
  const batch = state.queue.splice(0, 1000)
  void send(batch, beacon)
})

/* ── session replay: rules from the server, recorder loaded only when sampled in (SR-02, SR-39) ── */

type Recorder = { start: (o: unknown) => void; stop: () => void }
const recorder = () => (window as unknown as { platformReplay?: Recorder }).platformReplay

/** a stable 0..1 from the session id, so the browser and the server agree on sampling */
function sampleOf(id: string) {
  let h = 2166136261
  for (let i = 0; i < id.length; i++) h = Math.imul(h ^ id.charCodeAt(i), 16777619)
  return (h >>> 0) / 4294967296
}

const health = (reason: string, props: Props = {}) => capture('replay_health', { reason, ...props })

/** the project's rules, fetched once per page (the browser caches them for a minute) */
let rulesP: Promise<{ replay?: ReplayRules; heatmaps?: boolean; inventory?: boolean; off?: boolean; survey?: { question: string; options: string[] } | null } | null> | null = null
function rules() {
  if (!rulesP && state)
    rulesP = fetch(`${state.opts.host.replace(/\/$/, '')}/v1/c?key=${encodeURIComponent(state.opts.key)}`, { credentials: 'omit' })
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => ((rulesP = null), null))
  return rulesP ?? Promise.resolve(null)
}

const replayOn = safe(() => {
  if (!state || state.opts.replay === false || state.mode !== 'identified' || state.replay || store.get('clearlook_optout') === '1') return
  const ids = identity() as { session_id?: string }
  if (!ids.session_id) return
  // a browser that asks not to be tracked is never recorded (its visits still count, anonymously)
  const dnt = (navigator as { doNotTrack?: string }).doNotTrack ?? (window as { doNotTrack?: string }).doNotTrack
  if (dnt === '1' || dnt === 'yes') return ((state.replay = 'off'), health('do_not_track'))
  state.replay = 'loading'
  const host = state.opts.host.replace(/\/$/, '')
  rules()
    .then((j: { replay?: ReplayRules } | null) => {
      const rules = j?.replay
      if (!state || state.mode !== 'identified' || state.replay !== 'loading') return
      if (!rules?.enabled) return ((state.replay = 'off'), health('not_enabled'))
      const url = location.href
      const glob = (g: string) => new RegExp('^' + g.split('*').map((x) => x.replace(/[.+?^${}()|[\]\\]/g, '\\$&')).join('.*') + '$')
      if (rules.url_block_list.some((g) => glob(g).test(url))) return ((state.replay = 'off'), health('rule_not_matched', { rule: 'url_block_list' }))
      if (rules.url_triggers.length && !rules.url_triggers.some((g) => glob(g).test(url))) return ((state.replay = 'off'), health('rule_not_matched', { rule: 'url_triggers' }))
      if (sampleOf(ids.session_id!) >= rules.sample_rate) return ((state.replay = 'off'), health('sampled_out'))
      const go = () => {
        if (!state || state.mode !== 'identified') return
        const code = (state.opts.replay || {}) as ReplayCode
        recorder()?.start({ ...code, host, key: state.opts.key, sessionId: ids.session_id, minDurationMs: rules.min_duration_ms, capture })
        state.replay = 'on'
      }
      if (recorder()) return go()
      const el = document.createElement('script')
      el.src = `${host}/s/${VERSION}/r.js`
      if (REPLAY_SRI) {
        el.integrity = REPLAY_SRI
        el.crossOrigin = 'anonymous'
      }
      el.async = true
      el.onload = go
      el.onerror = () => {
        if (state) state.replay = 'off'
        health('script_load_failed', { error: 'blocked_or_failed' })
      }
      document.head.appendChild(el)
    })
    .catch(() => {
      if (state) state.replay = undefined // the next page tries again
    })
})

const replayOff = safe(() => {
  recorder()?.stop()
  if (state) state.replay = undefined
})

/* ── heatmaps (PRD 11.10): clicks and how far down people read; no identifier, so also in
 *  consent-free mode. Coordinates: x as a share of the page width, y in page pixels; a click in a
 *  scrolling box is also kept relative to that box, and the open dialog is named (SR-36). ── */

type HeatClick = { x: number; y: number; s: string; a?: string; l?: string; c?: string; cx?: number; cy?: number }
/** att: seconds each twentieth of the page was on screen (attention, from 0.4.1) */
let heat: { clicks: HeatClick[]; depth: number; path: string; att: number[] } | null = null
const noAtt = () => new Array<number>(20).fill(0)

/** a short, stable selector: data-testid, then id, then up to four tag:nth-of-type steps */
function sel(el: Element | null): string {
  const parts: string[] = []
  while (el && el.nodeType === 1 && el !== document.body && parts.length < 4) {
    const t = el.getAttribute('data-testid')
    if (t) return [`[data-testid="${t}"]`, ...parts].join(' > ')
    if (el.id && !/\d{4,}/.test(el.id)) return [`#${el.id}`, ...parts].join(' > ')
    let i = 1
    for (let p = el.previousElementSibling; p; p = p.previousElementSibling) if (p.tagName === el.tagName) i++
    parts.unshift(`${el.tagName.toLowerCase()}:nth-of-type(${i})`)
    el = el.parentElement
  }
  return parts.join(' > ')
}

/** the thing people meant to click: a button, a link, or anything marked as one */
const CLICKABLE = 'button,a[href],[role=button],[data-heat-label]'

/** a name the site gave the clicked thing: data-heat-label, or its aria-label. Never the visible
 *  words, which can hold a person's name or pay details; never inside anything masked or a form field. */
function heatText(el: Element | null): string | undefined {
  if (!el || el.closest('[data-replay-mask],[data-replay-block],[contenteditable=""],[contenteditable=true],input,textarea,select')) return
  const raw = el.getAttribute('data-heat-label') || el.getAttribute('aria-label') || ''
  return raw.replace(/\s+/g, ' ').trim().slice(0, 60).trim() || undefined
}

/** the page as boxes, for a heatmap without a recording: where headings, text, buttons, links,
 *  images and fields sit, and their size. Never a word or a picture. Once per page and layout in
 *  this page's life, held in memory (nothing is written to the device). */
const laidOut = new Set<string>()
const BOX: [string, string][] = [
  ['h1,h2,h3,h4', 'heading'],
  ['button,[role=button],input[type=submit],input[type=button]', 'button'],
  ['input,textarea,select', 'field'],
  ['img,svg,video,canvas,picture', 'image'],
  ['a[href]', 'link'],
  ['p,li,blockquote,figcaption,td,label', 'text'],
  ['header,nav,footer,aside,section,article,form', 'block'],
]
function wireframe() {
  const out: { k: string; x: number; y: number; w: number; h: number }[] = []
  const seen = new Set<Element>()
  for (const [q, k] of BOX) {
    for (const el of Array.from(document.querySelectorAll(q)).slice(0, 400)) {
      if (seen.has(el) || out.length >= 600) continue
      seen.add(el)
      const r = el.getBoundingClientRect()
      if (r.width < 4 || r.height < 4) continue
      out.push({ k, x: Math.round(r.left + scrollX), y: Math.round(r.top + scrollY), w: Math.round(r.width), h: Math.round(r.height) })
    }
  }
  return out
}

const flushHeat = safe(() => {
  if (!state || !heat || (!heat.clicks.length && !heat.depth) || store.get('clearlook_optout') === '1') return
  const b: Record<string, unknown> = { path: heat.path, vw: innerWidth, dw: document.documentElement.scrollWidth, dh: document.documentElement.scrollHeight, clicks: heat.clicks, depth: heat.depth }
  if (heat.att.some((x) => x > 0)) b.att = heat.att
  const lk = `${heat.path} ${innerWidth < 768 ? 'm' : innerWidth < 1280 ? 't' : 'd'}`
  if (!laidOut.has(lk)) {
    laidOut.add(lk)
    b.layout = safe(wireframe, [])()
  }
  const body = JSON.stringify(b)
  heat.clicks = []
  heat.depth = 0
  heat.att = noAtt()
  const url = `${state.opts.host.replace(/\/$/, '')}/v1/h?key=${encodeURIComponent(state.opts.key)}`
  if (!(navigator.sendBeacon && navigator.sendBeacon(url, new Blob([body], { type: 'text/plain' })))) void fetch(url, { method: 'POST', body, keepalive: true, credentials: 'omit' }).catch(() => {})
})

const heatOn = safe(() => {
  rules().then((j) => {
    if (!j?.heatmaps || heat) return
    heat = { clicks: [], depth: 0, path: location.pathname, att: noAtt() }
    // attention: once a second while the page is in view, a second for each twentieth on screen
    setInterval(
      safe(() => {
        if (!heat || document.visibilityState !== 'visible') return
        const h = Math.max(1, document.documentElement.scrollHeight)
        const top = Math.floor((scrollY / h) * 20)
        const end = Math.min(20, Math.ceil(((scrollY + innerHeight) / h) * 20))
        for (let i = Math.max(0, top); i < end; i++) heat.att[i] = Math.min(heat.att[i] + 1, 3600)
      }),
      1000,
    )
    const deepest = () => {
      const de = document.documentElement
      if (heat) heat.depth = Math.max(heat.depth, Math.min(1, (scrollY + innerHeight) / Math.max(1, de.scrollHeight)))
    }
    deepest()
    addEventListener('scroll', deepest, { passive: true })
    addEventListener(
      'click',
      safe((e: MouseEvent) => {
        if (!heat || !(e.target instanceof Element)) return
        const t = e.target
        const hit = t.closest(CLICKABLE)
        const c: HeatClick = { x: +(e.pageX / Math.max(1, document.documentElement.scrollWidth)).toFixed(4), y: Math.round(e.pageY), s: sel(hit ?? t) }
        const words = heatText(hit)
        if (words) c.a = words
        const dialog = t.closest('dialog[open],[role=dialog],[aria-modal=true]')
        if (dialog) c.l = sel(dialog)
        // the nearest box that scrolls on its own
        for (let p = t.parentElement; p && p !== document.body; p = p.parentElement) {
          const o = getComputedStyle(p).overflowY
          if ((o === 'auto' || o === 'scroll') && p.scrollHeight > p.clientHeight) {
            const r = p.getBoundingClientRect()
            c.c = sel(p)
            c.cx = Math.round(e.clientX - r.left)
            c.cy = Math.round(e.clientY - r.top + p.scrollTop)
            break
          }
        }
        heat.clicks.push(c)
        if (heat.clicks.length >= 50) flushHeat()
      }),
      { capture: true, passive: true },
    )
    addEventListener('pagehide', () => flushHeat())
    document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && flushHeat())
  })
})

/** a new route in a single-page app: send the last page's heat, start the next one's */
function heatRoute() {
  if (heat && heat.path !== location.pathname) {
    flushHeat()
    heat.path = location.pathname
  }
}

/* ── outbound links, downloads and forms ─────────────────
 * Opt-in (the WordPress plugin's toggles). Only the link or the form's
 * own name is sent: never field values, never link text.
 * ───────────────────────────────────────────────────────── */
const FILE_EXT = ['pdf', 'zip', 'rar', '7z', 'gz', 'dmg', 'exe', 'msi', 'pkg', 'apk', 'doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx', 'csv', 'txt', 'rtf', 'odt', 'epub', 'mp3', 'wav', 'mp4', 'mov', 'avi', 'key', 'numbers', 'pages']

const linkClick = safe((e: MouseEvent) => {
  if (!state || (e.type === 'auxclick' && e.button !== 1) || !(e.target instanceof Element)) return
  const a = e.target.closest('a[href]') as HTMLAnchorElement | null
  if (!a) return
  let u: URL
  try {
    u = new URL(a.href, location.href)
  } catch {
    return
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') return
  const url = cleanUrl(u.toString(), state.opts.stripParams)
  const d = state.opts.downloads
  if (d) {
    const ext = (u.pathname.match(/\.([a-z0-9]{1,8})$/i)?.[1] ?? '').toLowerCase()
    const list = Array.isArray(d) ? d.map((x) => String(x).toLowerCase().replace(/^\./, '')) : FILE_EXT
    if (a.hasAttribute('download') || (ext && list.includes(ext))) return capture('file_download', { url, ext: ext || undefined })
  }
  if (state.opts.outbound && u.host !== location.host) capture('outbound_link', { url })
})

function formName(f: HTMLFormElement): string {
  let action = ''
  try {
    action = f.getAttribute('action') ? new URL(f.action, location.href).pathname : ''
  } catch {
    /* no action */
  }
  return (f.id || f.getAttribute('name') || action || location.pathname).slice(0, 120)
}

const formSubmit = safe((e: SubmitEvent) => {
  if (!state?.opts.forms || !(e.target instanceof HTMLFormElement)) return
  capture('form_submit', { form: formName(e.target) })
})

/* ── contacts and reading (from 0.4.0) ────────────────────
 * Who reached out: a tap on a link that opens a chat, a call, a text or an email. Only the channel
 * (and the chat service's host) is sent: never the number, the address or the message.
 * ───────────────────────────────────────────────────────── */
const CHAT_HOSTS: [RegExp, string][] = [
  [/^(wa\.me|(api|web|chat)\.whatsapp\.com)$/, 'whatsapp'],
  [/^(t|telegram)\.me$/, 'telegram'],
  [/^(m\.me|messenger\.com)$/, 'messenger'],
  [/^ig\.me$/, 'instagram'],
]
const CHAT_PATHS: [string, string, string][] = [
  ['instagram.com', '/direct', 'instagram'],
  ['x.com', '/messages', 'x'],
  ['twitter.com', '/messages', 'x'],
]
const SCHEMES: Record<string, string> = { 'tel:': 'phone', 'sms:': 'sms', 'mailto:': 'email', 'whatsapp:': 'whatsapp', 'viber:': 'viber', 'tg:': 'telegram' }

export function contactOf(href: string): { channel: string; link_host?: string } | undefined {
  let u: URL
  try {
    u = new URL(href, location.href)
  } catch {
    return
  }
  if (SCHEMES[u.protocol]) return { channel: SCHEMES[u.protocol] }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') return
  const h = u.hostname.toLowerCase().replace(/^www\./, '')
  for (const [re, channel] of CHAT_HOSTS) if (re.test(h)) return { channel, link_host: h }
  for (const [host, path, channel] of CHAT_PATHS) if (h === host && u.pathname.startsWith(path)) return { channel, link_host: h }
}

const contactClick = safe((e: MouseEvent) => {
  if (!state || (e.type === 'auxclick' && e.button !== 1) || !(e.target instanceof Element)) return
  const a = e.target.closest('a[href]') as HTMLAnchorElement | null
  const c = a && contactOf(a.getAttribute('href') || '')
  if (c) {
    capture('$contact', c)
    flush(true) // the page is often about to be left for the chat app
  }
})

/* Consented leads (from 0.4.2): a form the owner marks with data-clearlook-lead sends what the visitor
 * typed and chose to send, straight to the owner's lead list (POST /v1/lead), never into events.
 * Never sent: passwords, hidden and file fields, card and one-time-code boxes, a field marked
 * data-clearlook-skip, or anything when the visitor opted out. A $lead event with the same
 * reference ties the lead to the visit, so the owner sees the source and the pages read. */
const SKIP_TYPES = new Set(['password', 'hidden', 'file', 'submit', 'button', 'reset', 'image'])
function fieldLabel(el: HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement): string {
  const named = el.getAttribute('data-clearlook-label')
  const label = el.labels?.[0]?.textContent?.replace(/\s+/g, ' ').replace(/[*:]+\s*$/, '').trim()
  return (named || label || el.getAttribute('aria-label') || el.name || el.id || el.getAttribute('placeholder') || '').slice(0, 60)
}
function leadFields(f: HTMLFormElement): { name: string; value: string }[] {
  const out = new Map<string, string[]>()
  for (const el of Array.from(f.elements)) {
    if (!(el instanceof HTMLInputElement || el instanceof HTMLSelectElement || el instanceof HTMLTextAreaElement)) continue
    if (el.disabled || el.hasAttribute('data-clearlook-skip')) continue
    const type = (el.getAttribute('type') || '').toLowerCase()
    const ac = (el.getAttribute('autocomplete') || '').toLowerCase()
    if (SKIP_TYPES.has(type) || /^cc-|one-time-code|password/.test(ac)) continue
    if ((type === 'checkbox' || type === 'radio') && !(el as HTMLInputElement).checked) continue
    const value = el instanceof HTMLSelectElement ? Array.from(el.selectedOptions, (o) => o.text.trim()).join(', ') : el.value.trim()
    // a tick box or a choice is named by its group, not its own label
    const group = type === 'checkbox' || type === 'radio' ? el.closest('fieldset')?.querySelector('legend')?.textContent?.trim() || el.name : ''
    const name = (group || fieldLabel(el)).slice(0, 60)
    if (!name || !value) continue
    out.set(name, [...(out.get(name) ?? []), value.slice(0, 2000)])
  }
  return Array.from(out, ([name, vs]) => ({ name, value: vs.join(', ') })).slice(0, 20)
}
const leadForm = safe((e: SubmitEvent) => {
  const f = e.target
  if (!state || !(f instanceof HTMLFormElement) || !f.hasAttribute('data-clearlook-lead') || optedOut()) return
  const fields = leadFields(f)
  if (!fields.length) return
  const b = new Uint8Array(12)
  crypto.getRandomValues(b)
  const reference = 'ld_' + Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
  const form = f.getAttribute('data-clearlook-lead') || formName(f)
  const body = JSON.stringify({ key: state.opts.key, reference, form: form.slice(0, 120), page: location.pathname, fields })
  const url = `${state.opts.host.replace(/\/$/, '')}/v1/lead`
  if (!(navigator.sendBeacon && navigator.sendBeacon(url, new Blob([body], { type: 'text/plain' })))) void fetch(url, { method: 'POST', body, keepalive: true, credentials: 'omit' }).catch(() => {})
  capture('$lead', { reference, form: form.slice(0, 120) })
  flush(true)
})

const contactForm = safe((e: SubmitEvent) => {
  const f = e.target
  if (!state || !(f instanceof HTMLFormElement) || !f.querySelector('input[type=email],input[type=tel],textarea')) return
  capture('$contact', { channel: 'form', form: formName(f) })
  flush(true) // a sent form usually leaves the page
})

/** how far down the page the visitor got (0 to 1) and how long the page was in view */
let reading: { path: string; url: string; depth: number; ms: number; since: number; sent?: boolean } | undefined

const readDepth = () => {
  const de = document.documentElement
  return Math.min(1, (scrollY + innerHeight) / Math.max(1, de.scrollHeight))
}
const readScroll = safe(() => reading && (reading.depth = Math.max(reading.depth, readDepth())))
function readStart() {
  reading = { path: location.pathname, url: cleanUrl(location.href, state!.opts.stripParams), depth: readDepth(), ms: 0, since: document.visibilityState === 'visible' ? Date.now() : 0 }
}
/** one $pageleave per page, the first time it's hidden or left */
const readLeave = safe(() => {
  const r = reading
  if (!r || r.sent) return
  if (r.since) r.ms += Date.now() - r.since
  r.since = 0
  r.sent = true
  capture('$pageleave', { $current_url: r.url, $pathname: r.path, $scroll_depth: Math.round(r.depth * 100), $engaged_ms: Math.min(r.ms, 3_600_000) })
})

/** window.clearlookq: calls queued before the script loaded, like [['capture', 'purchase', {revenue: 30}]].
 *  window.platformq, the old name, still drains for now. */
const drainQueue = safe(() => {
  const w = window as unknown as { clearlookq?: unknown; platformq?: unknown }
  const api: Record<string, (...a: never[]) => unknown> = { capture, pageview, identify, group, setConsent, reset }
  const run = (c: unknown) => {
    if (Array.isArray(c) && typeof c[0] === 'string' && api[c[0]]) safe(() => (api[c[0]] as (...a: unknown[]) => unknown)(...c.slice(1)))()
  }
  const q = [...(Array.isArray(w.platformq) ? (w.platformq as unknown[]) : []), ...(Array.isArray(w.clearlookq) ? (w.clearlookq as unknown[]) : [])]
  q.forEach(run)
  const live = { push: (...cs: unknown[]) => (cs.forEach(run), 0) }
  w.clearlookq = live
  if (w.platformq === undefined || Array.isArray(w.platformq)) w.platformq = live
})

/* ── feature flags (feature flags PRD FX-4): the stub ──────
 * The core carries only this. On a site whose snippet says data-flags, the rules are fetched and
 * the flags module (f.js, checked by its hash) is loaded in parallel at startup; the module keeps
 * the values, evaluates in the browser (no request per flag), re-evaluates on identify, group and
 * reset (FF-38), and sends exposures. Until it's there, flag() answers from the bootstrap or your
 * fallback. Nothing is stored (FF-11). */
type FlagsModule = { start: (b: unknown) => void; flag: (k: string, f?: unknown) => unknown; payload: (k: string) => unknown; all: () => Record<string, unknown>; ready: (ms: number) => Promise<void>; on: (cb: (v: Record<string, unknown>) => void) => () => void; refresh: () => Promise<void>; recompute: () => void }
const flagsModule = () => (window as unknown as { clearlookFlags?: FlagsModule }).clearlookFlags
let flagsStarted: Promise<void> | null = null
const boot = () => state?.opts.flagsBootstrap ?? {}

const flagsOn = safe(() => {
  if (!state?.opts.flags) return
  const host = state.opts.host.replace(/\/$/, '')
  const url = `${host}/v1/flags?key=${encodeURIComponent(state.opts.key)}`
  const get = (etag?: string) => fetch(url, { credentials: 'omit', headers: etag ? { 'If-None-Match': etag } : {} })
  const first = get().catch(() => null)
  flagsStarted = new Promise<void>((resolve) => {
    const el = document.createElement('script')
    el.src = `${host}/s/${VERSION}/f.js`
    if (FLAGS_SRI) {
      el.integrity = FLAGS_SRI
      el.crossOrigin = 'anonymous'
    }
    el.onload = () => {
      // raw parts; the module shapes them into the context its rules read
      flagsModule()?.start({ first, get, capture, boot, ctx: () => ({ ids: identity(), groups: state?.groups, traits: state?.traits, account: state?.accountTraits, base: base() }) })
      resolve()
    }
    el.onerror = () => resolve()
    document.head.appendChild(el)
  })
})
const flagsRecompute = safe(() => flagsModule()?.recompute())

/** A flag's value (true or false, or a variant key); before the rules arrive, the bootstrap value or your fallback */
export const flag = (key: string, fallback?: unknown): unknown => {
  const m = flagsModule()
  if (m && flagsStarted) return m.flag(key, fallback)
  const b = boot()
  return key in b ? b[key] : fallback
}
const fwd =
  (n: 'payload' | 'all' | 'refresh') =>
  (k?: string): any =>
    flagsStarted && flagsModule() ? flagsModule()![n](k as string) : n === 'all' ? { ...boot() } : undefined
/** A flag's JSON payload, if its variant has one */
export const flagPayload = fwd('payload')
/** Every flag's value, without sending exposures */
export const allFlags = fwd('all')
/** Fetch the rules again now */
export const refreshFlags = fwd('refresh')
/** Resolves when the rules are in (at once without flags); after timeoutMs your fallbacks stand */
export const flagsReady = (ms = 2000): Promise<void> => Promise.race([flagsStarted?.then(() => flagsModule()?.ready(ms)), new Promise<void>((r) => setTimeout(r, flagsStarted ? ms : 0))])
/** Called with every flag's value when loaded and whenever one changes; returns a stop function */
export const onFlags = (cb: (v: Record<string, unknown>) => void): (() => void) => {
  let stop: () => void = () => {}
  let live = true
  void flagsStarted?.then(() => live && (stop = flagsModule()?.on(cb) ?? stop))
  return () => ((live = false), stop())
}

/* ── public API ─────────────────────────────────────────── */

/* ── opting out (from 0.4.0) ─────────────────────────────
 * A visitor who opts out is never counted on this site again in this browser: clearlook.optOut(),
 * or a link to any page with #clearlook-optout (clearlook-optin undoes it).
 * ───────────────────────────────────────────────────────── */
const OPT = 'clearlook_optout'
export const optedOut = (): boolean => store.get(OPT) === '1'
export const optOut = safe(() => {
  store.set(OPT, '1')
  if (state) state.queue = []
  replayOff()
})
export const optIn = safe(() => store.set(OPT, '0'))

export const capture = safe((event: string, properties: Props = {}) => {
  if (!state || typeof event !== 'string' || !event || optedOut()) return
  const e: Event = {
    id: uuidv7(),
    event,
    timestamp: new Date().toISOString(),
    ...identity(),
    groups: Object.keys(state.groups).length ? state.groups : undefined,
    properties: { ...base(), ...(state.opts.release ? { $release: String(state.opts.release).slice(0, 100) } : {}), ...state.opts.properties, ...properties },
  }
  state.queue.push(e)
  if (state.queue.length >= FLUSH_AT) flush()
  else schedule()
})

export const pageview = safe((properties: Props = {}) => {
  if (!state) return
  const path = location.pathname + location.search
  if (path === state.lastPath) return
  const first = state.lastPath === undefined
  state.lastPath = path
  heatRoute()
  if (state.opts.contacts !== false) {
    readLeave()
    readStart()
  }
  // the page load's HTTP status when it failed (a 404 behind a campaign link): only the first view
  // of a load has one; Safari doesn't report it, so it's simply left out there
  if (first) {
    const nav = performance.getEntriesByType?.('navigation')[0] as (PerformanceEntry & { responseStatus?: number }) | undefined
    if (nav?.responseStatus && nav.responseStatus >= 400) properties = { ...properties, $status: nav.responseStatus }
  }
  capture('$pageview', properties)
})

/** Identified mode only: link this device to your user id. */
export const identify = safe((userId: string, traits?: Props) => {
  if (!state || !userId) return
  if (state.mode !== 'identified') {
    state.opts.onError?.({ code: 'consent_required', message: 'identify needs setConsent("granted") first; consent-free mode keeps no ids' })
    return
  }
  state.userId = String(userId)
  store.set('_pf_u', state.userId)
  if (traits) state.traits = { ...state.traits, ...traits }
  capture('$identify', traits ? { $set: traits } : {})
  flagsRecompute()
})

/** Tag every later event with this account; traits (name, plan, ...) set the account's properties. */
export const group = safe((type: string, id: string, traits?: Props) => {
  if (!state || !type || !id) return
  state.groups[type] = String(id)
  if (traits) state.accountTraits = { ...state.accountTraits, ...traits }
  if (traits) capture('$groupidentify', { $group_type: type, $group_key: String(id), $group_set: traits })
  flagsRecompute()
})

/** "granted" switches to identified mode; "denied" purges every stored id at once. */
export const setConsent = safe((v: 'granted' | 'denied') => {
  if (!state) return
  if (v === 'granted') {
    state.mode = 'identified'
    capture('$consent_granted')
    replayOn()
  } else {
    replayOff() // every observer stops and the unsent chunks are dropped (SR-03)
    state.mode = 'consent_free'
    state.userId = undefined
    store.clear()
  }
})

export const reset = safe(() => {
  if (!state) return
  replayOff()
  state.userId = undefined
  state.traits = {}
  state.accountTraits = {}
  store.clear()
  flagsRecompute()
})

/* ── payments: the reference only (revenue by source) ──
 * A payment the visitor completes in Paystack's checkout is tied to this visitor by its reference.
 * A page amount only ever marks a payment "seen on page": the confirmed figure comes from Paystack's
 * signed webhook, matched on the reference, so the browser can't invent confirmed revenue.
 *   popup     Paystack's checkout window tells the page "success" (v2: {event, data}; v1: a JSON
 *             string with status), from https://checkout.paystack.com only
 *   redirect  back from Paystack's own page, the address carries ?reference= (and trxref) */
const PAYSTACK = 'https://checkout.paystack.com'
const paidRefs = new Set<string>()
// the amount and currency the site handed Paystack for the checkout now open (read, never changed)
let pending: { amount?: number; currency?: string; at: number } | null = null
const fresh = () => (pending && Date.now() - pending.at < 30 * 60_000 ? pending : null)
const paid = (reference: unknown) => {
  if (typeof reference !== 'string' || !reference || reference.length > 200 || paidRefs.has(reference)) return
  paidRefs.add(reference)
  const p = fresh()
  // amount and currency only mark the payment "seen on page"; the confirmed figure is Paystack's
  capture('$payment', { provider: 'paystack', reference, ...(p?.amount ? { amount: p.amount, currency: p.currency ?? 'NGN' } : {}) })
  pending = null
  flush()
  ask('paystack', reference)
}

/* The after-payment question (revenue PRD 6): one tap, shown once per customer when the team turned
 * it on; never blocks anything, closes on its own after an answer. Only the answer is sent. */
const ask = (provider: string, reference: string) =>
  rules().then(
    safe((cfg) => {
      const sv = cfg?.survey
      try {
        if (!sv || localStorage.getItem('cl_said')) return
        localStorage.setItem('cl_said', '1')
      } catch {
        if (!sv) return
      }
      setTimeout(() => sheet(sv.question, sv.options, (answer) => (capture('$payment_survey', { provider, reference, answer }), flush())), 1200)
    }),
  )

function sheet(question: string, options: string[], done: (answer: string) => void) {
  const host = document.createElement('div')
  host.style.cssText = 'position:fixed;z-index:2147483646;right:16px;bottom:16px;left:auto'
  const root = host.attachShadow({ mode: 'closed' })
  const esc = (t: string) => t.replace(/[&<>"]/g, (c) => `&#${c.charCodeAt(0)};`)
  root.innerHTML = `<style>
:host{all:initial}.c{font:14px/1.4 system-ui,-apple-system,sans-serif;color:#17181a;background:#fff;border-radius:14px;padding:14px;width:min(320px,calc(100vw - 32px));box-shadow:0 0 0 1px rgba(0,0,0,.08),0 12px 32px -8px rgba(0,0,0,.25);opacity:0;transform:translateY(8px);transition:opacity .2s,transform .25s cubic-bezier(.2,0,0,1)}
.c.on{opacity:1;transform:none}.h{display:flex;justify-content:space-between;gap:8px;font-weight:600;margin-bottom:10px}.x{all:unset;cursor:pointer;color:#888;width:24px;height:24px;text-align:center;border-radius:12px}.x:hover{background:#f1f1f1}
.o{display:flex;flex-wrap:wrap;gap:6px}.b{all:unset;cursor:pointer;padding:6px 10px;border-radius:999px;background:#f1f2f4;font-size:13px}.b:hover{background:#e6e7ea}.b:active{transform:scale(.96)}
input{all:unset;box-sizing:border-box;width:100%;margin-top:8px;padding:8px 10px;border-radius:10px;background:#f1f2f4;font-size:16px}
@media (prefers-color-scheme:dark){.c{background:#1d1e21;color:#eee;box-shadow:0 0 0 1px rgba(255,255,255,.1),0 12px 32px -8px rgba(0,0,0,.6)}.b,input{background:#2b2c30}.b:hover{background:#35363b}.x:hover{background:#2b2c30}}
@media (prefers-reduced-motion:reduce){.c{transition:none}}</style>
<div class="c" role="dialog" aria-label="${esc(question)}"><div class="h"><span>${esc(question)}</span><button class="x" aria-label="Close">×</button></div>
<div class="o">${options.map((o, i) => `<button class="b" data-i="${i}">${esc(o)}</button>`).join('')}<button class="b" data-other>Other</button></div></div>`
  document.body.appendChild(host)
  const card = root.querySelector('.c') as HTMLElement
  requestAnimationFrame(() => card.classList.add('on'))
  const close = () => {
    card.classList.remove('on')
    setTimeout(() => host.remove(), 250)
  }
  const answer = (a: string) => {
    a = a.trim().slice(0, 80)
    if (!a) return
    done(a)
    card.innerHTML = '<div class="h"><span>Thank you</span></div>'
    setTimeout(close, 1200)
  }
  root.addEventListener('click', (e) => {
    const t = e.target as HTMLElement
    if (t.closest('.x')) return close()
    const b = t.closest('.b') as HTMLElement | null
    if (!b) return
    if (b.dataset.other === undefined) return answer(options[Number(b.dataset.i)])
    if (root.querySelector('input')) return
    const input = document.createElement('input')
    input.placeholder = 'Where did you hear about us?'
    input.maxLength = 80
    input.addEventListener('keydown', (ev) => ev.key === 'Enter' && answer(input.value))
    card.appendChild(input)
    input.focus()
  })
  setTimeout(() => card.isConnected && !root.querySelector('input') && close(), 30000)
}
const abandoned = () => {
  const p = fresh()
  if (!p) return
  capture('$payment_abandoned', { provider: 'paystack', ...(p.amount ? { amount: p.amount, currency: p.currency ?? 'NGN' } : {}) })
  pending = null
}
type Pop = { prototype?: Record<string, unknown>; setup?: (...a: unknown[]) => unknown; __cl?: boolean }
const remember = (o: unknown) => {
  const c = o as { amount?: unknown; currency?: unknown; metadata?: unknown } | null
  if (!c || typeof c !== 'object') return
  pending = { amount: Number(c.amount) > 0 ? Number(c.amount) : undefined, currency: typeof c.currency === 'string' ? c.currency : undefined, at: Date.now() }
  // the visitor rides along in Paystack's metadata, so the signed webhook names who paid
  const ids = checkout()
  if (!ids.clearlook_vid) return
  if (c.metadata == null) c.metadata = { ...ids }
  else if (typeof c.metadata === 'object' && !Array.isArray(c.metadata)) c.metadata = { ...ids, ...(c.metadata as object) }
  else if (typeof c.metadata === 'string') {
    try {
      const m = JSON.parse(c.metadata)
      if (m && typeof m === 'object' && !Array.isArray(m)) c.metadata = JSON.stringify({ ...ids, ...m })
    } catch {
      /* the seller's own string: left alone */
    }
  }
}
function wrapPop(P: Pop | undefined) {
  if (!P || P.__cl) return
  try {
    P.__cl = true
    const proto = P.prototype
    if (proto) {
      for (const m of ['newTransaction', 'checkout']) {
        const orig = proto[m]
        if (typeof orig === 'function') {
          proto[m] = function (this: unknown, ...args: unknown[]) {
            safe(remember)(args[0])
            return (orig as (...a: unknown[]) => unknown).apply(this, args)
          }
        }
      }
    }
    const setup = P.setup
    if (typeof setup === 'function') {
      P.setup = function (this: unknown, ...args: unknown[]) {
        safe(remember)(args[0])
        return setup.apply(this, args)
      }
    }
  } catch {
    /* Paystack's own object: never break it */
  }
}
/* Checkout helper (RV-5): links and forms carry the visitor without code.
 *   buy.stripe.com            ?client_reference_id=
 *   *.lemonsqueezy.com/buy|checkout   ?checkout[custom][clearlook_vid]=
 *   <form data-clearlook-checkout>    hidden clearlook_vid (and clearlook_uid)
 *   Paddle.js Checkout.open           customData.clearlook_vid */
function checkoutHelper() {
  addEventListener(
    'click',
    safe((e: MouseEvent) => {
      const a = (e.target as Element | null)?.closest?.('a[href]') as HTMLAnchorElement | null
      if (!a) return
      const ids = checkout()
      if (!ids.clearlook_vid) return
      let u: URL
      try {
        u = new URL(a.href)
      } catch {
        return
      }
      if (/(^|\.)lemonsqueezy\.com$/.test(u.hostname) && /\/(buy|checkout)\//.test(u.pathname) && !u.searchParams.has('checkout[custom][clearlook_vid]')) {
        u.searchParams.set('checkout[custom][clearlook_vid]', ids.clearlook_vid)
        a.href = u.toString()
      }
    }),
    true,
  )
  addEventListener(
    'submit',
    safe((e: SubmitEvent) => {
      const f = e.target as HTMLFormElement | null
      if (!f || !f.hasAttribute?.('data-clearlook-checkout')) return
      for (const [k, v] of Object.entries(checkout())) {
        if (!v || f.querySelector(`input[name="${k}"]`)) continue
        const i = document.createElement('input')
        i.type = 'hidden'
        i.name = k
        i.value = v
        f.appendChild(i)
      }
    }),
    true,
  )
  // Paddle.js, whenever it loads
  const paddle = () => {
    const P = (window as unknown as { Paddle?: { Checkout?: { open?: (o: Record<string, unknown>) => unknown; __cl?: boolean } } }).Paddle
    const C = P?.Checkout
    if (!C?.open || C.__cl) return !!C?.__cl
    const open = C.open
    C.open = function (this: unknown, o: Record<string, unknown> = {}) {
      safe(() => {
        const ids = checkout()
        if (ids.clearlook_vid) o.customData = { ...ids, ...((o.customData as object) ?? {}) }
      })()
      return open.call(this, o)
    }
    C.__cl = true
    return true
  }
  if (!paddle()) {
    let tries = 0
    const t = setInterval(() => (paddle() || ++tries > 20) && clearInterval(t), 1500)
  }
}

/* Stripe (RS-12): Payment Links carry the visitor as client_reference_id, so Stripe's own signed
 * event names who paid; a Checkout return page (?session_id=cs_…) is noted the same way. */
function stripePayments() {
  addEventListener(
    'click',
    safe((e: MouseEvent) => {
      const a = (e.target as Element | null)?.closest?.('a[href^="https://buy.stripe.com/"]') as HTMLAnchorElement | null
      const vid = (identity() as { device_id?: string }).device_id
      if (!a || !vid) return
      const u = new URL(a.href)
      if (!u.searchParams.has('client_reference_id')) {
        u.searchParams.set('client_reference_id', vid)
        a.href = u.toString()
      }
    }),
    true,
  )
  const sid = new URLSearchParams(location.search).get('session_id')
  if (sid && /^cs_(test|live)_[A-Za-z0-9]{10,}$/.test(sid) && !paidRefs.has(sid)) {
    paidRefs.add(sid)
    capture('$payment', { provider: 'stripe', reference: sid })
    flush()
    ask('stripe', sid)
  }
}

function paystackPayments() {
  addEventListener('message', (m: MessageEvent) => {
    if (m.origin !== PAYSTACK) return
    let d: unknown = m.data
    if (typeof d === 'string') {
      try {
        d = JSON.parse(d)
      } catch {
        if (d === 'close') abandoned()
        return
      }
    }
    const o = d as { event?: string; status?: string; reference?: string; trxref?: string; data?: { reference?: string; trxref?: string; status?: string } }
    if (o?.event === 'success') paid(o.data?.reference ?? o.data?.trxref)
    else if (o?.status === 'success') paid(o.reference ?? o.trxref)
    else if (o?.event === 'cancel' || o?.event === 'close') abandoned()
  })
  // Paystack's script, whether it loaded before this one or loads later
  const w = window as unknown as { PaystackPop?: Pop }
  if (w.PaystackPop) wrapPop(w.PaystackPop)
  else {
    try {
      let held: Pop | undefined
      Object.defineProperty(window, 'PaystackPop', {
        configurable: true,
        enumerable: true,
        get: () => held,
        set: (v: Pop) => {
          held = v
          wrapPop(v)
        },
      })
    } catch {
      /* already defined some other way */
    }
  }
  const q = new URLSearchParams(location.search)
  if (q.get('trxref') && q.get('reference')) paid(q.get('reference'))
}

/** The ids a checkout should carry so the provider's own signed event names who paid (revenue
 *  PRD RV-5): { clearlook_vid, clearlook_uid }. Empty in cookieless mode, where there is no id. */
let checkoutToken = ''
export const checkout = safe((): { clearlook_vid?: string; clearlook_uid?: string } => {
  if (!state) return {}
  const ids = identity() as { device_id?: string; user_id?: string }
  if (ids.device_id) return { clearlook_vid: ids.device_id, ...(ids.user_id ? { clearlook_uid: ids.user_id } : {}) }
  // cookieless: no id lives in the browser, so the page hands out a one-time token and tells the
  // server which visit it belongs to; the server swaps it for the visit when the payment arrives
  if (!checkoutToken) {
    const b = new Uint8Array(12)
    crypto.getRandomValues(b)
    checkoutToken = 'ct_' + Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
    capture('$checkout', { provider: 'checkout', reference: checkoutToken })
    flush()
  }
  return { clearlook_vid: checkoutToken }
}, {})

export const init = safe((o: Options) => {
  if (state || typeof window === 'undefined') return
  if (location.hash === '#clearlook-optout') optOut()
  else if (location.hash === '#clearlook-optin') optIn()
  state = {
    opts: { pageviews: true, host: location.origin, ...o, stripParams: [...DEFAULT_STRIP, ...(o.stripParams ?? [])] },
    mode: store.get('_pf_d') && !(navigator as { globalPrivacyControl?: boolean }).globalPrivacyControl ? 'identified' : 'consent_free',
    queue: [],
    timer: null,
    backoff: 0,
    groups: {},
    traits: {},
    accountTraits: {},
  }
  flagsOn()
  if (state.opts.contacts !== false) {
    addEventListener('click', contactClick, { capture: true, passive: true })
    addEventListener('auxclick', contactClick, { capture: true, passive: true })
    addEventListener('submit', contactForm, { capture: true, passive: true })
    addEventListener('scroll', readScroll, { passive: true })
    addEventListener('pagehide', readLeave)
    document.addEventListener('visibilitychange', () => (document.visibilityState === 'hidden' ? readLeave() : reading && !reading.sent && (reading.since = Date.now())))
  }
  addEventListener('pagehide', () => flush(true))
  document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && flush(true))
  if (state.opts.pageviews) {
    pageview()
    // SPA routes: call the original first; our part runs after and is wrapped
    for (const m of ['pushState', 'replaceState'] as const) {
      const orig = history[m]
      history[m] = function (this: History, ...args: Parameters<History['pushState']>) {
        const r = orig.apply(this, args)
        setTimeout(() => pageview(), 0)
        return r
      }
    }
    addEventListener('popstate', () => pageview())
  }
  if (state.opts.outbound || state.opts.downloads) {
    addEventListener('click', linkClick, { capture: true, passive: true })
    addEventListener('auxclick', linkClick, { capture: true, passive: true })
  }
  if (state.opts.forms) addEventListener('submit', formSubmit, { capture: true, passive: true })
  addEventListener('submit', leadForm, { capture: true, passive: true })
  paystackPayments()
  stripePayments()
  checkoutHelper()
  // ask the server once whether it's switched off, so every version from 0.2.0 obeys the incident
  // switch even when this file is cached or pinned (security PRD 9.2)
  void rules().then((r) => r?.off && pause())
  replayOn()
  heatOn()
  inventoryOn()
  vitalsOn()
  linkSentry()
  for (const ms of [1500, 6000]) setTimeout(() => linkSentry(), ms)
})

/* ── page speed (Core Web Vitals) ─────────────────────────
 * The browser's own measures, read with PerformanceObserver (no library): LCP, INP (the slowest
 * interaction), CLS (the worst burst of layout shifts), FCP and TTFB, in ms (CLS has no unit). One
 * $web_vitals event per page load, sent when the page is hidden. No identifier, so consent-free too.
 * ───────────────────────────────────────────────────────── */
const vitalsOn = safe(() => {
  if (typeof PerformanceObserver === 'undefined') return
  const v: { lcp?: number; fcp?: number; inp?: number; cls: number } = { cls: 0 }
  const watch = (type: string, cb: (e: PerformanceEntry & Record<string, unknown>) => void, extra: Record<string, unknown> = {}) => {
    try {
      new PerformanceObserver((l) => l.getEntries().forEach((e) => cb(e as PerformanceEntry & Record<string, unknown>))).observe({ type, buffered: true, ...extra } as PerformanceObserverInit)
    } catch {
      /* this browser doesn't measure it */
    }
  }
  watch('largest-contentful-paint', (e) => (v.lcp = e.startTime))
  watch('paint', (e) => e.name === 'first-contentful-paint' && (v.fcp = e.startTime))
  let burst = 0, first = 0, last = 0
  watch('layout-shift', (e) => {
    if (e.hadRecentInput) return
    if (burst && e.startTime - last < 1000 && e.startTime - first < 5000) burst += e.value as number
    else (burst = e.value as number), (first = e.startTime)
    last = e.startTime
    v.cls = Math.max(v.cls, burst)
  })
  watch('event', (e) => e.interactionId && (v.inp = Math.max(v.inp ?? 0, e.duration)), { durationThreshold: 40 })
  watch('first-input', (e) => (v.inp = Math.max(v.inp ?? 0, e.duration)))
  // frames a second over the first 5 seconds the page is visible (how smooth it feels while loading)
  let fps: number | undefined
  const frames = () => {
    if (typeof requestAnimationFrame === 'undefined' || document.visibilityState !== 'visible') return
    let n = 0
    const t0 = performance.now()
    const tick = (t: number) => {
      if (document.visibilityState !== 'visible') return
      n++
      if (t - t0 < 5000) requestAnimationFrame(tick)
      else fps = Math.min(240, Math.round((n * 1000) / (t - t0)))
    }
    requestAnimationFrame(tick)
  }
  if (document.readyState === 'complete') frames()
  else addEventListener('load', frames, { once: true })
  let sent = false
  const report = () => {
    if (sent || !state) return
    const nav = performance.getEntriesByType?.('navigation')[0] as PerformanceNavigationTiming | undefined
    const p: Props = {}
    if (v.lcp != null) p.$lcp = Math.round(v.lcp)
    if (v.inp != null) p.$inp = Math.round(v.inp)
    if (v.fcp != null) p.$fcp = Math.round(v.fcp)
    if (nav && nav.responseStart > 0) p.$ttfb = Math.round(nav.responseStart)
    if (v.lcp != null || v.fcp != null) p.$cls = Math.round(v.cls * 1000) / 1000
    if (fps != null) p.$fps = fps
    if (!Object.keys(p).length) return
    sent = true
    capture('$web_vitals', p)
    flush(true)
  }
  document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && report())
  addEventListener('pagehide', report)
})

/* ── script inventory (PRD 31.6.7): which scripts, frames and destinations each page uses ──
 * Off unless the project turns it on. Reads document.scripts and resource timing once the page
 * is idle, watches for added scripts for 30 seconds, hashes inline scripts (at most 50), strips
 * query strings, drops browser extensions, and sends one $script_inventory event per distinct
 * list in this page's life. Writes nothing to the device, so it runs in consent-free mode too. */
const invSent = new Set<string>()
const EXT = /^(chrome|moz|safari-web|ms-browser)-extension:/
const bare = (u: string) => {
  try {
    const x = new URL(u, location.href)
    return EXT.test(x.protocol) ? '' : x.origin + x.pathname
  } catch {
    return ''
  }
}
const sha256 = async (t: string) => {
  const d = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(t))
  return Array.from(new Uint8Array(d), (b) => b.toString(16).padStart(2, '0')).join('')
}
const idle = (fn: () => void) => ((window as { requestIdleCallback?: (f: () => void, o?: object) => void }).requestIdleCallback ?? ((f: () => void) => setTimeout(f, 1)))(fn, { timeout: 3000 })

const inventory = safe(() => {
  idle(
    safe(async () => {
      if (!state) return
      const scripts: { u?: string; h?: string; i?: 1 }[] = []
      let inline = 0
      for (const el of Array.from(document.scripts)) {
        if (el.src) {
          const u = bare(el.src)
          if (u) scripts.push(el.integrity ? { u, i: 1 } : { u })
        } else if (inline < 50 && el.textContent && crypto.subtle && (!el.type || /javascript|module/.test(el.type))) {
          inline++
          scripts.push({ h: await sha256(el.textContent) })
        }
      }
      const frames = new Set<string>()
      const connect = new Set<string>()
      for (const e of performance.getEntriesByType('resource') as PerformanceResourceTiming[]) {
        const u = bare(e.name)
        if (!u) continue
        if (e.initiatorType === 'script' && !scripts.some((x) => x.u === u)) scripts.push({ u })
        else if (e.initiatorType === 'iframe') frames.add(u)
        else if (e.initiatorType === 'fetch' || e.initiatorType === 'xmlhttprequest') connect.add(new URL(u).origin)
      }
      const list = { scripts: scripts.sort((a, b) => (a.u ?? a.h ?? '').localeCompare(b.u ?? b.h ?? '')), frames: [...frames].sort(), connect: [...connect].sort() }
      const key = location.pathname + '\n' + JSON.stringify(list)
      const digest = crypto.subtle ? await sha256(key) : key
      if (invSent.has(digest)) return
      invSent.add(digest)
      capture('$script_inventory', { $pathname: location.pathname, ...list })
    }),
  )
})

const inventoryOn = safe(() => {
  rules().then((j) => {
    if (!j?.inventory || !state) return
    const run = () => (document.readyState === 'complete' ? inventory() : addEventListener('load', () => inventory(), { once: true }))
    run()
    // scripts added after load (tag managers, chat widgets): look again for 30 seconds
    if (typeof MutationObserver === 'function') {
      let t: ReturnType<typeof setTimeout> | undefined
      const mo = new MutationObserver((ms) => {
        if (ms.some((m) => Array.from(m.addedNodes).some((n) => (n as Element).tagName === 'SCRIPT'))) (clearTimeout(t), (t = setTimeout(() => inventory(), 1000)))
      })
      mo.observe(document.documentElement, { childList: true, subtree: true })
      setTimeout(() => mo.disconnect(), 30_000)
    }
    // a new route in a single-page app can bring new scripts
    for (const m of ['pushState', 'replaceState'] as const) {
      const orig = history[m]
      history[m] = function (this: History, ...args: Parameters<History['pushState']>) {
        const r = orig.apply(this, args)
        setTimeout(() => inventory(), 2000)
        return r
      }
    }
  })
})

/* ── errors to recordings (SR-38) ──────────────────────────
 * Sentry's SDK stamps our session id on every error it sends, so an
 * error links to the moment in its recording. window.Sentry (the CDN
 * bundle) is found on its own, now and a little later in case it loads
 * after us; an imported Sentry is passed in: clearlook.linkSentry(Sentry).
 * consent_free mode has no session id, so nothing is added there.
 * ───────────────────────────────────────────────────────── */
type SentryLike = { addEventProcessor?: (fn: (e: { tags?: Record<string, unknown> }) => unknown) => void; getCurrentScope?: () => { addEventProcessor?: SentryLike['addEventProcessor'] } }
const linked = new WeakSet<object>()

/** the current session id, without starting or extending a session */
export const sessionId = (): string | undefined => {
  if (!state || state.mode === 'consent_free') return undefined
  try {
    const s = JSON.parse(store.get('_pf_s') ?? 'null') as { id: string; last: number } | null
    return s && Date.now() - s.last <= SESSION_IDLE ? s.id : undefined
  } catch {
    return undefined
  }
}

type Scope = { addEventProcessor?: SentryLike['addEventProcessor'] }
/** an imported Sentry isn't on window, but it keeps its scopes in window.__SENTRY__ (v8 and later:
 *  per version; v7: the hub and a list of processors). Found there, it links with no code at all. */
function sentryScope(): SentryLike | undefined {
  const c = (window as unknown as { __SENTRY__?: Record<string, unknown> & { version?: string } }).__SENTRY__
  if (!c) return
  const carrier = ((c.version && (c[c.version] as Record<string, unknown>)) || c) as Record<string, unknown>
  for (const k of ['globalScope', 'defaultIsolationScope', 'defaultCurrentScope']) {
    const sc = carrier[k] as Scope | undefined
    if (sc && typeof sc.addEventProcessor === 'function') return { addEventProcessor: sc.addEventProcessor.bind(sc) as SentryLike['addEventProcessor'], key: sc } as SentryLike & { key: object }
  }
  const list = c.globalEventProcessors as unknown[] | undefined
  if (Array.isArray(list)) return { addEventProcessor: (fn) => void list.push(fn), key: list } as SentryLike & { key: object }
}

export const linkSentry = safe((S?: SentryLike) => {
  const found = S ?? (window as unknown as { Sentry?: SentryLike }).Sentry ?? sentryScope()
  const sentry = found
  // the same Sentry found twice (on window, then through its scope) links once
  const mark = ((found as { key?: object } | undefined)?.key ?? found) as object | undefined
  if (!sentry || !mark || linked.has(mark)) return
  const add = sentry.addEventProcessor ?? sentry.getCurrentScope?.()?.addEventProcessor
  if (!add) return
  linked.add(mark)
  add.call(sentry.addEventProcessor ? sentry : sentry.getCurrentScope!(), (e) => {
    const id = sessionId()
    if (id) e.tags = { ...e.tags, session_id: id }
    return e
  })
})

/* Script-tag auto init: <script defer src="…/s/latest/w.js" data-key="pk_live_…"></script> */
safe(() => {
  const s = document.currentScript as HTMLScriptElement | null
  const key = s?.dataset.key
  const on = (k: string) => s?.dataset[k] === 'true'
  if (key)
    init({
      key,
      host: s!.dataset.host ?? new URL(s!.src).origin,
      pageviews: s!.dataset.pageviews !== 'false',
      replay: s!.dataset.replay === 'false' ? false : undefined,
      outbound: on('outbound'),
      downloads: on('downloads'),
      forms: on('forms'),
      contacts: s!.dataset.contacts !== 'false',
      release: s!.dataset.release || undefined,
      flags: on('flags'),
    })
  // window.clearlook; the old name window.platform stays for one version, but only when nothing else
  // owns it (platform.js, a popular library, uses the same name)
  const api = { init, optOut, optIn, optedOut, capture, pageview, identify, group, setConsent, reset, sessionId, linkSentry, checkout, flag, flagPayload, allFlags, flagsReady, onFlags, refreshFlags }
  const w = window as unknown as { clearlook?: unknown; platform?: unknown }
  w.clearlook = api
  if (w.platform === undefined) w.platform = api
  if (key) drainQueue()
})()
