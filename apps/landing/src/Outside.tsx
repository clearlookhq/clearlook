import type { ReactNode } from 'react'
import { Globe, Image, ImageOff } from 'lucide-react'
import { BrandMark, LogoTile, LOOK, Poster, readers, size, type Look } from '../../app/web/components/diagnosis/Poster'
import { BAND, Dot, SURFACE } from '../../app/web/components/diagnosis/Verdict'
import { host, type Report } from '../../app/web/components/diagnosis/types'

/* ─────────────────────────────────────────────────────────
 * WHAT WE GOT: four cards made of the site's own answers
 *   google    its title and description, as a result shows them
 *   chat      its link, with the picture's real size and weight
 *   bots      how many words the homepage arrives with, and which
 *   who       each company's crawler, let in or turned away
 *   A card with a fix opens it. The picture itself is never loaded
 *   here: it lives on someone else's server
 * ───────────────────────────────────────────────────────── */

const CARD = 'w-full rounded-[12px] bg-raised text-left shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06),0_12px_24px_-14px_oklch(from_var(--shadow-ink)_l_c_h/0.28)]'
const TONE = { good: ['Working', 'oklch(0.6 0.15 155)'], fix: ['Needs a fix', 'oklch(0.68 0.15 70)'], out: ['Turned away', 'oklch(0.58 0.21 25)'], unsure: ["Can't tell", 'oklch(0.7 0.01 255)'] } as const

function Card({ title, look, tone, line, issue, onFix, children }: { title: string; look: Look; tone: keyof typeof TONE; line: string; issue?: string; onFix: (id: string) => void; children: ReactNode }) {
  const [word, colour] = TONE[tone]
  return (
    <article className={`${SURFACE} relative flex flex-col overflow-hidden`}>
      <Poster {...look} className="m-1 flex flex-col rounded-[6px] p-3.5">
        <span className="flex items-center justify-between gap-2">
          <h3 className="text-lg font-semibold tracking-[-0.01em]">{title}</h3>
          <span className="flex items-center gap-1.5 rounded-full bg-raised px-2 py-0.5 text-[12px] font-medium whitespace-nowrap text-fg-1 shadow-[0_0_0_1px_oklch(from_var(--shadow-ink)_l_c_h/0.06)]">
            <Dot tone={colour} /> {word}
          </span>
        </span>
        <div className="flex h-[196px] items-center justify-center pt-2">{children}</div>
      </Poster>
      <div className="flex flex-1 flex-col justify-between gap-1 px-4 pt-2.5 pb-3.5">
        <p className="text-md leading-5 font-medium text-pretty break-words text-fg-1">{line}</p>
        {issue && <span className="text-sm text-accent-text">See the fix</span>}
      </div>
      {issue && <button type="button" aria-label={`${title}: see the fix`} onClick={() => onFix(issue)} className="absolute inset-0 rounded-[10px]" />}
    </article>
  )
}

const missing = (t: string) => <span className="inline-flex rounded-[6px] border border-dashed border-danger px-1.5 text-danger-text">{t}</span>

export function Outside({ rep, onFix }: { rep: Report; onFix: (id: string) => void }) {
  const home = (rep.bots ?? []).find((b) => b.path === '/')
  if (!home?.page) return null
  const p = home.page
  const all = [...rep.issues, ...rep.possible]
  // a fix only belongs on these cards when it is about the homepage they show
  const about = (...ids: string[]) => all.find((i) => ids.includes(i.id) && (!i.pages?.length || i.pages.includes('/')))
  const site = host(rep.site)
  const google = about('A1', 'A2', 'A4', 'C1')
  const chat = about('C3')
  const bots = about('A6')
  const who = readers(rep.access)
  const out = who.filter((r) => r.state === 'out')
  const search = (rep.access ?? []).filter((a) => a.purpose === 'search')
  const unsure = !out.length && search.some((a) => a.status === 'unknown' && a.away)
  const img = home.image
  const og = p.og?.['og:image'] || p.og?.['twitter:image']
  const px = img?.width && img.height ? `${img.width} by ${img.height}` : ''
  // what it means for getting visitors, not how it is built
  const long = [...(p.title ?? '')].length > 60
  const google_line = google ? (google.id === 'C1' ? google.why : google.text) : `People read this before they decide to click.${long ? ' The title is long, so Google may cut it.' : ''}`
  const chat_line = chat ? chat.why : img ? 'Share your link on WhatsApp or X and people see this card.' : 'The picture took too long to open for us.'
  const bots_line = bots ? bots.text : home.words < 150 ? `That is all ChatGPT and Google know about you from this page. More words give them more to show you for.` : 'ChatGPT and Google can quote these when someone asks about what you do.'
  return (
    <div className={`${BAND} mt-4`}>
      <div className="grid gap-1 sm:grid-cols-2 lg:grid-cols-4">
        <Card title="On Google" look={LOOK.converted} tone={google ? 'fix' : 'good'} line={google_line} issue={google?.id} onFix={onFix}>
          <div className={`${CARD} p-3.5`}>
            <div className="flex items-center gap-2">
              <Globe aria-hidden className="size-3.5 shrink-0 text-fg-3" strokeWidth={1.75} />
              <span className="min-w-0 flex-1 truncate text-[12px] text-fg-3">{site}</span>
              <BrandMark operator="Google" className="[&_svg]:!size-4" />
            </div>
            <p className="mt-2 line-clamp-2 text-[15px] leading-5 font-medium break-words text-accent-text">{p.title || missing('No title')}</p>
            <p className="mt-1 line-clamp-3 text-[12px] leading-[17px] break-words text-fg-3">{p.description || missing('No description')}</p>
          </div>
        </Card>
        <Card title="In a chat" look={LOOK.clicked} tone={chat ? 'fix' : og && !img ? 'unsure' : 'good'} line={chat_line} issue={chat?.id} onFix={onFix}>
          <div className={`${CARD} !rounded-[14px] !rounded-br-[5px] p-1.5`}>
            <div className="overflow-hidden rounded-[9px] bg-[var(--neutral-3)]">
              <div className={`flex h-[84px] flex-col items-center justify-center gap-1 text-fg-3 ${chat ? 'border-b border-dashed border-[var(--neutral-7)]' : ''}`}>
                {chat ? <ImageOff aria-hidden className="size-6 text-danger" strokeWidth={1.6} /> : <Image aria-hidden className="size-6" strokeWidth={1.6} />}
                <span className="text-[12px] font-medium text-fg-1 tabular-nums">{img?.ok ? size(img.bytes) : og ? "Doesn't load" : 'No picture'}</span>
                {img?.ok && px && <span className="text-[11px] tabular-nums">{px}</span>}
              </div>
              <div className="px-2.5 py-2">
                <p className="truncate text-[13px] leading-[18px] font-medium text-fg-1">{p.og?.['og:title'] || p.title || site}</p>
                <p className="truncate text-[11px] text-fg-3">{site}</p>
              </div>
            </div>
          </div>
        </Card>
        <Card title="What bots read" look={LOOK.found} tone={bots ? 'fix' : 'good'} line={bots_line} issue={bots?.id} onFix={onFix}>
          <div className="w-full">
            <p className="text-[40px] leading-[44px] font-semibold tracking-[-0.04em] tabular-nums">{home.words.toLocaleString()}</p>
            <p className="text-[13px] leading-[18px]">{home.words === 1 ? 'word' : 'words'} on your homepage</p>
            <p className={`${CARD} mt-3 line-clamp-4 max-h-[92px] overflow-hidden border-x-[12px] border-y-[10px] border-transparent text-[12px] leading-[18px] break-words text-fg-2`}>{p.text || 'Nothing arrives to read.'}</p>
          </div>
        </Card>
        <Card
          title="Who gets in"
          look={LOOK.stayed}
          tone={out.length ? 'out' : unsure ? 'unsure' : 'good'}
          line={out.length ? (about('A7')?.text ?? `${out.length} of ${who.length} are turned away.`) : unsure ? 'Nothing keeps them out by name, but the host turned our test away.' : `All ${who.length} can open your site, so they can send people to it.`}
          issue={out.length ? about('A7')?.id : undefined}
          onFix={onFix}
        >
          <div className="grid w-full max-w-[216px] grid-cols-3 gap-y-4">
            {who.slice(0, 6).map((r) => (
              <LogoTile key={r.operator} r={r} size={50} />
            ))}
          </div>
        </Card>
      </div>
    </div>
  )
}
