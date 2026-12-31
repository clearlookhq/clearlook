/**
 * Clearlook for Capacitor: open the right screen from a link, find where an install came from, and
 * make short links and invites. The same API as @clearlookhq/react-native.
 *
 *   import { Clearlook, ClearlookLinks } from '@clearlookhq/capacitor'
 *   Clearlook.init('pk_live_...', { linkDomains: ['go.yourapp.com'] })
 *   const first = await ClearlookLinks.getInitialLink(); if (first) router.push(first.path)
 *   const stop = ClearlookLinks.onLink((link) => router.push(link.path))
 *
 * The native SDKs (Android, iOS) do the work: they see the links that open the app themselves, so
 * @capacitor/app is not needed. Nothing here throws into the app: a failed call is ignored, and the
 * link calls answer null, the long link, or an 'unavailable' result with a reason and a message.
 */
import { Capacitor, registerPlugin } from '@capacitor/core'
import type { ClearlookNativePlugin, NativeLink } from './definitions'
import {
  branchParams,
  buildLongLink,
  fromFirebase,
  isAuthLink,
  toInstallResult,
  toLink,
  whatsAppShareUrl,
  type BranchSession,
  type ClearlookLink,
  type FirebaseLinkParams,
  type InstallResult,
  type LinkParams,
} from './core/links'
import { parseStack } from './core/stack'
import { WEB_MESSAGE } from './web'

export type { BranchSession, ClearlookLink, FirebaseLinkParams, InstallResult, LinkParams } from './core/links'
export { parseStack } from './core/stack'

export const VERSION = '0.0.1'
const WRAPPER = `capacitor/${VERSION}`

/** how long getInitialLink waits after init for the opening link (Play's referrer can take a moment) */
export const LAUNCH_WINDOW_MS = 6000
/** the same link handed over twice within this long reaches the app once */
export const DEDUPE_MS = 2000

export type ClearlookOptions = {
  /** your own server when you self-host */
  host?: string
  /** report JavaScript errors from the web view (on by default) and native crashes */
  crashes?: boolean
  contactTaps?: boolean
  kidsMode?: boolean
  flushIntervalSec?: number
  /** null: debug builds count as debug */
  debug?: boolean
  /** iOS: a hang is the main thread blocked this long */
  hangThresholdMs?: number
  /** your Clearlook link domains (go.yourapp.com); empty asks the server about any https link */
  linkDomains?: string[]
  /** iPhone installs from a link, opt in (off by default): the first launch looks once for the link copied on its page */
  iosDeferral?: boolean
}

const Native = registerPlugin<ClearlookNativePlugin>('Clearlook', {
  web: () => import('./web').then((m) => new m.ClearlookWeb()),
})

function warn(m: string, e?: unknown) {
  try {
    console.warn(`Clearlook: ${m}`, e ?? '')
  } catch {}
}

/** fire and forget: a native call that can never throw into the app */
function send(method: keyof ClearlookNativePlugin, arg?: unknown) {
  try {
    const f = (Native as unknown as Record<string, (a?: unknown) => Promise<unknown>>)[method]
    const p = f.call(Native, arg)
    if (p && typeof p.catch === 'function') p.catch((e: unknown) => warn(`${String(method)} ignored`, e))
  } catch (e) {
    warn(`${String(method)} ignored`, e)
  }
}

const native = () => {
  try {
    return Capacitor.isNativePlatform()
  } catch {
    return false
  }
}

let started = false

function reportError(e: unknown, fatal: boolean, props?: Record<string, unknown>) {
  try {
    const err = e instanceof Error ? e : new Error(String(e))
    send('captureError', { type: 'js', exceptionType: err.name || 'Error', message: err.message || String(e), frames: parseStack(err.stack), fatal, props: props ?? null })
  } catch {}
}

function hookErrors() {
  try {
    if (typeof window === 'undefined' || !window.addEventListener) return
    window.addEventListener('error', (ev) => reportError(ev.error ?? ev.message, false))
    window.addEventListener('unhandledrejection', (ev) => reportError(ev.reason, false, { unhandled_rejection: true }))
  } catch {}
}

export const Clearlook = {
  /** Starts Clearlook. Call it once when the app starts; later calls are ignored. */
  init(key: string, options: ClearlookOptions = {}) {
    if (started) return
    started = true
    if (!key || !/^pk_(live|test)_[A-Za-z0-9]{8,}$/.test(key)) {
      warn('the key should look like pk_live_... (the project key from the App page). Links will not resolve until it does.')
    }
    if (!native()) return
    links.start(
      Native.start({ key, options: { ...options, wrapper: WRAPPER } }).catch((e) => warn('init failed. Rebuild the app after installing (npx cap sync), then try again.', e)),
    )
    if (options.crashes !== false) hookErrors()
  },
  track(name: string, props?: Record<string, unknown>) {
    send('track', { name, props: props ?? null })
  },
  /**
   * An AI assistant opened the app and the platform said so (an App Intent, Siri, an Android App
   * Action). source: siri, chatgpt, claude, gemini, perplexity, copilot, google_assistant, alexa,
   * meta_ai or other; action names what was asked for. Links an assistant sent count without this.
   */
  assistantOpen(source: string, action?: string, path?: string) {
    send('assistantOpen', { source, action: action ?? null, path: path ?? null })
  },
  /** a screen change: call it from your router (Capacitor apps draw every screen in one web view) */
  screen(name: string, props?: Record<string, unknown>) {
    send('screen', { name, props: props ?? null })
  },
  identify(userId: string) {
    send('identify', { userId })
  },
  /**
   * The person using the app, by your app's own id (never an email or phone number), after sign-up
   * or log-in. It links analytics to them (as identify does, hashed) and, when an invite link opened
   * the app, records who invited them (the referral kit).
   */
  setUserId(userId: string) {
    send('setUserId', { userId })
  },
  reset() {
    send('reset')
  },
  setConsent(c: { analytics?: boolean; replay?: boolean; identify?: boolean }) {
    send('setConsent', { analytics: c.analytics ?? true, replay: c.replay ?? false, identify: c.identify ?? false })
  },
  optOut() {
    send('optOut')
  },
  optIn() {
    send('optIn')
  },
  async isOptedOut(): Promise<boolean> {
    try {
      return !!(await Native.isOptedOut()).value
    } catch {
      return false
    }
  },
  captureError(e: unknown, props?: Record<string, unknown>) {
    reportError(e, false, props)
  },
  addBreadcrumb(message: string, props?: Record<string, unknown>) {
    send('addBreadcrumb', { message, props: props ?? null })
  },
  purchase(amount: number, currency: string, productId: string) {
    this.track('$purchase', { amount, currency, product_id: productId, store: 'app' })
  },
  flush() {
    send('flush')
  },
  /** a deliberate native crash, to check setup (debug builds only) */
  testCrash() {
    send('testCrash')
  },
  /** call before opening a contact link (wa.me, tel:, mailto:): the channel is kept, never the number */
  contactTapped(url: string) {
    send('contact', { url })
  },
  /** a wa.me address with the message and link ready to send; see ClearlookLinks.whatsAppShareUrl */
  whatsAppShareUrl,
}

const notStarted: InstallResult = {
  status: 'unavailable',
  reason: 'not_started',
  message: "Clearlook.init hasn't run yet, or the native plugin isn't in the build (run npx cap sync, then rebuild the app). Call init first, then ask again.",
}

class Links {
  private listeners = new Set<(l: ClearlookLink) => void>()
  private lastKey: string | null = null
  private lastAt = 0
  private first: Promise<ClearlookLink | null>
  private settle: (l: ClearlookLink | null) => void = () => {}
  private ready: Promise<void> | null = null

  constructor() {
    this.first = new Promise((res) => (this.settle = res))
  }

  /** called by Clearlook.init once the native SDK is starting */
  start(ready: Promise<void>) {
    this.ready = ready
    let done = false
    const finish = (l: ClearlookLink | null) => {
      if (done) return
      done = true
      this.settle(l)
    }
    setTimeout(() => finish(null), LAUNCH_WINDOW_MS + 1000)
    // every link the native SDK resolves (the opening one, later ones, an install's link)
    ready
      .then(() => Native.addListener('link', (m: NativeLink) => {
        const l = toLink(m)
        if (l) this.emit(l)
      }))
      .catch((e) => warn('listening for links failed', e))
    // the link the app was opened with, or installed from (Play's referrer, the iPhone copy)
    ready
      .then(() => Native.getInitialLink())
      .then((r) => finish(toLink(r?.link)), () => finish(null))
  }

  getInitialLink(): Promise<ClearlookLink | null> {
    // a browser has no opening link
    return native() ? this.first : Promise.resolve(null)
  }

  async getInstallResult(): Promise<InstallResult> {
    if (!native()) return { status: 'unavailable', reason: 'web', message: WEB_MESSAGE }
    if (!this.ready) return notStarted
    try {
      await this.ready
      return toInstallResult(await Native.installResult())
    } catch (e) {
      warn('getInstallResult answered not_started', e)
      return notStarted
    }
  }

  onLink(cb: (l: ClearlookLink) => void): () => void {
    this.listeners.add(cb)
    return () => {
      this.listeners.delete(cb)
    }
  }

  branchSubscribe(cb: (s: BranchSession) => void): () => void {
    let firstKey: string | null = null
    let stopped = false
    const give = (l: ClearlookLink) => {
      try {
        cb({ error: null, params: branchParams(l), uri: l.url })
      } catch (e) {
        warn('branchSubscribe listener threw', e)
      }
    }
    const stop = this.onLink((l) => {
      const k = `${l.linkId}|${l.path}|${l.deferred}`
      if (k === firstKey) {
        firstKey = null // the first link, already given
        return
      }
      give(l)
    })
    this.getInitialLink().then((l) => {
      if (l && !stopped) {
        firstKey = `${l.linkId}|${l.path}|${l.deferred}`
        give(l)
      }
    }, () => {})
    return () => {
      stopped = true
      stop()
    }
  }

  async getLatestReferringParams(): Promise<Record<string, unknown>> {
    const l = await this.getInitialLink()
    return l ? branchParams(l) : { '+clicked_branch_link': false }
  }

  async createLink(p: LinkParams, o: { short?: boolean } = {}): Promise<string> {
    let long: string
    try {
      long = buildLongLink(p)
    } catch (e) {
      warn('createLink needs { domain, link }: both are missing or not text', e)
      return ''
    }
    if (o.short === false || !native() || !this.ready) return long
    try {
      await this.ready
      const r = await Native.createLink({ longLink: long })
      return typeof r?.url === 'string' && r.url.startsWith('https://') ? r.url : long
    } catch {
      return long
    }
  }

  async createInviteLink(p: LinkParams): Promise<string | null> {
    if (!native() || !this.ready) return null
    try {
      await this.ready
      const r = await Native.inviteLink({ longLink: buildLongLink(p) })
      return typeof r?.url === 'string' && r.url.startsWith('https://') ? r.url : null
    } catch {
      return null
    }
  }

  qualifyReferral(event = 'signup') {
    send('qualifyReferral', { event })
  }

  private emit(l: ClearlookLink) {
    const key = `${l.linkId}|${l.path}|${l.deferred}`
    const t = Date.now()
    const again = key === this.lastKey && t - this.lastAt < DEDUPE_MS
    this.lastKey = key
    this.lastAt = t
    if (again) return
    for (const cb of Array.from(this.listeners)) {
      try {
        cb(l)
      } catch (e) {
        warn('onLink listener threw', e)
      }
    }
  }
}

const links = new Links()

/**
 * Clearlook links, named as in Firebase Dynamic Links, the same on every Clearlook SDK.
 *
 *   const first = await ClearlookLinks.getInitialLink(); if (first) router.push(first.path)
 *   const stop = ClearlookLinks.onLink((link) => router.push(link.path))
 *   const url = await ClearlookLinks.createLink({ domain: 'go.yourapp.com', link: 'https://yourapp.com/product/42' })
 *   const invite = await ClearlookLinks.createInviteLink({ domain: 'go.yourapp.com', link: 'https://yourapp.com/invite' })
 */
export const ClearlookLinks = {
  /** the link that opened the app (or that it was installed from), or null a few seconds after init */
  getInitialLink: (): Promise<ClearlookLink | null> => links.getInitialLink(),
  /**
   * Where this install came from: { status: 'attributed', link }, { status: 'organic' }, or
   * { status: 'unavailable', reason, message }. Waits for the first launch to find out; the same
   * answer after. Never throws. In a browser the reason is 'web'.
   */
  getInstallResult: (): Promise<InstallResult> => links.getInstallResult(),
  /** every Clearlook link that opens the app while it runs; returns the way to stop listening */
  onLink: (cb: (link: ClearlookLink) => void): (() => void) => links.onLink(cb),
  /** a short link, or the long form when it can't be made short (it works the same) */
  createLink: (params: LinkParams, o?: { short?: boolean }): Promise<string> => links.createLink(params, o),
  /**
   * The referral kit: a link that invites someone on behalf of the person signed in
   * (Clearlook.setUserId first). The same person and page always get the same link. Null when
   * there's no user id yet or the server can't be reached: don't share a plain link then.
   */
  createInviteLink: (params: LinkParams): Promise<string | null> => links.createInviteLink(params),
  /**
   * The invitee did the thing you reward (default "signup"): their inviter is credited, once. It
   * waits and retries when offline. For rewards worth money, confirm from your server too.
   */
  qualifyReferral: (event?: string): void => links.qualifyReferral(event),
  /** For apps moved from Branch: branch.subscribe(cb) as Clearlook, with Branch's keys in params */
  branchSubscribe: (cb: (s: BranchSession) => void): (() => void) => links.branchSubscribe(cb),
  /** For apps moved from Branch: branch.getLatestReferringParams() */
  getLatestReferringParams: (): Promise<Record<string, unknown>> => links.getLatestReferringParams(),
  /** For code moved from Firebase Dynamic Links: the same object, a short link back */
  buildShortLink: async (params: FirebaseLinkParams, _type?: unknown): Promise<string> => {
    try {
      return await links.createLink(fromFirebase(params))
    } catch (e) {
      warn('buildShortLink needs { link, domainUriPrefix }', e)
      return ''
    }
  },
  /** For code moved from Firebase Dynamic Links: the long link, made on the phone */
  buildLink: async (params: FirebaseLinkParams): Promise<string> => {
    try {
      return buildLongLink(fromFirebase(params))
    } catch (e) {
      warn('buildLink needs { link, domainUriPrefix }', e)
      return ''
    }
  },
  buildLongLink,
  isAuthLink,
  whatsAppShareUrl,
  branchParams,
}

export default Clearlook
