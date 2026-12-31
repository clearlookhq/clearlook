import { selfTrack } from '../../app/web/lib/selftrack'

/* ─────────────────────────────────────────────────────────
 * WHAT PEOPLE DO ON THE FREE CHECK, told twice:
 *   our server   a daily total (admin, Website checks), with no site and
 *                no person in it
 *   Clearlook    the same step as an event in our own project
 * ───────────────────────────────────────────────────────── */

export const API = (import.meta.env.VITE_CHECK_API as string | undefined) ?? (import.meta.env.DEV ? 'http://localhost:8100' : 'https://app.clearlook.dev')

/** the site that sent them here, or the name the link was given; its domain only */
export const source = (() => {
  const tag = new URLSearchParams(location.search).get('utm_source')
  if (tag) return tag.slice(0, 60)
  try {
    return document.referrer ? new URL(document.referrer).hostname : ''
  } catch {
    return ''
  }
})()

/** a beacon, so it still goes when the same press leaves the page */
function tell(what: string, key: string) {
  try {
    const body = JSON.stringify({ what, key })
    if (!navigator.sendBeacon?.(`${API}/api/check/did`, body)) void fetch(`${API}/api/check/did`, { method: 'POST', body, keepalive: true }).catch(() => {})
  } catch {
    /* never in the way of the page */
  }
}

/** name: what it is called in our own project, when that has a property of its own */
export function did(what: 'read' | 'shared' | 'prompt' | 'install' | 'compared' | 'lookup' | 'kind' | 'asked_ai' | 'technical', key = '', props: Record<string, string> = {}) {
  selfTrack(`public_check_${what === 'asked_ai' ? 'asked' : what}`, props)
  tell(what, key)
}

export const opened = () => tell('opened', source)
