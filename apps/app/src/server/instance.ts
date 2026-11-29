/* ─────────────────────────────────────────────────────────
 * INSTANCE HEALTH AND FIRST RUN (PRD 19.1, 19.2 faults 8 to 11, SH-10, SH-14)
 *
 *   selftest   one synthetic event through the real path: capture →
 *              object store → queue → worker → ClickHouse, read back.
 *              It belongs to project 0, which no one can open, and is
 *              swept daily. The key is derived from SECRET_KEY.
 *   /healthz   the process is up (for restarts)
 *   /readyz    every dependency answers, the schema is this release's,
 *              and the last synthetic event made it through (for the
 *              load balancer and the installer). No heartbeat keys.
 *   setup      on a production install the first owner needs a
 *              one-time link, made by `platformctl setup-link` and
 *              printed by the installer; it lasts 24 hours. Nobody can
 *              take an open install by finding its URL first.
 * ───────────────────────────────────────────────────────── */
import { createHash, createHmac, randomBytes } from 'node:crypto'
import { readdir } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { Hono } from 'hono'
import { v7 as uuidv7 } from 'uuid'
import { config } from './config.ts'
import { clickhouse, postgres, valkey } from './db.ts'
import { checkStorage } from './storage.ts'

export const SELFTEST_PROJECT = 0
export const SELFTEST_ENV = 'selftest'

const secret = () => process.env.SECRET_KEY || 'development-only-secret'
export const selftestKey = () => 'pk_selftest_' + createHmac('sha256', secret()).update('selftest').digest('base64url').slice(0, 32)

type Stage = { stage: string; ok: boolean; ms: number; detail?: string }

/** send one event through the public capture endpoint and wait until ClickHouse has it */
export async function selftest(base = `http://127.0.0.1:${config.port}`, timeoutMs = 30_000): Promise<{ ok: boolean; stages: Stage[] }> {
  const stages: Stage[] = []
  const id = uuidv7()
  const step = async (stage: string, fn: () => Promise<string | void>) => {
    const t = Date.now()
    try {
      const detail = await fn()
      stages.push({ stage, ok: true, ms: Date.now() - t, ...(detail ? { detail } : {}) })
      return true
    } catch (e) {
      stages.push({ stage, ok: false, ms: Date.now() - t, detail: (e as Error).message })
      return false
    }
  }
  const ok =
    (await step('object store', () => checkStorage())) &&
    (await step('capture', async () => {
      const r = await fetch(`${base}/v1/b`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', authorization: `Bearer ${selftestKey()}` },
        body: JSON.stringify({ events: [{ id, event: 'platform_selftest', timestamp: new Date().toISOString(), device_id: 'selftest', properties: {} }] }),
      })
      if (!r.ok) throw new Error(`capture answered ${r.status} ${await r.text()}`)
    })) &&
    (await step('queue and worker', async () => {
      const end = Date.now() + timeoutMs
      while (Date.now() < end) {
        const q = await clickhouse().query({ query: `SELECT count() AS n FROM events WHERE project_id = 0 AND environment = 'selftest' AND id = {id:UUID}`, query_params: { id }, format: 'JSONEachRow' })
        if (Number(((await q.json()) as { n: number }[])[0]?.n)) return
        await new Promise((r) => setTimeout(r, 400))
      }
      throw new Error(`the event did not reach ClickHouse within ${timeoutMs / 1000}s; is a worker running?`)
    }))
  return { ok, stages }
}

/* ── schema version: every role refuses to be ready on a schema it was not built for ── */

const schemaRoot = fileURLToPath(new URL('../../../../packages/schema/src/', import.meta.url))
export async function schemaState() {
  const want = {
    postgres: (await readdir(schemaRoot + 'postgres')).filter((f) => f.endsWith('.sql')).sort(),
    clickhouse: (await readdir(schemaRoot + 'clickhouse')).filter((f) => f.endsWith('.sql')).sort(),
  }
  const pg = new Set((await postgres().query(`SELECT name FROM schema_migrations`)).rows.map((r) => r.name as string))
  const ch = new Set(((await (await clickhouse().query({ query: 'SELECT name FROM schema_migrations FINAL', format: 'JSONEachRow' })).json()) as { name: string }[]).map((r) => r.name))
  const missing = [...want.postgres.filter((f) => !pg.has(f)).map((f) => 'postgres/' + f), ...want.clickhouse.filter((f) => !ch.has(f)).map((f) => 'clickhouse/' + f)]
  // a newer release ran here: its files are unknown to us, so this image is older than the data
  const known = new Set([...want.postgres, ...want.clickhouse])
  const newer = [...pg, ...ch].filter((f) => !known.has(f))
  return { version: `${want.postgres.at(-1)}+${want.clickhouse.at(-1)}`, missing, newer }
}

/* ── the synthetic check, every 60 seconds, and the daily sweep ── */

let last: { at: number; ok: boolean; stages: Stage[] } | null = null

export function startHealth() {
  const run = async () => {
    const r = await selftest().catch((e) => ({ ok: false, stages: [{ stage: 'selftest', ok: false, ms: 0, detail: (e as Error).message }] }))
    last = { at: Date.now(), ...r }
    if (!r.ok) console.error('health: synthetic event failed', JSON.stringify(r.stages.filter((s) => !s.ok)))
  }
  const first = setTimeout(run, 5_000)
  const every = setInterval(run, 60_000)
  const sweep = setInterval(async () => {
    if (await valkey().set('selftest:swept', '1', 'EX', 23 * 3600, 'NX')) clickhouse().command({ query: `DELETE FROM events WHERE project_id = 0 AND environment = 'selftest' AND timestamp < now() - INTERVAL 1 DAY` }).catch(() => {})
  }, 3_600_000)
  return () => (clearTimeout(first), clearInterval(every), clearInterval(sweep))
}

export const health = new Hono()

health.get('/healthz', (c) => c.json({ status: 'ok' }))

health.get('/readyz', async (c) => {
  const checks: Record<string, string> = {}
  const ping = async (name: string, fn: () => Promise<unknown>) => {
    try {
      await Promise.race([fn(), new Promise((_, no) => setTimeout(() => no(new Error('timed out after 3s')), 3000))])
      checks[name] = 'ok'
    } catch (e) {
      checks[name] = (e as Error).message
    }
  }
  await Promise.all([
    ping('postgres', () => postgres().query('SELECT 1')),
    ping('clickhouse', () => clickhouse().query({ query: 'SELECT 1' })),
    ping('valkey', () => valkey().ping()),
    ping('object store', () => checkStorage()),
  ])
  try {
    const s = await schemaState()
    checks.schema = s.missing.length ? `missing ${s.missing.join(', ')}` : s.newer.length ? `the data is from a newer release (${s.newer.join(', ')}); run that release` : 'ok'
  } catch (e) {
    checks.schema = (e as Error).message
  }
  // the synthetic event only runs where a worker runs; a fresh process has no result yet
  if (last) checks.pipeline = last.ok ? 'ok' : last.stages.filter((s) => !s.ok).map((s) => `${s.stage}: ${s.detail}`).join('; ')
  const ok = Object.values(checks).every((v) => v === 'ok')
  return c.json({ status: ok ? 'ready' : 'not_ready', checks, last_synthetic_at: last ? new Date(last.at).toISOString() : null }, ok ? 200 : 503)
})

/* ── first-owner setup links ── */

const sha = (t: string) => createHash('sha256').update(t).digest('hex')

/** a setup link is needed when this is a production install and nobody has an account yet */
export const setupNeedsToken = () => config.env === 'production'

export async function makeSetupLink() {
  const users = Number((await postgres().query(`SELECT count(*) AS n FROM users`)).rows[0].n)
  if (users) return null
  const token = randomBytes(24).toString('base64url')
  await postgres().query(`INSERT INTO setup_tokens (token_hash, expires_at) VALUES ($1, now() + interval '24 hours')`, [sha(token)])
  return `${config.appUrl.replace(/\/$/, '')}/?setup=${token}`
}

export async function checkSetupToken(token: string | undefined) {
  if (!setupNeedsToken()) return true
  if (!token) return false
  const r = await postgres().query(`SELECT 1 FROM setup_tokens WHERE token_hash = $1 AND expires_at > now() AND used_at IS NULL`, [sha(token)])
  return !!r.rowCount
}

export async function useSetupToken(pg: { query: (q: string, v?: unknown[]) => Promise<unknown> }, token: string | undefined) {
  if (token) await pg.query(`UPDATE setup_tokens SET used_at = now() WHERE token_hash = $1`, [sha(token)])
}
