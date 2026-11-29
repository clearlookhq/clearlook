/* ─────────────────────────────────────────────────────────
 * WEB API (PRD 6.4 read path, 17)
 * Every route needs a session or a key (auth.ts); project
 * routes also need a role on that project.
 * ───────────────────────────────────────────────────────── */
import { Hono } from 'hono'
import { compile, QueryError, type QuerySpec } from '@platform/query'
import { clickhouse, postgres } from './db.ts'
import { config } from './config.ts'
import { hashKey, newWriteKey } from './keys.ts'
import { dashboards } from './dashboards.ts'
import { orgs } from './orgs.ts'
import { sso } from './sso.ts'
import { auth, hashPassword, joinOrg, projectGuard, requireAuth, startSession } from './auth.ts'
import { subscriptions } from './subscriptions.ts'
import { erasure } from './erasure.ts'
import { checkSetupToken, setupNeedsToken, useSetupToken } from './instance.ts'

export const api = new Hono()

// every API route needs a session or a key; project routes need a role on that project
api.use('/api/*', requireAuth)
api.use('/api/projects/*', projectGuard)
api.route('/', auth)
api.route('/', orgs)
api.route('/', sso)
api.route('/', dashboards)
api.route('/', subscriptions)
api.route('/', erasure)

/** First run: is there anything yet, and who is asking? */
api.get('/api/bootstrap', async (c) => {
  const r = await postgres().query(`SELECT (SELECT count(*) FROM organisations) AS orgs, (SELECT count(*) FROM users) AS users`)
  const orgs = Number(r.rows[0].orgs)
  const users = Number(r.rows[0].users)
  // no organisation: full setup; organisations but nobody to own them (an install from before sign-in): make the owner
  const setup = !orgs ? 'organisation' : !users ? 'owner' : null
  // a production install needs the one-time link the installer printed; say whether this one is good
  const token = c.req.query('setup')
  return c.json({ setup, publicUrl: config.publicUrl, ...(setup && setupNeedsToken() ? { needsLink: true, linkOk: await checkSetupToken(token) } : {}) })
})

/** Setup: the organisation, the first project and the owner's account in one step. The write key is shown once. */
api.post('/api/setup', async (c) => {
  const body = (await c.req.json().catch(() => ({}))) as { org?: string; project?: string; timezone?: string; email?: string; name?: string; password?: string; describes?: string; interests?: string[]; setup_token?: string }
  if (!(await checkSetupToken(body.setup_token))) return c.json({ code: 'setup_link_needed', message: 'Open the setup link the installer printed. Make a new one with: docker compose exec app platformctl setup-link' }, 403)
  const email = String(body.email ?? '').trim().toLowerCase()
  const password = String(body.password ?? '')
  const name = String(body.name ?? '').trim().slice(0, 120)
  if (!/^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/.test(email)) return c.json({ code: 'invalid_email', field: 'email', message: 'Enter a valid email address.' }, 400)
  if (password.length < 12) return c.json({ code: 'weak_password', field: 'password', message: 'Use at least 12 characters.' }, 400)
  const pg = await postgres().connect()
  try {
    await pg.query('BEGIN')
    // only while nobody has an account; after that, people join by invitation
    // one setup at a time, so two tabs cannot both become the owner
    await pg.query(`SELECT pg_advisory_xact_lock(7001)`)
    const state = await pg.query(`SELECT (SELECT count(*) FROM organisations) AS orgs, (SELECT count(*) FROM users) AS users`)
    if (Number(state.rows[0].users) > 0) {
      await pg.query('ROLLBACK')
      return c.json({ code: 'already_set_up', message: 'This install is set up. Sign in, or ask an owner for an invitation.' }, 409)
    }
    const profile = { describes: String(body.describes ?? '').slice(0, 60) || undefined, interests: (body.interests ?? []).map((x) => String(x).slice(0, 40)).slice(0, 12) }
    const uid = Number((await pg.query(`INSERT INTO users (email, name, password_hash, is_instance_admin, email_verified_at, profile) VALUES ($1, $2, $3, true, now(), $4) RETURNING id`, [email, name || null, await hashPassword(password), JSON.stringify(profile)])).rows[0].id)
    let pid: number | null = null
    let key: string | null = null
    if (Number(state.rows[0].orgs) === 0) {
      const org = (body.org ?? '').trim()
      const project = (body.project ?? '').trim()
      if (!org || !project) {
        await pg.query('ROLLBACK')
        return c.json({ code: 'missing_fields', field: !org ? 'org' : 'project', message: 'Give the organisation and the project a name.' }, 400)
      }
      const slug = org.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'org'
      const o = await pg.query(`INSERT INTO organisations (name, slug) VALUES ($1, $2 || '-' || substr(md5(random()::text), 1, 4)) RETURNING id`, [org, slug])
      const p = await pg.query(`INSERT INTO projects (organisation_id, name, timezone) VALUES ($1, $2, $3) RETURNING id`, [o.rows[0].id, project, body.timezone ?? 'UTC'])
      pid = Number(p.rows[0].id)
      for (const env of ['production', 'staging', 'development']) await pg.query(`INSERT INTO environments (project_id, name) VALUES ($1, $2)`, [pid, env])
      key = newWriteKey()
      await pg.query(`INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, created_by, name) VALUES ($1, $2, 'write', $3, $4, $5, 'Default write key')`, [pid, o.rows[0].id, key.slice(0, 12), hashKey(key), uid])
    }
    // the owner owns every organisation on the install (on a fresh one, the one just made)
    for (const o of (await pg.query(`SELECT id FROM organisations`)).rows) await joinOrg(pg, uid, Number(o.id), 'owner')
    await useSetupToken(pg, body.setup_token)
    await pg.query('COMMIT')
    await startSession(c, uid, 'password')
    return c.json({ projectId: pid, writeKey: key })
  } catch (e) {
    await pg.query('ROLLBACK')
    throw e
  } finally {
    pg.release()
  }
})

/** Run a typed question. Errors name the cause in plain words; no SQL ever reaches the screen. */
api.post('/api/projects/:id/query', async (c) => {
  const projectId = Number(c.req.param('id'))
  const spec = (await c.req.json().catch(() => null)) as QuerySpec | null
  if (!spec || typeof spec !== 'object') return c.json({ code: 'invalid_query', message: 'The question could not be read.' }, 400)
  try {
    const compiled = compile(spec, projectId)
    const started = performance.now()
    const results = await Promise.all(
      compiled.map(async (q) => {
        const rs = await clickhouse().query({
          query: q.sql,
          query_params: q.params,
          format: 'JSONEachRow',
          clickhouse_settings: { readonly: '2', max_execution_time: 30, max_result_rows: '50000', result_overflow_mode: 'throw' },
        })
        return rs.json()
      }),
    )
    return c.json({ results, ms: Math.round(performance.now() - started) })
  } catch (e) {
    if (e instanceof QueryError) return c.json({ code: e.code, message: e.message }, 400)
    const msg = (e as Error).message ?? ''
    console.error('query failed', msg)
    if (/TIMEOUT_EXCEEDED|timeout/i.test(msg)) return c.json({ code: 'timeout', message: 'This question took longer than 30 seconds. Try a shorter date range or fewer breakdowns.' }, 504)
    if (/ECONNREFUSED|connect/i.test(msg)) return c.json({ code: 'unavailable', message: 'The events database is not reachable right now. Try again in a moment.' }, 503)
    return c.json({ code: 'query_failed', message: 'This question could not be answered. Check the filters and try again.' }, 500)
  }
})

/* ── link users (PRD 10.9) ────────────────────────────────
 * Two user ids are never merged implicitly. An admin links one
 * into another: an alias row in Postgres (the source of truth),
 * mirrored to ClickHouse, read at query time by the user_alias
 * dictionary. Unlinking marks it deleted; no event is rewritten,
 * so both profiles come back with their own events.
 * ───────────────────────────────────────────────────────── */

const ENV = 'production'
const BLOCKED = new Set(['anonymous', 'guest', 'null', 'undefined', '0', '[object object]', 'email', 'true', 'false', '', '-1'])

async function mirrorAliases(projectId: number, rows: { from_user_id: string; to_user_id: string; deleted: boolean }[]) {
  if (!rows.length) return
  const version = Date.now()
  await clickhouse().insert({
    table: 'user_aliases',
    format: 'JSONEachRow',
    values: rows.map((r) => ({ project_id: projectId, environment: ENV, from_user_id: r.from_user_id, to_user_id: r.to_user_id, version, is_deleted: r.deleted ? 1 : 0 })),
  })
}

/** A user id's canonical id: where its live alias points, or itself. */
async function canonical(projectId: number, id: string) {
  const r = await postgres().query(`SELECT to_user_id FROM user_aliases WHERE project_id = $1 AND environment = $2 AND from_user_id = $3 AND deleted_at IS NULL`, [projectId, ENV, id])
  return (r.rows[0]?.to_user_id as string | undefined) ?? id
}

/** What linking would do: each side's events and the total after. */
api.get('/api/projects/:id/persons/link-preview', async (c) => {
  const projectId = Number(c.req.param('id'))
  const from = c.req.query('from') ?? ''
  const to = c.req.query('to') ?? ''
  if (!from || !to || from === to) return c.json({ code: 'invalid_link', message: 'Pick two different people.' }, 400)
  const target = await canonical(projectId, to)
  const count = async (id: string) => {
    const q = compile({ kind: 'person', id } as QuerySpec, projectId)[0]
    const rs = (await (await clickhouse().query({ query: q.sql, query_params: q.params, format: 'JSONEachRow' })).json()) as { events: number; first_seen: string; last_seen: string }[]
    return rs[0] ?? { events: 0, first_seen: '', last_seen: '' }
  }
  const [a, b] = await Promise.all([count(from), count(target)])
  return c.json({ from: { id: from, ...a }, to: { id: target, ...b }, combined: Number(a.events) + Number(b.events), redirected: target !== to })
})

api.post('/api/projects/:id/persons/link', async (c) => {
  const projectId = Number(c.req.param('id'))
  const body = (await c.req.json().catch(() => null)) as { from_user_id?: string; to_user_id?: string } | null
  const from = String(body?.from_user_id ?? '').trim()
  const to = String(body?.to_user_id ?? '').trim()
  if (!from || !to) return c.json({ code: 'invalid_link', message: 'Send from_user_id and to_user_id.' }, 400)
  if (BLOCKED.has(from.toLowerCase()) || BLOCKED.has(to.toLowerCase())) return c.json({ code: 'blocked_user_id', message: 'That id is a placeholder and cannot be linked.' }, 400)
  const target = await canonical(projectId, to)
  if (target === from) return c.json({ code: 'link_cycle', message: `${to} is already linked into ${from}. Unlink it first.` }, 409)
  if ((await canonical(projectId, from)) !== from) return c.json({ code: 'already_linked', message: `${from} is already linked to someone. Unlink it first.` }, 409)
  const pg = await postgres().connect()
  try {
    await pg.query('BEGIN')
    const ins = await pg.query(
      `INSERT INTO user_aliases (project_id, environment, from_user_id, to_user_id) VALUES ($1, $2, $3, $4) RETURNING id`,
      [projectId, ENV, from, target],
    )
    // anything that pointed at `from` now points at the canonical id, so links never chain
    const moved = await pg.query(
      `UPDATE user_aliases SET to_user_id = $4 WHERE project_id = $1 AND environment = $2 AND to_user_id = $3 AND deleted_at IS NULL RETURNING from_user_id`,
      [projectId, ENV, from, target],
    )
    await pg.query('COMMIT')
    await mirrorAliases(projectId, [{ from_user_id: from, to_user_id: target, deleted: false }, ...moved.rows.map((r) => ({ from_user_id: r.from_user_id as string, to_user_id: target, deleted: false }))])
    return c.json({ id: Number(ins.rows[0].id), from_user_id: from, to_user_id: target, moved: moved.rowCount })
  } catch (e) {
    await pg.query('ROLLBACK')
    console.error('link failed', (e as Error).message)
    return c.json({ code: 'link_failed', message: 'The link could not be saved. Try again.' }, 500)
  } finally {
    pg.release()
  }
})

/** Links into and out of one person. */
api.get('/api/projects/:id/persons/links', async (c) => {
  const projectId = Number(c.req.param('id'))
  const id = c.req.query('user') ?? ''
  const r = await postgres().query(
    `SELECT id, from_user_id, to_user_id, created_by, created_at FROM user_aliases
      WHERE project_id = $1 AND environment = $2 AND deleted_at IS NULL AND (to_user_id = $3 OR from_user_id = $3) ORDER BY created_at DESC`,
    [projectId, ENV, id],
  )
  return c.json({ links: r.rows.map((x) => ({ ...x, id: Number(x.id) })) })
})

api.delete('/api/projects/:id/persons/links/:linkId', async (c) => {
  const projectId = Number(c.req.param('id'))
  const r = await postgres().query(
    `UPDATE user_aliases SET deleted_at = now() WHERE project_id = $1 AND id = $2 AND deleted_at IS NULL RETURNING from_user_id, to_user_id`,
    [projectId, Number(c.req.param('linkId'))],
  )
  if (!r.rowCount) return c.json({ code: 'not_found', message: 'That link does not exist or was already removed.' }, 404)
  await mirrorAliases(projectId, [{ from_user_id: r.rows[0].from_user_id, to_user_id: r.rows[0].to_user_id, deleted: true }])
  return c.json({ ok: true })
})
