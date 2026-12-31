/**
 * Clearlook for React Native and Expo: who uses your app, where it breaks, and who taps to contact you.
 *
 *   import { Clearlook, useClearlookNavigation } from '@clearlookhq/react-native'
 *   Clearlook.init('pk_live_...')
 *   const nav = useNavigationContainerRef(); useClearlookNavigation(nav)
 *
 * In dev and release builds the native SDKs (Android, iOS) do the work: crashes, freezes, the disk
 * queue. In Expo Go, which can't load native code, events still go from JavaScript.
 */
import { Linking, NativeModules, Platform } from 'react-native'
import { Fallback } from './fallback'
import { Links, branchParams, buildLongLink, fromFirebase, isAuthLink, whatsAppShareUrl, type BranchSession, type FirebaseLinkParams, type ClearlookLink, type InstallResult, type LinkParams } from './links'
import { parseStack } from './stack'

export { parseStack } from './stack'
export { contactChannel } from './channel'
export type { BranchSession, ClearlookLink, FirebaseLinkParams, InstallResult, LinkParams } from './links'

export const VERSION = '0.0.3'
const WRAPPER = `react-native/${VERSION}`

export type ClearlookOptions = {
  /** your own server when you self-host */
  host?: string
  crashes?: boolean
  contactTaps?: boolean
  kidsMode?: boolean
  flushIntervalSec?: number
  /** null: debug builds count as debug */
  debug?: boolean
  /** iOS: a hang is the main thread blocked this long */
  hangThresholdMs?: number
  /** Expo Go only: the app id to send as (the key only works from the apps you allow) */
  appId?: string
  /** your Clearlook link domains (go.yourapp.com); empty asks the server about any https link */
  linkDomains?: string[]
  /** iPhone installs from a link, opt in (off by default): the first launch looks once for the link copied on its page */
  iosDeferral?: boolean
}

type Native = Record<string, (...a: any[]) => any>
const native = (): Native | undefined => NativeModules.Clearlook as Native | undefined

let started = false
let fallback: Fallback | null = null

function call(method: string, ...args: unknown[]) {
  try {
    const n = native()
    if (n && typeof n[method] === 'function') n[method](...args)
  } catch (e) {
    if (typeof __DEV__ !== 'undefined' && __DEV__) console.warn(`Clearlook: ${method} ignored`, e)
  }
}

function reportError(e: unknown, fatal: boolean, props?: Record<string, unknown>) {
  try {
    const err = e instanceof Error ? e : new Error(String(e))
    if (fallback) return // Expo Go: crash reports need the native SDK
    call('captureError', { type: 'js', exceptionType: err.name || 'Error', message: err.message || String(e), frames: parseStack(err.stack), fatal, props: props ?? null })
  } catch {}
}

function hookErrors() {
  if (typeof ErrorUtils !== 'undefined' && ErrorUtils) {
    const previous = ErrorUtils.getGlobalHandler()
    ErrorUtils.setGlobalHandler((e, fatal) => {
      reportError(e, !!fatal)
      if (fatal) call('flush')
      previous(e, fatal)
    })
  }
  try {
    if (typeof HermesInternal !== 'undefined' && HermesInternal?.enablePromiseRejectionTracker) {
      HermesInternal.enablePromiseRejectionTracker({ allRejections: true, onUnhandled: (_id, e) => reportError(e, false, { unhandled_rejection: true }) })
    }
  } catch {}
}

export const Clearlook = {
  /** Starts Clearlook. Safe to call once; later calls are ignored. */
  init(key: string, options: ClearlookOptions = {}) {
    if (started) return
    started = true
    const n = native()
    if (n) {
      call('init', key, { ...options, wrapper: WRAPPER })
    } else {
      // Expo Go: events only, from JavaScript
      fallback = new Fallback(key, options.host || 'https://app.clearlook.dev', options.appId || 'host.exp.Exponent', Platform.OS === 'ios' ? 'ios' : 'android', WRAPPER)
      const tick = () => {
        void fallback?.flush()
        setTimeout(tick, (options.flushIntervalSec || 30) * 1000)
      }
      setTimeout(tick, (options.flushIntervalSec || 30) * 1000)
      fallback.track('$app_open', { cold: true })
    }
    if (options.crashes !== false) hookErrors()
    if (n) {
      try {
        links.start(Linking, setTimeout)
      } catch {}
    }
  },
  track(name: string, props?: Record<string, unknown>) {
    fallback ? fallback.track(name, props) : call('track', name, props ?? null)
  },
  /**
   * An AI assistant opened the app and the platform said so (an App Intent, Siri, an Android App
   * Action). source: siri, chatgpt, claude, gemini, perplexity, copilot, google_assistant, alexa,
   * meta_ai or other; action names what was asked for. Links an assistant sent count without this.
   */
  assistantOpen(source: string, action?: string, path?: string) {
    if (!fallback) call('assistantOpen', source, action ?? null, path ?? null, null)
  },
  /** a screen your router can't report (tabs, sheets) */
  screen(name: string, props?: Record<string, unknown>) {
    fallback ? fallback.screenView(name) : call('screen', name, props ?? null)
  },
  identify(userId: string) {
    call('identify', userId)
  },
  /**
   * The person using the app, by your app's own id (never an email or phone number), after sign-up
   * or log-in. It links analytics to them (as identify does, hashed) and, when an invite link opened
   * the app, records who invited them (the referral kit).
   */
  setUserId(userId: string) {
    call('setUserId', userId)
  },
  reset() {
    call('reset')
  },
  setConsent(c: { analytics?: boolean; replay?: boolean; identify?: boolean }) {
    call('setConsent', c.analytics ?? true, c.replay ?? false, c.identify ?? false)
  },
  optOut() {
    call('optOut')
  },
  optIn() {
    call('optIn')
  },
  async isOptedOut(): Promise<boolean> {
    try {
      return !!(await native()?.isOptedOut?.())
    } catch {
      return false
    }
  },
  captureError(e: unknown, props?: Record<string, unknown>) {
    reportError(e, false, props)
  },
  addBreadcrumb(message: string, props?: Record<string, unknown>) {
    call('addBreadcrumb', message, props ?? null)
  },
  purchase(amount: number, currency: string, productId: string) {
    this.track('$purchase', { amount, currency, product_id: productId, store: 'app' })
  },
  flush() {
    fallback ? void fallback.flush() : call('flush')
  },
  /** a deliberate native crash, to check setup (debug builds only) */
  testCrash() {
    call('testCrash')
  },
  /** call before Linking.openURL(url) for a contact link: the channel is kept, never the number */
  contactTapped(url: string) {
    fallback ? fallback.contact(url) : call('contact', url)
  },
}

type NavRef = {
  isReady?: () => boolean
  getCurrentRoute: () => { name: string } | undefined
  addListener: (event: 'state', cb: () => void) => () => void
}

/**
 * Screens from React Navigation: call with your navigation container ref.
 * (Uses React's useEffect through the ref's own listener, so no React import is needed.)
 */
export function trackNavigation(ref: NavRef): () => void {
  let last = ''
  const report = () => {
    try {
      const name = ref.getCurrentRoute()?.name
      if (name && name !== last) {
        last = name
        Clearlook.screen(name)
      }
    } catch {}
  }
  if (!ref.isReady || ref.isReady()) report()
  return ref.addListener('state', report)
}

/** The hook form: const nav = useNavigationContainerRef(); useClearlookNavigation(nav) */
export function useClearlookNavigation(ref: NavRef) {
  // eslint-disable-next-line @typescript-eslint/no-var-requires
  const { useEffect } = require('react') as { useEffect: (f: () => void | (() => void), deps: unknown[]) => void }
  useEffect(() => trackNavigation(ref), [ref])
}

/** Expo Router: const path = usePathname(); useClearlookPathname(path) */
export function useClearlookPathname(pathname: string) {
  // eslint-disable-next-line @typescript-eslint/no-var-requires
  const { useEffect } = require('react') as { useEffect: (f: () => void, deps: unknown[]) => void }
  useEffect(() => {
    if (pathname) Clearlook.screen(pathname === '/' ? 'Home' : pathname)
  }, [pathname])
}

const links = new Links(native, (m, e) => {
  if (typeof __DEV__ !== 'undefined' && __DEV__) console.warn(`Clearlook: ${m}`, e)
})

/**
 * Clearlook links, named as in Firebase Dynamic Links, the same on every Clearlook SDK.
 *
 *   const first = await ClearlookLinks.getInitialLink(); if (first) navigate(first.path)
 *   const stop = ClearlookLinks.onLink((link) => navigate(link.path))
 *   const url = await ClearlookLinks.createLink({ domain: 'go.yourapp.com', link: 'https://yourapp.com/product/42' })
 *   const invite = await ClearlookLinks.createInviteLink({ domain: 'go.yourapp.com', link: 'https://yourapp.com/invite' })
 */
export const ClearlookLinks = {
  /** the link that opened the app (or that it was installed from), or null after a few seconds */
  getInitialLink: (): Promise<ClearlookLink | null> => links.getInitialLink(),
  /**
   * Where this install came from: { status: 'attributed', link }, { status: 'organic' }, or
   * { status: 'unavailable', reason, message }. Waits for the first launch to find out; the same
   * answer after. Never throws.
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
  /**
   * For apps moved from react-native-branch: branch.subscribe(cb) as Clearlook. cb gets
   * { error, params, uri } with Branch's keys (+clicked_branch_link, $deeplink_path, ~campaign …).
   */
  branchSubscribe: (cb: (s: BranchSession) => void): (() => void) => links.branchSubscribe(cb),
  /** For apps moved from react-native-branch: branch.getLatestReferringParams() */
  getLatestReferringParams: (): Promise<Record<string, unknown>> => links.getLatestReferringParams(),
  /** For code moved from @react-native-firebase/dynamic-links: the same object, a short link back */
  buildShortLink: (params: FirebaseLinkParams, _type?: unknown): Promise<string> => links.createLink(fromFirebase(params)),
  /** For code moved from @react-native-firebase/dynamic-links: the long link, made on the phone */
  buildLink: async (params: FirebaseLinkParams): Promise<string> => buildLongLink(fromFirebase(params)),
  buildLongLink,
  isAuthLink,
  whatsAppShareUrl,
  branchParams,
}

export default Clearlook
