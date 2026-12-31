// Copied from sdk/react-native/src/links.ts by sync-core.sh. Change it there, then run sync-core.sh.
/* ─────────────────────────────────────────────────────────
 * CLEARLOOK LINKS IN REACT NATIVE (Deep Links PRD DL-10)
 *   The same API as every Clearlook SDK, named as in Firebase
 *   Dynamic Links. React Native's own Linking hands over the
 *   links that open the app; the native SDK asks the server
 *   which link each is, records it once, and owns the Android
 *   install referrer and the opt-in iPhone copy (DL-8, DL-9).
 *   Kept free of React Native so it runs in plain Node tests.
 * ───────────────────────────────────────────────────────── */

export type ClearlookLink = {
  /** the page the link points to, like https://shop.example/product/42 */
  url: string
  /** its path and query, ready for a router: /product/42 */
  path: string
  linkId: string
  /** the link's tags: source, medium, campaign */
  utm: Record<string, string>
  campaign: string
  /** true when the app was installed from this link and is opening for the first time */
  deferred: boolean
}

export type LinkParams = {
  /** your link domain: go.yourapp.com */
  domain: string
  /** the page the link opens: https://yourapp.com/product/42 */
  link: string
  androidPackage?: string
  androidFallback?: string
  androidMinVersion?: number
  iosBundleId?: string
  iosFallback?: string
  iosMinVersion?: string
  iosScheme?: string
  appStoreId?: string
  desktopFallback?: string
  skipPreview?: boolean
  title?: string
  description?: string
  image?: string
  /** source, medium, campaign… (utm_ is added) */
  utm?: Record<string, string>
}

type Native = Record<string, (...a: any[]) => any>
export type LinkingLike = {
  getInitialURL(): Promise<string | null>
  addEventListener(type: 'url', cb: (e: { url: string }) => void): { remove(): void } | void
}

export const LAUNCH_WINDOW_MS = 6000

/** www-form encoding, the same bytes as the Android and iOS SDKs */
function enc(s: string): string {
  return encodeURIComponent(s).replace(/[!'()*]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase()).replace(/%20/g, '+')
}

/** the long form, built on the phone: the parameters Firebase Dynamic Links used */
/**
 * A wa.me address that opens WhatsApp with the message and link ready to send; the person picks
 * the chat, or `to` (a number with its country code) names one. Open it with Linking.openURL.
 * Taps on the link count as WhatsApp in Clearlook and open your app on the right screen. Put
 * {link} in the message to place the link inside it.
 */
export function whatsAppShareUrl(link: string, message = '', to = ''): string {
  const marked = link.includes('?') ? `${link}&wa=1` : `${link}?wa=1`
  const m = message.trim()
  const text = !m ? marked : m.includes('{link}') ? m.replace('{link}', marked) : `${m}\n${marked}`
  const number = to.replace(/[^0-9]/g, '').replace(/^0+/, '')
  return `https://wa.me/${number}?text=${encodeURIComponent(text)}`
}

export function buildLongLink(p: LinkParams): string {
  const q: [string, string][] = [['link', p.link]]
  const put = (k: string, v: unknown) => {
    if (v !== undefined && v !== null && `${v}` !== '') q.push([k, `${v}`])
  }
  put('apn', p.androidPackage)
  put('afl', p.androidFallback)
  put('amv', p.androidMinVersion)
  put('ibi', p.iosBundleId)
  put('ifl', p.iosFallback)
  put('imv', p.iosMinVersion)
  put('ius', p.iosScheme)
  put('isi', p.appStoreId)
  put('ofl', p.desktopFallback)
  if (p.skipPreview) q.push(['efr', '1'])
  put('st', p.title)
  put('sd', p.description)
  put('si', p.image)
  const utm = p.utm ?? {}
  for (const k of Object.keys(utm).sort()) put(k.startsWith('utm_') ? k : `utm_${k}`, utm[k])
  const host = p.domain.replace(/^https?:\/\//, '').split('/')[0]
  return `https://${host}/?` + q.map(([k, v]) => `${enc(k)}=${enc(v)}`).join('&')
}

/** Firebase Auth's email links (/__/auth/…) stay with Firebase Auth */
export function isAuthLink(url: string): boolean {
  const path = url.replace(/^[a-z]+:\/\/[^/]*/i, '').split(/[?#]/)[0]
  return path === '/__/auth' || path.startsWith('/__/auth/')
}

export function toLink(m: unknown): ClearlookLink | null {
  if (!m || typeof m !== 'object') return null
  const o = m as Record<string, any>
  if (typeof o.linkId !== 'string' || !o.linkId) return null
  const utm: Record<string, string> = {}
  if (o.utm && typeof o.utm === 'object') for (const k of Object.keys(o.utm)) utm[k] = `${o.utm[k]}`
  return { url: `${o.url ?? ''}`, path: `${o.path ?? '/'}`, linkId: o.linkId, utm, campaign: `${o.campaign ?? ''}`, deferred: o.deferred === true }
}

/**
 * The link the way Branch's session data had it (Deep Links PRD DL-40), for handlers moved from
 * react-native-branch: +clicked_branch_link, +is_first_session, $deeplink_path, $canonical_url,
 * ~campaign, ~channel (the source), ~feature (the medium), ~id, and every query parameter of the
 * url (where a Branch link's own data lives after the import).
 */
export function branchParams(l: ClearlookLink): Record<string, unknown> {
  const m: Record<string, unknown> = {}
  const [beforeHash] = l.url.split('#')
  const qi = beforeHash.indexOf('?')
  if (qi >= 0) {
    for (const part of beforeHash.slice(qi + 1).split('&')) {
      if (!part) continue
      const eq = part.indexOf('=')
      const dec = (s: string) => {
        try {
          return decodeURIComponent(s.replace(/\+/g, ' '))
        } catch {
          return s
        }
      }
      m[dec(eq < 0 ? part : part.slice(0, eq))] = eq < 0 ? '' : dec(part.slice(eq + 1))
    }
  }
  const path = (qi >= 0 ? beforeHash.slice(0, qi) : beforeHash).replace(/^[a-z]+:\/\/[^/]*/i, '') || l.path.split('?')[0]
  m['+clicked_branch_link'] = true
  m['+is_first_session'] = l.deferred
  m['$deeplink_path'] = path.replace(/^\//, '')
  m['$canonical_url'] = l.url
  m['~id'] = l.linkId
  const c = l.campaign || l.utm.campaign || ''
  if (c) m['~campaign'] = c
  if (l.utm.source) m['~channel'] = l.utm.source
  if (l.utm.medium) m['~feature'] = l.utm.medium
  return m
}

/**
 * @react-native-firebase/dynamic-links' buildShortLink / buildLink parameters (DL-40), so code
 * moved from Firebase keeps its object. domainUriPrefix is your Clearlook domain.
 */
export type FirebaseLinkParams = {
  link: string
  domainUriPrefix: string
  android?: { packageName: string; fallbackUrl?: string; minimumVersion?: string | number }
  ios?: { bundleId: string; appStoreId?: string; customScheme?: string; fallbackUrl?: string; minimumVersion?: string; ipadBundleId?: string; ipadFallbackUrl?: string }
  social?: { title?: string; descriptionText?: string; imageUrl?: string }
  analytics?: { source?: string; medium?: string; campaign?: string; term?: string; content?: string }
  navigation?: { forcedRedirectEnabled?: boolean }
  itunes?: { affiliateToken?: string; campaignToken?: string; providerToken?: string }
  otherPlatform?: { fallbackUrl?: string }
}

export function fromFirebase(p: FirebaseLinkParams): LinkParams {
  const utm: Record<string, string> = {}
  for (const k of ['source', 'medium', 'campaign', 'term', 'content'] as const) {
    const v = p.analytics?.[k]
    if (v) utm[k] = v
  }
  const amv = p.android?.minimumVersion
  return {
    domain: p.domainUriPrefix,
    link: p.link,
    androidPackage: p.android?.packageName,
    androidFallback: p.android?.fallbackUrl,
    androidMinVersion: amv === undefined || amv === '' ? undefined : Number(amv),
    iosBundleId: p.ios?.bundleId,
    iosFallback: p.ios?.fallbackUrl,
    iosMinVersion: p.ios?.minimumVersion,
    iosScheme: p.ios?.customScheme,
    appStoreId: p.ios?.appStoreId,
    desktopFallback: p.otherPlatform?.fallbackUrl,
    skipPreview: p.navigation?.forcedRedirectEnabled === true,
    title: p.social?.title,
    description: p.social?.descriptionText,
    image: p.social?.imageUrl,
    utm,
  }
}

/** what react-native-branch's subscribe handed its listener */
export type BranchSession = { error: string | null; params: Record<string, unknown>; uri: string }

/**
 * Where this install came from (Deep Links PRD DL-24), decided once on the first launch and the
 * same answer after. Unavailable's reason: simulator, no_play_services, not_play_install,
 * ios_deferral_off, network, not_first_launch or not_started; its message says what to do.
 */
export type InstallResult =
  | { status: 'attributed'; link: ClearlookLink }
  | { status: 'organic' }
  | { status: 'unavailable'; reason: string; message: string }

const notStarted: InstallResult = {
  status: 'unavailable',
  reason: 'not_started',
  message: "Clearlook.init hasn't run yet, or the native module isn't linked (rebuild the app after installing). Call init first, then ask again.",
}

export function toInstallResult(m: unknown): InstallResult {
  if (!m || typeof m !== 'object') return notStarted
  const o = m as Record<string, unknown>
  if (o.status === 'attributed') {
    const link = toLink(o.link)
    if (link) return { status: 'attributed', link }
  }
  if (o.status === 'organic') return { status: 'organic' }
  if (o.status === 'unavailable') return { status: 'unavailable', reason: `${o.reason ?? 'network'}`, message: `${o.message ?? ''}` }
  return notStarted
}

/** the same link handed over twice within this long (Linking and the SDK both firing) reaches the app once */
export const DEDUPE_MS = 2000

export class Links {
  private listeners = new Set<(l: ClearlookLink) => void>()
  private lastKey: string | null = null
  private lastAt = 0
  private first: Promise<ClearlookLink | null> | null = null
  private settle: ((l: ClearlookLink | null) => void) | null = null

  constructor(
    private native: () => Native | undefined,
    private warn: (m: string, e: unknown) => void = () => {},
    private now: () => number = Date.now,
  ) {
    this.first = new Promise((res) => (this.settle = res))
  }

  /** the link that opened the app (or that it was installed from), or null; the same answer every time */
  getInitialLink(): Promise<ClearlookLink | null> {
    return this.first!
  }

  /** where this install came from; waits for the first launch to find out; never throws */
  async getInstallResult(): Promise<InstallResult> {
    try {
      const n = this.native()
      if (!n?.installResult) return notStarted
      return toInstallResult(await n.installResult())
    } catch (e) {
      this.warn('getInstallResult answered not_started', e)
      return notStarted
    }
  }

  /** every Clearlook link that opens the app while it runs, including the first one; returns the way to stop */
  onLink(cb: (l: ClearlookLink) => void): () => void {
    this.listeners.add(cb)
    return () => {
      this.listeners.delete(cb)
    }
  }

  /**
   * branch.subscribe as Clearlook (DL-40): the link that opened the app first, then every one
   * after, each as { error: null, params: branchParams(link), uri }. Returns the way to stop.
   */
  branchSubscribe(cb: (s: BranchSession) => void): () => void {
    let firstKey: string | null = null
    let stopped = false
    const give = (l: ClearlookLink) => {
      try {
        cb({ error: null, params: branchParams(l), uri: l.url })
      } catch (e) {
        this.warn('branchSubscribe listener threw', e)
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

  /** branch.getLatestReferringParams as Clearlook: the opening link's params, or { '+clicked_branch_link': false } */
  async getLatestReferringParams(): Promise<Record<string, unknown>> {
    const l = await this.getInitialLink()
    return l ? branchParams(l) : { '+clicked_branch_link': false }
  }

  /** a short link (https://go.yourapp.com/~…), or the long form when it can't be made short */
  async createLink(p: LinkParams, o: { short?: boolean } = {}): Promise<string> {
    const long = buildLongLink(p)
    const n = this.native()
    if (o.short === false || !n?.createLink) return long
    try {
      const s = await n.createLink(long)
      return typeof s === 'string' && s.startsWith('https://') ? s : long
    } catch {
      return long
    }
  }

  /** the referral kit: an invite link for the person signed in (Clearlook.setUserId first), or null */
  async createInviteLink(p: LinkParams): Promise<string | null> {
    const n = this.native()
    if (!n?.inviteLink) return null
    try {
      const s = await n.inviteLink(buildLongLink(p))
      return typeof s === 'string' && s.startsWith('https://') ? s : null
    } catch {
      return null
    }
  }

  /** the invitee did the thing you reward: their inviter is credited, once */
  qualifyReferral(event = 'signup') {
    try {
      this.native()?.qualifyReferral?.(event)
    } catch (e) {
      this.warn('qualifyReferral ignored', e)
    }
  }

  /** called by Clearlook.init: links from Linking go through the native SDK */
  start(linking: LinkingLike | undefined, setTimer: (f: () => void, ms: number) => unknown) {
    const n = this.native()
    let left = 2
    let done = false
    const finish = (l: ClearlookLink | null) => {
      if (done) return
      if (l) {
        done = true
        this.settle?.(l)
        this.emit(l)
      } else if (--left === 0) {
        done = true
        this.settle?.(null)
      }
    }
    setTimer(() => {
      if (!done) {
        done = true
        this.settle?.(null)
      }
    }, LAUNCH_WINDOW_MS + 1000)
    // the link the app was opened with, or installed from (Play's referrer, the iPhone copy)
    Promise.resolve(n?.getInitialLink?.()).then(toLink, () => null).then(finish)
    Promise.resolve(linking?.getInitialURL?.())
      .then((u) => (u ? this.handle(u) : null), () => null)
      .then(finish)
    try {
      linking?.addEventListener?.('url', ({ url }) => {
        this.handle(url).then((l) => l && this.emit(l))
      })
    } catch (e) {
      this.warn('Linking ignored', e)
    }
  }

  private async handle(url: string): Promise<ClearlookLink | null> {
    if (!url.startsWith('https://') || isAuthLink(url)) return null
    try {
      return toLink(await this.native()?.handleLink?.(url))
    } catch (e) {
      this.warn('link ignored', e)
      return null
    }
  }

  private emit(l: ClearlookLink) {
    const key = `${l.linkId}|${l.path}|${l.deferred}`
    const t = this.now()
    const again = key === this.lastKey && t - this.lastAt < DEDUPE_MS
    this.lastKey = key
    this.lastAt = t
    if (again) return
    for (const cb of Array.from(this.listeners)) {
      try {
        cb(l)
      } catch (e) {
        this.warn('onLink listener threw', e)
      }
    }
  }
}
