/* ─────────────────────────────────────────────────────────
 * CAPTURE (PRD 6.3 write path, 8.13 ingestion API)
 *   1 key  →  2 limits  →  3 validate  →  4 enrich, drop IP + UA
 *   5 raw batch to storage  →  6 queue job  →  7 answer 200
 * Nothing is acknowledged before it is stored. 429 and 503 mean
 * nothing was stored, so the SDK retries with the same ids.
 * ───────────────────────────────────────────────────────── */
import { SELFTEST_ENV, SELFTEST_PROJECT, selftestKey } from './instance.ts'
import { Hono, type Context } from 'hono'
import { gunzipSync } from 'node:zlib'
import { v7 as uuidv7 } from 'uuid'
import { Queue } from 'bullmq'
import { LIMITS, validateEvent, correctTimestamp, type CaptureBatch, type Rejection } from '@platform/schema'
import { config } from './config.ts'
import { queueConnection } from './db.ts'
import { keyFromRequest, lookupWriteKey } from './keys.ts'
import { parseAgent, visitorHash, referrerDomain, utm, channel } from './enrich.ts'
import { putRaw, rawKey } from './storage.ts'

export const INGEST_QUEUE = 'ingest'

/** Same deny-list as the SDK, applied again here for callers that skip the SDK (PRD 8.5). */
const SECRET_PARAMS = new Set(['token', 'access_token', 'auth', 'password', 'pass', 'email', 'code', 'state', 'session', 'key', 'secret', 'jwt'])
function stripSecrets(href: string) {
  try {
    const u = new URL(href)
    let changed = false
    for (const k of [...u.searchParams.keys()]) if (SECRET_PARAMS.has(k.toLowerCase())) (u.searchParams.delete(k), (changed = true))
    return changed ? u.toString() : href
  } catch {
    return href
  }
}
let queue: Queue | null = null
export const ingestQueue = () => (queue ??= new Queue(INGEST_QUEUE, { connection: queueConnection() }))

/** The row the worker receives for each accepted event. */
export type StagedEvent = {
  id: string
  event: string
  timestamp: number
  client_timestamp: number
  received_at: number
  ts_status: 'ok' | 'skew_corrected' | 'future_clamped' | 'imported'
  device_id: string
  user_id: string
  session_id: string
  tracking_mode: 'consent_free' | 'identified'
  account_ids: Record<string, string>
  properties: Record<string, unknown>
  country_code: string
  region_code: string
  city: string
  browser: string
  browser_version: string
  os: string
  os_version: string
  device_type: string
  referrer_domain: string
  channel: string
  utm_source: string
  utm_medium: string
  utm_campaign: string
  is_bot: boolean
  lib: string
  lib_version: string
}

export type IngestJob = { projectId: number; environment: string; batchId: string; key: string; count: number }

let inFlight = 0
let depthCache = { at: 0, depth: 0 }
async function queueDepth() {
  if (Date.now() - depthCache.at > 1000) depthCache = { at: Date.now(), depth: await ingestQueue().getWaitingCount() }
  return depthCache.depth
}

const problem = (c: Context, status: 400 | 401 | 403 | 413 | 415 | 429 | 503, code: string, message: string, retryAfter?: number) => {
  if (retryAfter) c.header('Retry-After', String(retryAfter))
  return c.json({ status: 'error', code, message }, status)
}

function cors(c: Context) {
  const origin = c.req.header('Origin')
  if (origin) c.header('Access-Control-Allow-Origin', origin)
  c.header('Vary', 'Origin')
}

export const capture = new Hono()

capture.options('/v1/*', (c) => {
  cors(c)
  c.header('Access-Control-Allow-Methods', 'POST, GET, OPTIONS')
  c.header('Access-Control-Allow-Headers', 'Authorization, Content-Type, Content-Encoding, X-Sentry-Auth')
  c.header('Access-Control-Max-Age', '86400')
  return c.body(null, 204)
})

capture.post('/v1/b', async (c) => {
  cors(c)
  const receivedAt = Date.now()

  // 2. limits that need no body
  if (inFlight >= config.limits.inFlight) return problem(c, 429, 'rate_limited', 'Too many requests in flight.', 2)
  if ((await queueDepth().catch(() => Infinity)) >= config.limits.queueDepth) return problem(c, 429, 'rate_limited', 'The ingest queue is full.', 5)
  inFlight++
  try {
    // body: text/plain or application/json, optionally gzip
    const enc = c.req.header('Content-Encoding')
    if (enc && enc !== 'gzip' && enc !== 'identity') return problem(c, 415, 'unsupported_media_type', `Content-Encoding '${enc}' is not supported; use gzip.`)
    let raw = Buffer.from(await c.req.arrayBuffer())
    if (raw.length > LIMITS.bodyBytes) return problem(c, 413, 'payload_too_large', 'The body is over 5 MB. Send smaller batches.')
    if (enc === 'gzip' || (raw[0] === 0x1f && raw[1] === 0x8b)) {
      try {
        raw = gunzipSync(raw, { maxOutputLength: LIMITS.bodyBytes * 4 })
      } catch {
        return problem(c, 400, 'invalid_body', 'The body is not valid gzip.')
      }
    }
    let body: CaptureBatch & { writeKey?: string }
    try {
      body = JSON.parse(raw.toString('utf8'))
    } catch {
      return problem(c, 400, 'invalid_body', 'The body is not valid JSON.')
    }
    if (!body || !Array.isArray(body.events)) return problem(c, 400, 'invalid_body', 'The body needs an "events" array.')
    if (body.events.length > LIMITS.eventsPerBatch) return problem(c, 413, 'payload_too_large', `Send at most ${LIMITS.eventsPerBatch} events per batch.`)

    // 1. key: an unknown key is 401, never a silent 200
    const key = keyFromRequest(c.req.header('Authorization'), c.req.query('key'), body.writeKey)
    if (!key) return problem(c, 401, 'invalid_key', 'Send your write key as a Bearer token or ?key=.')
    let info
    // the synthetic health event: project 0, which nobody can open (instance.ts)
    const synthetic = key === selftestKey()
    try {
      info = synthetic ? { projectId: SELFTEST_PROJECT, allowedOrigins: null, trackingMode: 'identified' as const } : await lookupWriteKey(key)
    } catch {
      return problem(c, 503, 'unavailable', 'Key lookup is unavailable. Retry shortly.', 5)
    }
    if (!info) return problem(c, 401, 'invalid_key', 'This write key is unknown or revoked.')
    const origin = c.req.header('Origin')
    if (info.allowedOrigins?.length && origin && !info.allowedOrigins.includes(origin))
      return problem(c, 403, 'origin_not_allowed', `Origin ${origin} is not allowed for this key.`)

    // 3 + 4. validate and enrich; the IP and raw user agent stop here
    const ip = (c.req.header('X-Forwarded-For')?.split(',')[0] ?? c.req.header('X-Real-IP') ?? '').trim() || 'unknown'
    const ua = c.req.header('User-Agent') ?? ''
    const agent = parseAgent(ua)
    const country = config.trustGeoHeader ? (c.req.header(config.trustGeoHeader) ?? '').slice(0, 2).toUpperCase() : ''
    const mode = info.trackingMode
    const rejected: Rejection[] = []
    const staged: StagedEvent[] = []
    for (let i = 0; i < body.events.length; i++) {
      const e = body.events[i]
      const bad = validateEvent(e, i, mode)
      if (bad) {
        rejected.push(bad)
        continue
      }
      const t = correctTimestamp(e.timestamp, body.sent_at, receivedAt, !!body.historical)
      if (!t) {
        rejected.push({ index: i, id: e.id, code: 'timestamp_out_of_range', message: 'timestamp is before 2015-01-01 or unreadable' })
        continue
      }
      const props = { ...(e.properties ?? {}) }
      for (const k of ['$current_url', '$referrer'] as const) if (typeof props[k] === 'string') props[k] = stripSecrets(props[k] as string)
      const url = String(props.$current_url ?? '')
      let host = ''
      try {
        host = url ? new URL(url).hostname : ''
      } catch {
        /* keep empty */
      }
      if (url && props.$pathname === undefined) {
        try {
          props.$pathname = new URL(url).pathname
        } catch {
          /* ignore */
        }
      }
      const ref = referrerDomain(String(props.$referrer ?? ''), host)
      const u = utm(url)
      const device = e.device_id || (await visitorHash(info.projectId, url, ip, ua, new Date(t.ts)))
      staged.push({
        id: e.id,
        event: e.event,
        timestamp: t.ts,
        client_timestamp: t.client,
        received_at: receivedAt,
        ts_status: t.status,
        device_id: device,
        user_id: e.user_id ?? '',
        session_id: e.session_id ?? '',
        tracking_mode: e.device_id ? 'identified' : 'consent_free',
        account_ids: e.groups ?? {},
        properties: props,
        country_code: country,
        region_code: '',
        city: '',
        ...agent,
        referrer_domain: ref,
        channel: e.event === '$pageview' ? channel(ref, u) : '',
        utm_source: u.utm_source,
        utm_medium: u.utm_medium,
        utm_campaign: u.utm_campaign,
        lib: body.lib?.name ?? '',
        lib_version: body.lib?.version ?? '',
      })
    }
    if (!staged.length && rejected.length) return c.json({ status: 'error', code: 'all_events_invalid', rejected }, 400)

    // 5 + 6. store, then queue; only then 200
    const batchId = uuidv7()
    const environment = synthetic ? SELFTEST_ENV : 'production'
    const objectKey = rawKey(info.projectId, batchId)
    try {
      await putRaw(objectKey, staged)
      await ingestQueue().add(
        'ingest',
        { projectId: info.projectId, environment, batchId, key: objectKey, count: staged.length } satisfies IngestJob,
        { jobId: batchId, attempts: 6, backoff: { type: 'exponential', delay: 5000 }, removeOnComplete: 1000, removeOnFail: 5000 },
      )
    } catch (err) {
      console.error('capture: store or enqueue failed', err)
      return problem(c, 503, 'unavailable', 'Storage is unavailable; nothing was stored. Retry with the same ids.', 5)
    }
    return c.json({ status: 'ok', accepted: staged.length, rejected, batch_id: batchId })
  } finally {
    inFlight--
  }
})

capture.get('/v1/health', (c) => c.json({ status: 'ok' }))
