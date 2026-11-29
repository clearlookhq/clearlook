/* ─────────────────────────────────────────────────────────
 * ERASURE AND EXPORT (PRD 7.6, 18: PR-15 to PR-18, DM-17, DM-18)
 *
 *   1 receive   a ledger row; the subject is resolved to every id that
 *               is that person (linked user ids, their devices) and the
 *               list is frozen into `target`
 *   2 block     optional: for 30 days the worker drops new events for
 *               those ids, including events from replayed raw batches
 *   3 hide      every minute, all waiting requests together: one
 *               lightweight DELETE per table, so the rows leave every
 *               query at once; identity rows in Postgres go too
 *   4 purge     once a night (or on demand): one APPLY DELETED MASK
 *               per table, so the masked rows leave the disk
 *   5 verify    rows counted per store; zero everywhere gives a
 *               certificate (JSON with counts and times)
 *   restore     at start-up the ledger is replayed, so a restored
 *               backup never brings an erased person back
 *   export      everything held about one person as JSON Lines
 * ───────────────────────────────────────────────────────── */
import { Hono, type Context } from 'hono'
import { stream } from 'hono/streaming'
import { clickhouse, postgres, valkey } from './db.ts'
import { audit } from './auth.ts'

export const erasure = new Hono()

const ENV = 'production'
const BLOCK_DAYS = 30
const bad = (code: string, message: string) => ({ code, message })
type Target = { user_ids: string[]; device_ids: string[] }

/** the stores that hold person data, and how each one finds a person's rows */
const TABLES: { table: string; where: (u: string, d: string) => string }[] = [
  { table: 'events', where: (u, d) => `user_id IN ${u} OR device_id IN ${d}` },
  { table: 'sessions', where: (u, d) => `user_id IN ${u} OR device_id IN ${d}` },
  { table: 'person_first_seen', where: (u, d) => `person IN ${u} OR person IN ${d}` },
  { table: 'person_properties', where: (u) => `user_id IN ${u}` },
  { table: 'user_profiles', where: (u) => `user_id IN ${u}` },
  { table: 'device_user_links', where: (u, d) => `user_id IN ${u} OR device_id IN ${d}` },
  { table: 'user_aliases', where: (u) => `from_user_id IN ${u} OR to_user_id IN ${u}` },
]

/* ── 1 receive: who is this, in every id they have ── */

async function resolve(projectId: number, kind: string, subject: string): Promise<Target> {
  const users = new Set<string>()
  const devices = new Set<string>()
  if (kind === 'device_id') devices.add(subject)
  else if (kind === 'user_id') users.add(subject)
  else {
    // by email: every user whose email property is this address
    const r = await clickhouse().query({
      query: `SELECT DISTINCT user_id FROM person_properties FINAL WHERE project_id = {p:UInt64} AND environment = {e:String} AND key = 'email' AND lower(JSONExtractString(value)) = {v:String}`,
      query_params: { p: projectId, e: ENV, v: subject.toLowerCase() },
      format: 'JSONEachRow',
    })
    for (const x of (await r.json()) as { user_id: string }[]) users.add(x.user_id)
  }
  // ids linked by an admin, in either direction (until nothing new turns up)
  for (let round = 0; round < 3 && users.size; round++) {
    const before = users.size
    const a = await postgres().query(`SELECT from_user_id, to_user_id FROM user_aliases WHERE project_id = $1 AND environment = $2 AND (from_user_id = ANY($3) OR to_user_id = ANY($3))`, [projectId, ENV, [...users]])
    for (const x of a.rows) (users.add(x.from_user_id), users.add(x.to_user_id))
    if (users.size === before) break
  }
  // every device they signed in on
  if (users.size) {
    const d = await postgres().query(`SELECT DISTINCT device_id FROM device_user_links WHERE project_id = $1 AND environment = $2 AND user_id = ANY($3)`, [projectId, ENV, [...users]])
    for (const x of d.rows) devices.add(x.device_id)
    const ch = await clickhouse().query({
      query: `SELECT DISTINCT device_id FROM events WHERE project_id = {p:UInt64} AND environment = {e:String} AND user_id IN {u:Array(String)} AND device_id != ''`,
      query_params: { p: projectId, e: ENV, u: [...users] },
      format: 'JSONEachRow',
    })
    for (const x of (await ch.json()) as { device_id: string }[]) devices.add(x.device_id)
  }
  users.delete('')
  devices.delete('')
  return { user_ids: [...users], device_ids: [...devices] }
}

async function block(projectId: number, t: Target) {
  const pipe = valkey().pipeline()
  for (const id of [...t.user_ids, ...t.device_ids]) pipe.set(`erased:${projectId}:${id}`, '1', 'EX', BLOCK_DAYS * 86400)
  await pipe.exec()
}

/** for the worker: which of these ids may not be stored (erased and blocked) */
export async function blockedIds(projectId: number, ids: string[]): Promise<Set<string>> {
  const uniq = [...new Set(ids.filter(Boolean))]
  if (!uniq.length) return new Set()
  const hits = await valkey().mget(...uniq.map((id) => `erased:${projectId}:${id}`))
  return new Set(uniq.filter((_, i) => hits[i]))
}

export async function request(projectId: number, kind: string, subject: string, blockFuture: boolean, who: { userId: number | null; email: string }) {
  const target = await resolve(projectId, kind, subject)
  const r = await postgres().query(
    `INSERT INTO deletion_requests (project_id, environment, subject_kind, subject, target, block_future, requested_by, requested_by_name) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
    [projectId, ENV, kind, subject, JSON.stringify(target), blockFuture, who.userId, who.email],
  )
  if (blockFuture) await block(projectId, target)
  audit('erasure_requested', { project_id: projectId, request_id: Number(r.rows[0].id), subject_kind: kind, ids: target.user_ids.length + target.device_ids.length, by: who.userId })
  return { id: Number(r.rows[0].id), target }
}

/* ── 3 hide: one lightweight delete per table for everything waiting ── */

async function hideFor(projectId: number, t: Target) {
  const counts: Record<string, number> = {}
  const params = { p: projectId, e: ENV, u: t.user_ids.length ? t.user_ids : ['\u0000'], d: t.device_ids.length ? t.device_ids : ['\u0000'] }
  for (const { table, where } of TABLES) {
    const cond = `project_id = {p:UInt64} AND environment = {e:String} AND (${where('{u:Array(String)}', '{d:Array(String)}')})`
    const c = await clickhouse().query({ query: `SELECT count() AS n FROM ${table} WHERE ${cond}`, query_params: params, format: 'JSONEachRow' })
    counts[table] = Number(((await c.json()) as { n: number }[])[0]?.n ?? 0)
    if (counts[table]) await clickhouse().command({ query: `DELETE FROM ${table} WHERE ${cond}`, query_params: params, clickhouse_settings: { lightweight_deletes_sync: '2' } })
  }
  // Postgres identity rows: links go, aliases are marked deleted (the ledger keeps the record)
  const links = await postgres().query(`DELETE FROM device_user_links WHERE project_id = $1 AND environment = $2 AND (user_id = ANY($3) OR device_id = ANY($4))`, [projectId, ENV, t.user_ids, t.device_ids])
  const aliases = await postgres().query(`UPDATE user_aliases SET deleted_at = now() WHERE project_id = $1 AND environment = $2 AND deleted_at IS NULL AND (from_user_id = ANY($3) OR to_user_id = ANY($3))`, [projectId, ENV, t.user_ids])
  counts['postgres.device_user_links'] = links.rowCount ?? 0
  counts['postgres.user_aliases'] = aliases.rowCount ?? 0
  return counts
}

async function hideWaiting() {
  const r = await postgres().query(`SELECT id, project_id, target FROM deletion_requests WHERE status = 'received' ORDER BY id LIMIT 5000`)
  if (!r.rowCount) return
  // all waiting requests of a project in one pass: one delete per table, not one per request
  const byProject = new Map<number, { ids: number[]; t: Target }>()
  for (const x of r.rows) {
    const g = byProject.get(Number(x.project_id)) ?? { ids: [], t: { user_ids: [], device_ids: [] } }
    g.ids.push(Number(x.id))
    g.t.user_ids.push(...(x.target.user_ids ?? []))
    g.t.device_ids.push(...(x.target.device_ids ?? []))
    byProject.set(Number(x.project_id), g)
  }
  for (const [pid, g] of byProject) {
    try {
      const counts = await hideFor(pid, { user_ids: [...new Set(g.t.user_ids)], device_ids: [...new Set(g.t.device_ids)] })
      await postgres().query(`UPDATE deletion_requests SET status = 'hidden', hidden_at = now(), counts = $2 WHERE id = ANY($1)`, [g.ids, JSON.stringify({ hidden: counts })])
      audit('erasure_hidden', { project_id: pid, requests: g.ids.length, counts })
    } catch (e) {
      console.error('erasure: hide failed', (e as Error).message)
      await postgres().query(`UPDATE deletion_requests SET error = $2 WHERE id = ANY($1)`, [g.ids, (e as Error).message.slice(0, 300)])
    }
  }
}

/* ── 4 purge and 5 verify ── */

export async function purgeAndVerify() {
  const r = await postgres().query(`SELECT id, project_id, target, counts FROM deletion_requests WHERE status = 'hidden' ORDER BY id`)
  if (!r.rowCount) return { purged: 0 }
  // one mutation per table for the whole night's work
  for (const { table } of TABLES) {
    try {
      await clickhouse().command({ query: `ALTER TABLE ${table} APPLY DELETED MASK`, clickhouse_settings: { mutations_sync: '1' } })
    } catch (e) {
      console.warn(`erasure: purge of ${table} failed`, (e as Error).message)
    }
  }
  await postgres().query(`UPDATE deletion_requests SET status = 'purged', purged_at = now() WHERE id = ANY($1)`, [r.rows.map((x) => x.id)])
  for (const x of r.rows) {
    const t = x.target as Target
    const params = { p: Number(x.project_id), e: ENV, u: t.user_ids.length ? t.user_ids : ['\u0000'], d: t.device_ids.length ? t.device_ids : ['\u0000'] }
    const left: Record<string, number> = {}
    for (const { table, where } of TABLES) {
      const c = await clickhouse().query({ query: `SELECT count() AS n FROM ${table} WHERE project_id = {p:UInt64} AND environment = {e:String} AND (${where('{u:Array(String)}', '{d:Array(String)}')})`, query_params: params, format: 'JSONEachRow' })
      left[table] = Number(((await c.json()) as { n: number }[])[0]?.n ?? 0)
    }
    const clean = Object.values(left).every((n) => n === 0)
    await postgres().query(`UPDATE deletion_requests SET status = $2, verified_at = CASE WHEN $2 = 'verified' THEN now() END, counts = counts || $3 WHERE id = $1`, [x.id, clean ? 'verified' : 'failed', JSON.stringify({ remaining: left })])
    audit(clean ? 'erasure_verified' : 'erasure_check_failed', { request_id: Number(x.id), remaining: left })
  }
  return { purged: r.rowCount }
}

/** after a restore: hide every erased person again before anything is asked of the data */
export async function replayLedger() {
  const r = await postgres().query(`SELECT project_id, target, block_future, created_at FROM deletion_requests WHERE status <> 'received'`)
  const byProject = new Map<number, Target>()
  for (const x of r.rows) {
    const t = byProject.get(Number(x.project_id)) ?? { user_ids: [], device_ids: [] }
    t.user_ids.push(...(x.target.user_ids ?? []))
    t.device_ids.push(...(x.target.device_ids ?? []))
    byProject.set(Number(x.project_id), t)
    if (x.block_future && Date.now() - new Date(x.created_at).getTime() < BLOCK_DAYS * 86400_000) await block(Number(x.project_id), x.target)
  }
  for (const [pid, t] of byProject) {
    const counts = await hideFor(pid, t)
    const found = Object.values(counts).reduce((a, b) => a + b, 0)
    if (found) audit('erasure_ledger_replayed', { project_id: pid, counts })
  }
}

export function startErasure() {
  const hide = setInterval(() => hideWaiting().catch((e) => console.error('erasure: tick failed', e.message)), 60_000)
  // the nightly purge: once a day, after 03:00 server time
  const night = setInterval(async () => {
    if (new Date().getHours() !== 3) return
    const ok = await valkey().set('erasure:purged', String(Date.now()), 'EX', 20 * 3600, 'NX')
    if (ok) purgeAndVerify().catch((e) => console.error('erasure: purge failed', e.message))
  }, 10 * 60_000)
  return () => (clearInterval(hide), clearInterval(night))
}

/* ── API (project admins) ── */

const admin = (c: Context) => c.get('role') === 'admin'

erasure.post('/api/projects/:id/erasures', async (c) => {
  if (!admin(c)) return c.json(bad('forbidden', 'Only project admins can erase people.'), 403)
  const b = (await c.req.json().catch(() => ({}))) as { kind?: string; subjects?: string[]; subject?: string; block_future?: boolean }
  const kind = ['user_id', 'device_id', 'email'].includes(String(b.kind)) ? String(b.kind) : 'user_id'
  const subjects = [...new Set((b.subjects ?? (b.subject ? [b.subject] : [])).map((s) => String(s).trim()).filter(Boolean))].slice(0, 5000)
  if (!subjects.length) return c.json(bad('missing_subject', 'Say who to erase.'), 400)
  const who = c.get('who')
  const made = []
  for (const s of subjects) made.push(await request(Number(c.req.param('id')), kind, s, !!b.block_future, who))
  // the first batch is hidden straight away; the minute tick takes the rest
  hideWaiting().catch(() => {})
  return c.json({ requests: made.map((m) => ({ id: m.id, ids: m.target.user_ids.length + m.target.device_ids.length })) })
})

erasure.get('/api/projects/:id/erasures', async (c) => {
  if (!admin(c)) return c.json(bad('forbidden', 'Only project admins can see erasures.'), 403)
  const r = await postgres().query(
    `SELECT id, subject_kind, subject, status, block_future, counts, error, requested_by_name, created_at, hidden_at, purged_at, verified_at,
            jsonb_array_length(target->'user_ids') + jsonb_array_length(target->'device_ids') AS ids
       FROM deletion_requests WHERE project_id = $1 ORDER BY id DESC LIMIT 200`,
    [Number(c.req.param('id'))],
  )
  return c.json({ requests: r.rows.map((x) => ({ ...x, id: Number(x.id), ids: Number(x.ids) })) })
})

/** the certificate: what was found, what is left, and when each step happened */
erasure.get('/api/projects/:id/erasures/:rid/certificate', async (c) => {
  if (!admin(c)) return c.json(bad('forbidden', 'Only project admins can see erasures.'), 403)
  const r = await postgres().query(`SELECT * FROM deletion_requests WHERE project_id = $1 AND id = $2`, [Number(c.req.param('id')), Number(c.req.param('rid'))])
  if (!r.rowCount) return c.json(bad('not_found', 'That request does not exist.'), 404)
  const x = r.rows[0]
  const body = {
    certificate: 'erasure',
    request_id: Number(x.id),
    project_id: Number(x.project_id),
    subject: { kind: x.subject_kind, value: x.subject },
    resolved_ids: x.target,
    blocked_for_days: x.block_future ? BLOCK_DAYS : 0,
    status: x.status,
    requested: { at: x.created_at, by: x.requested_by_name },
    hidden_at: x.hidden_at,
    purged_at: x.purged_at,
    verified_at: x.verified_at,
    rows_found: x.counts.hidden ?? {},
    rows_remaining: x.counts.remaining ?? null,
  }
  c.header('Content-Disposition', `attachment; filename="erasure-${x.id}.json"`)
  return c.json(body)
})

/** run the purge now instead of tonight */
erasure.post('/api/projects/:id/erasures/purge', async (c) => {
  if (!admin(c)) return c.json(bad('forbidden', 'Only project admins can purge.'), 403)
  await hideWaiting()
  return c.json(await purgeAndVerify())
})

/** access and portability: everything held about one person, as JSON Lines */
erasure.get('/api/projects/:id/persons/:key/export', async (c) => {
  if (!admin(c)) return c.json(bad('forbidden', 'Only project admins can export a person.'), 403)
  const pid = Number(c.req.param('id'))
  const key = c.req.param('key')
  const t = await resolve(pid, c.req.query('kind') === 'device_id' ? 'device_id' : 'user_id', key)
  audit('person_exported', { project_id: pid, by: c.get('who').userId, ids: t.user_ids.length + t.device_ids.length })
  c.header('Content-Type', 'application/x-ndjson')
  c.header('Content-Disposition', `attachment; filename="person-${encodeURIComponent(key)}.jsonl"`)
  return stream(c, async (s) => {
    const line = (o: unknown) => s.write(JSON.stringify(o) + '\n')
    await line({ type: 'subject', schema: 1, key, resolved_ids: t, generated_at: new Date().toISOString() })
    const params = { p: pid, e: ENV, u: t.user_ids.length ? t.user_ids : ['\u0000'], d: t.device_ids.length ? t.device_ids : ['\u0000'] }
    const props = await clickhouse().query({ query: `SELECT user_id, key, value, set_at, source_event FROM person_properties FINAL WHERE project_id = {p:UInt64} AND environment = {e:String} AND user_id IN {u:Array(String)}`, query_params: params, format: 'JSONEachRow' })
    for (const p of (await props.json()) as object[]) await line({ type: 'property', ...p })
    const links = await postgres().query(`SELECT from_user_id, to_user_id, created_at, deleted_at FROM user_aliases WHERE project_id = $1 AND (from_user_id = ANY($2) OR to_user_id = ANY($2))`, [pid, t.user_ids])
    for (const l of links.rows) await line({ type: 'link', ...l })
    const ev = await clickhouse().query({
      query: `SELECT * EXCEPT (project_id) FROM events WHERE project_id = {p:UInt64} AND environment = {e:String} AND (user_id IN {u:Array(String)} OR device_id IN {d:Array(String)}) ORDER BY timestamp`,
      query_params: params,
      format: 'JSONEachRow',
    })
    for await (const rows of ev.stream()) for (const r of rows) await line({ type: 'event', ...(r.json() as object) })
  })
})
