/* Enrichment at capture and in the worker (PRD 6.3, 9.5 to 9.9). */
import { createHmac, randomBytes } from 'node:crypto'
import UAParser from 'ua-parser-js'
import { valkey } from './db.ts'

/* ── user agent (9.8) and bots (9.9) ────────────────────── */

const BOT = /bot|crawl|spider|slurp|headless|lighthouse|pingdom|uptime|monitor|preview|facebookexternalhit|curl|wget|python-requests|httpclient|go-http|axios|node-fetch|okhttp/i

export function parseAgent(ua: string) {
  const r = new UAParser(ua).getResult()
  const type = r.device.type === 'mobile' ? 'Mobile' : r.device.type === 'tablet' ? 'Tablet' : ua ? 'Desktop' : ''
  return {
    browser: r.browser.name ?? '',
    browser_version: (r.browser.version ?? '').split('.')[0],
    os: r.os.name ?? '',
    os_version: r.os.version ?? '',
    device_type: type,
    is_bot: !ua || BOT.test(ua),
  }
}

/* ── consent-free visitor id (9.5) ──────────────────────────
 * HMAC-SHA256 with a daily salt over project, root domain, IP
 * and user agent, truncated to 16 bytes. The salt rotates at
 * 00:00 UTC and old salts are deleted, so ids cannot be joined
 * across days and the IP is never stored. */

const salts = new Map<string, Buffer>()
async function dailySalt(day: string) {
  const hit = salts.get(day)
  if (hit) return hit
  const r = valkey()
  await r.set(`salt:${day}`, randomBytes(32).toString('hex'), 'EX', 2 * 86400, 'NX')
  const v = Buffer.from((await r.get(`salt:${day}`))!, 'hex')
  salts.clear()
  salts.set(day, v)
  return v
}

export function rootDomain(url: string) {
  try {
    const h = new URL(url).hostname.replace(/^www\./, '')
    const parts = h.split('.')
    return parts.length > 2 && !/^\d+$/.test(parts.at(-1)!) ? parts.slice(-2).join('.') : h
  } catch {
    return ''
  }
}

export async function visitorHash(projectId: number, url: string, ip: string, ua: string, at = new Date()) {
  const salt = await dailySalt(at.toISOString().slice(0, 10))
  return createHmac('sha256', salt).update(`${projectId}|${rootDomain(url)}|${ip}|${ua}`).digest().subarray(0, 16).toString('hex')
}

/* ── sources and channels (9.6) ─────────────────────────── */

const SEARCH = /(^|\.)(google|bing|duckduckgo|yahoo|yandex|baidu|ecosia|brave|startpage|qwant|kagi)\./i
const SOCIAL = /(^|\.)(facebook|fb|instagram|twitter|x|t\.co|linkedin|lnkd|reddit|youtube|tiktok|pinterest|threads|mastodon|bsky|news\.ycombinator|ycombinator)\.|^t\.co$|^x\.com$|^news\.ycombinator\.com$/i
const EMAIL = /(^|\.)(mail\.google|outlook\.live|mail\.yahoo|mail\.proton)\./i

export function referrerDomain(ref: string, host: string) {
  try {
    const d = new URL(ref).hostname.replace(/^www\./, '')
    return d && d !== host.replace(/^www\./, '') ? d : ''
  } catch {
    return ''
  }
}

export function utm(url: string) {
  try {
    const q = new URL(url).searchParams
    return {
      utm_source: q.get('utm_source') ?? '',
      utm_medium: q.get('utm_medium') ?? '',
      utm_campaign: q.get('utm_campaign') ?? '',
      click: q.has('gclid') || q.has('msclkid') ? 'paid_search' : q.has('fbclid') ? 'social' : '',
    }
  } catch {
    return { utm_source: '', utm_medium: '', utm_campaign: '', click: '' }
  }
}

// AI assistants (PRD 9.6, row 9), the same list as internal/capture/enrich.go
const AI = /(^|\.)(chatgpt\.com|chat\.openai\.com|openai\.com|claude\.ai|perplexity\.ai|gemini\.google\.com|bard\.google\.com|copilot\.microsoft\.com|copilot\.com|you\.com|phind\.com|poe\.com|meta\.ai|chat\.deepseek\.com|deepseek\.com|grok\.com|chat\.mistral\.ai|kimi\.com)\.$/i

export function channel(refDomain: string, u: ReturnType<typeof utm>) {
  const med = u.utm_medium.toLowerCase()
  const src = u.utm_source.toLowerCase()
  if (u.click === 'paid_search' || /^(cpc|ppc|paid_?search|sem)$/.test(med)) return SOCIAL.test(src + '.') ? 'Paid Social' : 'Paid Search'
  if (/^(paid_?social|social_?paid)$/.test(med)) return 'Paid Social'
  if (/^(e-?mail|newsletter)$/.test(med) || src === 'newsletter' || EMAIL.test(refDomain + '.')) return 'Email'
  if (/^(display|banner|cpm)$/.test(med)) return 'Display'
  if (/^affiliate/.test(med)) return 'Affiliates'
  if (AI.test(refDomain + '.') || AI.test(src + '.')) return 'AI Assistants'
  if (/^(social|social-network|sm)$/.test(med) || SOCIAL.test(refDomain + '.') || SOCIAL.test(src + '.')) return 'Organic Social'
  if (SEARCH.test(refDomain + '.')) return 'Organic Search'
  if (refDomain) return 'Referral'
  if (src) return 'Referral'
  return 'Direct'
}
