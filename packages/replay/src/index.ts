/* ─────────────────────────────────────────────────────────
 * @platform/replay: the session recorder (PRD 11, v0.2)
 *
 * Loaded by the core SDK only in identified mode and only for a
 * sampled session (SR-02, SR-03). Upstream @rrweb/record 2.2.2,
 * pinned exactly (SR-01). Rules this file keeps:
 *   - private by default: every text node and input masked, media
 *     and canvas blocked, title and placeholder dropped (SR-04)
 *   - an input that was ever a password stays masked (SR-05)
 *   - URL query values and fragments become * (SR-06)
 *   - a mutation storm stops rrweb before it serialises (SR-18)
 *   - gzip in a worker, falling back without throwing (SR-19)
 *   - flush at 5 s, 500 events or 1 MB, on page hide; 3 retries (SR-22)
 *   - 60 min max, 5 min idle pause, 15 min idle end, 20 MB buffer (SR-20)
 *   - rage, dead and slow clicks as ordinary events (SR-34)
 *   - nothing thrown here reaches the page
 * ───────────────────────────────────────────────────────── */

import { record } from '@rrweb/record'

type Ev = { type: number; data: any; timestamp: number }
type Props = Record<string, unknown>

export type ReplayOptions = {
  host: string
  key: string
  sessionId: string
  /** extra elements to show unmasked, as CSS selectors (markup: data-replay-unmask) */
  unmask?: string[]
  /** extra elements to block, as CSS selectors (markup: data-replay-block) */
  block?: string[]
  /** query parameters kept in URLs (default utm_*) */
  urlParamAllowList?: string[]
  minDurationMs?: number
  mutationLimit?: number
  /** console levels to keep (default warn and error) */
  console?: ('log' | 'info' | 'warn' | 'error')[]
  /** a same-origin worker file, for sites whose CSP forbids blob workers */
  workerUrl?: string
  /** analytics: the core SDK's capture, for health and frustration events */
  capture: (event: string, props?: Props) => void
}

const FLUSH_MS = 5000
const FLUSH_EVENTS = 500
const FLUSH_BYTES = 1 << 20
const BUFFER_CAP = 20 << 20
const MAX_MS = 60 * 60_000
const IDLE_PAUSE = 5 * 60_000
const IDLE_END = 15 * 60_000
const CHECKOUT_MS = 300_000
const RETRIES = [5000, 10_000, 20_000]
const MUTATION_WARN = 750

const BLOCK = ['[data-replay-block]', 'img', 'svg', 'video', 'object', 'picture', 'embed', 'map', 'audio', 'canvas']
const PAYMENT = /^(cc-|card|password|new-password|current-password|one-time-code)/i

let active: Recorder | null = null

/** start recording; a second call while recording does nothing */
export function start(o: ReplayOptions) {
  try {
    if (!active) active = new Recorder(o)
  } catch (e) {
    try {
      o.capture('replay_health', { reason: 'script_error', error: String((e as Error)?.message ?? e).slice(0, 200) })
    } catch {
      /* never rethrow */
    }
  }
}

/** opt-out: stop every observer and drop what is unsent within 100 ms (SR-03) */
export function stop() {
  try {
    active?.end('opted_out', false)
  } catch {
    /* never rethrow */
  }
  active = null
}

/** masking audit (SR-10): records nothing; lists what would be visible */
export function audit(o: Pick<ReplayOptions, 'unmask' | 'block'> = {}) {
  const shown: string[] = []
  const unmask = ['[data-replay-unmask]', ...(o.unmask ?? [])].join(',')
  document.querySelectorAll<HTMLElement>(unmask).forEach((el) => {
    el.style.outline = '2px solid #f59e0b'
    shown.push(selectorOf(el))
  })
  document.querySelectorAll<HTMLElement>('[data-replay-unblock]').forEach((el) => {
    el.style.outline = '2px solid #ef4444'
    shown.push(selectorOf(el))
  })
  ;(window as unknown as { __replayAudit?: () => string[] }).__replayAudit = () => shown.slice()
  return shown
}

function selectorOf(el: Element) {
  const t = el.getAttribute('data-testid')
  if (t) return `[data-testid="${t}"]`
  if (el.id) return `#${el.id}`
  const parts: string[] = []
  let e: Element | null = el
  while (e && e !== document.body && parts.length < 5) {
    const p: Element | null = e.parentElement
    const i = p ? Array.prototype.indexOf.call(p.children, e) + 1 : 1
    parts.unshift(`${e.tagName.toLowerCase()}:nth-child(${i})`)
    e = p
  }
  return parts.join(' > ')
}

/* ── URLs: every query value and the fragment become * (SR-06) ── */

function scrubUrl(href: string, allow: string[]) {
  try {
    const u = new URL(href, location.href)
    for (const k of [...new Set(u.searchParams.keys())]) {
      const keep = allow.some((a) => (a.endsWith('*') ? k.startsWith(a.slice(0, -1)) : k === a))
      if (!keep) u.searchParams.set(k, '*')
    }
    if (u.hash) u.hash = '*'
    return u.toString()
  } catch {
    return href.replace(/\?.*$/, '?*')
  }
}

/* ── the compression worker (SR-19) ── */

const WORKER_SRC = `onmessage=async(e)=>{try{const s=new Blob([e.data.body]).stream().pipeThrough(new CompressionStream('gzip'));const b=await new Response(s).arrayBuffer();postMessage({id:e.data.id,body:b},[b])}catch(err){postMessage({id:e.data.id,error:String(err)})}}`

class Gzip {
  worker: Worker | null = null
  waiting = new Map<number, (b: ArrayBuffer | null) => void>()
  n = 0
  failed = false
  constructor(url: string | undefined, onFail: (why: string) => void) {
    try {
      let src = url
      let blob = ''
      if (!src) {
        blob = URL.createObjectURL(new Blob([WORKER_SRC], { type: 'text/javascript' }))
        src = blob
      }
      this.worker = new Worker(src)
      if (blob) setTimeout(() => URL.revokeObjectURL(blob), 1000)
      this.worker.onmessage = (e) => {
        const done = this.waiting.get(e.data.id)
        this.waiting.delete(e.data.id)
        done?.(e.data.error ? null : e.data.body)
      }
      this.worker.onerror = () => {
        this.failed = true
        this.worker = null
        for (const d of this.waiting.values()) d(null)
        this.waiting.clear()
        onFail('worker_error')
      }
    } catch (e) {
      this.failed = true
      onFail(String((e as Error)?.name ?? 'blocked'))
    }
  }
  /** gzip in the worker; without one, small bodies are compressed here when idle, big ones go plain */
  async pack(body: string): Promise<{ body: BodyInit; gz: boolean }> {
    if (this.worker && !this.failed) {
      const id = ++this.n
      const out = await new Promise<ArrayBuffer | null>((r) => {
        this.waiting.set(id, r)
        this.worker!.postMessage({ id, body })
      })
      if (out) return { body: out, gz: true }
    }
    if (body.length < 100_000 && typeof CompressionStream === 'function') {
      try {
        const s = new Blob([body]).stream().pipeThrough(new CompressionStream('gzip'))
        return { body: await new Response(s).arrayBuffer(), gz: true }
      } catch {
        /* send plain */
      }
    }
    return { body, gz: false }
  }
  end() {
    this.worker?.terminate()
    this.worker = null
  }
}

/* ── the recorder ── */

class Recorder {
  o: ReplayOptions
  allow: string[]
  unmaskSel: string
  blockSel: string
  stopRrweb: (() => void) | undefined
  buf: Ev[] = []
  bytes = 0
  held: { seq: number; body: string }[] = [] // over the minimum duration only; shorter sessions are never sent
  heldBytes = 0
  seq = 0
  windowId = Math.random().toString(36).slice(2, 10)
  started = Date.now()
  lastInput = Date.now()
  lastFlush = Date.now()
  paused = false
  timer = 0
  gz: Gzip
  sentFirst = false
  restarts: number[] = []
  quietTimer = 0
  everPassword = new WeakSet<Element>()
  consoleKept = 0
  consoleDropped = 0
  undo: (() => void)[] = []
  done = false

  constructor(o: ReplayOptions) {
    this.o = o
    this.allow = o.urlParamAllowList ?? ['utm_*']
    this.unmaskSel = ['[data-replay-unmask]', ...(o.unmask ?? [])].join(',')
    this.blockSel = [...BLOCK, ...(o.block ?? [])].map((s) => `${s}:not([data-replay-unblock])`).join(',')
    this.gz = new Gzip(o.workerUrl, (why) => o.capture('replay_health', { reason: 'worker_failed', error: why }))
    this.guard()
    this.begin()
    this.watch()
    this.timer = window.setInterval(() => this.tick(), 1000)
    const first = Date.now()
    o.capture('replay_health', { reason: 'started', first_snapshot_ms: Date.now() - first, window_id: this.windowId })
  }

  /* rrweb with our privacy defaults */
  begin() {
    const self = this
    this.stopRrweb = record({
      emit(e: Ev) {
        self.push(e)
      },
      maskAllInputs: true,
      maskTextSelector: '*',
      maskTextFn: (text: string, el: HTMLElement | null) => (el && self.unmasked(el) ? text : text.replace(/\S/g, '*')),
      maskInputFn: (text: string, el: HTMLElement) => (self.unmasked(el) && !self.secret(el) ? text : text.replace(/./g, '*')),
      blockSelector: this.blockSel,
      ignoreSelector: '[data-replay-ignore]',
      recordCanvas: false,
      recordCrossOriginIframes: false,
      inlineStylesheet: true,
      inlineImages: false,
      collectFonts: false,
      checkoutEveryNms: CHECKOUT_MS,
      sampling: { mousemove: 50, scroll: 150, media: 800, input: 'last' },
      slimDOMOptions: { script: true, comment: true, headFavicon: true, headWhitespace: true, headMetaSocial: true, headMetaRobots: true, headMetaHttpEquiv: true, headMetaVerification: true, headMetaAuthorship: true, headMetaDescKeywords: true },
      errorHandler: (err: unknown) => {
        try {
          self.o.capture('replay_health', { reason: 'recorder_error', error: String((err as Error)?.message ?? err).slice(0, 200) })
        } catch {
          /* never rethrow */
        }
        return true
      },
    } as Parameters<typeof record>[0])
  }

  /** an input that was ever a password, or a payment field, never unmasks (SR-05) */
  secret(el: Element) {
    if (this.everPassword.has(el)) return true
    const input = el as HTMLInputElement
    const ac = (input.getAttribute?.('autocomplete') ?? '').trim()
    if (input.type === 'password' || PAYMENT.test(ac) || el.hasAttribute?.('data-rr-is-password')) {
      this.everPassword.add(el)
      return true
    }
    return false
  }

  /** the nearest explicit attribute wins; block beats mask beats unmask */
  unmasked(el: Element) {
    try {
      const m = el.closest('[data-replay-mask],[data-replay-unmask]')
      if (m) return m.hasAttribute('data-replay-unmask')
      return this.unmaskSel !== '[data-replay-unmask]' && !!el.closest(this.unmaskSel)
    } catch {
      return false
    }
  }

  /* ── events in: scrub, count, buffer ── */

  push(e: Ev) {
    if (this.done) return
    if (!scrub(e, this.allow)) return // never send what could not be scrubbed
    if (e.type === 3 && (e.data?.source === 2 || e.data?.source === 5)) this.lastInput = e.timestamp // a click or an input
    const size = JSON.stringify(e).length // the honest size; one stringify per event
    if (this.bytes + this.heldBytes + size > BUFFER_CAP) {
      this.end('buffer_full', true)
      return
    }
    this.buf.push(e)
    this.bytes += size
    if (this.buf.length >= FLUSH_EVENTS || this.bytes >= FLUSH_BYTES || (size > FLUSH_BYTES && this.buf.length === 1)) this.flush(false)
  }

  custom(tag: string, payload: Props) {
    this.push({ type: 5, data: { tag, payload }, timestamp: Date.now() })
  }

  plugin(plugin: string, payload: Props) {
    this.push({ type: 6, data: { plugin, payload }, timestamp: Date.now() })
  }

  tick() {
    const now = Date.now()
    if (now - this.started > MAX_MS) return this.end('max_duration', true)
    const idle = now - this.lastInput
    if (idle > IDLE_END) return this.end('idle_expired', true)
    if (idle > IDLE_PAUSE && !this.paused) {
      this.paused = true
      this.stopRrweb?.()
      this.custom('idle', { pause: true })
      this.flush(false)
    }
    if (now - this.lastFlush >= FLUSH_MS) this.flush(false)
  }

  resume() {
    this.lastInput = Date.now()
    if (this.paused && !this.done) {
      this.paused = false
      this.begin()
    }
  }

  /* ── out: chunks to /v1/r (SR-22, SR-23) ── */

  flush(hiding: boolean) {
    this.lastFlush = Date.now()
    if (!this.buf.length) return
    const body = JSON.stringify(this.buf)
    this.buf = []
    this.bytes = 0
    const seq = this.seq++
    // under the minimum duration nothing leaves the page; it waits here
    if (!this.sentFirst && Date.now() - this.started < (this.o.minDurationMs ?? 5000)) {
      this.held.push({ seq, body })
      this.heldBytes += body.length
      return
    }
    const out = [...this.held, { seq, body }]
    this.held = []
    this.heldBytes = 0
    this.sentFirst = true
    for (const c of out) void this.send(c.seq, c.body, hiding, 0)
  }

  url(seq: number, gz: boolean) {
    const q = new URLSearchParams({ k: this.o.key, s: this.o.sessionId, w: this.windowId, q: String(seq), t: new Date().toISOString() })
    if (gz) q.set('z', '1')
    return `${this.o.host.replace(/\/$/, '')}/v1/r?${q}`
  }

  async send(seq: number, body: string, hiding: boolean, attempt: number): Promise<void> {
    let packed: { body: BodyInit; gz: boolean }
    if (hiding) {
      // the page is going away: no worker round trip; keepalive bodies must stay under 64 KB
      packed = { body, gz: false }
      if (body.length > 60_000 && navigator.sendBeacon) {
        navigator.sendBeacon(this.url(seq, false), new Blob([body], { type: 'text/plain' }))
        return
      }
    } else packed = await this.gz.pack(body)
    let res: Response | null = null
    try {
      res = await fetch(this.url(seq, packed.gz), { method: 'POST', body: packed.body, headers: { 'Content-Type': 'text/plain' }, keepalive: hiding, credentials: 'omit' })
    } catch {
      res = null
    }
    if (res?.ok) {
      try {
        const j = await res.json()
        if (j?.stop) this.end(String(j.stop), false)
      } catch {
        /* fine */
      }
      return
    }
    if (res && res.status >= 400 && res.status < 500 && res.status !== 429) {
      this.o.capture('replay_health', { reason: 'chunk_send_failed', status: res.status })
      if (res.status === 403) this.end('not_enabled', false)
      return
    }
    if (attempt >= RETRIES.length) {
      this.o.capture('replay_health', { reason: 'chunk_send_failed', status: res?.status ?? 'blocked_or_offline', retries: attempt })
      return
    }
    const after = Number(res?.headers.get('Retry-After') ?? 0) * 1000
    setTimeout(() => void this.send(seq, body, false, attempt + 1), Math.max(after, RETRIES[attempt]))
  }

  /* ── page hooks: visibility, clicks, console, network ── */

  watch() {
    const on = <K extends keyof WindowEventMap>(t: K, f: (e: WindowEventMap[K]) => void, opts?: AddEventListenerOptions) => {
      window.addEventListener(t, f, opts)
      this.undo.push(() => window.removeEventListener(t, f, opts))
    }
    const hide = () => {
      if (Date.now() - this.started < (this.o.minDurationMs ?? 5000) && !this.sentFirst) {
        this.o.capture('replay_health', { reason: 'duration_below_min' })
        return
      }
      this.flush(true)
    }
    const vis = () => document.visibilityState === 'hidden' && hide()
    document.addEventListener('visibilitychange', vis)
    this.undo.push(() => document.removeEventListener('visibilitychange', vis))
    on('pagehide', hide)
    for (const t of ['pointerdown', 'keydown', 'scroll'] as const) on(t, () => this.resume(), { capture: true, passive: true })
    this.clicks(on)
    this.consoleHook()
    this.network()
  }

  /** rage, dead and slow clicks (11.9): ordinary analytics events, so they filter without reading chunks */
  clicks(on: (t: 'click', f: (e: MouseEvent) => void, o?: AddEventListenerOptions) => void) {
    let recent: { x: number; y: number; t: number }[] = []
    const IGNORE = /^(next|previous|prev|>|<|\+|-|−|–)$/i
    let changed = 0
    const mo = new MutationObserver(() => (changed = performance.now()))
    mo.observe(document, { subtree: true, childList: true, attributes: true, characterData: true })
    this.undo.push(() => mo.disconnect())
    let scrolled = 0
    const sc = () => (scrolled = performance.now())
    window.addEventListener('scroll', sc, { capture: true, passive: true })
    this.undo.push(() => window.removeEventListener('scroll', sc, { capture: true }))
    on(
      'click',
      (e) => {
        const el = e.target as Element | null
        if (!el || !(el instanceof Element)) return
        const label = (el.getAttribute('aria-label') ?? (el as HTMLElement).innerText ?? '').trim()
        const typing = el.closest('input,textarea,[contenteditable],select')
        const t = performance.now()
        const props = { $el: selectorOf(el), $x: Math.round(e.clientX), $y: Math.round(e.clientY) }
        if (!typing && !IGNORE.test(label) && !el.closest('[data-replay-no-rage]')) {
          recent = recent.filter((c) => t - c.t <= 1000 && Math.hypot(c.x - e.clientX, c.y - e.clientY) <= 30)
          recent.push({ x: e.clientX, y: e.clientY, t })
          if (recent.length === 3) {
            this.o.capture('rage_click', { ...props, $clicks: 3 })
            this.custom('frustration', { kind: 'rage', ...props })
          }
        }
        if (typing || el.closest('[data-replay-no-dead]')) return
        const href = location.href
        const sel = String(getSelection?.() ?? '')
        setTimeout(() => {
          if (this.done) return
          const answered = (changed > t && changed - t < 3000) || (scrolled > t && scrolled - t < 300) || location.href !== href || String(getSelection?.() ?? '') !== sel
          if (!answered) {
            this.o.capture('dead_click', props)
            this.custom('frustration', { kind: 'dead', ...props })
          } else if (changed > t && changed - t > 1000 && changed - t < 3000) {
            this.o.capture('slow_click', { ...props, $ms: Math.round(changed - t) })
            this.custom('frustration', { kind: 'slow', ...props })
          }
        }, 3000)
      },
      { capture: true, passive: true },
    )
  }

  /** console warn and error by default; 5,000 characters per argument, 100 per chunk (11.2) */
  consoleHook() {
    const levels = this.o.console ?? ['warn', 'error']
    for (const level of levels) {
      const orig = console[level]
      const self = this
      const wrapped = function (this: Console, ...args: unknown[]) {
        try {
          if (self.consoleKept < 100) {
            self.consoleKept++
            self.plugin('console', { level, args: args.map((a) => str(a).slice(0, 5000)) })
          } else self.consoleDropped++
        } catch {
          /* never break the page's console */
        }
        return orig.apply(this, args as [])
      }
      console[level] = wrapped as typeof orig
      this.undo.push(() => {
        if (console[level] === wrapped) console[level] = orig
      })
    }
    const onErr = (e: ErrorEvent) => this.plugin('console', { level: 'error', args: [String(e.message).slice(0, 5000)], uncaught: true })
    window.addEventListener('error', onErr)
    this.undo.push(() => window.removeEventListener('error', onErr))
  }

  /** timing only, from the Performance API; no fetch or XHR patching (11.2) */
  network() {
    if (typeof PerformanceObserver !== 'function') return
    try {
      const po = new PerformanceObserver((list) => {
        for (const r of list.getEntries() as PerformanceResourceTiming[]) {
          if (r.name.includes('/v1/r?') || r.name.includes('/v1/b')) continue // our own sends
          this.plugin('network', {
            url: scrubUrl(r.name, this.allow),
            type: r.initiatorType,
            start: Math.round(performance.timeOrigin + r.startTime),
            duration: Math.round(r.duration),
            size: r.transferSize || undefined,
            status: (r as { responseStatus?: number }).responseStatus || undefined,
          })
        }
      })
      po.observe({ type: 'resource', buffered: false })
      this.undo.push(() => po.disconnect())
    } catch {
      /* no network panel then */
    }
  }

  /** the mutation guard (SR-18): count before rrweb sees the batch, stop it at the limit */
  guard() {
    const limit = this.o.mutationLimit ?? 2500
    let warned = false
    const mo = new MutationObserver((records) => {
      if (this.paused || this.done || !this.stopRrweb) return
      let n = 0
      for (const r of records) {
        n += 1
        r.addedNodes.forEach((a) => (n += a.nodeType === 1 ? 1 + (a as Element).getElementsByTagName('*').length : 1))
        if (n >= limit) break
      }
      if (n >= MUTATION_WARN && !warned) {
        warned = true
        this.o.capture('replay_health', { reason: 'mutation_warning', nodes: n })
      }
      if (n < limit) return
      // too big: stop rrweb before it serialises, mark the gap, restart when the page is quiet
      this.stopRrweb()
      this.stopRrweb = undefined
      this.custom('gap', { reason: 'mutation_limit', nodes: n })
      const now = Date.now()
      this.restarts = this.restarts.filter((t) => now - t < 60_000)
      this.restarts.push(now)
      if (this.restarts.length > 3) return this.end('stopped_mutation_limit', true)
      const quiet = new MutationObserver(() => {
        clearTimeout(this.quietTimer)
        this.quietTimer = window.setTimeout(again, 500)
      })
      const again = () => {
        quiet.disconnect()
        if (!this.done && !this.paused) this.begin()
      }
      quiet.observe(document, { subtree: true, childList: true, attributes: true, characterData: true })
      this.quietTimer = window.setTimeout(again, 500)
    })
    // created before rrweb's observer, so this one hears every batch first
    mo.observe(document, { subtree: true, childList: true, attributes: true, characterData: true })
    this.undo.push(() => mo.disconnect())
  }

  end(reason: string, send: boolean) {
    if (this.done) return
    if (send) {
      this.custom('stop', { reason })
      this.flush(false)
    } else {
      this.buf = []
      this.held = []
    }
    this.done = true
    try {
      this.stopRrweb?.()
    } catch {
      /* fine */
    }
    clearInterval(this.timer)
    clearTimeout(this.quietTimer)
    for (const u of this.undo.splice(0)) u()
    setTimeout(() => this.gz.end(), send ? 30_000 : 0)
    if (reason !== 'opted_out') this.o.capture('replay_health', { reason, console_dropped: this.consoleDropped || undefined })
    if (active === this) active = null
  }
}

function str(a: unknown) {
  if (typeof a === 'string') return a
  if (a instanceof Error) return `${a.name}: ${a.message}`
  try {
    return JSON.stringify(a)
  } catch {
    return String(a)
  }
}

/* ── scrubbing serialised events (11.3): URLs, title, placeholder, alt, aria-label ── */

const URL_ATTRS = ['href', 'src', 'action', 'formaction', 'cite', 'poster']

function scrubAttrs(attrs: Record<string, unknown> | undefined, allow: string[]) {
  if (!attrs) return
  for (const k of URL_ATTRS) if (typeof attrs[k] === 'string' && /[?#]/.test(attrs[k] as string)) attrs[k] = scrubUrl(attrs[k] as string, allow)
  if ('title' in attrs) delete attrs.title
  if ('placeholder' in attrs) delete attrs.placeholder
  for (const k of ['alt', 'aria-label']) if (typeof attrs[k] === 'string') attrs[k] = (attrs[k] as string).replace(/\S/g, '*')
}

function walk(node: any, allow: string[]) {
  if (!node) return
  if (node.type === 2) scrubAttrs(node.attributes, allow)
  if (Array.isArray(node.childNodes)) for (const c of node.childNodes) walk(c, allow)
}

function scrub(e: Ev, allow: string[]): boolean {
  try {
    if (e.type === 4 && e.data?.href) e.data.href = scrubUrl(e.data.href, allow)
    else if (e.type === 2) walk(e.data?.node, allow)
    else if (e.type === 3 && e.data?.source === 0) {
      for (const a of e.data.adds ?? []) walk(a.node, allow)
      for (const a of e.data.attributes ?? []) scrubAttrs(a.attributes, allow)
    }
    return true
  } catch {
    return false
  }
}

;(window as unknown as { platformReplay?: unknown }).platformReplay = { start, stop, audit }
