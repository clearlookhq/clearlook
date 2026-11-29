/* ─────────────────────────────────────────────────────────
 * WORKER (PRD 6.3 steps 7 to 10)
 *   dedup by event id (24 h)  →  session id  →  identity links
 *   →  ClickHouse insert (dedup token = batch id)  →  ledger
 * A failed job retries 6 times; the raw batch stays 7 days, so
 * nothing is lost if ClickHouse is down for a while.
 * ───────────────────────────────────────────────────────── */
import { blockedIds } from './erasure.ts'
import { Worker } from 'bullmq'
import { v7 as uuidv7 } from 'uuid'
import { config } from './config.ts'
import { clickhouse, postgres, queueConnection, valkey } from './db.ts'
import { getRaw } from './storage.ts'
import { BLOCKED_IDS } from '@platform/schema'
import { INGEST_QUEUE, type IngestJob, type StagedEvent } from './capture.ts'

const SESSION_IDLE_MS = 30 * 60_000
const SESSION_MAX_MS = 24 * 3_600_000

const chTime = (ms: number) => new Date(ms).toISOString().replace('T', ' ').replace('Z', '')

/** Keep the SDK's session id; otherwise derive one: 30 min idle or 24 h cap starts a new visit (PRD 7.5). */
async function assignSessions(projectId: number, env: string, events: StagedEvent[]) {
  const r = valkey()
  const sorted = [...events].sort((a, b) => a.timestamp - b.timestamp)
  for (const e of sorted) {
    if (e.session_id) continue
    const k = `sess:${projectId}:${env}:${e.device_id}`
    const cur = await r.get(k)
    let s = cur ? (JSON.parse(cur) as { id: string; start: number; last: number }) : null
    if (!s || e.timestamp - s.last > SESSION_IDLE_MS || e.timestamp - s.start > SESSION_MAX_MS) {
      s = { id: uuidv7(), start: e.timestamp, last: e.timestamp }
    } else if (e.timestamp > s.last) s.last = e.timestamp
    e.session_id = s.id
    await r.set(k, JSON.stringify(s), 'PX', SESSION_IDLE_MS + 60_000)
  }
}

/** $identify links a device to a user: Postgres is the source of truth, ClickHouse mirrors it (PRD 7.4). */
async function linkIdentities(projectId: number, env: string, events: StagedEvent[]) {
  const links = events.filter((e) => e.event === '$identify' && e.user_id && e.device_id)
  if (!links.length) return
  const rows = links.map((e) => ({
    project_id: projectId,
    environment: env,
    device_id: e.device_id,
    user_id: e.user_id,
    linked_at: chTime(e.timestamp),
    source: 'identify',
    version: Date.now(),
    is_deleted: 0,
  }))
  try {
    for (const l of rows)
      await postgres().query(
        `INSERT INTO device_user_links (project_id, environment, device_id, user_id, linked_at, source)
         VALUES ($1,$2,$3,$4,$5,'identify') ON CONFLICT DO NOTHING`,
        [projectId, env, l.device_id, l.user_id, new Date(l.linked_at + 'Z')],
      )
  } catch (e) {
    // Postgres being down never blocks ingest (PRD 6.3.1); the mirror below still records the link
    console.warn('worker: identity link not written to postgres', (e as Error).message)
  }
  await clickhouse().insert({ table: 'device_user_links', values: rows, format: 'JSONEachRow' })
}

/* ── identity hygiene and profiles (PRD 10.9, 10.10) ────── */

/** Placeholder ids that would glue strangers together; rejected as user ids and counted. */
const MAX_ACCOUNT_TYPES = 5

type Issue = { kind: string; detail: string }

function dropBlockedIds(events: StagedEvent[], issues: Issue[]) {
  for (const e of events) {
    if (!e.user_id) continue
    if (BLOCKED_IDS.has(e.user_id.trim().toLowerCase()) || !e.user_id.trim()) {
      issues.push({ kind: 'blocked_user_id', detail: e.user_id })
      e.user_id = ''
    }
  }
}

const obj = (v: unknown) => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null)

const ONCE = 9223372036854775807n

/**
 * Person properties, one row per key, appended without reading: $set keeps the
 * newest value, $set_once and location keep the oldest. Each row says when and by
 * which event. Concurrent batches cannot overwrite each other.
 */
async function writePersonProperties(projectId: number, env: string, events: StagedEvent[]) {
  const rows: Record<string, unknown>[] = []
  const row = (e: StagedEvent, key: string, value: unknown, mode: 'set' | 'once') =>
    rows.push({
      project_id: projectId,
      environment: env,
      user_id: e.user_id,
      key,
      mode,
      value: JSON.stringify(value ?? null),
      set_at: chTime(e.timestamp),
      source_event: e.event,
      version: (mode === 'set' ? BigInt(e.timestamp) : ONCE - BigInt(e.timestamp)).toString(),
    })
  for (const e of events) {
    if (!e.user_id) continue
    for (const [k, v] of Object.entries(obj(e.properties.$set) ?? {})) row(e, k, v, 'set')
    for (const [k, v] of Object.entries(obj(e.properties.$set_once) ?? {})) row(e, k, v, 'once')
    // location, the oldest wins, so a later event or a link never overwrites it
    if (e.country_code) row(e, '$initial_country', e.country_code, 'once')
    if (e.city) row(e, '$initial_city', e.city, 'once')
    // no $initial_channel: the first signed-in event is the sign-in, which has no referrer;
    // where someone came from is read from their first event, anonymous ones included
  }
  if (rows.length) await clickhouse().insert({ table: 'person_properties', values: rows, format: 'JSONEachRow' })
}

/** $groupidentify sets an account's properties (newest wins); at most 5 account types per project. */
async function writeAccountProperties(projectId: number, env: string, events: StagedEvent[], issues: Issue[]) {
  const r = valkey()
  const typesKey = `acct_types:${projectId}:${env}`
  const allowed = async (type: string) => {
    if (await r.sismember(typesKey, type)) return true
    if ((await r.scard(typesKey)) >= MAX_ACCOUNT_TYPES) return false
    await r.sadd(typesKey, type)
    return true
  }
  // events tagged with a sixth type keep their other accounts; the extra one is dropped and counted
  for (const e of events)
    for (const type of Object.keys(e.account_ids ?? {}))
      if (!(await allowed(type))) {
        issues.push({ kind: 'account_type_limit', detail: type })
        delete e.account_ids[type]
      }
  const rows: Record<string, unknown>[] = []
  for (const e of events) {
    if (e.event !== '$groupidentify') continue
    const type = String(e.properties.$group_type ?? '')
    const key = String(e.properties.$group_key ?? '')
    if (!type || !key || !(await allowed(type))) continue
    for (const [k, v] of Object.entries(obj(e.properties.$group_set) ?? {}))
      rows.push({
        project_id: projectId,
        environment: env,
        account_type: type,
        account_id: key,
        key: k,
        value: JSON.stringify(v ?? null),
        set_at: chTime(e.timestamp),
        source_event: e.event,
        version: String(e.timestamp),
      })
  }
  if (rows.length) await clickhouse().insert({ table: 'account_properties', values: rows, format: 'JSONEachRow' })
}

async function recordIssues(projectId: number, env: string, issues: Issue[]) {
  if (!issues.length) return
  const day = new Date().toISOString().slice(0, 10)
  const counts = new Map<string, number>()
  for (const i of issues) counts.set(`${i.kind}\u0000${i.detail}`, (counts.get(`${i.kind}\u0000${i.detail}`) ?? 0) + 1)
  await clickhouse().insert({
    table: 'data_quality',
    format: 'JSONEachRow',
    values: [...counts].map(([k, count]) => {
      const [kind, detail] = k.split('\u0000')
      return { project_id: projectId, environment: env, day, kind, detail, count }
    }),
  })
}

export async function processBatch(job: IngestJob) {
  const all = await getRaw<StagedEvent>(job.key)
  // the same id twice in one batch is stored once
  const seen = new Set<string>()
  const staged = all.filter((e) => !seen.has(e.id) && (seen.add(e.id), true))

  // 7. dedup by event id for 24 h; a retried batch keeps its own claims
  const r = valkey()
  const pipe = r.pipeline()
  for (const e of staged) pipe.set(`dedup:${job.projectId}:${e.id}`, job.batchId, 'EX', 86400, 'NX')
  const claimed = await pipe.exec()
  const owners = await r.mget(...staged.map((e) => `dedup:${job.projectId}:${e.id}`))
  const fresh = staged.filter((_, i) => claimed?.[i]?.[1] === 'OK' || owners[i] === job.batchId)

  // 8. enrich
  const issues: Issue[] = []
  dropBlockedIds(fresh, issues)
  // erased people stay erased: their new events (and replayed raw batches) are not stored (DM-18)
  const erased = await blockedIds(job.projectId, fresh.flatMap((e) => [e.user_id, e.device_id]))
  if (erased.size) fresh.splice(0, fresh.length, ...fresh.filter((e) => !erased.has(e.user_id) && !erased.has(e.device_id)))
  await assignSessions(job.projectId, job.environment, fresh)
  await linkIdentities(job.projectId, job.environment, fresh)
  await writeAccountProperties(job.projectId, job.environment, fresh, issues)
  await writePersonProperties(job.projectId, job.environment, fresh)
  await recordIssues(job.projectId, job.environment, issues)

  // 9. insert; the token makes a retried insert of the same batch a no-op
  if (fresh.length) {
    await clickhouse().insert({
      table: 'events',
      format: 'JSONEachRow',
      values: fresh.map((e) => {
        const nullKeys = Object.entries(e.properties).filter(([, v]) => v === null).map(([k]) => k)
        return {
          ...e,
          project_id: job.projectId,
          environment: job.environment,
          timestamp: chTime(e.timestamp),
          client_timestamp: chTime(e.client_timestamp),
          received_at: chTime(e.received_at),
          properties: e.properties,
          properties_null_keys: nullKeys,
          ip: null,
          batch_id: job.batchId,
        }
      }),
      clickhouse_settings: {
        async_insert: 1,
        wait_for_async_insert: 1,
        insert_deduplication_token: `${job.batchId}:events`,
        input_format_skip_unknown_fields: 1,
      },
    })
  }

  // 10. ledger
  await clickhouse().insert({
    table: 'ingest_batches',
    format: 'JSONEachRow',
    values: [{ project_id: job.projectId, batch_id: job.batchId, object_key: job.key, event_count: fresh.length, processed_at: chTime(Date.now()) }],
  })
  return { inserted: fresh.length, duplicates: all.length - fresh.length }
}

export function startWorker() {
  const w = new Worker<IngestJob>(INGEST_QUEUE, async (job) => processBatch(job.data), {
    connection: queueConnection(),
    concurrency: config.workerConcurrency,
  })
  w.on('failed', (job, err) => console.error(`worker: batch ${job?.id} failed (attempt ${job?.attemptsMade})`, err.message))
  return w
}
