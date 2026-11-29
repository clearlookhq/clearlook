/* ─────────────────────────────────────────────────────────
 * SUBSCRIPTIONS (PRD 10.11)
 * A dashboard or an insight sent on a schedule: daily, weekly or
 * monthly at an hour in the project timezone, to email addresses
 * or a Slack incoming webhook. Each send is a PNG snapshot with
 * the numbers also written out as text, and a link back.
 *
 *   scheduler   every minute (worker role): due rows move their
 *               next_run_at on and become jobs on the `reports` queue
 *   sender      builds the report, sends it; 3 tries with backoff,
 *               then last_error is kept and shown to the owner
 * ───────────────────────────────────────────────────────── */
import { Hono } from 'hono'
import { Queue, Worker } from 'bullmq'
import { randomBytes } from 'node:crypto'
import { Resvg } from '@resvg/resvg-js'
import nodemailer from 'nodemailer'
import { compile, headline, rangeFor, savedSpec, savedSpecFor, type Headline, type InsightKind, type Preset, type Range } from '@platform/query'
import { clickhouse, postgres, queueConnection } from './db.ts'
import { config } from './config.ts'
import { getObject, putObject } from './storage.ts'

export const subscriptions = new Hono()

const REPORTS = 'reports'
let queue: Queue | null = null
const reportQueue = () => (queue ??= new Queue(REPORTS, { connection: queueConnection() }))

type Sub = {
  id: number
  project_id: number
  target_type: 'dashboard' | 'insight'
  target_id: number
  frequency: 'daily' | 'weekly' | 'monthly'
  hour: number
  weekday: number
  day_of_month: number
  channel: 'email' | 'slack'
  recipients: string[]
  webhook_url: string | null
  next_run_at: Date
  last_sent_at: Date | null
  last_error: string | null
  failures: number
}

/* ── when ─────────────────────────────────────────────── */

/** the zone's offset from UTC at an instant, in ms */
function offset(d: Date, tz: string) {
  const p = Object.fromEntries(
    new Intl.DateTimeFormat('en-US', { timeZone: tz, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' })
      .formatToParts(d)
      .map((x) => [x.type, x.value]),
  )
  return Date.UTC(+p.year, +p.month - 1, +p.day, +p.hour, +p.minute, +p.second) - Math.floor(d.getTime() / 1000) * 1000
}

/** the next time after `after` that matches the schedule, in the zone */
export function nextRun(s: Pick<Sub, 'frequency' | 'hour' | 'weekday' | 'day_of_month'>, tz: string, after = new Date()) {
  const local = new Date(after.getTime() + offset(after, tz))
  for (let i = 0; i < 70; i++) {
    const day = new Date(Date.UTC(local.getUTCFullYear(), local.getUTCMonth(), local.getUTCDate() + i))
    const isoDow = ((day.getUTCDay() + 6) % 7) + 1
    if (s.frequency === 'weekly' && isoDow !== s.weekday) continue
    if (s.frequency === 'monthly' && day.getUTCDate() !== s.day_of_month) continue
    const guess = Date.UTC(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate(), s.hour)
    const at = new Date(guess - offset(new Date(guess), tz))
    if (at > after) return at
  }
  throw new Error('no next run found')
}

/* ── the written report (PRD 10.11) ────────────────────────
 * A dashboard as a short report: each insight this period and the
 * period before, then sentences written from those numbers only:
 * a headline, a summary, a takeaway per insight and a key takeaway.
 * Nothing is invented; when nothing moved, it says so.
 * ───────────────────────────────────────────────────────── */

export type ReportItem = { id: number; name: string; kind: InsightKind; now: Headline; before: Headline | null; change: number | null; changeText: string; up: boolean | null }
export type Report = { title: string; dashboard: string; period: { from: string; to: string; label: string }; date: string; summary: string; items: ReportItem[]; takeaways: { title: string; body: string }[]; key: string }

async function run(projectId: number, spec: ReturnType<typeof savedSpecFor>) {
  return Promise.all(
    compile(spec, projectId).map(async (q) => (await clickhouse().query({ query: q.sql, query_params: q.params, format: 'JSONEachRow', clickhouse_settings: { readonly: '2', max_execution_time: 60 } })).json() as Promise<unknown[]>),
  )
}

const PERIOD: Record<string, string> = { today: 'Today', yesterday: 'Yesterday', '7d': 'Last 7 days', '30d': 'Last 30 days', '90d': 'Last 90 days', mtd: 'Month to date', '12mo': 'Last 12 months' }

export async function dashboardReport(projectId: number, dashboardId: number, preset: Preset): Promise<Report> {
  const { tz } = await projectZone(projectId)
  const d = await postgres().query(`SELECT name, layout, timezone FROM dashboards WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [projectId, dashboardId])
  if (!d.rowCount) throw new Error('The dashboard was deleted.')
  const zone = (d.rows[0].timezone as string | null) ?? tz
  const range = rangeFor(preset, zone)
  const len = Date.parse(range.to) - Date.parse(range.from)
  const prev: Range = { from: new Date(Date.parse(range.from) - len).toISOString(), to: range.from, timezone: zone }
  const tiles = (d.rows[0].layout as { type: string; insight_id?: number }[]).filter((t) => t.type === 'insight').slice(0, 12)
  const ins = tiles.length ? await postgres().query(`SELECT * FROM insights WHERE project_id = $1 AND id = ANY($2::bigint[]) AND deleted_at IS NULL`, [projectId, tiles.map((t) => t.insight_id)]) : { rows: [] }
  const byId = new Map(ins.rows.map((r) => [Number(r.id), r]))
  const items: ReportItem[] = []
  for (const t of tiles) {
    const i = byId.get(t.insight_id!)
    if (!i) continue
    // retention needs whole periods to have passed, so it keeps its own (longer) range
    const own = i.kind === 'retention' ? ((i.query_spec.preset as Preset | undefined) ?? '90d') : preset
    const r1 = own === preset ? range : rangeFor(own, zone)
    const l1 = Date.parse(r1.to) - Date.parse(r1.from)
    const r0: Range = own === preset ? prev : { from: new Date(Date.parse(r1.from) - l1).toISOString(), to: r1.from, timezone: zone }
    const [a, b] = await Promise.all([run(projectId, savedSpecFor(i.kind, i.query_spec, r1)), run(projectId, savedSpecFor(i.kind, i.query_spec, r0))])
    const now = headline(i.kind, i.query_spec, a, own)
    const before = headline(i.kind, i.query_spec, b, own)
    let change: number | null = null
    let changeText = 'no earlier data'
    // a rate with nothing to compare against (no data before) has no change
    const emptyBefore = before.unit === 'percent' ? !before.series.some((v) => v > 0) : false
    if (now.unit === 'percent' && !emptyBefore) {
      change = now.n - before.n
      changeText = `${change >= 0 ? '+' : ''}${Math.round(change)} pts`
    } else if (before.n > 0) {
      change = ((now.n - before.n) / before.n) * 100
      changeText = `${change >= 0 ? '+' : ''}${Math.abs(change) < 10 ? change.toFixed(1) : Math.round(change)}%`
    }
    items.push({ id: Number(i.id), name: i.name, kind: i.kind, now, before, change, changeText, up: change === null || Math.abs(change) < 0.5 ? null : change > 0 })
  }

  // the words, from the numbers only
  const movers = items.filter((x) => x.change !== null).sort((x, y) => Math.abs(y.change!) - Math.abs(x.change!))
  const lead = movers[0]
  const steady = !lead || Math.abs(lead.change!) < 2
  const said = (x: ReportItem) => (x.up === null ? `${x.name} held at ${x.now.value}.` : `${x.name} ${x.up ? 'rose to' : 'fell to'} ${x.now.value}, ${x.changeText} on the period before.`)
  const title = steady ? `${d.rows[0].name}: a steady period.` : `${d.rows[0].name}: ${lead.name.toLowerCase()} ${lead.up ? 'up' : 'down'} ${lead.changeText.replace(/^[+-]/, '')}.`
  const summary = items.length ? movers.slice(0, 3).map(said).join(' ') || items.slice(0, 3).map(said).join(' ') : 'This dashboard has no saved insights yet.'
  const takeaways = items.slice(0, 4).map((x) => {
    if (x.kind === 'funnels' && x.now.steps && x.now.steps.length > 1) {
      let worst = 1
      let loss = 0
      for (let k = 1; k < x.now.steps.length; k++) {
        const prevN = x.now.steps[k - 1].n
        const l = prevN ? 100 - (100 * x.now.steps[k].n) / prevN : 0
        if (l > loss) (loss = l), (worst = k)
      }
      return { title: `${x.name}: ${x.now.value} get through.`, body: `${x.now.steps[0].n.toLocaleString('en-US')} started and ${x.now.steps[x.now.steps.length - 1].n.toLocaleString('en-US')} finished. Most are lost before ${x.now.steps[worst].name}: ${Math.round(loss)}% of those at ${x.now.steps[worst - 1].name} stop there.` }
    }
    if (x.kind === 'retention') {
      const s = x.now.series.filter((v) => v > 0)
      return { title: `${x.name}: ${x.now.value} come back.`, body: `${x.now.label[0].toUpperCase()}${x.now.label.slice(1)}.${s.length > 1 ? ` By the last full period it is ${Math.round(s[s.length - 1])}%.` : ''}${x.change !== null ? ` That is ${x.changeText} on the period before.` : ''}` }
    }
    const s = x.now.series
    const peak = s.length ? Math.max(...s) : 0
    const avg = s.length ? s.reduce((p, v) => p + v, 0) / s.length : 0
    return { title: `${x.name}: ${x.now.value}.`, body: `${x.now.label[0].toUpperCase()}${x.now.label.slice(1)}.${s.length > 1 ? ` On a typical day ${Math.round(avg).toLocaleString('en-US')}, at the peak ${Math.round(peak).toLocaleString('en-US')}.` : ''}${x.change !== null ? ` ${x.changeText} on the period before.` : ''}` }
  })
  const fall = movers.find((x) => x.up === false)
  const key = !items.length ? 'Add saved insights to this dashboard to see a report.' : steady ? 'Nothing moved by more than two percent against the period before.' : `${said(lead)}${fall && fall !== lead ? ` Watch ${fall.name.toLowerCase()}: ${fall.changeText}.` : ''}`
  const day = (iso: string) => new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: zone }).format(new Date(iso))
  return {
    title,
    dashboard: d.rows[0].name,
    period: { from: range.from, to: range.to, label: `${PERIOD[preset] ?? 'Custom'}, ${day(range.from)} to ${day(new Date(Date.parse(range.to) - 1).toISOString())}` },
    date: day(new Date().toISOString()),
    summary,
    items,
    takeaways,
    key,
  }
}

subscriptions.get('/api/projects/:id/dashboards/:did/report', async (c) => {
  const p = (c.req.query('range') ?? '7d') as Preset
  try {
    return c.json(await dashboardReport(Number(c.req.param('id')), Number(c.req.param('did')), p))
  } catch (e) {
    return c.json(bad('report_failed', (e as Error).message), 404)
  }
})

/* ── the report ───────────────────────────────────────── */

type Item = { name: string; kind: InsightKind; value: string; label: string; series: number[]; deleted?: boolean }

async function projectZone(projectId: number) {
  const r = await postgres().query(`SELECT timezone, name FROM projects WHERE id = $1`, [projectId])
  return { tz: (r.rows[0]?.timezone as string) ?? 'UTC', project: (r.rows[0]?.name as string) ?? '' }
}

async function answer(projectId: number, kind: InsightKind, def: Record<string, unknown>, tz: string, preset: Preset | null) {
  const compiled = compile(savedSpec(kind, def, tz, preset), projectId)
  const results = await Promise.all(
    compiled.map(async (q) =>
      (await clickhouse().query({ query: q.sql, query_params: q.params, format: 'JSONEachRow', clickhouse_settings: { readonly: '2', max_execution_time: 60 } })).json() as Promise<unknown[]>,
    ),
  )
  return headline(kind, def, results, preset)
}

export async function buildReport(sub: Pick<Sub, 'project_id' | 'target_type' | 'target_id'>) {
  const { tz, project } = await projectZone(sub.project_id)
  const items: Item[] = []
  let title = ''
  let link = ''
  if (sub.target_type === 'dashboard') {
    // a dashboard goes out as its written report, drawn in the same layout as the report page
    const f = await postgres().query(`SELECT filters FROM dashboards WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [sub.project_id, sub.target_id])
    if (!f.rowCount) throw new Error('The dashboard was deleted.')
    const rep = await dashboardReport(sub.project_id, sub.target_id, ((f.rows[0].filters as { preset?: string })?.preset as Preset | undefined) ?? '7d')
    const link2 = `${config.publicUrl}/p/${sub.project_id}/dashboards/${sub.target_id}/report`
    const when2 = new Intl.DateTimeFormat('en-GB', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: tz }).format(new Date())
    const its: Item[] = rep.items.map((x) => ({ name: x.name, kind: x.kind, value: x.now.value, label: `${x.now.label}${x.change === null ? '' : `, ${x.changeText} on the period before`}`, series: x.now.series }))
    return { title: rep.title, project, when: when2, link: link2, items: its, summary: rep.summary, png: renderReportPng(rep) }
  } else {
    const i = await postgres().query(`SELECT * FROM insights WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [sub.project_id, sub.target_id])
    if (!i.rowCount) throw new Error('The insight was deleted.')
    const row = i.rows[0]
    title = row.name
    link = `${config.publicUrl}/p/${sub.project_id}/insights?${row.kind === 'trends' ? '' : `kind=${row.kind}&`}insight=${sub.target_id}`
    items.push({ name: row.name, kind: row.kind, ...(await answer(sub.project_id, row.kind, row.query_spec, tz, null)) })
  }
  const when = new Intl.DateTimeFormat('en-GB', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: tz }).format(new Date())
  return { title, project, when, link, items, summary: '', png: renderPng(title, `${project} · ${when}`, items) }
}

/* the snapshot: one white card per insight, two to a row, drawn as SVG then made a PNG */
const esc = (s: string) => s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!)
function renderPng(title: string, sub: string, items: Item[]) {
  const W = 1200
  const pad = 48
  const gap = 16
  const cw = (W - pad * 2 - gap) / 2
  const ch = 196
  const rows = Math.ceil(items.length / 2)
  const H = 150 + rows * (ch + gap) + pad - gap
  const ink = '#1d2433'
  const soft = '#6b7385'
  const faint = '#9aa1b0'
  const accent = '#2f6fe4'
  const cards = items
    .map((it, i) => {
      const x = pad + (i % 2) * (cw + gap)
      const y = 150 + Math.floor(i / 2) * (ch + gap)
      let chart = ''
      const s = it.series
      if (!it.deleted && s.length > 1) {
        const cx = x + 24
        const cy = y + 118
        const w = cw - 48
        const h = 54
        if (it.kind === 'funnels') {
          const max = Math.max(...s, 1)
          const bw = (w - (s.length - 1) * 8) / s.length
          chart = s.map((v, k) => `<rect x="${cx + k * (bw + 8)}" y="${cy + h - (h * v) / max}" width="${bw}" height="${Math.max(2, (h * v) / max)}" rx="4" fill="${accent}" opacity="${1 - k * 0.12}"/>`).join('')
        } else {
          const max = Math.max(...s, 1)
          const pts = s.map((v, k) => `${(cx + (w * k) / (s.length - 1)).toFixed(1)},${(cy + h - (h * v) / max).toFixed(1)}`)
          chart = `<polygon points="${cx},${cy + h} ${pts.join(' ')} ${cx + w},${cy + h}" fill="${accent}" opacity="0.08"/><polyline points="${pts.join(' ')}" fill="none" stroke="${accent}" stroke-width="2.5" stroke-linejoin="round" stroke-linecap="round"/>`
        }
      }
      return `<g>
        <rect x="${x}" y="${y}" width="${cw}" height="${ch}" rx="14" fill="#ffffff" stroke="#e3e6ec"/>
        <text x="${x + 24}" y="${y + 36}" font-size="17" font-weight="600" fill="${ink}">${esc(it.name)}</text>
        <text x="${x + 24}" y="${y + 80}" font-size="34" font-weight="600" fill="${ink}">${esc(it.value)}</text>
        <text x="${x + 24}" y="${y + 104}" font-size="14" fill="${it.deleted ? '#c2410c' : soft}">${esc(it.label.length > 64 ? `${it.label.slice(0, 62)}…` : it.label)}</text>
        ${chart}
      </g>`
    })
    .join('')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" font-family="Figtree, Inter, Helvetica, Arial, sans-serif">
    <rect width="${W}" height="${H}" fill="#f3f4f7"/>
    <text x="${pad}" y="78" font-size="30" font-weight="600" fill="${ink}">${esc(title)}</text>
    <text x="${pad}" y="110" font-size="16" fill="${faint}">${esc(sub)}</text>
    ${cards}
  </svg>`
  return new Resvg(svg, { fitTo: { mode: 'width', value: W }, font: { loadSystemFonts: true, defaultFontFamily: 'Helvetica' } }).render().asPng()
}

/* the report snapshot: the report page's layout as a picture */
function wrap(text: string, max: number) {
  const out: string[] = []
  let line = ''
  for (const w of text.split(/\s+/)) {
    if ((line + ' ' + w).trim().length > max) (out.push(line.trim()), (line = w))
    else line += ' ' + w
  }
  if (line.trim()) out.push(line.trim())
  return out
}
function renderReportPng(rep: Report) {
  // the report page as a picture: no frame, the date and period on one line, stats on our grey band of white cards
  const W = 1200
  const P = 72
  const ink = '#1d2433'
  const soft = '#5b6372'
  const faint = '#8a91a0'
  const line = '#e3e6ec'
  const band = '#eef0f4'
  const title = wrap(rep.title, 50)
  const summary = wrap(rep.summary, 96)
  const parts: string[] = []
  let y = 64
  const pill = rep.date.length * 7.6 + 18
  parts.push(`<rect x="${P}" y="${y}" width="${pill}" height="26" rx="6" fill="${band}"/><text x="${P + 9}" y="${y + 18}" font-size="13" fill="${soft}">${esc(rep.date)}</text><text x="${P + pill + 12}" y="${y + 18}" font-size="14" fill="${faint}">${esc(rep.period.label)}</text>`)
  y += 26 + 52
  title.forEach((t, i) => parts.push(`<text x="${P}" y="${y + i * 42}" font-size="34" font-weight="600" fill="${ink}">${esc(t)}</text>`))
  y += (title.length - 1) * 42 + 36
  summary.forEach((t, i) => parts.push(`<text x="${P}" y="${y + i * 28}" font-size="18" fill="${soft}">${esc(t)}</text>`))
  y += (summary.length - 1) * 28 + 40
  const stats = rep.items.slice(0, 3)
  const cw = W - P * 2
  const change = (x: ReportItem) => (x.change === null ? 'No earlier data' : x.up === null ? 'Same as the period before' : `${x.changeText} vs the period before`)
  const col = (x: ReportItem) => (x.up === null ? faint : x.up ? '#1f8a4c' : '#c43d3d')
  if (stats.length) {
    const g = 3
    const sw = (cw - 6 - g * (stats.length - 1)) / stats.length
    parts.push(`<rect x="${P}" y="${y}" width="${cw}" height="132" rx="12" fill="${band}"/>`)
    stats.forEach((x, i) => {
      const sx = P + 3 + i * (sw + g)
      parts.push(`<rect x="${sx}" y="${y + 3}" width="${sw}" height="126" rx="9" fill="#fff" stroke="${line}"/>`)
      parts.push(`<text x="${sx + 18}" y="${y + 32}" font-size="14" fill="${faint}">${esc(x.name.length > 34 ? x.name.slice(0, 33) + '…' : x.name)}</text>`)
      parts.push(`<text x="${sx + 18}" y="${y + 76}" font-size="32" font-weight="500" fill="${ink}">${esc(x.now.value)}</text>`)
      parts.push(`<text x="${sx + 18}" y="${y + 108}" font-size="14" fill="${col(x)}">${esc(change(x))}</text>`)
    })
    y += 132 + 48
  }
  parts.push(`<text x="${P}" y="${y}" font-size="16" fill="${ink}">Every insight</text>`)
  y += 16
  const rowsH = 44 + rep.items.length * 50
  parts.push(`<rect x="${P}" y="${y}" width="${cw}" height="${rowsH + 3}" rx="12" fill="${band}"/><rect x="${P + 3}" y="${y + 44}" width="${cw - 6}" height="${rowsH - 44}" rx="8" fill="#fff" stroke="${line}"/>`)
  parts.push(`<text x="${P + 20}" y="${y + 28}" font-size="14" fill="${faint}">Insight</text><text x="${P + cw - 240}" y="${y + 28}" font-size="14" fill="${faint}" text-anchor="end">Now</text><text x="${P + cw - 20}" y="${y + 28}" font-size="14" fill="${faint}" text-anchor="end">Change</text>`)
  rep.items.forEach((x, i) => {
    const ry = y + 44 + i * 50
    if (i) parts.push(`<line x1="${P + 3}" y1="${ry}" x2="${P + cw - 3}" y2="${ry}" stroke="${line}"/>`)
    parts.push(`<text x="${P + 20}" y="${ry + 31}" font-size="15" fill="${ink}">${esc(x.name)}</text><text x="${P + cw - 240}" y="${ry + 31}" font-size="15" fill="${ink}" text-anchor="end">${esc(x.now.value)}</text><text x="${P + cw - 20}" y="${ry + 31}" font-size="15" fill="${col(x)}" text-anchor="end">${esc(x.change === null ? '' : x.up === null ? 'No change' : x.changeText)}</text>`)
  })
  y += rowsH + 52
  parts.push(`<text x="${P}" y="${y}" font-size="16" fill="${ink}">Key takeaway</text>`)
  const key = wrap(rep.key, 92).slice(0, 3)
  key.forEach((t, i) => parts.push(`<text x="${P}" y="${y + 32 + i * 27}" font-size="17" fill="${soft}">${esc(t)}</text>`))
  y += 32 + (key.length - 1) * 27 + 56
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${W}" height="${y}" viewBox="0 0 ${W} ${y}" font-family="Figtree, Inter, Helvetica, Arial, sans-serif">
    <rect width="${W}" height="${y}" fill="#fbfbfc"/>
    ${parts.join('')}
  </svg>`
  return new Resvg(svg, { fitTo: { mode: 'width', value: W }, font: { loadSystemFonts: true, defaultFontFamily: 'Helvetica' } }).render().asPng()
}

/* ── delivery ─────────────────────────────────────────── */

const SLACK_HOOK = /^https:\/\/hooks\.slack\.com\/services\/[A-Za-z0-9/_-]+$/
const EMAIL = /^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/

/** keep the PNG where Slack can fetch it: an unguessable name under /r/ */
async function storeImage(png: Buffer) {
  const token = randomBytes(16).toString('hex')
  await putObject(`reports/${token}.png`, png, 'image/png')
  return `${config.publicUrl}/r/${token}.png`
}

export async function deliver(sub: Sub) {
  const r = await buildReport(sub)
  const lines = r.items.map((i) => `${i.name}: ${i.deleted ? 'insight deleted' : `${i.value}, ${i.label}`}`)
  if (sub.channel === 'email') {
    if (!config.smtpUrl) throw new Error('Email is not set up on this server. Set SMTP_URL (and SMTP_FROM) and try again.')
    const mail = nodemailer.createTransport(config.smtpUrl)
    await mail.sendMail({
      from: config.smtpFrom,
      to: sub.recipients,
      subject: `${r.title}, ${r.when}`,
      text: `${r.title}\n${r.project}, ${r.when}\n\n${r.summary ? `${r.summary}\n\n` : ''}${lines.join('\n')}\n\nOpen it: ${r.link}\n`,
      html: `<div style="font-family:Helvetica,Arial,sans-serif;color:#1d2433;max-width:640px">
        <h2 style="margin:0 0 4px;font-size:20px">${esc(r.title)}</h2>
        <p style="margin:0 0 12px;color:#6b7385">${esc(r.project)}, ${esc(r.when)}</p>
        ${r.summary ? `<p style="margin:0 0 16px;line-height:1.55;color:#3b4252">${esc(r.summary)}</p>` : ''}
        <img src="cid:snapshot" alt="${esc(lines.join('. '))}" width="600" style="width:100%;border-radius:12px"/>
        <ul style="padding-left:18px;line-height:1.6">${lines.map((l) => `<li>${esc(l)}</li>`).join('')}</ul>
        <p><a href="${esc(r.link)}" style="color:#2f6fe4">Open in the app</a></p></div>`,
      attachments: [{ filename: 'snapshot.png', content: r.png, cid: 'snapshot' }],
    })
  } else {
    if (!sub.webhook_url || !SLACK_HOOK.test(sub.webhook_url)) throw new Error('The Slack webhook address is not valid.')
    // Slack fetches images itself, so only a public instance can show the picture
    const publicHost = !/^https?:\/\/(localhost|127\.|\[::1\])/.test(config.publicUrl)
    const image = publicHost ? await storeImage(r.png) : null
    const res = await fetch(sub.webhook_url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        text: `${r.title}: ${lines.join('; ')}`,
        blocks: [
          { type: 'header', text: { type: 'plain_text', text: r.title.slice(0, 150) } },
          { type: 'context', elements: [{ type: 'mrkdwn', text: `${r.project}, ${r.when}` }] },
          ...(image ? [{ type: 'image', image_url: image, alt_text: lines.join('. ').slice(0, 1900) }] : []),
          { type: 'section', text: { type: 'mrkdwn', text: lines.map((l) => `• ${l}`).join('\n').slice(0, 2900) } },
          { type: 'actions', elements: [{ type: 'button', text: { type: 'plain_text', text: 'Open in the app' }, url: r.link }] },
        ],
      }),
      signal: AbortSignal.timeout(15_000),
    })
    if (!res.ok) throw new Error(`Slack answered ${res.status}: ${(await res.text()).slice(0, 200)}`)
  }
  return r
}

/* ── scheduler and sender (worker role) ───────────────── */

async function tick() {
  const pg = await postgres().connect()
  try {
    await pg.query('BEGIN')
    const due = await pg.query(
      `SELECT s.*, p.timezone FROM subscriptions s JOIN projects p ON p.id = s.project_id
        WHERE s.deleted_at IS NULL AND s.next_run_at <= now() ORDER BY s.next_run_at LIMIT 100 FOR UPDATE OF s SKIP LOCKED`,
    )
    for (const s of due.rows) {
      const next = nextRun(s, s.timezone)
      await pg.query(`UPDATE subscriptions SET next_run_at = $2 WHERE id = $1`, [s.id, next])
      // one job per scheduled time, so a restart never sends twice
      await reportQueue().add('send', { id: Number(s.id) }, { jobId: `sub-${s.id}-${new Date(s.next_run_at).getTime()}`, attempts: 3, backoff: { type: 'exponential', delay: 60_000 }, removeOnComplete: 500, removeOnFail: 500 })
    }
    await pg.query('COMMIT')
  } catch (e) {
    await pg.query('ROLLBACK')
    console.error('subscriptions: tick failed', (e as Error).message)
  } finally {
    pg.release()
  }
}

export function startReports() {
  const w = new Worker<{ id: number }>(
    REPORTS,
    async (job) => {
      const r = await postgres().query(`SELECT * FROM subscriptions WHERE id = $1 AND deleted_at IS NULL`, [job.data.id])
      if (!r.rowCount) return
      await deliver(r.rows[0])
      await postgres().query(`UPDATE subscriptions SET last_sent_at = now(), last_error = NULL, failures = 0 WHERE id = $1`, [job.data.id])
    },
    { connection: queueConnection(), concurrency: 2 },
  )
  w.on('failed', async (job, err) => {
    if (!job || job.attemptsMade < (job.opts.attempts ?? 1)) return
    // out of tries: keep the reason where the owner sees it (sign-in, and so owner email, comes later)
    await postgres().query(`UPDATE subscriptions SET last_error = $2, failures = failures + 1 WHERE id = $1`, [job.data.id, err.message.slice(0, 500)])
    console.error(`subscriptions: ${job.data.id} failed 3 times`, err.message)
  })
  const t = setInterval(tick, 60_000)
  tick()
  return () => (clearInterval(t), w.close())
}

/* ── API ──────────────────────────────────────────────── */

const bad = (code: string, message: string, field?: string) => ({ code, message, ...(field ? { field } : {}) })
const out = (s: Record<string, unknown>) => ({ ...s, id: Number(s.id), target_id: Number(s.target_id), project_id: Number(s.project_id), webhook_url: s.webhook_url ? String(s.webhook_url).replace(/\/[^/]{6,}$/, '/…') : null })

subscriptions.get('/api/projects/:id/subscriptions', async (c) => {
  const vals: unknown[] = [Number(c.req.param('id'))]
  let where = 'project_id = $1 AND deleted_at IS NULL'
  const tt = c.req.query('target_type')
  const ti = c.req.query('target_id')
  if (tt && ti) (vals.push(tt, Number(ti)), (where += ' AND target_type = $2 AND target_id = $3'))
  const r = await postgres().query(`SELECT * FROM subscriptions WHERE ${where} ORDER BY created_at`, vals)
  return c.json({ subscriptions: r.rows.map(out), email_ready: !!config.smtpUrl })
})

subscriptions.post('/api/projects/:id/subscriptions', async (c) => {
  const projectId = Number(c.req.param('id'))
  const b = (await c.req.json().catch(() => ({}))) as Partial<Sub>
  if (b.target_type !== 'dashboard' && b.target_type !== 'insight') return c.json(bad('invalid_target', 'Send a dashboard or an insight.'), 400)
  if (!['daily', 'weekly', 'monthly'].includes(String(b.frequency))) return c.json(bad('invalid_frequency', 'Pick daily, weekly or monthly.', 'frequency'), 400)
  const hour = Number(b.hour)
  if (!Number.isInteger(hour) || hour < 0 || hour > 23) return c.json(bad('invalid_hour', 'Pick an hour.', 'hour'), 400)
  const weekday = Number(b.weekday ?? 1)
  const dom = Number(b.day_of_month ?? 1)
  if (!(weekday >= 1 && weekday <= 7) || !(dom >= 1 && dom <= 28)) return c.json(bad('invalid_day', 'Pick a day.'), 400)
  let recipients: string[] = []
  let hook: string | null = null
  if (b.channel === 'email') {
    recipients = [...new Set((b.recipients ?? []).map((e) => String(e).trim().toLowerCase()).filter(Boolean))]
    if (!recipients.length || recipients.length > 50 || !recipients.every((e) => EMAIL.test(e))) return c.json(bad('invalid_recipients', 'Add up to 50 email addresses, separated by commas.', 'recipients'), 400)
  } else if (b.channel === 'slack') {
    hook = String(b.webhook_url ?? '').trim()
    if (!SLACK_HOOK.test(hook)) return c.json(bad('invalid_webhook', 'Paste a Slack incoming webhook address. It starts with https://hooks.slack.com/services/.', 'webhook_url'), 400)
  } else return c.json(bad('invalid_channel', 'Send by email or to Slack.'), 400)
  const target = await postgres().query(`SELECT 1 FROM ${b.target_type === 'dashboard' ? 'dashboards' : 'insights'} WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [projectId, Number(b.target_id)])
  if (!target.rowCount) return c.json(bad('not_found', `That ${b.target_type} does not exist.`), 404)
  const { tz } = await projectZone(projectId)
  const sched = { frequency: b.frequency as Sub['frequency'], hour, weekday, day_of_month: dom }
  const r = await postgres().query(
    `INSERT INTO subscriptions (project_id, target_type, target_id, frequency, hour, weekday, day_of_month, channel, recipients, webhook_url, next_run_at, owner_name)
     VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'you') RETURNING *`,
    [projectId, b.target_type, Number(b.target_id), sched.frequency, hour, weekday, dom, b.channel, recipients, hook, nextRun(sched, tz)],
  )
  return c.json(out(r.rows[0]))
})

subscriptions.delete('/api/projects/:id/subscriptions/:sid', async (c) => {
  const r = await postgres().query(`UPDATE subscriptions SET deleted_at = now() WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [Number(c.req.param('id')), Number(c.req.param('sid'))])
  if (!r.rowCount) return c.json(bad('not_found', 'That subscription does not exist.'), 404)
  return c.json({ ok: true })
})

/** send one now, to check it works; the error comes back in words */
subscriptions.post('/api/projects/:id/subscriptions/:sid/test', async (c) => {
  const r = await postgres().query(`SELECT * FROM subscriptions WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [Number(c.req.param('id')), Number(c.req.param('sid'))])
  if (!r.rowCount) return c.json(bad('not_found', 'That subscription does not exist.'), 404)
  try {
    await deliver(r.rows[0])
    await postgres().query(`UPDATE subscriptions SET last_sent_at = now(), last_error = NULL WHERE id = $1`, [r.rows[0].id])
    return c.json({ ok: true })
  } catch (e) {
    return c.json(bad('send_failed', (e as Error).message), 502)
  }
})

/** what a report would look like, as a PNG (the snapshot preview) */
subscriptions.get('/api/projects/:id/report-preview', async (c) => {
  const type = c.req.query('target_type') === 'insight' ? 'insight' : 'dashboard'
  try {
    const r = await buildReport({ project_id: Number(c.req.param('id')), target_type: type, target_id: Number(c.req.query('target_id')) })
    return new Response(new Uint8Array(r.png), { headers: { 'Content-Type': 'image/png', 'Cache-Control': 'no-store' } })
  } catch (e) {
    return c.json(bad('preview_failed', (e as Error).message), 404)
  }
})

/** stored report images, for Slack to fetch; names are unguessable */
subscriptions.get('/r/:file', async (c) => {
  const f = c.req.param('file')
  if (!/^[a-f0-9]{32}\.png$/.test(f)) return c.notFound()
  const png = await getObject(`reports/${f}`).catch(() => null)
  if (!png) return c.notFound()
  return new Response(new Uint8Array(png), { headers: { 'Content-Type': 'image/png', 'Cache-Control': 'public, max-age=604800' } as Record<string, string> })
})
