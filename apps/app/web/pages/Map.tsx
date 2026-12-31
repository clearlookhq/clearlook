import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useMemo, useState } from 'react'
import { ArrowLeft, Check, Minus } from 'lucide-react'
import { Button } from '@platform/ui/components/primitives'
import type { Filter } from '@platform/query'
import { PRESETS, presetLabel, rangeFor, previous, type Preset } from '../lib/dates'
import { DateRange } from '../components/DateRange'
import { useQuery, useResource, type Project } from '../lib/api'
import { useLive } from '../lib/live'
import { setParams, useLocation } from '../lib/router'
import { countryName, flag } from '../lib/geo'
import { Globe3D, short, type CityRow, type GlobeRow, type RegionRow } from '../components/Globe3D'
import { ErrorNote } from '../components/ErrorNote'
import { Card } from '../components/Card'
import { CountUp } from '../components/CountUp'
import { PillSelect, TextTabs } from '@platform/ui/components/product'

/* ─────────────────────────────────────────────────────────
 * MAP (after the reference film, in Clearlook's colours)
 *   top     a range pill and a country pill, each opening a plain
 *           list; the answer: "5.26K visitors worldwide · 16
 *           countries"
 *   globe   Globe3D, full width; picking a country flies down to it
 *           and blocks rise; the bottom fades into the page
 *   cards   float over the fade, two by two:
 *             Visitors     the day against the daily average, a bar
 *                          per day; visits, pageviews and bounce
 *                          with a ring and the change
 *             This week    days above the 30-day average
 *             Bounce rate  where it sits on a green to red scale
 *             By country   (by city inside a country) the top three
 *                          in colour with a dot grid, K or %
 * ───────────────────────────────────────────────────────── */

const EASE = [0.32, 0.72, 0, 1] as const
type BRow = { key: string; visitors: number | string }
type Ov = { visitors: number; visits: number; pageviews: number; bounce_rate: number }
type Pt = { t: string; value: number | string }

const HUES = ['oklch(0.62 0.16 250)', 'oklch(0.72 0.15 70)', 'oklch(0.62 0.2 0)']

export function MapPage({ project }: { project: Project }) {
  const { search } = useLocation()
  const qs = new URLSearchParams(search)
  // the same ranges as Web; "Last 30 minutes" is the live view (the last 5 minutes, refreshed)
  const preset = (PRESETS.find((r) => r.id === qs.get('range'))?.id ?? '30d') as Preset
  const live = preset === '30m'
  const picked = qs.get('country')
  const region = picked ? qs.get('region') : null
  const range = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const filters: Filter[] = [...(picked ? [{ dimension: 'country_code' as const, op: 'is' as const, value: picked }] : []), ...(region ? [{ dimension: 'region_code' as const, op: 'is' as const, value: region }] : [])]
  // inside a country: its states and cities, and where each city is
  const inCountry: Filter[] = picked ? [{ dimension: 'country_code', op: 'is', value: picked }] : []
  const regionQ = useQuery<BRow[][]>(picked && !live ? project.id : null, { kind: 'web_breakdown', range, dimension: 'region_code', filters: inCountry, limit: 100 })
  const cityQ = useQuery<BRow[][]>(picked && !live ? project.id : null, { kind: 'web_breakdown', range, dimension: 'city', filters: inCountry, limit: 200 })
  const placesQ = useResource<{ places: { region: string; city: string; lat: number; lon: number }[] }>(picked ? `/api/projects/${project.id}/geo/places?country=${picked}` : null)
  const regions: RegionRow[] = useMemo(() => (regionQ.data?.[0] ?? []).filter((r) => r.key).map((r) => ({ name: String(r.key), visitors: Number(r.visitors) })), [regionQ.data])
  const cities: CityRow[] = useMemo(() => {
    const at = new Map((placesQ.data?.places ?? []).map((p) => [p.city.toLowerCase(), p]))
    return (cityQ.data?.[0] ?? [])
      .filter((r) => r.key)
      .map((r) => {
        const p = at.get(String(r.key).toLowerCase())
        return { name: String(r.key), region: p?.region ?? '', visitors: Number(r.visitors), lat: p?.lat ?? 0, lon: p?.lon ?? 0 }
      })
  }, [cityQ.data, placesQ.data])
  const pickRegion = (r: string | null) => setParams({ region: r })

  const hist = useQuery<BRow[][]>(live ? null : project.id, { kind: 'web_breakdown', range, dimension: 'country_code', limit: 200 })
  const now = useLive(live ? project.id : null)
  const rows: GlobeRow[] = useMemo(() => {
    const src = live ? (now.data?.[3] ?? []) : (hist.data?.[0] ?? [])
    return src.map((r) => ({ code: String(r.key), visitors: Number(r.visitors) })).filter((r) => /^[A-Z]{2}$/.test(r.code))
  }, [live, now.data, hist.data])
  const total = picked ? (rows.find((r) => r.code === picked)?.visitors ?? 0) : rows.reduce((s, r) => s + r.visitors, 0)
  const pick = (c: string | null) => setParams({ country: c, region: null })
  const rangeLabel = live ? 'Right now' : presetLabel(preset)
  // Esc steps back one level: a state, then the country, then the world
  useEffect(() => {
    if (!picked) return
    const k = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || (e.target as HTMLElement)?.closest?.('input, textarea, [role=dialog], [role=listbox], [role=menu]')) return
      if (region) pickRegion(null)
      else pick(null)
    }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [picked, region])

  return (
    <div className="relative pb-24">
      <header className="relative z-20 mx-auto flex w-full max-w-[1100px] flex-wrap items-center gap-2 px-4 pt-6 sm:px-8">
        <DateRange tz={project.timezone} value={preset} onChange={(v) => setParams({ range: v === '30d' ? null : v })} options={PRESETS} />
        <PillSelect
          label="Country"
          value={picked ?? 'all'}
          options={[{ id: 'all', label: 'All countries' }, ...rows.slice(0, 60).map((r) => ({ id: r.code, label: `${flag(r.code)}  ${countryName(r.code)}` }))]}
          onChange={(v) => pick(v === 'all' ? null : v)}
        />
        {/* the way out of the close-up: one level up (Esc does the same) */}
        <span className="flex-1" />
        <AnimatePresence initial={false}>
          {picked && (
            <motion.span key="back" initial={{ opacity: 0, x: 4 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0, x: 4 }} transition={{ duration: 0.18, ease: EASE }}>
              <Button size="sm" leading={<ArrowLeft />} onClick={() => (region ? pickRegion(null) : pick(null))}>
                {region ? countryName(picked) : 'All countries'}
              </Button>
            </motion.span>
          )}
        </AnimatePresence>
      </header>
      <div className="pointer-events-none relative z-10 mx-auto w-full max-w-[1100px] px-4 pt-6 sm:px-8">
        <p className="text-[34px] leading-[40px] font-semibold tracking-[-0.02em] text-fg-1">
          <CountUp value={region ? (regions.find((r) => r.name === region)?.visitors ?? 0) : total} format={short} />
        </p>
        <p className="text-md text-fg-3">
          {live ? 'visitors right now' : region ? `visitors from ${region}, ${countryName(picked!)}` : picked ? `visitors from ${countryName(picked)}` : 'visitors worldwide'} ·{' '}
          {picked ? (regions.length ? `${regions.length} ${regions.length === 1 ? 'state or region' : 'states and regions'}` : rangeLabel.toLowerCase()) : `${rows.length} ${rows.length === 1 ? 'country' : 'countries'}`}
        </p>
      </div>
      {(hist.error ?? now.error) && (
        <div className="relative z-10 mx-auto max-w-[1100px] px-4 sm:px-8">
          <ErrorNote error={(hist.error ?? now.error)!} />
        </div>
      )}

      {/* the globe sits behind; the bottom fades into the page under the cards */}
      <div className="relative -mt-[90px]">
        <Globe3D rows={rows} selected={picked} onSelect={pick} regions={regions} cities={cities} region={region} onRegion={pickRegion} height={picked ? 640 : 600} />
        <div className="pointer-events-none absolute inset-x-0 bottom-0 h-[220px] bg-[linear-gradient(to_bottom,transparent,var(--raised)_80%)]" />
      </div>

      <div className="relative z-10 mx-auto -mt-[150px] grid w-full max-w-[1100px] gap-4 px-4 sm:px-8 md:grid-cols-2">
        <div className="md:row-span-2">
          <PlacesCard project={project} picked={picked} region={region} live={live} preset={preset} onPick={pick} onRegion={pickRegion} />
        </div>
        {picked ? (
          <div className="md:row-span-2">
            <PlaceCard project={project} filters={filters} preset={preset} title={region ? `${region}, ${countryName(picked)}` : countryName(picked)} lead={region ? '' : flag(picked)} />
          </div>
        ) : (
          <>
            <VisitorsCard project={project} filters={filters} />
            <WeekCard project={project} filters={filters} />
          </>
        )}
      </div>
    </div>
  )
}

/* ── Visitors: the day against the average, a bar per day, three rings ── */

function Ring({ value, hue }: { value: number; hue: string }) {
  const r = 9
  const c = 2 * Math.PI * r
  return (
    <svg viewBox="0 0 24 24" className="size-6 -rotate-90" aria-hidden>
      <circle cx="12" cy="12" r={r} fill="none" stroke="var(--neutral-5)" strokeWidth="2.5" />
      <motion.circle
        cx="12"
        cy="12"
        r={r}
        fill="none"
        stroke={hue}
        strokeWidth="2.5"
        strokeLinecap="round"
        strokeDasharray={c}
        initial={{ strokeDashoffset: c }}
        animate={{ strokeDashoffset: c * (1 - Math.max(0.04, Math.min(1, value))) }}
        transition={{ duration: 0.9, ease: EASE }}
      />
    </svg>
  )
}

function VisitorsCard({ project, filters }: { project: Project; filters: Filter[] }) {
  const week = useMemo(() => rangeFor('7d', project.timezone), [project.timezone])
  const series = useQuery<Pt[][]>(project.id, { kind: 'web_series', range: week, metric: 'visitors', interval: 'day', filters })
  const ov = useQuery<Ov[][]>(project.id, { kind: 'web_overview', range: week, compare: previous(week), filters })
  const pts = (series.data?.[0] ?? []).map((p) => Number(p.value))
  const today = pts[pts.length - 1] ?? 0
  const avg = pts.length > 1 ? pts.slice(0, -1).reduce((a, b) => a + b, 0) / (pts.length - 1) : 0
  const top = Math.max(1, ...pts)
  const cur = ov.data?.[0]?.[0]
  const old = ov.data?.[1]?.[0]
  const change = (k: keyof Ov) => (cur && old && Number(old[k]) >= 1 ? Math.round(((Number(cur[k]) - Number(old[k])) / Number(old[k])) * 100) : null)
  const diff = Math.round(today - avg)
  return (
    <Card label="Visitors" title="Visitors">
      <div className="p-4">
        <div className="flex items-end justify-between gap-4">
          <div>
            <p className="text-[28px] leading-8 font-semibold tracking-[-0.02em] text-fg-1">
              <CountUp value={today} format={short} />
            </p>
            <p className="text-sm text-fg-3">{pts.length > 1 ? `${Math.abs(diff).toLocaleString()} ${diff >= 0 ? 'over' : 'under'} the daily average today` : 'today'}</p>
          </div>
          <div className="relative flex h-12 items-end gap-1.5">
            {avg > 0 && <span className="absolute inset-x-0 border-t border-dashed border-[oklch(0.62_0.16_250/0.5)]" style={{ bottom: `${(avg / top) * 100}%` }} />}
            {pts.map((v, i) => (
              <motion.span
                key={i}
                initial={{ height: 0 }}
                animate={{ height: `${Math.max(8, (v / top) * 100)}%` }}
                transition={{ duration: 0.6, ease: EASE, delay: i * 0.04 }}
                className="w-3.5 rounded-full"
                style={{ background: i === pts.length - 1 ? 'oklch(0.62 0.16 250)' : 'oklch(0.62 0.16 250 / 0.25)' }}
              />
            ))}
          </div>
        </div>
        <div className="mt-4 grid grid-cols-3 gap-2">
          {(
            [
              ['Visits', 'visits', HUES[0]],
              ['Pageviews', 'pageviews', 'oklch(0.6 0.17 290)'],
              ['Bounce rate', 'bounce_rate', 'oklch(0.6 0.2 25)'],
            ] as const
          ).map(([label, k, hue]) => {
            const ch = change(k)
            const value = k === 'bounce_rate' ? Number(cur?.bounce_rate ?? 0) / 100 : cur && old ? Number(cur[k]) / Math.max(Number(cur[k]), Number(old[k]) || 1) : 0
            return (
              <div key={k} className="rounded-[12px] bg-[var(--neutral-2)] p-3">
                <Ring value={value} hue={hue} />
                <p className="mt-3 text-md font-medium text-fg-1">{label}</p>
                <p className="tabular text-sm text-fg-3">
                  {k === 'bounce_rate' ? `${Number(cur?.bounce_rate ?? 0).toFixed(1)}%` : Number(cur?.[k] ?? 0).toLocaleString()}
                  {ch !== null && (
                    <span className="text-fg-4">
                      {' '}
                      · {ch >= 0 ? '+' : ''}
                      {ch}%
                    </span>
                  )}
                </p>
              </div>
            )
          })}
        </div>
      </div>
    </Card>
  )
}

/* ── This week: days above the 30-day average ── */

function WeekCard({ project, filters }: { project: Project; filters: Filter[] }) {
  const month = useMemo(() => rangeFor('30d', project.timezone), [project.timezone])
  const s = useQuery<Pt[][]>(project.id, { kind: 'web_series', range: month, metric: 'visitors', interval: 'day', filters })
  const all = (s.data?.[0] ?? []).map((p) => ({ t: p.t, v: Number(p.value) }))
  const avg = all.length ? all.reduce((a, b) => a + b.v, 0) / all.length : 0
  const days = all.slice(-7)
  const top = Math.max(1, ...days.map((d) => d.v), avg)
  const above = days.filter((d) => d.v >= avg).length
  return (
    <Card label="This week" title="This week">
      <div className="p-4">
        <p className="tabular text-[28px] leading-8 font-semibold tracking-[-0.02em] text-fg-1">
          {above} of {days.length || 7}
        </p>
        <p className="text-sm text-fg-3">days above the 30-day average</p>
        <div className="relative mt-4 flex items-end justify-between px-2">
          <span className="absolute inset-x-0 border-t border-dashed border-[var(--neutral-7)]" style={{ bottom: `${48 + (avg / top) * 56}px` }} />
          {days.map((d, i) => {
            const ok = d.v >= avg
            return (
              <div key={d.t} className="relative flex flex-col items-center gap-2">
                <div className="flex h-14 w-3.5 items-end rounded-full bg-[var(--neutral-3)]">
                  <motion.span
                    initial={{ height: 0 }}
                    animate={{ height: `${Math.max(14, (d.v / top) * 100)}%` }}
                    transition={{ duration: 0.6, ease: EASE, delay: i * 0.05 }}
                    className="w-full rounded-full"
                    style={{ background: ok ? 'oklch(0.74 0.15 160)' : 'oklch(0.78 0.14 75)' }}
                  />
                </div>
                <span className={`flex size-4 items-center justify-center rounded-full ${ok ? 'bg-[oklch(0.74_0.15_160)] text-white' : 'text-fg-4 shadow-[inset_0_0_0_1.5px_var(--neutral-7)]'}`}>
                  {ok ? <Check className="size-2.5" strokeWidth={3} /> : <Minus className="size-2.5" strokeWidth={3} />}
                </span>
                <span className="text-xs text-fg-3">{new Date(d.t).toLocaleDateString(undefined, { weekday: 'narrow' })}</span>
              </div>
            )
          })}
        </div>
      </div>
    </Card>
  )
}

/* ── Places: every country (or, inside one, its regions and cities) with its share ── */

type PRow = { key: string; visitors: number | string; visits?: number | string; events?: number | string }

function PlacesCard({
  project,
  picked,
  region,
  live,
  preset,
  onPick,
  onRegion,
}: {
  project: Project
  picked: string | null
  region: string | null
  live: boolean
  preset: Preset
  onPick: (c: string | null) => void
  onRegion: (r: string | null) => void
}) {
  // the level follows the map: countries, a country's states (or cities), a state's cities
  const [inside, setInside] = useState<'region_code' | 'city'>('region_code')
  useEffect(() => setInside('region_code'), [picked])
  const dim = !picked ? 'country_code' : region ? 'city' : inside
  const r = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const f: Filter[] = [...(picked && dim !== 'country_code' ? [{ dimension: 'country_code' as const, op: 'is' as const, value: picked }] : []), ...(region ? [{ dimension: 'region_code' as const, op: 'is' as const, value: region }] : [])]
  const q = useQuery<PRow[][]>(live && dim === 'country_code' ? null : project.id, { kind: 'web_breakdown', range: r, dimension: dim, filters: f, limit: 100 })
  const now = useLive(live && dim === 'country_code' ? project.id : null)
  // only one of the two is asked: the live feed for countries right now, else the range
  const src = live && dim === 'country_code' ? now : q
  const rows = (live && dim === 'country_code' ? (now.data?.[3] ?? []) : (q.data?.[0] ?? [])).filter((x) => x.key) as PRow[]
  const total = Math.max(
    1,
    rows.reduce((a, b) => a + Number(b.visitors), 0),
  )
  const top = Math.max(1, ...rows.map((x) => Number(x.visitors)))
  const crumbs = [
    { label: 'All countries', go: picked ? () => onPick(null) : undefined },
    ...(picked ? [{ label: countryName(picked), go: region ? () => onRegion(null) : undefined }] : []),
    ...(region ? [{ label: region, go: undefined }] : []),
  ]
  const noun = dim === 'country_code' ? 'Country' : dim === 'region_code' ? 'State or region' : 'City'
  return (
    <Card
      label="Places"
      title={
        <span className="flex min-w-0 items-center gap-1">
          {crumbs.map((c, i) => (
            <span key={i} className="flex min-w-0 items-center gap-1">
              {i > 0 && <span className="text-fg-4">/</span>}
              {c.go ? (
                <button onClick={c.go} className="truncate text-fg-3 transition-colors duration-150 hover-fine:text-fg-1">
                  {c.label}
                </button>
              ) : (
                <span className="truncate text-fg-1">{c.label}</span>
              )}
            </span>
          ))}
        </span>
      }
      action={
        picked && !region && !live ? (
          <TextTabs
            value={inside}
            onChange={(v) => setInside(v as typeof inside)}
            items={[
              { id: 'region_code', label: 'States' },
              { id: 'city', label: 'Cities' },
            ]}
          />
        ) : undefined
      }
    >
      <div className="grid grid-cols-[minmax(0,1fr)_72px_64px] gap-3 border-b border-[var(--neutral-5)] px-3.5 py-2 text-xs text-fg-4">
        <span>{noun}</span>
        <span className="text-right">Visitors</span>
        <span className="text-right">Share</span>
      </div>
      <ul className="max-h-[520px] overflow-y-auto">
        {!rows.length && (
          <li className="px-3.5 py-4 text-sm text-pretty text-fg-3">
            {src.error ? (
              <span className="flex flex-wrap items-center gap-x-2">
                <span className="text-danger-text">Places could not load. {src.error.message}</span>
                <button onClick={() => location.reload()} className="text-fg-1 underline underline-offset-2">
                  Try again
                </button>
              </span>
            ) : src.loading && !src.data ? (
              'Loading'
            ) : dim === 'country_code' ? (
              live ? (
                'No one is on the site right now.'
              ) : (
                'No visitors in this range.'
              )
            ) : (
              'No states or cities yet. They show for visits after the server has its city file.'
            )}
          </li>
        )}
        {rows.map((x, i) => {
          const v = Number(x.visitors)
          const on = (dim === 'country_code' && picked === x.key) || (dim === 'region_code' && region === x.key)
          const act = dim === 'country_code' ? () => onPick(on ? null : x.key) : dim === 'region_code' ? () => onRegion(on ? null : x.key) : undefined
          const Row = act ? 'button' : 'div'
          return (
            <li key={x.key} className="border-b border-[var(--neutral-5)] last:border-0">
              <Row
                {...(act ? { onClick: act, 'aria-pressed': on } : {})}
                className={`group relative isolate grid h-11 w-full grid-cols-[minmax(0,1fr)_72px_64px] items-center gap-3 px-3.5 text-left transition-colors duration-150 ${on ? 'bg-accent-soft' : act ? 'hover-fine:bg-surface' : ''}`}
              >
                <span aria-hidden className="pointer-events-none absolute inset-[5px] -z-10">
                  <motion.span
                    className="block h-full rounded-[5px]"
                    style={{ backgroundColor: on ? 'var(--neutral-4)' : 'var(--neutral-3)' }}
                    initial={{ width: 0 }}
                    animate={{ width: `${(100 * v) / top}%` }}
                    transition={{ duration: 0.5, ease: EASE, delay: Math.min(i, 12) * 0.02 }}
                  />
                </span>
                <span className="flex min-w-0 items-center gap-2.5 text-md text-fg-1">
                  {dim === 'country_code' && <span className="text-[16px] leading-none">{flag(x.key)}</span>}
                  <span className="truncate">{dim === 'country_code' ? countryName(x.key) : x.key}</span>
                </span>
                <span className="tabular text-right text-md text-fg-1">{v.toLocaleString()}</span>
                <span className="tabular text-right text-sm text-fg-3">{((100 * v) / total).toFixed(1)}%</span>
              </Row>
            </li>
          )
        })}
      </ul>
    </Card>
  )
}

/* ── the picked place: its numbers against the period before, and what its visitors did ── */

function PlaceCard({ project, filters, preset, title, lead }: { project: Project; filters: Filter[]; preset: Preset; title: string; lead: string }) {
  const r = useMemo(() => rangeFor(preset, project.timezone), [preset, project.timezone])
  const ov = useQuery<(Ov & { visit_duration: number })[][]>(project.id, { kind: 'web_overview', range: r, compare: previous(r), filters })
  const pages = useQuery<PRow[][]>(project.id, { kind: 'web_breakdown', range: r, dimension: 'pathname', filters, limit: 5 })
  const sources = useQuery<PRow[][]>(project.id, { kind: 'web_breakdown', range: r, dimension: 'channel', filters, limit: 5 })
  const devices = useQuery<PRow[][]>(project.id, { kind: 'web_breakdown', range: r, dimension: 'device_type', filters, limit: 3 })
  const cur = ov.data?.[0]?.[0]
  const old = ov.data?.[1]?.[0]
  const stats: { label: string; v: number; o?: number; fmt: (n: number) => string; better: 'up' | 'down' }[] = [
    { label: 'Visitors', v: Number(cur?.visitors ?? 0), o: old?.visitors, fmt: (n) => n.toLocaleString(), better: 'up' },
    { label: 'Pageviews', v: Number(cur?.pageviews ?? 0), o: old?.pageviews, fmt: (n) => n.toLocaleString(), better: 'up' },
    { label: 'Bounce rate', v: Number(cur?.bounce_rate ?? 0), o: old?.bounce_rate, fmt: (n) => `${n.toFixed(1)}%`, better: 'down' },
    { label: 'Visit time', v: Number(cur?.visit_duration ?? 0), o: old?.visit_duration, fmt: (n) => (n >= 60 ? `${Math.floor(n / 60)}m ${Math.round(n % 60)}s` : `${Math.round(n)}s`), better: 'up' },
  ]
  const list = (title: string, rows: PRow[], name: (k: string) => string) => (
    <div className="min-w-0">
      <p className="mb-1.5 text-xs text-fg-4">{title}</p>
      {!rows.length && <p className="text-sm text-fg-4">None yet</p>}
      {rows.map((x) => (
        <p key={x.key} className="flex items-center justify-between gap-3 py-1 text-sm">
          <span className="truncate text-fg-2">{name(x.key)}</span>
          <span className="tabular text-fg-3">{Number(x.visitors).toLocaleString()}</span>
        </p>
      ))}
    </div>
  )
  return (
    <Card
      label="Place"
      title={
        <span className="flex items-center gap-2">
          {lead && <span className="text-[15px] leading-none">{lead}</span>}
          {title}
        </span>
      }
    >
      <div className="grid grid-cols-2 gap-px bg-[var(--neutral-5)] sm:grid-cols-4">
        {stats.map((x) => {
          const ch = x.o != null && Number(x.o) >= 1 ? ((x.v - Number(x.o)) / Number(x.o)) * 100 : null
          const good = ch === null || Math.abs(ch) < 0.5 ? null : x.better === 'up' ? ch > 0 : ch < 0
          return (
            <div key={x.label} className="bg-panel px-3.5 py-3">
              <p className="text-xs text-fg-4">{x.label}</p>
              <p className="mt-0.5 text-lg font-medium text-fg-1">{cur ? <CountUp value={x.v} format={x.fmt} /> : '·'}</p>
              <p className="h-5">
                {ch !== null && (
                  <span className={`tabular rounded-[5px] px-1.5 py-px text-xs font-medium ${good === null ? 'bg-forecast-soft text-forecast-text' : good ? 'bg-positive-soft text-positive-text' : 'bg-danger-soft text-danger-text'}`}>
                    {ch >= 0 ? '+' : ''}
                    {Math.round(ch)}%
                  </span>
                )}
              </p>
            </div>
          )
        })}
      </div>
      <div className="grid gap-4 border-t border-[var(--neutral-5)] p-3.5 sm:grid-cols-3">
        {list('Top pages', (pages.data?.[0] ?? []) as PRow[], (k) => k)}
        {list('Sources', (sources.data?.[0] ?? []) as PRow[], (k) => k)}
        {list('Devices', (devices.data?.[0] ?? []) as PRow[], (k) => k.charAt(0).toUpperCase() + k.slice(1))}
      </div>
    </Card>
  )
}
