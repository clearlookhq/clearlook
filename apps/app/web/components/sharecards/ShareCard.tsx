import { useEffect, useMemo, useRef, useState } from 'react'
import { motion, useReducedMotion } from 'motion/react'
import { Activity, Banknote, CalendarHeart, ChartNoAxesColumn, Check, Download, Eye, Flag, ImagePlus, Plus, Share, TrendingUp, Users, Asterisk, FileText, ReceiptText, Rocket, Smartphone, type LucideIcon } from 'lucide-react'
import { cn } from '@platform/ui/components/cn'
import { Button, buttonClass } from '@platform/ui/components/primitives'
import { Input, Switch } from '@platform/ui/components/controls'
import { CopyButton, CopyMark, PillSelect, useCopy } from '@platform/ui/components/product'
import { IconToggle } from '@platform/ui/components/patterns'
import { api, useResource, type ApiError, type Project } from '../../lib/api'
import { Callout, Dialog, usePhone } from '../Dialog'
import { FormError } from '../ErrorNote'
import { rowIcon } from '../SourceIcon'
import { Scene, type SceneData } from './Scene'
import { SizePick, dim, type Size } from './SizePick'
import { ColorPick } from './ColorPick'
import { Float, PANEL } from './Float'
import { Names, Pager, Reel, type Offer, type Picture } from './Reel'
import type { CardStart, CardType } from './open'

/* ─────────────────────────────────────────────────────────
 * MAKE A SHARE CARD (Share Cards PRD)
 *   left     the card, drawn live as it will be posted; its sizes and light or dark under it
 *   right    what it says, then its style and colour (all drawn live with the real numbers),
 *            then the number, the days, how much of it shows, and the owner's words
 *   money    an amount is asked about once more, every time
 *   done     the picture from the server, then share, save, copy, or post where they like
 *
 *   The server sends the card laid out at every size in every mode, so everything but the number
 *   and the days changes at once, with nothing to wait for.
 * ───────────────────────────────────────────────────────── */

type Mode = 'exact' | 'rounded' | 'hidden'
type Theme = 'light' | 'dark'
type Look = 'number' | 'chart' | 'scene' | 'poster' | 'photo'
type Inks = Record<Theme, Record<string, string>>
type Choices = {
  metrics: { id: string; label: string; group: string; money?: boolean }[]
  types: CardType[]
  sets: CardType[]
  periods: Record<CardType, string[]>
  currencies: string[]
  site: string
  sample: boolean
  hosted: boolean
  languages: string[]
  colors: { id: string; hex: string }[]
  page: string
}
type Preview = {
  views: Partial<Record<Mode, { scenes: Record<Size, SceneData>; alt: string; post: string }>>
  modes: { id: Mode; ok: boolean; why?: string }[]
  default_mode: Mode
  from: string
  looks: Record<Look, SceneData>
  colors: Record<string, Inks>
  color: string
  notes: { code: string; level?: string; text: string }[]
  money: boolean
  pictures: Picture[]
  offers: Offer[]
}
export type MadeCard = { pictures?: string[]; app?: string; code: string; type: CardType; title: string; period: string; main: string; size: Size; theme: Theme; look: Look; numbers: Mode; image: string; file: string; alt: string; post: string; views: number; indexed: boolean; created_at: string; url?: string }

const TYPES: Record<CardType, string> = { weekly: 'Weekly recap', milestone: 'Milestone', single: 'One number', growth: 'Growth', revenue: 'Revenue', customer_proof: 'Customers', launch: 'Launch day', first_sale: 'First sale', uptime: 'Uptime', app: 'App', year: 'Year in review' }
const LOOKS: { id: Look; label: string }[] = [{ id: 'number', label: 'Number' }, { id: 'chart', label: 'Chart' }, { id: 'scene', label: 'Scene' }, { id: 'poster', label: 'Poster' }, { id: 'photo', label: 'Photo' }]
/** looks with a picture in them: one set of colours, and the owner's own photo if they like */
const pictured = (l: Look) => l === 'poster' || l === 'photo'
const ICONS: Record<CardType, LucideIcon> = { weekly: ChartNoAxesColumn, milestone: Flag, single: Asterisk, growth: TrendingUp, revenue: Banknote, customer_proof: Users, launch: Rocket, first_sale: ReceiptText, uptime: Activity, app: Smartphone, year: CalendarHeart }
const PERIODS: Record<string, string> = {
  today: 'Today', '7d': 'Last 7 days', '28d': 'Last 28 days', '30d': 'Last 30 days', this_week: 'This week', last_week: 'Last week', this_month: 'This month', last_month: 'Last month',
  this_quarter: 'This quarter', last_quarter: 'Last quarter', this_year: 'This year', last_year: 'Last year', custom: 'Pick days', all: 'All time',
}
const LANGS: Record<string, string> = { en: 'English', fr: 'Français', pt: 'Português', es: 'Español', ar: 'العربية' }
/** the card at the largest it fits: its frame eases between shapes */
function useFit(size: Size, phone: boolean, less = 0) {
  const box = phone ? { w: Math.min(innerWidth - 72, 420), h: Math.min(innerHeight * 0.42, 380) } : { w: 436, h: 520 - less }
  const { w, h } = dim(size)
  const k = Math.min(box.w / w, box.h / h)
  return { width: Math.round(w * k), height: Math.round(h * k), box }
}

export function ShareCard({ project, start, onClose }: { project: Project; start: CardStart | null; onClose: () => void }) {
  // the last thing opened stays drawn while the dialog leaves
  const [kept, keep] = useState(start)
  const [n, next] = useState(0)
  useEffect(() => {
    if (!start) return
    keep(start)
    next((x) => x + 1)
  }, [start])
  return kept ? <Editor key={n} project={project} start={kept} open={!!start} onClose={onClose} onAgain={() => next((x) => x + 1)} /> : null
}

function Editor({ project, start, open, onClose, onAgain }: { project: Project; start: CardStart; open: boolean; onClose: () => void; onAgain: () => void }) {
  const phone = usePhone()
  const root = `/api/projects/${project.id}/share-cards`
  const choices = useResource<Choices>(`${root}/choices`)
  const c = choices.data
  const [type, setType] = useState<CardType>(start.type ?? 'weekly')
  const [metric, setMetric] = useState(start.metric ?? 'visitors')
  const [period, setPeriod] = useState(start.period ?? '')
  const [from, setFrom] = useState(start.from ?? '')
  const [to, setTo] = useState(start.to ?? '')
  const [currency, setCurrency] = useState('')
  const [lang, setLang] = useState(() => navigator.language.slice(0, 2))
  const [size, setSize] = useState<Size>(start.type === 'year' ? 'story' : 'portrait')
  const [several, setSeveral] = useState(false) // a carousel
  const [without, setWithout] = useState<string[]>([])
  const [at, setAt] = useState('')
  const [theme, setTheme] = useState<Theme>('light')
  // the style and a brand's colour are remembered: the next card should look like theirs again
  const kept = useMemo(() => remembered(project.id), [project.id])
  const [look, setLook] = useState<Look>(kept.look)
  const [color, setColor] = useState(kept.color)
  const [brand, setBrand] = useState(kept.brand)
  const [photo, setPhoto] = useState<{ id: string; url: string } | null>(null)
  const [sending, setSending] = useState(false)
  useEffect(() => remember(project.id, { look, color, brand }), [project.id, look, color, brand])
  const [picked, setMode] = useState<Mode | null>(null)
  const [caption, setCaption] = useState('')
  const [site, setSite] = useState(true)
  const [link, setLink] = useState(true)
  const [view, setView] = useState<Preview | null>(null)
  const [no, setNo] = useState<ApiError | null>(null)
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<ApiError | null>(null)
  const [made, setMade] = useState<MadeCard | null>(null)

  const year = type === 'year'
  const set = year || (several && !!c?.sets.includes(type))
  const ask = useMemo(() => ({ type, metric: type === 'revenue' ? 'revenue' : metric, period, from: period === 'custom' || type === 'launch' ? from : '', to: period === 'custom' ? to : '', set, without: set ? without : [], ...(set ? { size, numbers: picked ?? undefined } : {}), currency, lang, look, color: color || (set ? '' : brand), brand, photo: pictured(look) ? photo?.id : undefined }), [type, metric, period, from, to, currency, lang, look, color, brand, photo, set, without, set && size, set && picked])
  const seq = useRef(0)
  useEffect(() => {
    if (!open || (period === 'custom' && (!from || !to))) return
    const me = ++seq.current
    const t = setTimeout(() => {
      api<Preview>(`${root}/preview`, ask).then(
        (v) => me === seq.current && (setView(v), setNo(null)),
        (e) => me === seq.current && (setNo(e as ApiError), setView(null)),
      )
    }, 60)
    return () => clearTimeout(t)
  }, [ask, open, root])

  const pick = (t: CardType) => {
    if ((t === 'year') !== year) setSize(t === 'year' ? 'story' : 'portrait') // a year is a story first
    setWithout([])
    setAt('')
    setType(t)
    setPeriod('')
    setMode(null)
    setAsking(false)
    setErr(null)
  }
  const change = <T,>(set: (v: T) => void) => (v: T) => {
    set(v)
    setErr(null)
    setAsking(false)
  }
  const ok = (m: Mode | null) => !!m && !!view?.modes.find((x) => x.id === m)?.ok
  const mode: Mode = view ? (ok(picked) ? picked! : view.default_mode) : 'exact'
  const now = view?.views[mode]
  const inks = view?.colors[color || view.color] ?? view?.colors[view.color]
  // a set's pictures; the one looked at stays in view while others come and go
  const pictures = set ? (view?.pictures ?? []) : []
  const here = Math.max(0, pictures.findIndex((p) => p.kind === at))
  const picture = pictures[here]
  const shade = pictured(look) && !year && (!picture || picture.kind === 'card') ? 'light' : theme
  const tint = (p?: Picture) => view?.colors[color || p?.color || view.color] ?? inks
  const take = (id: string, on: boolean) => setWithout((l) => (on ? l.filter((x) => x !== id) : [...l, id]))
  const names = view?.offers.find((o) => o.id === picture?.kind && (o.names?.length ?? 0) > 0)
  const addPhoto = async (f?: File) => {
    if (!f) return
    setSending(true)
    setErr(null)
    try {
      const r = await fetch(`/api/projects/${project.id}/share-photos`, { method: 'POST', headers: { 'content-type': 'image/jpeg' }, body: await smaller(f) })
      const b = await r.json()
      if (!r.ok) throw b
      setPhoto(b)
    } catch (e) {
      setErr((e as ApiError)?.message ? (e as ApiError) : ({ code: 'photo', message: 'That photo could not be added. Try another one.' } as ApiError))
    } finally {
      setSending(false)
    }
  }
  const money = !!view?.money && mode !== 'hidden'
  const periods = c?.periods[type] ?? []
  const own = type === 'uptime' ? 'Uptime' : type === 'app' ? 'App' : ''
  const metrics = (year || type === 'first_sale' ? [] : (c?.metrics ?? []))
    .filter((m) => (own ? m.group === own : m.group !== 'Uptime' && m.id !== 'crash_free' && (m.id !== 'countries' || type === 'milestone' || type === 'single'))).map((m) => ({ id: m.id, label: m.label, group: m.group }))

  const make = async (sure = false, as: Mode = mode) => {
    if (money && as !== 'hidden' && !sure) return setAsking(true)
    setBusy(true)
    setErr(null)
    try {
      setMade(await api<MadeCard>(root, { ...ask, color, size, theme: pictured(look) && !year && !set ? 'light' : theme, numbers: as, caption, show_site: site, link, confirm_amount: sure }))
      dispatchEvent(new Event('clearlook:card-made'))
    } catch (e) {
      setErr(e as ApiError)
      setAsking(false)
    } finally {
      setBusy(false)
    }
  }

  if (made) return <Done open={open} card={made} root={root} phone={phone} scenes={set ? undefined : now?.scenes} inks={inks?.[shade]} show={{ site, link, caption }} onClose={onClose} onAgain={onAgain} />

  return (
    <Dialog
      open={open}
      width={940}
      title="Share your numbers"
      onClose={onClose}
      footer={
        asking ? (
          <>
            <Button variant="ghost" onClick={() => setAsking(false)}>Back</Button>
            {mode === 'exact' && ok('rounded') && <Button onClick={() => (setMode('rounded'), make(true, 'rounded'))} disabled={busy}>Use rounded</Button>}
            <Button variant="primary" onClick={() => make(true)} disabled={busy}>{busy ? 'Making your card' : 'Show the amount'}</Button>
          </>
        ) : (
          <>
            <Button variant="ghost" onClick={onClose}>Cancel</Button>
            <Button variant="primary" onClick={() => make()} disabled={!now || busy || !!no}>{busy ? (set ? 'Making your cards' : 'Making your card') : set ? `Make ${pictures.length || ''} cards` : 'Make card'}</Button>
          </>
        )
      }
    >
      <div className="grid gap-6 pt-1 pb-2 sm:grid-cols-[468px_minmax(0,1fr)]">
        <div className="flex min-w-0 flex-col gap-3">
          <Stage size={size} phone={phone} less={set ? 112 : 0}>
            {picture && view ? (
              <Scene key={`${type}${size}${picture.kind}`} scene={picture.scene} inks={tint(picture)![shade]} show={{ site, link, caption }} label={picture.alt} className="card-in size-full" />
            ) : now && view && inks ? (
              <Scene key={`${type}${size}${now.scenes[size].paper}`} scene={now.scenes[size]} inks={inks[pictured(look) ? 'light' : theme]} show={{ site, link, caption }} label={now.alt} className="card-in size-full" />
            ) : no ? (
              <div className="flex size-full flex-col items-center justify-center gap-1 bg-raised px-8 text-center">
                <p className="text-md text-pretty text-fg-2">{no.message}</p>
              </div>
            ) : (
              <div className="size-full bg-[var(--neutral-3)]" />
            )}
          </Stage>
          {set && view && <Reel pictures={pictures} offers={view.offers} at={here} size={size} onAt={setAt} onTake={take} ink={(p) => tint(p)![pictured(look) && p.kind === 'card' ? 'light' : theme]} />}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <SizePick value={size} onChange={setSize} scenes={now?.scenes} inks={tint(pictures[0])?.[pictured(look) && !year ? 'light' : theme]} show={{ site, link, caption }} />
            {pictured(look) && !year && !set ? <PhotoPick photo={photo} busy={sending} onPick={addPhoto} onClear={() => setPhoto(null)} /> : <IconToggle value={theme} onChange={setTheme} items={[{ id: 'light', label: 'Light' }, { id: 'dark', label: 'Dark' }]} />}
          </div>
          {view && view.notes.length > 0 && <Notes list={view.notes} />}
        </div>

        <div className="flex min-w-0 flex-col gap-5">
          <div data-autofocus tabIndex={-1} className="outline-none">
            <PillSelect label="Card" variant="field" value={type} onChange={pick} options={(c?.types ?? (Object.keys(TYPES) as CardType[]).filter((t) => t !== 'revenue')).map((t) => ({ id: t, label: TYPES[t], icon: <TypeIcon type={t} /> }))} icon={<TypeIcon type={type} />} />
          </div>

          <div className="flex flex-col gap-3.5">
            {!year && <div role="radiogroup" aria-label="Style" className="grid grid-cols-5 gap-2 max-sm:grid-cols-3 max-sm:gap-2.5">
              {LOOKS.map((l) => (
                <LookTile key={l.id} label={l.label} on={l.id === look} scene={view?.looks[l.id]} inks={inks?.[pictured(l.id) ? 'light' : theme]} onClick={() => setLook(l.id)} />
              ))}
            </div>}
            <Colors list={c?.colors ?? []} own={set ? '' : (view?.color ?? '')} value={color} each={set} brand={brand} onChange={setColor} onBrand={(hex) => (setBrand(hex), setColor(hex))} />
          </div>

          <div className="flex flex-col divide-y divide-[var(--neutral-4)] border-y border-[var(--neutral-4)]">
            {!!c?.sets.includes(type) && (
              <Line label="Pictures" help={several ? 'A set to swipe through' : undefined}>
                <IconToggle value={several ? 'set' : 'one'} onChange={(v) => (setSeveral(v === 'set'), setAt(''))} items={[{ id: 'one', label: 'One' }, { id: 'set', label: 'Several' }]} />
              </Line>
            )}
            {names && <Names offer={names} without={without} onTake={take} />}
            {type === 'launch' && (
              <Line label="Launch day">
                <Input type="date" aria-label="Launch day" value={from || view?.from || ''} onChange={(e) => change(setFrom)(e.target.value)} />
              </Line>
            )}
            {type !== 'revenue' && metrics.length > (own ? 1 : 0) && (
              <Line label={type === 'uptime' ? 'Check' : 'Number'}>
                <PillSelect label={type === 'uptime' ? 'Check' : 'Number'} align="end" value={metrics.some((m) => m.id === metric) ? metric : metrics[0].id} onChange={change(setMetric)} options={metrics} />
              </Line>
            )}
            {(type === 'revenue' || (ask.metric === 'revenue' && type !== 'first_sale' && !year && !own)) && (c?.currencies.length ?? 0) > 1 && (
              <Line label="Currency">
                <PillSelect label="Currency" align="end" value={currency || c!.currencies[0]} onChange={change(setCurrency)} options={c!.currencies.map((x) => ({ id: x, label: x }))} />
              </Line>
            )}
            {periods.length > 1 && (
              <Line label="Days">
                <PillSelect label="Days" align="end" value={period || periods[0]} onChange={change(setPeriod)} options={periods.map((p) => ({ id: p, label: PERIODS[p] ?? p }))} />
              </Line>
            )}
            {period === 'custom' && type !== 'launch' && (
              <div className="flex items-center gap-2 py-2.5">
                <Input type="date" aria-label="First day" value={from} max={to || undefined} onChange={(e) => setFrom(e.target.value)} className="flex-1" />
                <span className="text-sm text-fg-4">to</span>
                <Input type="date" aria-label="Last day" value={to} min={from || undefined} onChange={(e) => setTo(e.target.value)} className="flex-1" />
              </div>
            )}
            {(!view || view.modes.filter((m) => m.ok).length > 1) && (
              <Line label={type === 'first_sale' ? 'What it was worth' : 'Show numbers'}>
                <IconToggle value={mode} onChange={change(setMode)} items={(['exact', 'rounded', 'hidden'] as Mode[]).filter((m) => !view || ok(m)).map((m) => ({ id: m, label: { exact: 'Exact', rounded: 'Rounded', hidden: 'Hidden' }[m] }))} />
              </Line>
            )}
            <Line label="Site name" help={c?.site}>
              <Switch checked={site} onChange={(e) => setSite(e.target.checked)} aria-label="Show the site name" />
            </Line>
            <Line label="Link to check it" help="Anyone can check the card is real">
              <Switch checked={link} onChange={(e) => setLink(e.target.checked)} aria-label="A link where anyone can check the card" />
            </Line>
            {(c?.languages.length ?? 0) > 1 && (
              <Line label="Language">
                <PillSelect label="Language" align="end" value={c!.languages.includes(lang) ? lang : 'en'} onChange={setLang} options={c!.languages.map((l) => ({ id: l, label: LANGS[l] ?? l }))} />
              </Line>
            )}
          </div>

          <Input aria-label="Your own words" placeholder="Add your own words" value={caption} maxLength={60} onChange={(e) => (setCaption(e.target.value), setErr(null))} trailing={<span className="tabular text-xs">{60 - [...caption].length}</span>} inputSize="lg" />

          {asking && <Callout tone="danger">Anyone who sees this card will see {type === 'first_sale' ? 'what this sale was worth' : 'your revenue'}. Posting amounts can bring copycats and unwanted attention.</Callout>}
          <FormError error={err} />
        </div>
      </div>
    </Dialog>
  )
}

function Line({ label, help, children }: { label: string; help?: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-12 items-center justify-between gap-4 py-2">
      <span className="min-w-0">
        <span className="block text-md text-fg-1">{label}</span>
        {help && <span className="block text-sm text-pretty text-fg-3">{help}</span>}
      </span>
      <span className="shrink-0">{children}</span>
    </div>
  )
}

function Notes({ list }: { list: Preview['notes'] }) {
  return (
    <ul className="flex flex-col gap-1.5">
      {[...list].sort((a, b) => +(b.level === 'warn') - +(a.level === 'warn')).map((n) => (
        <li key={n.code} className={cn('flex gap-2 text-sm text-pretty', n.level === 'warn' ? 'text-fg-1' : 'text-fg-3')}>
          <span aria-hidden className={cn('mt-[7px] size-1.5 shrink-0 rounded-full', n.level === 'warn' ? 'bg-[var(--warning)]' : 'bg-[var(--neutral-7)]')} />
          {n.text}
        </li>
      ))}
    </ul>
  )
}

/** the table the card lies on */
function Stage({ size, phone, less, children }: { less?: number; size: Size; phone: boolean; children: React.ReactNode }) {
  const fit = useFit(size, phone, less)
  const still = useReducedMotion()
  return (
    <div className="flex items-center justify-center rounded-[14px] bg-[color-mix(in_oklab,var(--fg-1)_5%,var(--raised))]" style={{ height: fit.box.h + 32 }}>
      <motion.div
        initial={false}
        animate={{ width: fit.width, height: fit.height }}
        transition={still ? { duration: 0 } : { type: 'spring', stiffness: 360, damping: 32 }}
        className="overflow-hidden rounded-[12px] shadow-[0_0_0_1px_oklch(0_0_0/0.06),0_1px_2px_oklch(0_0_0/0.06),0_18px_36px_-16px_oklch(from_var(--shadow-ink)_l_c_h/0.35)]"
      >
        {children}
      </motion.div>
    </div>
  )
}

/* ── what it says, how it looks ── */

function TypeIcon({ type }: { type: CardType }) {
  const Icon = ICONS[type]
  return <Icon className="size-4" aria-hidden />
}

const ALL: { site: boolean; link: boolean; caption: string } = { site: true, link: true, caption: '' }

/** a style, drawn small with the card's own numbers */
function LookTile({ label, on, scene, inks, onClick }: { label: string; on: boolean; scene?: SceneData; inks?: Record<string, string>; onClick: () => void }) {
  return (
    <button type="button" role="radio" aria-checked={on} aria-label={label} onClick={onClick} className="press group flex flex-col items-center gap-2 outline-none">
      <span className={cn('relative block aspect-[4/5] w-full overflow-hidden rounded-[10px] bg-[var(--neutral-3)] transition-shadow duration-150 group-focus-visible:shadow-[0_0_0_2px_var(--raised),0_0_0_4px_var(--focus)]', on ? 'shadow-[0_0_0_2px_var(--raised),0_0_0_3.5px_var(--fg-1)]' : 'shadow-[0_0_0_1px_oklch(0_0_0/0.07)]')}>
        {scene && inks && <Scene scene={scene} inks={inks} show={ALL} label="" className="pointer-events-none size-full" />}
      </span>
      <span className={cn('text-sm transition-colors duration-150', on ? 'text-fg-1' : 'text-fg-3 hover-fine:text-fg-2')}>{label}</span>
    </button>
  )
}

function Colors({ list, own, value, brand, each, onChange, onBrand }: { each?: boolean; list: Choices['colors']; own: string; value: string; brand: string; onChange: (id: string) => void; onBrand: (hex: string) => void }) {
  const now = value || own
  const ring = (on: boolean) => cn('relative size-7 rounded-full transition-shadow duration-150', on ? 'shadow-[0_0_0_2px_var(--raised),0_0_0_3.5px_var(--fg-1)]' : 'shadow-[inset_0_0_0_1px_oklch(0_0_0/0.1)]')
  const tint = useRef(0)
  const plus = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  return (
    <div role="radiogroup" aria-label="Colour" className="flex items-center justify-between gap-1">
      {each && (
        <button type="button" role="radio" aria-checked={!now} aria-label="A colour each" title="A colour each" onClick={() => onChange('')} className="hit press rounded-full">
          <span className={cn('block', ring(!now))} style={{ background: `conic-gradient(${['#ff6a2b', '#f6d24c', '#2fb673', '#2aa4dc', '#9d95e6', '#f58fd2'].map((c, i) => `${c} ${i * 60}deg ${i * 60 + 60}deg`).join(', ')})` }} />
        </button>
      )}
      {list.map((c) => (
        <button key={c.id} type="button" role="radio" aria-checked={now === c.id} aria-label={c.id} title={c.id[0].toUpperCase() + c.id.slice(1)} onClick={() => onChange(c.id)} className="hit press rounded-full">
          <span className={cn('block', ring(now === c.id))} style={{ background: c.hex }} />
        </button>
      ))}
      <button ref={plus} type="button" aria-haspopup="dialog" aria-expanded={open} aria-label="Your own colour" title="Your own colour" onClick={() => (brand && now !== brand ? onChange(brand) : undefined, setOpen((o) => !o))} className="hit press rounded-full">
        <span className={cn('flex items-center justify-center', ring(!!brand && now === brand), !brand && 'border-[1.5px] border-dashed border-[var(--neutral-7)] text-fg-3 shadow-none')} style={{ background: brand || undefined }}>{!brand && <Plus className="size-3.5" aria-hidden />}</span>
      </button>
      <Float by={plus} open={open} onClose={() => setOpen(false)} label="Your colour" align="end" width={272} className={cn('rounded-[18px]', PANEL)}>
        <ColorPick
          value={brand || list.find((c) => c.id === now)?.hex || '#ff6a2b'}
          onChange={(hex) => {
            clearTimeout(tint.current)
            tint.current = window.setTimeout(() => onBrand(hex), 90)
          }}
          onClose={() => setOpen(false)}
        />
      </Float>
    </div>
  )
}

function PhotoPick({ photo, busy, onPick, onClear }: { photo: { url: string } | null; busy: boolean; onPick: (f?: File) => void; onClear: () => void }) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <span className="flex items-center gap-1.5">
      {photo && <Button variant="ghost" size="sm" onClick={onClear}>Remove</Button>}
      <Button size="sm" leading={photo ? <img src={photo.url} alt="" className="size-4 rounded-[4px] object-cover" /> : <ImagePlus />} disabled={busy} onClick={() => input.current?.click()}>{busy ? 'Adding' : photo ? 'Change photo' : 'Use your photo'}</Button>
      <input ref={input} type="file" accept="image/*" hidden onChange={(e) => (onPick(e.target.files?.[0]), (e.target.value = ''))} />
    </span>
  )
}

/** a phone's photo is far bigger than a card: made smaller here, the right way up, before it is sent */
async function smaller(f: File): Promise<Blob> {
  try {
    const m = await createImageBitmap(f, { imageOrientation: 'from-image' })
    const k = Math.min(1, 1920 / Math.max(m.width, m.height))
    const c = document.createElement('canvas')
    c.width = Math.round(m.width * k)
    c.height = Math.round(m.height * k)
    const x = c.getContext('2d')!
    x.fillStyle = '#fff'
    x.fillRect(0, 0, c.width, c.height)
    x.drawImage(m, 0, 0, c.width, c.height)
    m.close()
    return await new Promise((ok, no) => c.toBlob((b) => (b ? ok(b) : no(new Error('empty'))), 'image/jpeg', 0.88))
  } catch {
    return f // the server says what is wrong with it
  }
}

type Taste = { look: Look; color: string; brand: string }
function remembered(id: number | string): Taste {
  try {
    const v = JSON.parse(localStorage.getItem(`card-look-${id}`) ?? '{}')
    const brand = /^#[0-9a-f]{6}$/.test(v.brand) ? v.brand : ''
    return { look: LOOKS.some((l) => l.id === v.look) ? v.look : 'number', color: typeof v.color === 'string' && (!v.color.startsWith('#') || v.color === brand) ? v.color : '', brand }
  } catch {
    return { look: 'number', color: '', brand: '' }
  }
}
function remember(id: number | string, t: Taste) {
  try {
    localStorage.setItem(`card-look-${id}`, JSON.stringify(t))
  } catch {
    /* private window: not kept */
  }
}

/* ── made: the picture, and everywhere it can go ── */

/** clipboards take pictures only as PNG */
async function asPNG(f: Blob): Promise<Blob> {
  const m = await createImageBitmap(f)
  const c = document.createElement('canvas')
  c.width = m.width
  c.height = m.height
  c.getContext('2d')!.drawImage(m, 0, 0)
  return new Promise((ok, no) => c.toBlob((b) => (b ? ok(b) : no(new Error('empty'))), 'image/png'))
}

const named = (card: MadeCard, size: Size, type: string, slide: number) => card.file.replace(/\.(png|jpg)$/, '') + `-${size}${slide ? `-${slide}` : ''}.${type === 'image/jpeg' ? 'jpg' : 'png'}`

const iPhone = /iP(hone|ad|od)/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)

export function Done({ open, card, root, phone, scenes, inks, show, onClose, onAgain }: { open: boolean; card: MadeCard; root: string; phone: boolean; scenes?: Record<Size, SceneData>; inks?: Record<string, string>; show?: { site: boolean; link: boolean; caption: string }; onClose: () => void; onAgain?: () => void }) {
  const [size, setSize] = useState<Size>(card.size)
  const many = card.pictures?.length ?? 0
  const [n, setN] = useState(0) // which picture of a set
  const [all, setAll] = useState<{ size: Size; files: File[] } | null>(null)
  const [post, setPost] = useState(card.post)
  const [file, setFile] = useState<{ src: string; f: File; url: string } | null>(null)
  const [did, setDid] = useState('')
  const postCopy = useCopy()
  const altCopy = useCopy()
  const [err, setErr] = useState('')
  const [again, retry] = useState(0)
  const src = `${root}/${card.code}/image?size=${size}${many ? `&slide=${n + 1}` : ''}`
  // the picture is here before the tap: phones only open the share sheet straight from one
  useEffect(() => {
    let alive = true
    let url = ''
    setErr('')
    fetch(src)
      .then((r) => (r.ok ? r.blob() : Promise.reject(r.status)))
      .then((b) => {
        if (!alive) return
        url = URL.createObjectURL(b)
        setFile({ src, f: new File([b], named(card, size, b.type, many ? n + 1 : 0), { type: b.type }), url })
      })
      .catch(() => alive && setErr('The picture did not load. Check your connection.'))
    return () => {
      alive = false
      if (url) setTimeout(() => URL.revokeObjectURL(url), 1000)
    }
  }, [src, again])
  // a set is shared whole, so all of it has to be here before the tap
  useEffect(() => {
    if (!many) return
    let alive = true
    ;(async () => {
      const files: File[] = []
      for (let i = 1; i <= many && alive; i++) {
        const r = await fetch(`${root}/${card.code}/image?size=${size}&slide=${i}`)
        if (!r.ok) return
        const b = await r.blob()
        files.push(new File([b], named(card, size, b.type, i), { type: b.type }))
      }
      if (alive) setAll({ size, files })
    })().catch(() => {}) // the one in view says what went wrong
    return () => {
      alive = false
    }
  }, [card, many, root, size, again])
  const here = file?.src === src ? file : null
  const whole = many ? (all?.size === size ? all.files : null) : here ? [here.f] : null
  const flash = (k: string) => {
    setDid(k)
    setTimeout(() => setDid((x) => (x === k ? '' : x)), 1800)
  }
  const canShare = !!whole && typeof navigator.canShare === 'function' && navigator.canShare({ files: whole })
  const canCopy = typeof ClipboardItem !== 'undefined' && !!navigator.clipboard?.write
  const share = () => whole && navigator.share({ files: whole, text: card.url ? `${post}\n${card.url}` : post }).catch(() => {}) // closed without sharing is fine
  const save = () => {
    if (!here) return
    const a = document.createElement('a')
    a.href = here.url
    a.download = here.f.name
    a.click()
    flash('save')
  }
  const copy = (k: string, what: () => Promise<void>) => what().then(() => flash(k), () => setErr('Your browser did not allow copying.'))
  const t = encodeURIComponent(post)
  const u = card.url ? encodeURIComponent(card.url) : ''
  const places = [
    { name: 'WhatsApp', href: `https://wa.me/?text=${t}${u ? `%0A${u}` : ''}` },
    { name: 'X', href: `https://x.com/intent/post?text=${t}${u ? `&url=${u}` : ''}` },
    ...(u
      ? [
          { name: 'LinkedIn', href: `https://www.linkedin.com/sharing/share-offsite/?url=${u}` },
          { name: 'Facebook', href: `https://www.facebook.com/sharer/sharer.php?u=${u}` },
          { name: 'Telegram', href: `https://t.me/share/url?url=${u}&text=${t}` },
        ]
      : []),
  ]
  return (
    <Dialog
      open={open}
      width={940}
      title={many ? `Your ${many} cards are ready` : 'Your card is ready'}
      onClose={onClose}
      footer={
        <>
          {onAgain && <Button variant="ghost" onClick={onAgain}>Make another</Button>}
          <Button onClick={onClose}>Done</Button>
        </>
      }
    >
      <div className="grid gap-6 pt-1 pb-2 sm:grid-cols-[468px_minmax(0,1fr)]">
        <div className="flex min-w-0 flex-col gap-3">
          <Stage size={size} phone={phone}>
            {here ? <img key={here.url} src={here.url} alt={card.pictures?.[n] ?? card.alt} className="size-full" /> : scenes && inks && show ? <Scene scene={scenes[size]} inks={inks} show={show} label={card.alt} className="size-full" /> : <div className="size-full bg-[var(--neutral-4)]" />}
          </Stage>
          {many > 0 && <Pager n={n} of={many} onChange={setN} />}
          <div className="flex items-center justify-between gap-3">
            <SizePick value={size} onChange={setSize} scenes={scenes} inks={inks} show={show} />
            <span className="truncate text-sm text-fg-3">{here || err ? dim(size).use : 'Preparing your card'}</span>
          </div>
        </div>
        <div className="flex min-w-0 flex-col gap-5">
          <div className="flex flex-col gap-2" data-autofocus tabIndex={-1} style={{ outline: 'none' }}>
            {canShare && (
              <Button variant="primary" size="lg" leading={<Share />} onClick={share}>{iPhone ? 'Share or save to Photos' : 'Share'}</Button>
            )}
            {many > 0 && (
              <div className="grid grid-cols-2 gap-2">
                <a href={`${root}/${card.code}/set?as=zip&size=${size}`} download className={buttonClass({ size: 'lg', variant: canShare ? 'secondary' : 'primary', className: 'gap-2' })}><Download aria-hidden />All {many} pictures</a>
                <a href={`${root}/${card.code}/set?as=pdf&size=${size}`} download className={buttonClass({ size: 'lg', variant: 'secondary', className: 'gap-2' })}><FileText aria-hidden />PDF for LinkedIn</a>
              </div>
            )}
            <div className="grid grid-cols-2 gap-2">
              <Button size="lg" variant={many || canShare ? 'secondary' : 'primary'} className={canCopy ? '' : 'col-span-2'} leading={did === 'save' ? <Check /> : <Download />} onClick={save} disabled={!here}>{did === 'save' ? 'Saved' : many ? 'This picture' : 'Download'}</Button>
              {canCopy && (
                <Button size="lg" leading={<CopyMark done={did === 'image'} />} disabled={!here} onClick={() => here && copy('image', () => navigator.clipboard.write([new ClipboardItem({ 'image/png': here.f.type === 'image/png' ? here.f : asPNG(here.f) })]))}>{did === 'image' ? 'Copied' : 'Copy image'}</Button>
              )}
            </div>
          </div>

          <div>
            <div className="text-sm text-fg-3">Post it on</div>
            <div className="mt-2 flex flex-wrap gap-2">
              {places.map((p) => (
                <a key={p.name} href={p.href} target="_blank" rel="noopener" aria-label={p.name} title={p.name} className="press flex size-11 items-center justify-center rounded-[11px] bg-raised shadow-[inset_0_0_0_1px_var(--neutral-6)] hover-fine:shadow-[inset_0_0_0_1px_var(--neutral-8)] [&_svg]:size-5">
                  {rowIcon('source', p.name)}
                </a>
              ))}
            </div>
          </div>

          <label className="flex flex-col">
            <span className="flex items-center justify-between text-sm text-fg-3">
              Words to go with it
              <button type="button" onClick={() => void postCopy.copy(post)} className={`hit press flex items-center gap-1.5 text-sm transition-colors ${postCopy.done ? 'text-positive-text' : 'text-fg-2 hover-fine:text-fg-1'}`}>
                <CopyMark done={postCopy.done} className="size-3.5" />
                <span aria-live="polite">{postCopy.done ? 'Copied' : 'Copy'}</span>
              </button>
            </span>
            <textarea value={post} onChange={(e) => setPost(e.target.value)} rows={3} className="mt-2 resize-none rounded-[10px] bg-raised px-3 py-2.5 text-md text-fg-1 shadow-control outline-none focus-visible:shadow-[inset_0_0_0_1px_var(--focus),0_0_0_3px_oklch(from_var(--focus)_l_c_h/0.18)] [@media(pointer:coarse)]:text-[16px]" />
          </label>

          {card.url && (
            <div className="flex items-center gap-2 rounded-[10px] bg-[var(--neutral-2)] py-1.5 pr-1.5 pl-3 shadow-[inset_0_0_0_1px_var(--neutral-5)]">
              <span className="min-w-0 flex-1 truncate font-mono text-sm text-fg-2">{card.url.replace(/^https?:\/\//, '')}</span>
              <a href={card.url} target="_blank" rel="noopener" aria-label="Open the card’s page" title="Open" className="hit press flex size-7 items-center justify-center rounded-[7px] text-fg-3 hover-fine:bg-hover hover-fine:text-fg-1"><Eye className="size-4" /></a>
              <CopyButton size="sm" text={card.url} label="Copy link" />
            </div>
          )}
          <button type="button" onClick={() => void altCopy.copy(card.alt)} className={`hit press flex items-center gap-1.5 self-start text-sm transition-colors ${altCopy.done ? 'text-positive-text' : 'text-fg-3 hover-fine:text-fg-1'}`}>
            <CopyMark done={altCopy.done} className="size-3.5" />
            <span aria-live="polite" className="underline decoration-[var(--neutral-6)] underline-offset-2">{altCopy.done ? 'Copied' : 'Copy a description for people who can’t see it'}</span>
          </button>
          {err && (
            <p role="alert" className="text-sm text-danger-text">
              {err}{' '}
              {!here && <button type="button" className="underline underline-offset-2" onClick={() => retry((x) => x + 1)}>Try again</button>}
            </p>
          )}
        </div>
      </div>
    </Dialog>
  )
}
