/* ─────────────────────────────────────────────────────────
 * SAVED INSIGHTS AND DASHBOARDS (PRD 10.11)
 * An insight keeps the question as the view's own settings
 * ("def"), never SQL, so the query layer can change under it.
 * A dashboard keeps its tiles as one ordered list in `layout`.
 * Deletes are soft: a tile whose insight went says who and when.
 * Login comes later in the build order; until then the author
 * is "you" and the API only answers locally (see api.ts).
 * ───────────────────────────────────────────────────────── */
import { Hono } from 'hono'
import { randomUUID } from 'node:crypto'
import { postgres } from './db.ts'

export const dashboards = new Hono()

const KINDS = new Set(['trends', 'funnels', 'retention'])
const PRESETS = new Set(['today', 'yesterday', '7d', '30d', '90d', 'mtd', '12mo'])
const TILE_TYPES = new Set(['insight', 'text', 'heading'])
const ME = 'you'

export type Tile = { id: string; type: 'insight' | 'text' | 'heading'; insight_id?: number; text?: string; w: 1 | 2 | 3; preset?: string }

const bad = (code: string, message: string, field?: string) => ({ code, message, ...(field ? { field } : {}) })
const pid = (v: string) => Number(v)

/** a tile list from the client: known types, sane sizes, short text, at most 60 tiles */
function cleanTiles(raw: unknown): Tile[] | null {
  if (!Array.isArray(raw) || raw.length > 60) return null
  const out: Tile[] = []
  for (const t of raw as Record<string, unknown>[]) {
    if (!t || typeof t !== 'object' || !TILE_TYPES.has(String(t.type))) return null
    const w = Number(t.w ?? (t.type === 'heading' ? 3 : 1))
    const tile: Tile = { id: typeof t.id === 'string' && t.id.length <= 40 ? t.id : randomUUID(), type: t.type as Tile['type'], w: (w >= 1 && w <= 3 ? Math.round(w) : 1) as Tile['w'] }
    if (t.type === 'insight') {
      if (!Number.isInteger(Number(t.insight_id))) return null
      tile.insight_id = Number(t.insight_id)
      if (t.preset !== undefined && t.preset !== null) {
        if (!PRESETS.has(String(t.preset))) return null
        tile.preset = String(t.preset)
      }
    } else tile.text = String(t.text ?? '').slice(0, 8000)
    out.push(tile)
  }
  return out
}

const insightRow = (r: Record<string, unknown>) => ({
  id: Number(r.id),
  name: r.name as string,
  kind: r.kind as string,
  description: r.description as string,
  def: r.query_spec,
  updated_at: r.updated_at,
  deleted_at: r.deleted_at ?? null,
  deleted_by: r.deleted_by ?? null,
})

/* ── insights ─────────────────────────────────────────── */

dashboards.get('/api/projects/:id/insights', async (c) => {
  const r = await postgres().query(
    `SELECT i.id, i.name, i.kind, i.description, i.query_spec, i.updated_at,
            coalesce((SELECT array_agg(d.name ORDER BY d.name) FROM dashboards d
                       WHERE d.project_id = i.project_id AND d.deleted_at IS NULL
                         AND d.layout @> jsonb_build_array(jsonb_build_object('insight_id', i.id))), '{}') AS dashboards
       FROM insights i WHERE i.project_id = $1 AND i.deleted_at IS NULL ORDER BY i.updated_at DESC LIMIT 500`,
    [pid(c.req.param('id'))],
  )
  return c.json({ insights: r.rows.map((x) => ({ ...insightRow(x), dashboards: x.dashboards })) })
})

dashboards.get('/api/projects/:id/insights/:iid', async (c) => {
  const r = await postgres().query(`SELECT * FROM insights WHERE project_id = $1 AND id = $2`, [pid(c.req.param('id')), Number(c.req.param('iid'))])
  if (!r.rowCount) return c.json(bad('not_found', 'That insight does not exist.'), 404)
  return c.json(insightRow(r.rows[0]))
})

dashboards.post('/api/projects/:id/insights', async (c) => {
  const projectId = pid(c.req.param('id'))
  const b = (await c.req.json().catch(() => ({}))) as { name?: string; kind?: string; def?: unknown; description?: string; dashboard_id?: number }
  const name = String(b.name ?? '').trim().slice(0, 200)
  if (!name) return c.json(bad('missing_name', 'Give the insight a name.', 'name'), 400)
  if (!KINDS.has(String(b.kind))) return c.json(bad('invalid_kind', 'An insight is a trend, a funnel or a retention table.'), 400)
  if (!b.def || typeof b.def !== 'object' || JSON.stringify(b.def).length > 20_000) return c.json(bad('invalid_def', 'The question could not be saved.'), 400)
  const pg = await postgres().connect()
  try {
    await pg.query('BEGIN')
    const r = await pg.query(
      `INSERT INTO insights (project_id, name, kind, description, query_spec, spec_version) VALUES ($1, $2, $3, $4, $5, 1) RETURNING id`,
      [projectId, name, b.kind, String(b.description ?? '').slice(0, 2000), JSON.stringify(b.def)],
    )
    const id = Number(r.rows[0].id)
    if (b.dashboard_id) {
      const tile: Tile = { id: randomUUID(), type: 'insight', insight_id: id, w: 1 }
      const u = await pg.query(
        `UPDATE dashboards SET layout = layout || $3::jsonb, updated_at = now() WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL RETURNING id`,
        [projectId, Number(b.dashboard_id), JSON.stringify([tile])],
      )
      if (!u.rowCount) {
        await pg.query('ROLLBACK')
        return c.json(bad('not_found', 'That dashboard does not exist.'), 404)
      }
    }
    await pg.query('COMMIT')
    return c.json({ id })
  } catch (e) {
    await pg.query('ROLLBACK')
    throw e
  } finally {
    pg.release()
  }
})

dashboards.patch('/api/projects/:id/insights/:iid', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as { name?: string; def?: unknown; description?: string }
  const sets: string[] = []
  const vals: unknown[] = [pid(c.req.param('id')), Number(c.req.param('iid'))]
  if (b.name !== undefined) {
    const n = String(b.name).trim().slice(0, 200)
    if (!n) return c.json(bad('missing_name', 'Give the insight a name.', 'name'), 400)
    vals.push(n), sets.push(`name = $${vals.length}`)
  }
  if (b.description !== undefined) vals.push(String(b.description).slice(0, 2000)), sets.push(`description = $${vals.length}`)
  if (b.def !== undefined) {
    if (!b.def || typeof b.def !== 'object' || JSON.stringify(b.def).length > 20_000) return c.json(bad('invalid_def', 'The question could not be saved.'), 400)
    vals.push(JSON.stringify(b.def)), sets.push(`query_spec = $${vals.length}`)
  }
  if (!sets.length) return c.json({ ok: true })
  const r = await postgres().query(`UPDATE insights SET ${sets.join(', ')}, updated_at = now() WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, vals)
  if (!r.rowCount) return c.json(bad('not_found', 'That insight does not exist.'), 404)
  return c.json({ ok: true })
})

dashboards.delete('/api/projects/:id/insights/:iid', async (c) => {
  const r = await postgres().query(`UPDATE insights SET deleted_at = now(), deleted_by = $3 WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [
    pid(c.req.param('id')),
    Number(c.req.param('iid')),
    ME,
  ])
  if (!r.rowCount) return c.json(bad('not_found', 'That insight does not exist or was already deleted.'), 404)
  return c.json({ ok: true })
})

/* ── dashboards ───────────────────────────────────────── */

const dashRow = (r: Record<string, unknown>) => ({
  id: Number(r.id),
  name: r.name as string,
  description: r.description as string,
  tags: r.tags as string[],
  certified: r.certified as boolean,
  owner: (r.owner_name as string | null) ?? ME,
  layout: r.layout as Tile[],
  filters: r.filters as Record<string, unknown>,
  timezone: (r.timezone as string | null) ?? null,
  template: (r.template as string | null) ?? null,
  updated_at: r.updated_at,
})

dashboards.get('/api/projects/:id/dashboards', async (c) => {
  const r = await postgres().query(`SELECT * FROM dashboards WHERE project_id = $1 AND deleted_at IS NULL ORDER BY certified DESC, updated_at DESC LIMIT 500`, [pid(c.req.param('id'))])
  return c.json({ dashboards: r.rows.map(dashRow) })
})

dashboards.get('/api/projects/:id/dashboards/:did', async (c) => {
  const projectId = pid(c.req.param('id'))
  const r = await postgres().query(`SELECT * FROM dashboards WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [projectId, Number(c.req.param('did'))])
  if (!r.rowCount) return c.json(bad('not_found', 'That dashboard does not exist.'), 404)
  const d = dashRow(r.rows[0])
  const ids = d.layout.filter((t) => t.type === 'insight').map((t) => t.insight_id)
  // deleted insights come back too, so their tiles can say so
  const ins = ids.length ? await postgres().query(`SELECT * FROM insights WHERE project_id = $1 AND id = ANY($2::bigint[])`, [projectId, ids]) : { rows: [] }
  return c.json({ ...d, insights: ins.rows.map(insightRow) })
})

dashboards.post('/api/projects/:id/dashboards', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as { name?: string; description?: string; tiles?: unknown; template?: string }
  const name = String(b.name ?? '').trim().slice(0, 200)
  if (!name) return c.json(bad('missing_name', 'Give the dashboard a name.', 'name'), 400)
  const tiles = b.tiles === undefined ? [] : cleanTiles(b.tiles)
  if (!tiles) return c.json(bad('invalid_tiles', 'The tiles could not be read.'), 400)
  const r = await postgres().query(
    `INSERT INTO dashboards (project_id, name, description, layout, template, owner_name) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
    [pid(c.req.param('id')), name, String(b.description ?? '').slice(0, 2000), JSON.stringify(tiles), b.template ? String(b.template).slice(0, 60) : null, ME],
  )
  return c.json({ id: Number(r.rows[0].id) })
})

dashboards.patch('/api/projects/:id/dashboards/:did', async (c) => {
  const b = (await c.req.json().catch(() => ({}))) as Record<string, unknown>
  const sets: string[] = []
  const vals: unknown[] = [pid(c.req.param('id')), Number(c.req.param('did'))]
  const set = (col: string, v: unknown) => (vals.push(v), sets.push(`${col} = $${vals.length}`))
  if (b.name !== undefined) {
    const n = String(b.name).trim().slice(0, 200)
    if (!n) return c.json(bad('missing_name', 'Give the dashboard a name.', 'name'), 400)
    set('name', n)
  }
  if (b.description !== undefined) set('description', String(b.description).slice(0, 2000))
  if (b.tags !== undefined) {
    if (!Array.isArray(b.tags) || b.tags.length > 20) return c.json(bad('invalid_tags', 'Use at most 20 tags.'), 400)
    set('tags', [...new Set(b.tags.map((t) => String(t).trim().slice(0, 40)).filter(Boolean))])
  }
  if (b.certified !== undefined) set('certified', Boolean(b.certified))
  if (b.layout !== undefined) {
    const tiles = cleanTiles(b.layout)
    if (!tiles) return c.json(bad('invalid_tiles', 'The tiles could not be read.'), 400)
    set('layout', JSON.stringify(tiles))
  }
  if (b.filters !== undefined) {
    const f = (b.filters ?? {}) as { preset?: string }
    if (f.preset !== undefined && !PRESETS.has(String(f.preset))) return c.json(bad('invalid_range', 'That date range is not supported.'), 400)
    set('filters', JSON.stringify({ preset: f.preset }))
  }
  if (b.timezone !== undefined) {
    const tz = b.timezone === null || b.timezone === '' ? null : String(b.timezone)
    if (tz) {
      try {
        new Intl.DateTimeFormat('en', { timeZone: tz })
      } catch {
        return c.json(bad('invalid_timezone', 'That timezone is not known.'), 400)
      }
    }
    set('timezone', tz)
  }
  if (!sets.length) return c.json({ ok: true })
  const r = await postgres().query(`UPDATE dashboards SET ${sets.join(', ')}, updated_at = now() WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, vals)
  if (!r.rowCount) return c.json(bad('not_found', 'That dashboard does not exist.'), 404)
  return c.json({ ok: true })
})

dashboards.delete('/api/projects/:id/dashboards/:did', async (c) => {
  const r = await postgres().query(`UPDATE dashboards SET deleted_at = now() WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL`, [pid(c.req.param('id')), Number(c.req.param('did'))])
  if (!r.rowCount) return c.json(bad('not_found', 'That dashboard does not exist or was already deleted.'), 404)
  return c.json({ ok: true })
})

/** add one tile to the end */
dashboards.post('/api/projects/:id/dashboards/:did/tiles', async (c) => {
  const tiles = cleanTiles([await c.req.json().catch(() => null)])
  if (!tiles) return c.json(bad('invalid_tile', 'The tile could not be read.'), 400)
  const r = await postgres().query(
    `UPDATE dashboards SET layout = layout || $3::jsonb, updated_at = now() WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL AND jsonb_array_length(layout) < 60 RETURNING id`,
    [pid(c.req.param('id')), Number(c.req.param('did')), JSON.stringify(tiles)],
  )
  if (!r.rowCount) return c.json(bad('not_found', 'That dashboard does not exist or is full (60 tiles).'), 404)
  return c.json({ tile: tiles[0] })
})

/* ── templates (JSON files in apps/app/templates) ─────────
 * A template names placeholders; the user maps each to their own
 * event or account type, and every {{key}} in a tile is replaced.
 * The dashboard and its insights are created in one transaction.
 * ───────────────────────────────────────────────────────── */

type Template = {
  id: string
  name: string
  description: string
  placeholders: { key: string; label: string; hint?: string; kind: 'event' | 'account_type'; suggest?: string[] }[]
  tiles: ({ type: 'heading' | 'text'; text: string; w?: number } | { type: 'insight'; w?: number; insight: { name: string; kind: string; def: Record<string, unknown> } })[]
}

const TEMPLATE_DIR = new URL('../../templates/', import.meta.url)
let templates: Template[] | null = null
async function loadTemplates() {
  if (templates) return templates
  const { readdir, readFile } = await import('node:fs/promises')
  const files = (await readdir(TEMPLATE_DIR)).filter((f) => f.endsWith('.json')).sort()
  const order = ['product-overview', 'activation', 'retention', 'feature-adoption', 'b2b-account-health', 'marketing-acquisition', 'web-overview']
  const list = await Promise.all(files.map(async (f) => JSON.parse(await readFile(new URL(f, TEMPLATE_DIR), 'utf8')) as Template))
  templates = list.sort((a, b) => (order.indexOf(a.id) + 1 || 99) - (order.indexOf(b.id) + 1 || 99))
  return templates
}

/** replace {{key}} everywhere in a JSON value */
function fill<T>(v: T, map: Record<string, string>): T {
  return JSON.parse(JSON.stringify(v).replace(/\{\{(\w+)\}\}/g, (_, k: string) => JSON.stringify(map[k] ?? '').slice(1, -1))) as T
}

dashboards.get('/api/projects/:id/dashboard-templates', async (c) => {
  const list = await loadTemplates()
  return c.json({
    templates: list.map((t) => ({ id: t.id, name: t.name, description: t.description, placeholders: t.placeholders, tiles: t.tiles.filter((x) => x.type === 'insight').length })),
  })
})

dashboards.post('/api/projects/:id/dashboards/from-template', async (c) => {
  const projectId = pid(c.req.param('id'))
  const b = (await c.req.json().catch(() => ({}))) as { template?: string; mapping?: Record<string, string>; name?: string }
  const t = (await loadTemplates()).find((x) => x.id === b.template)
  if (!t) return c.json(bad('not_found', 'That template does not exist.'), 404)
  const map: Record<string, string> = {}
  for (const p of t.placeholders) {
    const v = String(b.mapping?.[p.key] ?? '').trim()
    if (!v || v.length > 200) return c.json(bad('missing_mapping', `Pick something for "${p.label}".`, p.key), 400)
    map[p.key] = v
  }
  const pg = await postgres().connect()
  try {
    await pg.query('BEGIN')
    const tiles: Tile[] = []
    for (const raw of t.tiles) {
      const x = fill(raw, map)
      if (x.type === 'insight') {
        const r = await pg.query(`INSERT INTO insights (project_id, name, kind, query_spec, spec_version) VALUES ($1, $2, $3, $4, 1) RETURNING id`, [projectId, x.insight.name, x.insight.kind, JSON.stringify(x.insight.def)])
        tiles.push({ id: randomUUID(), type: 'insight', insight_id: Number(r.rows[0].id), w: (x.w ?? 1) as Tile['w'] })
      } else tiles.push({ id: randomUUID(), type: x.type, text: x.text, w: (x.type === 'heading' ? 3 : (x.w ?? 1)) as Tile['w'] })
    }
    const name = String(b.name ?? '').trim().slice(0, 200) || t.name
    const d = await pg.query(
      `INSERT INTO dashboards (project_id, name, description, layout, template, owner_name) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
      [projectId, name, t.description, JSON.stringify(tiles), t.id, ME],
    )
    await pg.query('COMMIT')
    return c.json({ id: Number(d.rows[0].id) })
  } catch (e) {
    await pg.query('ROLLBACK')
    throw e
  } finally {
    pg.release()
  }
})
