import type { CSSProperties, ReactNode } from 'react'
import { AppWindow, Bell, Bot, Braces, CalendarClock, Check, Download, FileQuestion, FileText, Files, Globe, Heading1, HeartHandshake, Image, ImageOff, Languages, Link2, ListChecks, Lock, Mail, MailCheck, MapPin, MessageCircle, MousePointerClick, Package, Quote, Route, ShieldAlert, ShieldCheck, Tag as TagIcon, Timer, TriangleAlert, UserRound, Users, Weight, X, type LucideIcon } from 'lucide-react'
import { DotArt, useArt, type ArtKey } from '@platform/ui/kit/DotArt'
import { rowIcon } from '../SourceIcon'
import { host, type Access, type BotView, type Report, type StageId, type From, shotUrl } from './types'

/* ─────────────────────────────────────────────────────────
 * POSTER: the colour and the pictures of Diagnosis
 *   colour   soft paper with dark ink of the same hue; the strong
 *            colour is kept for marks that mean something (the lit
 *            dots, the bar you picked)
 *   stage    each stage owns one hue and one texture, so a colour
 *            always means the same place in the journey:
 *            found sky grid · clicked violet lines · stayed apricot
 *            hatch · converted green crosses
 *   plain    everything that isn't the answer or a stage is grey
 *   scene    what is wrong, drawn with the site's own words, pages
 *            and numbers: never placeholder bars, never made up
 * ───────────────────────────────────────────────────────── */

export type Texture = 'grid' | 'lines' | 'hatch' | 'cross'
/** hue: an OKLCH hue, or null for grey */
export type Look = { hue: number | null; texture: Texture }
export const LOOK: Record<StageId, Look> = {
  found: { hue: 235, texture: 'grid' },
  clicked: { hue: 300, texture: 'lines' },
  stayed: { hue: 58, texture: 'hatch' },
  converted: { hue: 158, texture: 'cross' },
}
export const PLAIN: Look = { hue: null, texture: 'grid' }

/** one hue as paper, the ink printed on it, the mark that stands out, and the mark at rest.
 *  Chroma is set per step (never a colour at low opacity, which goes grey), and dark is its own set */
export function tones(hue: number | null) {
  if (hue == null) return { paper: 'light-dark(var(--neutral-3), var(--neutral-2))', ink: 'var(--fg-1)', mark: 'light-dark(oklch(0.47 0.025 255), oklch(0.74 0.015 255))', rest: 'light-dark(oklch(0.83 0.01 255), oklch(0.4 0.012 255))', line: 'light-dark(oklch(0.922 0.005 255), oklch(0.26 0.008 255))' }
  // sky and violet look stronger than apricot and green at the same chroma
  const k = hue > 200 && hue < 260 ? 0.62 : hue < 320 && hue > 260 ? 0.75 : 1
  const c = (l: number, d: number, x: number, y: number) => `light-dark(oklch(${l} ${(x * k).toFixed(3)} ${hue}), oklch(${d} ${(y * k).toFixed(3)} ${hue}))`
  return { paper: c(0.938, 0.275, 0.042, 0.035), ink: c(0.36, 0.91, 0.075, 0.035), mark: c(0.6, 0.72, 0.14, 0.11), rest: c(0.8, 0.45, 0.075, 0.06), line: c(0.908, 0.305, 0.046, 0.038) }
}

const TEXTURE: Record<Texture, CSSProperties> = {
  grid: { backgroundImage: 'linear-gradient(var(--p-line) 1px, transparent 1px), linear-gradient(90deg, var(--p-line) 1px, transparent 1px)', backgroundSize: '16px 16px' },
  lines: { backgroundImage: 'linear-gradient(var(--p-line) 1px, transparent 1px)', backgroundSize: '12px 12px' },
  hatch: { backgroundImage: 'repeating-linear-gradient(135deg, var(--p-line) 0 1px, transparent 1px 11px)' },
  // small plus signs: a mask, so they take the line colour
  cross: { backgroundColor: 'var(--p-line)', maskImage: `url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='18' height='18'%3E%3Cpath d='M9 6v6M6 9h6' stroke='%23000'/%3E%3C/svg%3E")` },
}

export function Poster({ hue, texture, className = '', children }: Look & { className?: string; children?: ReactNode }) {
  const t = tones(hue)
  return (
    <div className={`relative isolate overflow-hidden ${className}`} style={{ ['--p-ink' as string]: t.ink, ['--p-mark' as string]: t.mark, ['--p-rest' as string]: t.rest, ['--p-line' as string]: t.line, ['--p-paper' as string]: t.paper, background: t.paper, color: t.ink }}>
      <div aria-hidden className="absolute inset-0 -z-10" style={TEXTURE[texture]} />
      {children}
    </div>
  )
}

/* ── brands ── */

const BRAND: Record<string, ReactNode> = {
  Google: rowIcon('source', 'Google'),
  Microsoft: rowIcon('source', 'Bing'),
  OpenAI: rowIcon('source', 'ChatGPT'),
  Anthropic: rowIcon('source', 'Claude'),
  Perplexity: rowIcon('source', 'Perplexity'),
  Apple: rowIcon('os', 'iOS'),
}
const NAME: Record<string, string> = { Microsoft: 'Bing', OpenAI: 'ChatGPT', Anthropic: 'Claude', Apple: 'Siri' }
export const operatorName = (o: string) => NAME[o] ?? o
export function BrandMark({ operator, className = '[&_svg]:!size-5' }: { operator: string; className?: string }) {
  return <span className={`flex shrink-0 items-center justify-center text-fg-1 ${className}`}>{BRAND[operator] ?? <Bot aria-hidden strokeWidth={1.75} />}</span>
}

const ORDER = ['Google', 'OpenAI', 'Anthropic', 'Perplexity', 'Microsoft', 'Apple']
export type Reader = { operator: string; state: 'in' | 'out' | 'maybe' }
/** one entry per company: turned away when the bot that finds sites for people is */
export function readers(access: Access[] | null): Reader[] {
  const by = new Map<string, Reader['state']>()
  for (const a of access ?? []) {
    if (a.purpose === 'training') continue
    const s = a.status.startsWith('blocked') ? 'out' : a.status === 'probably_blocked' ? 'maybe' : 'in'
    const was = by.get(a.operator)
    by.set(a.operator, was === 'out' || s === 'out' ? 'out' : was === 'maybe' || s === 'maybe' ? 'maybe' : 'in')
  }
  const at = (o: string) => (ORDER.indexOf(o) + 1 || 99)
  return [...by].map(([operator, state]) => ({ operator, state })).sort((a, b) => at(a.operator) - at(b.operator))
}

/** a logo on a tile; out: an empty place with a cross on it */
export function LogoTile({ r, size = 44 }: { r: Reader; size?: number }) {
  const out = r.state === 'out'
  return (
    <span className="relative flex w-fit" title={`${operatorName(r.operator)}: ${{ in: 'let in', out: 'turned away', maybe: 'probably turned away' }[r.state]}`}>
      <span style={{ width: size, height: size }} className={`flex items-center justify-center rounded-[12px] ${out ? 'border-[1.5px] border-dashed border-[var(--p-rest)]' : 'bg-raised shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.08)]'}`}>
        <BrandMark operator={r.operator} className={out ? 'opacity-45 [&_svg]:!size-5' : '[&_svg]:!size-5'} />
      </span>
      {r.state !== 'in' && (
        <span className={`absolute -top-1.5 -right-1.5 flex size-[18px] items-center justify-center rounded-full text-[11px] leading-none font-semibold text-white shadow-[0_0_0_2px_var(--p-paper)] ${out ? 'bg-danger' : 'bg-[oklch(0.62_0.13_75)]'}`}>{out ? <X className="size-3" strokeWidth={3} /> : '?'}</span>
      )}
    </span>
  )
}

/* ── pieces the scenes are built from ── */

const LIFT = 'shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]'
const CARD = `rounded-[12px] bg-raised text-left ${LIFT}`

/** a browser window with a real address in it */
function Window({ url, className = '', children }: { url: string; className?: string; children: ReactNode }) {
  return (
    <div className={`${CARD} overflow-hidden ${className}`}>
      <div className="flex h-7 items-center gap-2 px-2.5 shadow-[0_1px_0_var(--neutral-4)]">
        <span className="flex gap-1">
          {[0, 1, 2].map((i) => (
            <span key={i} className="size-[7px] rounded-full bg-[var(--neutral-6)]" />
          ))}
        </span>
        <span className="min-w-0 flex-1 truncate rounded-[5px] bg-[var(--neutral-3)] px-1.5 text-[10.5px] leading-[17px] text-fg-3">{url}</span>
      </div>
      {children}
    </div>
  )
}
const Tag = ({ children, className = '' }: { children: ReactNode; className?: string }) => <span className={`text-[12px] leading-4 font-medium whitespace-nowrap text-[var(--p-ink)] ${className}`}>{children}</span>

function Art({ k }: { k: ArtKey }) {
  const ill = useArt(k)
  return <div className={`${CARD} flex h-[168px] w-[208px] items-center justify-center p-5`}>{ill && <DotArt ill={ill} maxPitch={3} />}</div>
}

export type SceneOf = { id: string; quotes?: string[]; text?: string; pages?: string[] | null; affected?: number } | null

/** "1.7 MB" for a picture too heavy to be shown */
const weight = (b?: BotView) => (b?.image?.ok && b.image.bytes > 600_000 ? size(b.image.bytes) : null)
export const size = (n: number) => (n >= 1e6 ? `${(n / 1e6).toFixed(1)} MB` : `${Math.round(n / 1000)} KB`)

/** the problem, drawn. Scenes are about 320 by 190 and sit in the middle of a poster */
export function Scene({ rep, issue, state, projectId }: { rep: Report; issue: SceneOf; state?: string; projectId: From }) {
  const site = host(rep.site)
  const path = issue?.pages?.[0] ?? '/'
  const bot = (rep.bots ?? []).find((b) => b.path === path) ?? rep.bots?.[0]
  const url = site + (path === '/' ? '' : path)
  const title = bot?.page?.title || bot?.page?.h1?.[0] || site
  const id = issue?.id ?? ''

  if (state === 'no_visits' || state === 'not_installed') return <Wire rep={rep} state={state} />
  if (id[0] === 'W') return <Stands id={id} site={url} quotes={issue?.quotes ?? []} />
  if (id === 'A6')
    return (
      <div className="relative h-[206px] w-[316px]">
        <div className="absolute top-[26px] left-0 w-[206px]">
          <Window url={url}>
            <div className="h-[128px] overflow-hidden px-3 pt-2.5">
              {bot?.shot ? (
                <img alt="" src={shotUrl(projectId, bot.path)} className="-mx-3 -mt-2.5 w-[206px] max-w-none" />
              ) : (
                <>
                  <p className="line-clamp-3 text-[15px] leading-[19px] font-semibold tracking-[-0.01em] text-fg-1">{title}</p>
                  <p className="mt-1.5 line-clamp-3 text-[11px] leading-4 text-fg-3">{bot?.page?.description}</p>
                </>
              )}
            </div>
          </Window>
          <Tag className="absolute bottom-full left-0 mb-1.5">People see</Tag>
        </div>
        <div className="absolute right-0 bottom-0 w-[186px]">
          <Window url={url}>
            <div className="flex h-[112px] flex-col items-center justify-center">
              <span className="text-[44px] leading-none font-semibold tracking-[-0.04em] text-danger tabular-nums">{bot?.words ?? 0}</span>
              <span className="mt-1 text-[12px] text-fg-3">words</span>
            </div>
          </Window>
          <Tag className="absolute right-0 bottom-full mb-1.5">Bots get</Tag>
        </div>
      </div>
    )
  if (id === 'C3')
    return (
      <div className="w-[256px]">
        {/* a shared link, the way a chat shows it */}
        <div className={`${CARD} !rounded-[16px] !rounded-br-[5px] p-1.5`}>
          <div className="overflow-hidden rounded-[11px] bg-[var(--neutral-3)]">
            <div className="flex h-[92px] flex-col items-center justify-center gap-1.5 border-b border-dashed border-[var(--neutral-7)] text-fg-4">
              <ImageOff className="size-7 text-danger" strokeWidth={1.6} />
              <span className="text-[11px]">{weight(bot) ?? 'No picture'}</span>
            </div>
            <div className="px-2.5 py-2">
              <p className="truncate text-[13px] leading-[18px] font-medium text-fg-1">{title}</p>
              <p className="truncate text-[11px] text-fg-3">{site}</p>
            </div>
          </div>
          <p className="truncate px-1.5 pt-1.5 pb-1 text-[12.5px] text-accent-text">{url}</p>
        </div>
      </div>
    )
  if (id === 'A7' || id === 'A1' || id === 'A2') {
    const all = readers(rep.access)
    const out = id === 'A7' ? all.filter((r) => r.state === 'out') : all.filter((r) => r.operator === 'Google' || r.operator === 'Microsoft').map((r) => ({ ...r, state: 'in' as const }))
    return (
      <div className="flex items-center">
        <div className="flex flex-col gap-3">
          {(out.length ? out : all).slice(0, 3).map((r) => (
            <LogoTile key={r.operator} r={{ ...r, state: 'in' }} size={50} />
          ))}
        </div>
        <span className="w-9 border-t-2 border-dashed border-[var(--p-mark)]" />
        {/* the barrier */}
        <span className="relative flex h-[150px] w-4 items-center justify-center rounded-full bg-[var(--p-mark)]">
          <span className="absolute flex size-9 items-center justify-center rounded-full bg-danger text-white shadow-[0_0_0_4px_var(--p-paper)]">
            <X className="size-5" strokeWidth={2.75} />
          </span>
        </span>
        <span className="w-9 border-t-2 border-dashed border-[var(--p-rest)]" />
        <Window url={site} className="w-[128px]">
          <p className="line-clamp-4 h-[76px] px-2.5 pt-2 text-[12px] leading-4 font-medium text-fg-1">{rep.bots?.[0]?.page?.title || site}</p>
        </Window>
      </div>
    )
  }
  if (['C1', 'C2', 'C5', 'A4', 'A9', 'G4'].includes(id)) {
    const blank = (t: string) => <span className="inline-flex items-center gap-1 rounded-[6px] border border-dashed border-danger px-1.5 text-danger-text">{t}</span>
    const desc = bot?.page?.description
    return (
      <div className={`${CARD} w-[300px] p-4`}>
        <div className="flex items-center gap-2">
          <span className="flex size-6 items-center justify-center rounded-full bg-[var(--neutral-3)] text-fg-3">
            <Globe className="size-3.5" strokeWidth={1.75} />
          </span>
          <span className="min-w-0 flex-1 truncate text-[12px] text-fg-3">{url}</span>
          <BrandMark operator="Google" className="[&_svg]:!size-4" />
        </div>
        <p className="mt-2.5 line-clamp-2 text-[17px] leading-[22px] font-medium text-accent-text">{id === 'C1' && !bot?.page?.title ? blank('No title') : title}</p>
        <p className="mt-1.5 line-clamp-2 text-[12.5px] leading-[18px] text-fg-3">{desc || blank('No description')}</p>
      </div>
    )
  }
  if (id === 'A5') {
    // the addresses that open the same site, side by side
    const seen = [...new Set([site, ...((issue?.text ?? '').match(/(?:https?:\/\/)?(?:[\w-]+\.)+[a-z]{2,}/g) ?? []).map((u) => (u.startsWith('http://') ? u : host(u)))])].slice(0, 3)
    return (
      <div className="flex w-[270px] flex-col gap-2.5">
        {seen.map((u, i) => (
          <div key={u} className={`${i ? 'border-[1.5px] border-dashed border-[var(--p-mark)]' : `bg-raised text-fg-1 ${LIFT}`} flex h-[52px] items-center gap-3 rounded-[12px] px-3.5`} style={{ marginLeft: i * 18, marginRight: -i * 18 }}>
            <Globe className="size-5 shrink-0" strokeWidth={1.75} />
            <span className="truncate text-[15px] font-medium">{u}</span>
          </div>
        ))}
      </div>
    )
  }
  if (id === 'B1' || id === 'B2') {
    const m = (issue?.text ?? '').match(/([\d.]+) ?(seconds|MB)/)
    return (
      <div className="relative flex size-[176px] items-center justify-center rounded-full bg-raised shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_1px_2px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]">
        <svg viewBox="0 0 100 100" className="absolute inset-0 -rotate-90" aria-hidden>
          {Array.from({ length: 60 }, (_, i) => (
            <line key={i} x1="50" y1="5" x2="50" y2={i % 5 ? 8.5 : 11} stroke={i < Math.min(60, (parseFloat(m?.[1] ?? '5') / 10) * 60) ? 'var(--danger)' : 'var(--neutral-6)'} strokeWidth="1.4" strokeLinecap="round" transform={`rotate(${i * 6} 50 50)`} />
          ))}
        </svg>
        <span className="text-center">
          <Timer className="mx-auto size-5 text-fg-3" strokeWidth={1.75} />
          <span className="block text-[40px] leading-none font-semibold tracking-[-0.04em] text-fg-1 tabular-nums">{m?.[1] ?? 'Slow'}</span>
          {m && <span className="text-[12px] text-fg-3">{m[2]}</span>}
        </span>
      </div>
    )
  }
  if (id === 'G1' || id === 'G2' || id === 'A3' || id === 'D1' || id === 'D2')
    return (
      <div className="relative">
        {/* the pages it happens on, stacked */}
        {(issue?.pages ?? ['/']).slice(0, 3).map((p, i, all) => (
          <div key={p} className={i ? 'absolute inset-x-0' : 'relative'} style={i ? { top: i * -13, left: i * 12, right: i * 12, zIndex: -i } : { zIndex: 1 }}>
            <Window url={site + p} className="w-full min-w-[240px]">
              {!i && (
                <div className="flex h-[112px] flex-col items-center justify-center gap-2">
                  {id === 'D1' ? <Lock className="size-8 text-danger" strokeWidth={1.6} /> : <TriangleAlert className="size-9 text-danger" strokeWidth={1.5} />}
                  <span className="text-[13px] font-medium text-fg-1">{id === 'G2' ? 'An error here' : id === 'A3' ? "Doesn't open" : id === 'D1' ? 'Not encrypted' : id === 'D2' ? 'Too small to read' : 'Stuck here'}</span>
                  {all.length > 1 && <span className="-mt-1 text-[11px] text-fg-3">and {issue!.pages!.length - 1} more</span>}
                </div>
              )}
            </Window>
          </div>
        ))}
      </div>
    )
  const art: Record<string, ArtKey> = { unreachable: 'satellite', blocked_check: 'lock', new_site: 'hourglass', not_enough_data: 'hourglass', fell: 'linechart', healthy: 'chart' }
  return <Art k={id === 'A8' ? 'satellite' : (art[state ?? ''] ?? 'broken')} />
}

/** what a visitor came for and didn't find, or the site's own words that stand in the way */
const SOUGHT: Record<string, [string, LucideIcon]> = { W2: ['How to reach you', Mail], W3: ['What to do next', MousePointerClick], W4: ['What it costs', TagIcon], W5: ['Who else trusts you', Quote], W6: ['Delivery and returns', Package], W7: ['Where, and when', MapPin], W9: ['Something new', CalendarClock], W10: ['A way to follow', Mail], W11: ['A way to give', HeartHandshake], W12: ['Where to get it', Download],
  W19: ['How to reach you', Mail], W20: ['A form that is easy to send', ListChecks], W21: ['A picture', ImageOff], W23: ['Your own icon', AppWindow], W25: ['Something new', CalendarClock], W27: ['A way to message you', MessageCircle], W28: ['Your app', Download], W29: ['What you did', UserRound], W30: ['Who runs this', Users], W31: ['What happens to my details', ShieldCheck], W32: ['Your own picture', Image],
  W38: ['A picture of each', Image], W41: ['More to read', FileText], W42: ['What is different here', Files], W43: ['What this page is', Heading1], W44: ['The details, for Google', Braces], W45: ['What is in the picture', ImageOff], W46: ['Which language', Languages], W47: ['Are we there yet', Route], W49: ['Is this a page', FileQuestion], W50: ['How long is it safe', ShieldAlert], W51: ['How long is it yours', CalendarClock],
  W52: ['Is this email from you', MailCheck], W53: ['Your website', Link2], W54: ['Still loading', Weight], W55: ['When is the next one', CalendarClock], W56: ['Tell me when', Bell],
}
function Stands({ id, site, quotes }: { id: string; site: string; quotes: string[] }) {
  if (id === 'W1')
    return (
      <div className="grid w-[312px] grid-cols-3 gap-2.5">
        {Array.from({ length: 6 }, (_, i) => (
          <div key={i} className={`${CARD} !rounded-[10px] p-1`}>
            <div className="flex h-[58px] items-center justify-center rounded-[7px] bg-[var(--neutral-3)] text-fg-3">
              <Image className="size-5" strokeWidth={1.6} />
            </div>
            <p className="mx-0.5 my-1.5 rounded-[5px] border border-dashed border-danger text-center text-[11px] leading-4 text-danger-text">{['What?', 'Your part?', 'Result?'][i % 3]}</p>
          </div>
        ))}
      </div>
    )
  const [word, Icon] = SOUGHT[id] ?? []
  return (
    <Window url={site} className="w-[270px]">
      <div className="flex min-h-[128px] flex-col justify-center gap-2 p-4">
        {word && Icon ? (
          <div className="flex flex-col items-center gap-2 rounded-[10px] border-[1.5px] border-dashed border-danger py-5 text-danger-text">
            <Icon className="size-7" strokeWidth={1.5} />
            <span className="text-[14px] font-medium">{word}?</span>
          </div>
        ) : (
          quotes.slice(0, 3).map((q) => (
            <p key={q} className="truncate rounded-[8px] border border-dashed border-danger px-2.5 py-1.5 text-[14px] leading-5 font-medium text-fg-1">{q}</p>
          ))
        )}
      </div>
    </Window>
  )
}

/** the script's line from the site to this project, and where it stops */
function Wire({ rep, state }: { rep: Report; state: string }) {
  const none = state === 'not_installed'
  const away = rep.script === 'elsewhere'
  return (
    <div className="flex w-[330px] flex-col items-center">
      <Window url={host(rep.site)} className="w-[220px]">
        <div className="px-3 py-2.5">
          <p className="line-clamp-2 text-[14px] leading-[18px] font-semibold text-fg-1">{rep.bots?.[0]?.page?.title || host(rep.site)}</p>
          <p className={`mt-2 flex items-center gap-1.5 text-[11.5px] ${none ? 'text-fg-3' : 'text-positive-text'}`}>
            {none ? <X className="size-3.5 text-danger" strokeWidth={2.5} /> : <Check className="size-3.5" strokeWidth={2.5} />} {none ? 'No script yet' : 'Script found'}
          </p>
        </div>
      </Window>
      <svg viewBox="0 0 220 44" className="h-11 w-[220px]" fill="none" stroke="var(--p-mark)" strokeWidth="2" aria-hidden>
        <path d="M110 0 V16 H48 V44" strokeDasharray="4 4" opacity={away ? 0.5 : 1} />
        {away && <path d="M110 0 V16 H172 V44" />}
      </svg>
      <div className={`flex w-full gap-3 ${away ? 'justify-between' : 'justify-start pl-[26px]'}`}>
        {[true, away].map(
          (on, i) =>
            on && (
              <div key={i} className={`${i ? 'bg-raised' : 'border-[1.5px] border-dashed border-[var(--p-mark)]'} flex w-[154px] items-center gap-2.5 rounded-[12px] px-3 py-2.5 ${i ? LIFT : ''}`}>
                <span className={`text-[24px] leading-none font-semibold tabular-nums ${i ? 'text-positive-text' : ''}`}>{i ? <Check className="size-6" strokeWidth={2.5} /> : '0'}</span>
                <span className={`text-[12px] leading-4 ${i ? 'text-fg-1' : ''}`}>{i ? 'Another project gets the visits' : 'visits in this project'}</span>
              </div>
            ),
        )}
      </div>
    </div>
  )
}
