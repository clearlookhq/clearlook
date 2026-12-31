/**
 * The native side of @clearlookhq/capacitor (sdk/CONTRACT.md, the React Native section): the same
 * methods as React Native's NativeModules.Clearlook, with Capacitor's one-object arguments. The app
 * never calls these; it calls Clearlook and ClearlookLinks from index.ts.
 */
import type { PluginListenerHandle } from '@capacitor/core'

/** a link the way the native SDKs hand it over: { url, path, linkId, utm, campaign, deferred } */
export type NativeLink = Record<string, unknown>

export interface ClearlookNativePlugin {
  start(o: { key: string; options: Record<string, unknown> }): Promise<void>
  track(o: { name: string; props?: Record<string, unknown> | null }): Promise<void>
  screen(o: { name: string; props?: Record<string, unknown> | null }): Promise<void>
  assistantOpen(o: { source: string; action?: string | null; path?: string | null }): Promise<void>
  identify(o: { userId: string }): Promise<void>
  setUserId(o: { userId: string }): Promise<void>
  reset(): Promise<void>
  setConsent(o: { analytics: boolean; replay: boolean; identify: boolean }): Promise<void>
  optOut(): Promise<void>
  optIn(): Promise<void>
  isOptedOut(): Promise<{ value: boolean }>
  addBreadcrumb(o: { message: string; props?: Record<string, unknown> | null }): Promise<void>
  flush(): Promise<void>
  contact(o: { url: string }): Promise<void>
  captureError(o: { type: string; exceptionType: string; message: string; frames: unknown[]; fatal: boolean; props?: Record<string, unknown> | null }): Promise<void>
  testCrash(): Promise<void>

  /** the opening or install link, or { } after the launch window */
  getInitialLink(): Promise<{ link?: NativeLink | null }>
  /** { status: attributed|organic|unavailable, link?, reason?, message? } */
  installResult(): Promise<Record<string, unknown>>
  /** a long link made short on the server, or the long link itself */
  createLink(o: { longLink: string }): Promise<{ url?: string | null }>
  /** the referral kit: an invite link for the person signed in, or { } */
  inviteLink(o: { longLink: string }): Promise<{ url?: string | null }>
  qualifyReferral(o: { event: string }): Promise<void>

  /** every Clearlook link that opens the app while it runs (from the native SDK, already recorded) */
  addListener(event: 'link', cb: (link: NativeLink) => void): Promise<PluginListenerHandle>
}
