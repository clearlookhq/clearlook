/* ─────────────────────────────────────────────────────────
 * EVENT SCHEMA (PRD 8.13.3, 8.13.7, 8.13.8, 8.14)
 * One place that says what a valid event is. capture uses it
 * to accept or reject each event; the SDK uses the types.
 * ───────────────────────────────────────────────────────── */

export const RESERVED_EVENTS = new Set([
  '$pageview', '$pageleave', '$heartbeat', '$identify', '$groupidentify', '$autocapture', '$rageclick', '$deadclick',
  '$exception', '$web_vitals', '$flag_exposure', '$survey_shown', '$survey_answered', '$survey_dismissed',
  '$consent_granted', '$consent_denied', '$screen', '$app_installed', '$app_updated', '$app_opened', '$app_backgrounded',
  '$sdk_error', '$queue_overflow', '$process_profile',
])

export const RESERVED_PROPERTIES = new Set([
  '$current_url', '$pathname', '$host', '$referrer', '$title', '$screen_width', '$screen_height', '$viewport_width',
  '$viewport_height', '$lib', '$lib_version', '$os', '$os_version', '$device_model', '$app_version', '$app_build',
  '$screen_name', '$session_id', '$window_id', '$set', '$set_once', '$unset', '$groups', '$ip', '$gpc', '$revenue',
  '$currency', '$utm_source', '$utm_medium', '$utm_campaign', '$utm_term', '$utm_content', '$gclid', '$fbclid', '$msclkid',
  // account traits sent by group(type, id, traits) as $groupidentify
  '$group_type', '$group_key', '$group_set',
])

/** Ids that would silently merge unrelated people (PRD 7.4). */
export const BLOCKED_IDS = new Set([
  'anonymous', 'guest', 'null', 'undefined', '0', '[object object]', 'email', 'true', 'false', '', '-1',
  '00000000-0000-0000-0000-000000000000',
])

export const LIMITS = {
  bodyBytes: 5 * 1024 * 1024,
  eventsPerBatch: 1000,
  eventBytes: 256 * 1024,
  nameLength: 200,
  maxDepth: 10,
  stringBytes: 64 * 1024,
  propertiesPerEvent: 1000,
  futureSkewMs: 10 * 60 * 1000,
  earliest: Date.UTC(2015, 0, 1),
} as const

export type Properties = Record<string, unknown>

export type IncomingEvent = {
  id: string
  event: string
  timestamp?: string
  device_id?: string
  session_id?: string
  user_id?: string
  groups?: Record<string, string>
  properties?: Properties
}

export type CaptureBatch = {
  sent_at?: string
  historical?: boolean
  lib?: { name: string; version: string }
  events: IncomingEvent[]
}

export type RejectCode =
  | 'missing_event_name'
  | 'missing_id_fields'
  | 'invalid_uuid'
  | 'event_too_large'
  | 'timestamp_out_of_range'
  | 'reserved_name_misuse'
  | 'blocked_user_id'
  | 'invalid_property_type'

export type Rejection = { index: number; id?: string; code: RejectCode; message: string }

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

function depth(v: unknown, d = 0): number {
  if (d > LIMITS.maxDepth) return d
  if (v && typeof v === 'object') {
    let m = d
    for (const x of Object.values(v as object)) m = Math.max(m, depth(x, d + 1))
    return m
  }
  return d
}

/** Validate one event. Returns null when it is fine. */
export function validateEvent(e: IncomingEvent, index: number, mode: 'consent_free' | 'identified'): Rejection | null {
  const r = (code: RejectCode, message: string): Rejection => ({ index, id: typeof e?.id === 'string' ? e.id : undefined, code, message })
  if (!e || typeof e !== 'object') return r('invalid_property_type', 'event is not an object')
  if (typeof e.event !== 'string' || !e.event.trim()) return r('missing_event_name', 'event name is required')
  if (e.event.length > LIMITS.nameLength) return r('invalid_property_type', `event name is over ${LIMITS.nameLength} characters`)
  if (typeof e.id !== 'string' || !UUID.test(e.id)) return r('invalid_uuid', 'id must be a UUID (the SDK sends UUIDv7)')
  if (e.event.startsWith('$') && !RESERVED_EVENTS.has(e.event)) return r('reserved_name_misuse', `'${e.event}' is not a known $ event; drop the $ for custom events`)
  if (mode === 'identified' && !e.device_id && !e.user_id) return r('missing_id_fields', 'send device_id or user_id')
  if (e.user_id !== undefined) {
    if (typeof e.user_id !== 'string') return r('invalid_property_type', 'user_id must be a string')
    // a blocked id (anonymous, null, ...) is not a rejection: the worker drops the id, keeps the event and counts it
  }
  if (e.properties !== undefined) {
    if (typeof e.properties !== 'object' || Array.isArray(e.properties) || e.properties === null) return r('invalid_property_type', 'properties must be an object')
    const keys = Object.keys(e.properties)
    if (keys.length > LIMITS.propertiesPerEvent) return r('event_too_large', `over ${LIMITS.propertiesPerEvent} properties`)
    for (const k of keys) {
      if (k.length > LIMITS.nameLength) return r('invalid_property_type', `property '${k.slice(0, 40)}…' name is too long`)
      if (k.startsWith('$') && !RESERVED_PROPERTIES.has(k)) return r('reserved_name_misuse', `'${k}' is not a known $ property; drop the $`)
      const v = e.properties[k]
      if (typeof v === 'string' && v.length > LIMITS.stringBytes) return r('event_too_large', `property '${k}' is over 64 KB`)
    }
    if (depth(e.properties) > LIMITS.maxDepth) return r('invalid_property_type', `properties nest deeper than ${LIMITS.maxDepth}`)
  }
  if (JSON.stringify(e).length > LIMITS.eventBytes) return r('event_too_large', 'event is over 256 KB')
  return null
}

/**
 * Stored time = received_at − (sent_at − client timestamp)   (PRD 6.3.4)
 * Future times beyond 10 minutes are clamped; times before 2015 are rejected.
 */
export function correctTimestamp(clientTs: string | undefined, sentAt: string | undefined, receivedAt: number, historical: boolean) {
  const client = clientTs ? Date.parse(clientTs) : NaN
  if (historical) {
    if (Number.isNaN(client) || client < LIMITS.earliest) return null
    return { ts: client, client, status: 'imported' as const }
  }
  const c = Number.isNaN(client) ? receivedAt : client
  const sent = sentAt ? Date.parse(sentAt) : NaN
  let ts = Number.isNaN(sent) ? c : receivedAt - (sent - c)
  let status: 'ok' | 'skew_corrected' | 'future_clamped' = Number.isNaN(sent) || Math.abs(ts - c) < 1000 ? 'ok' : 'skew_corrected'
  if (ts > receivedAt + LIMITS.futureSkewMs) {
    ts = receivedAt
    status = 'future_clamped'
  }
  if (ts < LIMITS.earliest) return null
  return { ts, client: c, status }
}
