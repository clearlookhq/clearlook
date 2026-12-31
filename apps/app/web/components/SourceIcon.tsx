import type { ReactNode } from 'react'
import { Bot, Globe, Link2, Mail, Megaphone, Monitor, MousePointerClick, Search, Smartphone, Tablet, Users } from 'lucide-react'
import {
  siAndroid, siApple, siBrave, siClaude, siDuckduckgo, siFacebook, siFirefoxbrowser, siGithub, siGooglechrome, siGoogle, siGooglegemini,
  siInstagram, siLinux, siMessenger, siNotion, siOpenai, siOpera, siPerplexity, siPinterest, siProducthunt, siReddit, siSafari, siSamsung, siSnapchat,
  siTelegram, siThreads, siTiktok, siVivaldi, siWhatsapp, siX, siYcombinator, siYoutube, siGooglechrome as siChromeOS, type SimpleIcon,
} from 'simple-icons'

/* ─────────────────────────────────────────────────────────
 * ICONS FOR BREAKDOWN ROWS
 *   sources     the brand of a named source (X, Instagram, Google…), from
 *               the same rules as the server (internal/sources), whether the
 *               row is a source, a referring domain or a UTM tag
 *   browsers    Chrome, Safari, Firefox, Edge, Opera, Samsung…, and in-app
 *               browsers ("Instagram app") with the app's own mark
 *   systems     macOS, iOS, Windows, Android, Linux, Chrome OS
 *   channels,   our own line icons
 *   devices
 * Brand marks keep their colour; near-black marks (X, GitHub, Apple)
 * follow the text colour so they show in dark mode. Unknown sites get a
 * globe: fetching each site's favicon would tell a third party who sends
 * you traffic.
 * ───────────────────────────────────────────────────────── */

// the server's naming rules (internal/sources/sources.go), kept in the same order
const RULES: [string, RegExp][] = [
  ['X', /^(x\.com|t\.co|twitter\.com|mobile\.twitter\.com|tweetdeck\.twitter\.com)$|^(x|twitter|tw)$/i],
  ['Instagram', /(^|\.)instagram\.com$|^(instagram|ig|insta)$/i],
  ['Facebook', /(^|\.)(facebook\.com|fb\.com|fb\.me)$|^(facebook|fb)$/i],
  ['WhatsApp', /(^|\.)(whatsapp\.com|wa\.me)$|^(whatsapp|wa)$/i],
  ['Telegram', /(^|\.)(t\.me|telegram\.org|telegram\.me)$|^(telegram|tg)$/i],
  ['TikTok', /(^|\.)tiktok\.com$|^tiktok$/i],
  ['LinkedIn', /(^|\.)(linkedin\.com|lnkd\.in)$|^linkedin$/i],
  ['YouTube', /(^|\.)(youtube\.com|youtu\.be)$|^(youtube|yt)$/i],
  ['Reddit', /(^|\.)reddit\.com$|^reddit$/i],
  ['Hacker News', /^news\.ycombinator\.com$|^(hn|hackernews)$/i],
  ['Snapchat', /(^|\.)snapchat\.com$|^snapchat$/i],
  ['Threads', /(^|\.)threads\.net$|^threads$/i],
  ['Pinterest', /(^|\.)pinterest\.[a-z.]+$|^pin\.it$|^pinterest$/i],
  ['GitHub', /(^|\.)github\.com$|^github$/i],
  ['Notion', /(^|\.)(notion\.so|notion\.site)$|^notion$/i],
  ['Product Hunt', /(^|\.)producthunt\.com$|^producthunt$/i],
  ['Gemini', /^gemini\.google\.com$|^gemini$/i],
  ['Google', /(^|\.)google\.[a-z.]+$|^google$/i],
  ['Bing', /(^|\.)bing\.com$|^bing$/i],
  ['DuckDuckGo', /(^|\.)duckduckgo\.com$|^duckduckgo$/i],
  ['Yahoo', /(^|\.)yahoo\.[a-z.]+$|^yahoo$/i],
  ['ChatGPT', /(^|\.)(chatgpt\.com|chat\.openai\.com)$|^chatgpt(\.com)?$/i],
  ['Claude', /^claude\.ai$|^claude$/i],
  ['Perplexity', /(^|\.)perplexity\.ai$|^perplexity$/i],
  ['Email', /^(newsletter|email|e-mail|mailchimp|convertkit|substack|beehiiv)$/i],
]

/** a domain or tag as people say it ("t.co" → "X"); unknown ones keep their own words */
export function sourceName(v: string) {
  const s = v.trim().replace(/^www\./, '')
  for (const [name, re] of RULES) if (re.test(s)) return name
  return s
}

const BRANDS: Record<string, SimpleIcon> = {
  X: siX, Instagram: siInstagram, Facebook: siFacebook, WhatsApp: siWhatsapp, Telegram: siTelegram, TikTok: siTiktok, YouTube: siYoutube,
  Reddit: siReddit, 'Hacker News': siYcombinator, Snapchat: siSnapchat, Threads: siThreads, Pinterest: siPinterest, GitHub: siGithub,
  Notion: siNotion, 'Product Hunt': siProducthunt, Gemini: siGooglegemini, Google: siGoogle, DuckDuckGo: siDuckduckgo, ChatGPT: siOpenai,
  Claude: siClaude, Perplexity: siPerplexity, Messenger: siMessenger,
  // browsers
  Chrome: siGooglechrome, 'Mobile Chrome': siGooglechrome, Safari: siSafari, 'Mobile Safari': siSafari, Firefox: siFirefoxbrowser,
  Opera: siOpera, Brave: siBrave, 'Samsung Internet': siSamsung, Vivaldi: siVivaldi,
  // systems
  macOS: siApple, iOS: siApple, Android: siAndroid, Linux: siLinux, 'Chrome OS': siChromeOS,
}

// near-black brand colours read as the text colour, so they show on dark backgrounds
const dark = (hex: string) => {
  const n = parseInt(hex, 16)
  const [r, g, b] = [(n >> 16) & 255, (n >> 8) & 255, n & 255]
  return 0.2126 * r + 0.7152 * g + 0.0722 * b < 60
}

function Brand({ icon }: { icon: SimpleIcon }) {
  return (
    <svg viewBox="0 0 24 24" className="size-4 shrink-0" aria-hidden style={{ color: dark(icon.hex) ? 'var(--fg-1)' : `#${icon.hex}` }}>
      <path d={icon.path} fill="currentColor" />
    </svg>
  )
}

// the marks the icon set no longer carries, drawn simply in the brand's colour
const OWN: Record<string, ReactNode> = {
  Windows: (
    <svg viewBox="0 0 24 24" className="size-4 shrink-0" aria-hidden fill="#0078D4">
      <path d="M2 4.5 10.5 3.3v8.2H2zM11.5 3.2 22 1.7v9.8H11.5zM2 12.5h8.5v8.2L2 19.5zM11.5 12.5H22v9.8l-10.5-1.5z" />
    </svg>
  ),
  Edge: (
    <svg viewBox="0 0 24 24" className="size-4 shrink-0" aria-hidden>
      <circle cx="12" cy="12" r="10" fill="#0C8CE9" />
      <path d="M6 13.5c0-3.6 2.8-6 6.3-6 3.2 0 5.7 2 5.7 4.6 0 1.6-1.2 2.6-2.8 2.6H10c.3 1.9 2 3 4.2 3 1.4 0 2.7-.4 3.8-1.1-1.1 2.2-3.4 3.4-6 3.4C8.6 20 6 17.3 6 13.5Z" fill="#fff" opacity=".9" />
    </svg>
  ),
  LinkedIn: (
    <svg viewBox="0 0 24 24" className="size-4 shrink-0" aria-hidden>
      <rect x="2" y="2" width="20" height="20" rx="4" fill="#0A66C2" />
      <path d="M7 10h2.4v7H7zm1.2-3.6a1.3 1.3 0 1 1 0 2.6 1.3 1.3 0 0 1 0-2.6zM11 10h2.3v1c.4-.7 1.3-1.2 2.4-1.2 2 0 2.6 1.3 2.6 3.1V17h-2.4v-3.6c0-.9-.2-1.6-1.1-1.6-.9 0-1.4.6-1.4 1.6V17H11z" fill="#fff" />
    </svg>
  ),
  Bing: (
    <svg viewBox="0 0 24 24" className="size-4 shrink-0" aria-hidden fill="#008373">
      <path d="M5 2.5 8.6 3.8v12.6l5-2.9-2.4-1.1-1.5-3.8 8.3 2.9v4.3L8.6 21.5 5 19.5z" />
    </svg>
  ),
  Yahoo: (
    <svg viewBox="0 0 24 24" className="size-4 shrink-0" aria-hidden>
      <rect x="2" y="2" width="20" height="20" rx="5" fill="#6001D2" />
      <path d="M6.5 8h2.6l1.6 4 1.6-4h2.5l-3 6.6V17H9.5v-2.4z" fill="#fff" />
    </svg>
  ),
}

const line = (n: ReactNode) => <span className="flex size-4 shrink-0 items-center justify-center text-fg-3 [&>svg]:size-[15px]" aria-hidden>{n}</span>

const CHANNELS: Record<string, ReactNode> = {
  Direct: <MousePointerClick strokeWidth={1.75} />,
  'Organic Search': <Search strokeWidth={1.75} />,
  'Organic Social': <Users strokeWidth={1.75} />,
  'Paid Search': <Megaphone strokeWidth={1.75} />,
  'Paid Social': <Megaphone strokeWidth={1.75} />,
  Email: <Mail strokeWidth={1.75} />,
  Referral: <Link2 strokeWidth={1.75} />,
  'AI Assistants': <Bot strokeWidth={1.75} />,
}

const DEVICES: Record<string, ReactNode> = { Desktop: <Monitor strokeWidth={1.75} />, Mobile: <Smartphone strokeWidth={1.75} />, Tablet: <Tablet strokeWidth={1.75} /> }

/** the icon for one breakdown row, or null when the dimension has none (pages, countries use their own) */
export function rowIcon(dim: string, key: string): ReactNode {
  if (dim === 'channel') return CHANNELS[key] ? line(CHANNELS[key]) : line(<Globe strokeWidth={1.75} />)
  if (dim === 'device_type') return DEVICES[key] ? line(DEVICES[key]) : null
  if (dim === 'browser' || dim === 'browser_version' || dim === 'os') {
    const name = (dim === 'browser_version' ? key.replace(/\s+\d+$/, '') : key).replace(/ app$/, '')
    if (OWN[name]) return OWN[name]
    return BRANDS[name] ? <Brand icon={BRANDS[name]} /> : null
  }
  if (dim === 'source' || dim === 'referrer_domain' || dim === 'utm_source') {
    if (key === 'Direct' || key === '(direct)') return line(CHANNELS.Direct)
    const name = sourceName(key)
    if (OWN[name]) return OWN[name]
    if (BRANDS[name]) return <Brand icon={BRANDS[name]} />
    if (name === 'Email') return line(CHANNELS.Email)
    return line(<Globe strokeWidth={1.75} />)
  }
  return null
}

/** a row that names a website, which the row can link to */
export function siteOf(dim: string, key: string): string | null {
  if (dim !== 'referrer_domain' && dim !== 'source') return null
  return /^[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(key) ? key : null
}
