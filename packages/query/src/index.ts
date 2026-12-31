/* ─────────────────────────────────────────────────────────
 * QUERY COMPILER (PRD 6.4)
 * The client sends a typed JSON spec, never SQL. Each spec is
 * compiled here into parameterised ClickHouse SQL. Every user
 * value travels as a {param:Type} binding; only names from the
 * allow-lists below are ever written into the SQL text.
 * ───────────────────────────────────────────────────────── */

export type Interval = 'minute' | 'hour' | 'day' | 'week' | 'month'

export type Range = {
  /** ISO timestamps, inclusive from, exclusive to */
  from: string
  to: string
  timezone?: string
}

/** Dimensions a filter or breakdown may use, mapped to SQL expressions. */
export const DIMENSIONS = {
  pathname: { label: 'Page', sql: 'pathname' },
  host: { label: 'Hostname', sql: 'host' },
  channel: { label: 'Channel', sql: 'channel' },
  source: { label: 'Source', sql: 'source' },
  referrer_domain: { label: 'Referrer', sql: "if(referrer_domain = '', '(direct)', referrer_domain)" },
  utm_source: { label: 'UTM source', sql: 'utm_source' },
  utm_medium: { label: 'UTM medium', sql: 'utm_medium' },
  utm_campaign: { label: 'UTM campaign', sql: 'utm_campaign' },
  country_code: { label: 'Country', sql: 'toString(country_code)' },
  region_code: { label: 'Region', sql: 'region_code' },
  city: { label: 'City', sql: 'city' },
  device_type: { label: 'Device', sql: 'device_type' },
  browser: { label: 'Browser', sql: 'browser' },
  os: { label: 'OS', sql: 'os' },
  browser_version: { label: 'Browser version', sql: 'browser_version' },
  language: { label: 'Language', sql: 'language' },
  timezone: { label: 'Time zone', sql: 'timezone' },
  screen: { label: 'Screen size', sql: 'screen' },
  event: { label: 'Event', sql: 'event' },
} as const

export type Dimension = keyof typeof DIMENSIONS

export type Filter = { dimension: Dimension; op: 'is' | 'is_not' | 'contains' | 'not_contains'; value: string }

export type WebMetric = 'visitors' | 'visits' | 'pageviews' | 'bounce_rate' | 'visit_duration' | 'views_per_visit'

export type QuerySpec =
  | { kind: 'web_overview'; range: Range; compare?: Range; filters?: Filter[] }
  | { kind: 'web_series'; range: Range; compare?: Range; metric: WebMetric; interval: Interval; filters?: Filter[] }
  | {
      kind: 'web_breakdown'
      range: Range
      dimension: Dimension | 'entry_page' | 'exit_page'
      filters?: Filter[]
      limit?: number
    }
  | { kind: 'web_live'; filters?: Filter[] }
  | { kind: 'web_goals'; range: Range; filters?: Filter[]; goals: GoalDef[] }
  // who reached out and how far people read (script 0.4.0's $contact and $pageleave)
  | { kind: 'web_contacts'; range: Range; filters?: Filter[] }
  | { kind: 'web_reading'; range: Range; filters?: Filter[] }
  | { kind: 'web_stuck'; range: Range; filters?: Filter[]; limit?: number }
  | { kind: 'web_vitals'; range: Range; filters?: Filter[]; percentile?: 50 | 75 | 90 | 95 | 99; dimension?: 'pathname' | 'country_code' | 'region_code' | 'city' | 'browser' }
  | { kind: 'web_funnel'; range: Range; filters?: Filter[]; goals: GoalDef[] }
  | { kind: 'web_buckets'; range: Range; compare?: Range; interval: Interval; filters?: Filter[] }
  | {
      kind: 'trends'
      range: Range
      interval: Interval
      series: { event: string; math: 'total' | 'unique_users' | 'unique_sessions' }[]
      breakdown?: Dimension
      filters?: Filter[]
    }
  | ({ kind: 'funnel' } & FunnelSpec)
  | ({ kind: 'funnel_people'; step: number; outcome: 'converted' | 'dropped'; offset?: number } & FunnelSpec)
  | ({ kind: 'funnel_correlation' } & FunnelSpec)
  | ({ kind: 'retention' } & RetentionSpec)
  | ({ kind: 'retention_people'; cohort: string; index: number; offset?: number } & RetentionSpec)
  | { kind: 'person'; id: string; unit?: 'person' | 'session'; offset?: number; events?: string[] }
  | { kind: 'persons'; search?: string; offset?: number; filter?: PersonFilter }
  | { kind: 'person_countries' }
  | { kind: 'people_overview'; range: Range }
  | { kind: 'duplicates' }
  | { kind: 'account_types' }
  | { kind: 'accounts'; type: string; search?: string; sort?: AccountSort; desc?: boolean; offset?: number; keyEvent?: string }
  | { kind: 'account'; type: string; id: string; offset?: number }
  | { kind: 'event_names' }
  | { kind: 'flag_exposures'; range: Range }

/** a web analytics goal (PRD 9.11): a page someone reaches, or an event they send */
export type GoalDef = { id: string; name: string; kind: 'path' | 'event'; match: string; prop_key?: string; prop_value?: string; revenue_prop?: string; currency?: string }

/** narrows the people list: when last seen, whether they belong to an account, or where they are */
export type PersonFilter = { seen?: 'active_7d' | 'active_30d' | 'quiet_30d' | 'new_7d'; account?: 'any' | 'none'; countries?: string[]; identified?: 'yes' | 'no'; sessions?: '1' | '2+' | '3+' }

/* ── funnels (PRD 10.4) ─────────────────────────────────── */

export type FunnelOrder = 'sequential' | 'strict_order' | 'strict_increase' | 'strict_dedup' | 'any'

export type FunnelSpec = {
  range: Range
  /** 2 to 20 steps; a step matches any of its events (OR) */
  steps: { events: string[] }[]
  /** conversion window in seconds, 60 to 365 days */
  window: number
  order: FunnelOrder
  /** 'account' counts accounts of accountType: converted when any member finishes */
  unit: 'person' | 'session' | 'account'
  accountType?: string
  /** attributed from the first step */
  breakdown?: Dimension
  filters?: Filter[]
  /** leave out anyone who did one of these events between step `from` and step `to` (1-based) */
  exclusions?: { events: string[]; from: number; to: number }[]
  /** 'every': each finished run counts (in order only); default 'first' */
  conversions?: 'first' | 'every'
}

export type AccountSort = 'last_seen' | 'members' | 'active_7d' | 'events_30d' | 'days_since_key' | 'first_seen' | 'name'

/* ── retention (PRD 10.5) ────────────────────────────────── */

export type RetentionSpec = {
  /** cohorts start inside this range */
  range: Range
  start: { events: string[] }
  /** empty events = any event counts as coming back */
  back: { events: string[] }
  period: 'day' | 'week' | 'month'
  /** 1 to 52 periods after the first */
  periods: number
  /** first-time: the period of their first-ever start event; recurring: every period they did it */
  entry: 'first' | 'recurring'
  /** bounded: came back in period N; unbounded: in period N or later */
  mode: 'bounded' | 'unbounded'
  breakdown?: Dimension
  filters?: Filter[]
  /** count people (default) or accounts of accountType */
  unit?: 'person' | 'account'
  accountType?: string
}

export type Compiled = { sql: string; params: Record<string, unknown> }

/* ── helpers ────────────────────────────────────────────── */

const TZ = /^[A-Za-z_]+(?:\/[A-Za-z_+-]+){0,2}$|^UTC$/

class Params {
  values: Record<string, unknown> = {}
  private n = 0
  add(v: unknown, type: string) {
    const k = `p${this.n++}`
    this.values[k] = v
    return `{${k}:${type}}`
  }
}

/**
 * Who an event belongs to (PRD 7.4): its user id, else the user its device was first
 * linked to, else the device; then any admin link to the canonical user. Decided at
 * query time from two dictionaries, so linking and unlinking never rewrite events.
 */
export const resolveKey = (k: string) => {
  const dev = `dictGetOrDefault('device_owner', 'user_id', (project_id, toString(environment), ${k}), ${k})`
  return `dictGetOrDefault('user_alias', 'to_user_id', (project_id, toString(environment), ${dev}), ${dev})`
}
export const PERSON = resolveKey("if(user_id != '', user_id, device_id)")

const ACCOUNT_TYPE = /^[A-Za-z0-9_-]{1,40}$/

/** What a funnel or retention counts: people, visits, or accounts of one type. */
function unitSql(p: Params, unit: string | undefined, accountType?: string) {
  if (unit === 'session') return 'session_id'
  if (unit === 'account') {
    if (!accountType || !ACCOUNT_TYPE.test(accountType)) throw new QueryError('invalid_account_type', 'Pick an account type to count by.')
    return `account_ids[${p.add(accountType, 'String')}]`
  }
  return PERSON
}

/** Each person's current properties as one JSON object (a $set value beats a $set_once one). */
function personProps(p: Params, projectId: number, env: string) {
  return `SELECT user_id, concat('{', arrayStringConcat(groupArray(concat(toJSONString(key), ':', v)), ','), '}') AS props
          FROM (SELECT user_id, key, argMin(value, toUInt8(mode)) AS v FROM person_properties FINAL
                WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} GROUP BY user_id, key)
          GROUP BY user_id`
}

/** Each account's current properties as one JSON object, and its name. */
function accountProps(p: Params, projectId: number, env: string, type: string) {
  return `SELECT account_id, JSONExtractString(props, 'name') AS name, props FROM (
            SELECT account_id, concat('{', arrayStringConcat(groupArray(concat(toJSONString(key), ':', value)), ','), '}') AS props
            FROM account_properties FINAL
            WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} AND account_type = ${p.add(type, 'String')}
            GROUP BY account_id)`
}

/**
 * Rows that may belong to a person: their ids, ids linked into them, and devices
 * linked to any of those (index friendly), then the exact resolution.
 */
function personRows(p: Params, projectId: number, env: string, id: string) {
  const v = p.add(id, 'String')
  const pid = p.add(projectId, 'UInt64')
  const e = p.add(env, 'String')
  const ids = `(SELECT ${v} UNION ALL SELECT from_user_id FROM user_aliases FINAL WHERE project_id = ${pid} AND environment = ${e} AND to_user_id = ${v} AND is_deleted = 0)`
  return `(user_id = ${v} OR device_id = ${v} OR user_id IN ${ids}
           OR device_id IN (SELECT device_id FROM device_user_links FINAL WHERE project_id = ${pid} AND environment = ${e} AND user_id IN ${ids} AND is_deleted = 0))
          AND ${PERSON} = ${v}`
}

function tz(r: Range) {
  const t = r.timezone ?? 'UTC'
  if (!TZ.test(t)) throw new QueryError('invalid_timezone', `Timezone '${t}' is not recognised. Use an IANA name such as Europe/London.`)
  return t
}

export class QueryError extends Error {
  constructor(
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

function ts(v: string, field: string) {
  const d = Date.parse(v)
  if (Number.isNaN(d)) throw new QueryError('invalid_range', `The ${field} date is not a valid date.`)
  return new Date(d).toISOString().replace('T', ' ').replace('Z', '')
}

function where(p: Params, projectId: number, env: string, range: Range | null, filters: Filter[] = []) {
  const parts = [`project_id = ${p.add(projectId, 'UInt64')}`, `environment = ${p.add(env, 'String')}`, 'NOT is_bot']
  if (range) {
    parts.push(`timestamp >= ${p.add(ts(range.from, 'start'), "DateTime64(3, 'UTC')")}`)
    parts.push(`timestamp < ${p.add(ts(range.to, 'end'), "DateTime64(3, 'UTC')")}`)
  }
  for (const f of filters) {
    const d = DIMENSIONS[f.dimension]
    if (!d) throw new QueryError('invalid_filter', `There is no filter called '${String(f.dimension)}'.`)
    const v = p.add(f.value, 'String')
    if (f.op === 'is') parts.push(`${d.sql} = ${v}`)
    else if (f.op === 'is_not') parts.push(`${d.sql} != ${v}`)
    else if (f.op === 'contains') parts.push(`positionCaseInsensitive(${d.sql}, ${v}) > 0`)
    else if (f.op === 'not_contains') parts.push(`positionCaseInsensitive(${d.sql}, ${v}) = 0`)
    else throw new QueryError('invalid_filter', `The filter '${String(f.op)}' is not supported.`)
  }
  return parts.join(' AND ')
}

/** Every bucket is a DateTime in the project's zone, so WITH FILL bounds match its type. */
/**
 * Web analytics filters pick whole visits, then count everything in them
 * (a channel is set on a visit's first pageview only; filtering events would
 * cut every visit down to one event and make every visit a bounce).
 */
function scoped(p: Params, projectId: number, env: string, range: Range | null, filters: Filter[] = []) {
  const base = where(p, projectId, env, range)
  if (!filters.length) return base
  return `${base} AND session_id IN (SELECT session_id FROM events WHERE ${where(p, projectId, env, range, filters)} AND session_id != '')`
}

const bucket = (interval: Interval, zone: string, col = 'timestamp') =>
  ({
    minute: `toStartOfMinute(toDateTime(${col}, '${zone}'))`,
    hour: `toStartOfHour(toDateTime(${col}, '${zone}'))`,
    day: `toDateTime(toStartOfDay(toDateTime(${col}, '${zone}')), '${zone}')`,
    week: `toDateTime(toStartOfWeek(toDateTime(${col}, '${zone}'), 1), '${zone}')`,
    month: `toDateTime(toStartOfMonth(toDateTime(${col}, '${zone}')), '${zone}')`,
  })[interval]

const fillClause = (interval: Interval, zone: string, from: string, to: string) =>
  `WITH FILL FROM ${bucket(interval, zone, from)} TO toDateTime(${to}, '${zone}') STEP INTERVAL 1 ${fill(interval)}`

const fill = (interval: Interval) => ({ minute: 'MINUTE', hour: 'HOUR', day: 'DAY', week: 'WEEK', month: 'MONTH' })[interval]

/**
 * Sessions built from events (PRD 9.4):
 *   a visit ends after 30 minutes idle (session_id from SDK or worker)
 *   a bounce is fewer than 2 pageviews and no interactive event
 *   duration is last event minus first event
 */
const SESSIONS = (w: string, extra = '') => `
  SELECT session_id, any(device_id) AS device_id,
         countIf(event = '$pageview') AS s_pv,
         countIf(event NOT IN ('$pageview', '$pageleave', '$heartbeat')) AS s_int,
         dateDiff('second', min(timestamp), max(timestamp)) AS s_dur,
         argMin(pathname, timestamp) AS entry_page,
         argMaxIf(pathname, timestamp, event = '$pageview') AS exit_page,
         min(timestamp) AS started_at ${extra}
  FROM events WHERE ${w} AND session_id != ''
  GROUP BY session_id`

const OVERVIEW_SELECT = `
  uniqExact(device_id) AS visitors,
  count() AS visits,
  sum(s_pv) AS pageviews,
  if(count() = 0, 0, round(100 * countIf(s_pv < 2 AND s_int = 0) / count(), 1)) AS bounce_rate,
  if(count() = 0, 0, round(avg(s_dur))) AS visit_duration,
  if(count() = 0, 0, round(sum(s_pv) / count(), 2)) AS views_per_visit`

const METRIC_SQL: Record<WebMetric, string> = {
  visitors: 'uniqExact(device_id)',
  visits: 'count()',
  pageviews: 'sum(s_pv)',
  bounce_rate: 'if(count() = 0, 0, round(100 * countIf(s_pv < 2 AND s_int = 0) / count(), 1))',
  visit_duration: 'if(count() = 0, 0, round(avg(s_dur)))',
  views_per_visit: 'if(count() = 0, 0, round(sum(s_pv) / count(), 2))',
}

/* ── compile ────────────────────────────────────────────── */

export function compile(spec: QuerySpec, projectId: number, env = 'production'): Compiled[] {
  const out: Compiled[] = []
  const one = (build: (p: Params) => string) => {
    const p = new Params()
    out.push({ sql: build(p), params: p.values })
  }

  switch (spec.kind) {
    case 'web_overview': {
      for (const r of [spec.range, spec.compare].filter(Boolean) as Range[]) {
        one((p) => `SELECT ${OVERVIEW_SELECT} FROM (${SESSIONS(scoped(p, projectId, env, r, spec.filters))})`)
      }
      break
    }
    case 'web_series': {
      const ranges = [spec.range, spec.compare].filter(Boolean) as Range[]
      for (const r of ranges) {
        const zone = tz(r)
        one((p) => {
          const b = bucket(spec.interval, zone, 'started_at')
          const w = scoped(p, projectId, env, r, spec.filters)
          const from = p.add(ts(r.from, 'start'), "DateTime64(3, 'UTC')")
          const to = p.add(ts(r.to, 'end'), "DateTime64(3, 'UTC')")
          return `SELECT ${b} AS t, ${METRIC_SQL[spec.metric]} AS value
            FROM (${SESSIONS(w)})
            GROUP BY t ORDER BY t ${fillClause(spec.interval, zone, from, to)}`
        })
      }
      break
    }
    case 'web_buckets': {
      // every web metric per bucket: drives the chart line and the hover card together
      for (const r of [spec.range, spec.compare].filter(Boolean) as Range[]) {
        const zone = tz(r)
        one((p) => {
          const w = scoped(p, projectId, env, r, spec.filters)
          const from = p.add(ts(r.from, 'start'), "DateTime64(3, 'UTC')")
          const to = p.add(ts(r.to, 'end'), "DateTime64(3, 'UTC')")
          return `SELECT ${bucket(spec.interval, zone, 'started_at')} AS t, ${OVERVIEW_SELECT}
            FROM (${SESSIONS(w)})
            GROUP BY t ORDER BY t ${fillClause(spec.interval, zone, from, to)}`
        })
      }
      break
    }
    case 'web_breakdown': {
      const limit = Math.min(Math.max(spec.limit ?? 10, 1), 200)
      one((p) => {
        const w = scoped(p, projectId, env, spec.range, spec.filters)
        if (spec.dimension === 'entry_page' || spec.dimension === 'exit_page') {
          return `SELECT ${spec.dimension} AS key, uniqExact(device_id) AS visitors, count() AS visits, sum(s_pv) AS pageviews,
                    if(count() = 0, 0, round(100 * countIf(s_pv < 2 AND s_int = 0) / count(), 1)) AS bounce_rate
                  FROM (${SESSIONS(w)}) WHERE key != ''
                  GROUP BY key ORDER BY visitors DESC, key LIMIT ${limit}`
        }
        const d = DIMENSIONS[spec.dimension]
        if (!d) throw new QueryError('invalid_breakdown', `There is no breakdown called '${String(spec.dimension)}'.`)
        const pageOnly = spec.dimension === 'pathname' ? ` AND event = '$pageview'` : ''
        return `SELECT ${d.sql} AS key, uniqExact(device_id) AS visitors, count() AS events, uniqExact(session_id) AS visits
                FROM events WHERE ${w}${pageOnly}
                GROUP BY key HAVING key != '' ORDER BY visitors DESC, key LIMIT ${limit}`
      })
      break
    }
    case 'web_live': {
      const recent = (p: Params) =>
        `${where(p, projectId, env, null, spec.filters)} AND timestamp >= now64(3) - INTERVAL 5 MINUTE`
      one((p) => `SELECT uniqExact(device_id) AS visitors FROM events WHERE ${recent(p)}`)
      for (const [dim, extra] of [
        ['pathname', ` AND event = '$pageview'`],
        ['referrer_domain', ''],
        ['country_code', ''],
      ] as const) {
        one((p) => `SELECT ${DIMENSIONS[dim].sql} AS key, uniqExact(device_id) AS visitors FROM events
                    WHERE ${recent(p)}${extra} GROUP BY key HAVING key != '' ORDER BY visitors DESC LIMIT 3`)
      }
      one(
        (p) => `SELECT toStartOfMinute(toDateTime(timestamp, 'UTC')) AS t, uniqExact(device_id) AS value FROM events
                WHERE ${where(p, projectId, env, null, spec.filters)} AND timestamp >= now64(3) - INTERVAL 30 MINUTE
                GROUP BY t ORDER BY t WITH FILL FROM toStartOfMinute(now('UTC') - INTERVAL 29 MINUTE) TO toStartOfMinute(now('UTC')) + 60 STEP 60`,
      )
      // the five minutes before, for the change chip
      one(
        (p) => `SELECT uniqExact(device_id) AS visitors FROM events
                WHERE ${where(p, projectId, env, null, spec.filters)}
                  AND timestamp >= now64(3) - INTERVAL 10 MINUTE AND timestamp < now64(3) - INTERVAL 5 MINUTE`,
      )
      break
    }
    case 'trends': {
      if (!spec.series.length || spec.series.length > 10) throw new QueryError('invalid_series', 'Add between 1 and 10 series.')
      const zone = tz(spec.range)
      for (const s of spec.series) {
        one((p) => {
          const math = { total: 'count()', unique_users: `uniqExact(${PERSON})`, unique_sessions: 'uniqExact(session_id)' }[s.math]
          if (!math) throw new QueryError('invalid_math', `'${s.math}' is not a supported calculation.`)
          const w = `${where(p, projectId, env, spec.range, spec.filters)} AND event = ${p.add(s.event, 'String')}`
          const b = bucket(spec.interval, zone)
          const from = p.add(ts(spec.range.from, 'start'), "DateTime64(3, 'UTC')")
          const to = p.add(ts(spec.range.to, 'end'), "DateTime64(3, 'UTC')")
          if (spec.breakdown) {
            const d = DIMENSIONS[spec.breakdown]
            return `SELECT ${b} AS t, ${d.sql} AS key, ${math} AS value FROM events WHERE ${w}
                    AND ${d.sql} IN (SELECT ${d.sql} FROM events WHERE ${w} GROUP BY ${d.sql} ORDER BY count() DESC LIMIT 25)
                    GROUP BY t, key ORDER BY key, t`
          }
          return `SELECT ${b} AS t, ${math} AS value FROM events WHERE ${w} GROUP BY t ORDER BY t ${fillClause(spec.interval, zone, from, to)}`
        })
      }
      // one true total per series over the whole range (summing daily uniques would count people twice)
      for (const s of spec.series) {
        one((p) => {
          const math = { total: 'count()', unique_users: `uniqExact(${PERSON})`, unique_sessions: 'uniqExact(session_id)' }[s.math]
          return `SELECT ${math} AS value FROM events WHERE ${where(p, projectId, env, spec.range, spec.filters)} AND event = ${p.add(s.event, 'String')}`
        })
      }
      break
    }
    case 'funnel': {
      // 0 overall · 1 conversion trend by entry bucket · 2 time-to-convert histogram · 3 breakdown (optional)
      const n = spec.steps.length
      one((p) => `SELECT ${funnelAgg(n)} FROM (${funnelPeople(p, projectId, env, spec)})`)
      const zone = tz(spec.range)
      const interval: Interval = Date.parse(spec.range.to) - Date.parse(spec.range.from) > 92 * 86_400_000 ? 'week' : 'day'
      one((p) => {
        const inner = funnelPeople(p, projectId, env, spec)
        const from = p.add(ts(spec.range.from, 'start'), "DateTime64(3, 'UTC')")
        const to = p.add(ts(spec.range.to, 'end'), "DateTime64(3, 'UTC')")
        return `SELECT ${bucket(interval, zone, 'entered_at')} AS t, sum(reached[1]) AS entered, sum(reached[${n}]) AS converted
                FROM (${inner}) GROUP BY t ORDER BY t ${fillClause(interval, zone, from, to)}`
      })
      one(
        (p) => `SELECT b, count() AS people FROM (
                  SELECT multiIf(d < 10, 0, d < 30, 1, d < 60, 2, d < 120, 3, d < 300, 4, d < 900, 5, d < 3600, 6, d < 21600, 7, d < 86400, 8, d < 259200, 9, d < 604800, 10, 11) AS b
                  FROM (SELECT t${n} - t1 AS d FROM (${funnelPeople(p, projectId, env, spec)}) WHERE level >= ${n} AND t${n} >= t1)
                ) GROUP BY b ORDER BY b`,
      )
      if (spec.breakdown) {
        one((p) => `SELECT key, ${funnelAgg(n)} FROM (${funnelPeople(p, projectId, env, spec)})
                    GROUP BY key ORDER BY steps[1] DESC, key LIMIT 10`)
      }
      break
    }
    case 'funnel_correlation': {
      // 0 how many finished and not · 1 events · 2 properties at entry
      const n = spec.steps.length
      const W = Math.trunc(spec.window)
      const unit = (p: Params) => unitSql(p, spec.unit, spec.accountType)
      // finishers count only what they did before finishing: what follows the last step is its result, not its cause
      const people = (p: Params) =>
        `SELECT pk, t1, level >= ${n} AS conv, if(level >= ${n}, t${n}, t1 + ${Math.trunc(spec.window)}) AS until FROM (${funnelPeople(p, projectId, env, { ...spec, conversions: 'first' })})`
      const scan = (p: Params) => {
        const from = p.add(ts(spec.range.from, 'start'), "DateTime64(3, 'UTC')")
        const to = p.add(ts(spec.range.to, 'end'), "DateTime64(3, 'UTC')")
        return `${where(p, projectId, env, null, spec.filters)} AND timestamp >= ${from} AND timestamp < ${to} + INTERVAL ${W} SECOND`
      }
      one((p) => `SELECT countIf(conv) AS finished, countIf(NOT conv) AS others FROM (${people(p)})`)
      one((p) => {
        // page views always count per page ("$pageview /pricing"), even when page views are a step
        const stepEvents = p.add([...new Set(spec.steps.flatMap((s) => s.events))].filter((e) => e !== '$pageview'), 'Array(String)')
        return `SELECT event, countIf(conv) AS s, countIf(NOT conv) AS f FROM (
                  SELECT DISTINCT pp.pk AS pk, ev.event AS event, pp.conv AS conv
                  FROM (SELECT ${unit(p)} AS pk, if(event = '$pageview', concat('$pageview ', pathname), event) AS event, toUInt32(toUnixTimestamp(timestamp)) AS sec FROM events
                        WHERE ${scan(p)} AND event NOT IN ${stepEvents} AND event NOT IN ('$heartbeat', '$pageleave', '$identify')) AS ev
                  INNER JOIN (${people(p)}) AS pp ON ev.pk = pp.pk
                  WHERE ev.sec >= pp.t1 AND ev.sec < pp.until
                ) GROUP BY event HAVING s + f >= 3 ORDER BY s + f DESC LIMIT 200`
      })
      one((p) => {
        const dims = (['channel', 'referrer_domain', 'utm_campaign', 'country_code', 'device_type', 'browser', 'os'] as const)
          .map((d) => `('${d}', ${DIMENSIONS[d].sql})`)
          .join(', ')
        return `SELECT kv.1 AS dimension, kv.2 AS value, countIf(conv) AS s, countIf(NOT conv) AS f FROM (
                  SELECT pp.pk AS pk, any(pp.conv) AS conv, argMin([${dims}], ev.sec) AS kvs
                  FROM (SELECT *, ${unit(p)} AS pk, toUInt32(toUnixTimestamp(timestamp)) AS sec FROM events WHERE ${scan(p)}) AS ev
                  INNER JOIN (${people(p)}) AS pp ON ev.pk = pp.pk
                  WHERE ev.sec >= pp.t1 AND ev.sec <= pp.until
                  GROUP BY pp.pk
                ) ARRAY JOIN kvs AS kv
                WHERE kv.2 != '' GROUP BY dimension, value HAVING s + f >= 3 ORDER BY s + f DESC LIMIT 300`
      })
      break
    }
    case 'retention': {
      // 0 cohorts · 1 anonymous visitors left out · 2 breakdown (optional)
      one((p) => {
        const { body, n } = retentionRows(p, projectId, env, spec)
        return `SELECT c AS cohort, count() AS size, sumForEach(r) AS kept FROM (${body}) GROUP BY cohort ORDER BY cohort LIMIT 52`.replace('__N__', String(n))
      })
      one((p) => {
        const evs = p.add(spec.start.events.filter(Boolean), 'Array(String)')
        return `SELECT uniqExact(device_id) AS anonymous FROM events
                WHERE ${where(p, projectId, env, spec.range, spec.filters)} AND event IN ${evs} AND user_id = '' AND tracking_mode = 'consent_free'`
      })
      if (spec.breakdown) {
        one((p) => {
          // per cohort, so open periods can be left out of each value's curve the same way as the average
          const top = retentionRows(p, projectId, env, spec).body
          const { body } = retentionRows(p, projectId, env, spec)
          return `SELECT key, c AS cohort, count() AS size, sumForEach(r) AS kept FROM (${body})
                  WHERE key IN (SELECT key FROM (${top}) GROUP BY key ORDER BY count() DESC, key LIMIT 10)
                  GROUP BY key, cohort ORDER BY key, cohort`
        })
      }
      break
    }
    case 'retention_people': {
      const k = Math.trunc(spec.index)
      if (!(k >= 0 && k <= spec.periods)) throw new QueryError('invalid_period', `Pick a period between 0 and ${spec.periods}.`)
      const offset = Math.max(0, Math.trunc(spec.offset ?? 0))
      one((p) => {
        const { body } = retentionRows(p, projectId, env, spec)
        const cohort = p.add(ts(spec.cohort, 'cohort'), "DateTime64(3, 'UTC')")
        return `SELECT pk AS id, identified, country, last_at FROM (${body})
                WHERE toDateTime64(c, 3) = ${cohort}${k ? ` AND r[${k}] = 1` : ''}
                ORDER BY last_at DESC, pk LIMIT 101 OFFSET ${offset}`
      })
      break
    }
    case 'person': {
      // 0 summary · 1 timeline · 2 profile properties · 3 devices · 4 accounts · 5 events they did (for the filter)
      if (typeof spec.id !== 'string' || !spec.id || spec.id.length > 200) throw new QueryError('invalid_person', 'That person could not be found.')
      const offset = Math.max(0, Math.trunc(spec.offset ?? 0))
      const who = (p: Params) => (spec.unit === 'session' ? `session_id = ${p.add(spec.id, 'String')}` : personRows(p, projectId, env, spec.id))
      one(
        (p) => `SELECT min(timestamp) AS first_seen, max(timestamp) AS last_seen, count() AS events, uniqExact(session_id) AS visits,
                  max(user_id) AS uid, argMax(toString(country_code), timestamp) AS country, argMax(city, timestamp) AS city_now,
                  argMax(device_type, timestamp) AS device, argMax(browser, timestamp) AS browser_now, argMax(os, timestamp) AS os_now,
                  argMinIf(channel, timestamp, channel != '') AS first_channel, argMinIf(referrer_domain, timestamp, referrer_domain != '') AS referrer,
                  argMin(pathname, timestamp) AS first_page
                FROM events WHERE ${where(p, projectId, env, null)} AND ${who(p)}`,
      )
      one((p) => {
        const evs = (spec.events ?? []).filter(Boolean).slice(0, 20)
        return `SELECT timestamp, event, pathname, session_id, device_id, user_id, toJSONString(properties) AS props FROM events
                WHERE ${where(p, projectId, env, null)} AND ${who(p)} AND event NOT IN ('$heartbeat')
                  ${evs.length ? `AND event IN ${p.add(evs, 'Array(String)')}` : ''}
                ORDER BY timestamp DESC LIMIT 201 OFFSET ${offset}`
      })
      one(
        (p) => `SELECT user_id, key, cur.1 AS value, cur.2 AS set_at, cur.3 AS source_event, cur.4 AS mode FROM (
                  SELECT user_id, key, argMin((value, set_at, source_event, toString(mode)), toUInt8(mode)) AS cur
                  FROM person_properties FINAL
                  WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} AND ${resolveKey('user_id')} = ${p.add(spec.id, 'String')}
                  GROUP BY user_id, key)
                ORDER BY user_id = ${p.add(spec.id, 'String')} DESC, user_id, startsWith(key, '$'), key`,
      )
      one(
        (p) => `SELECT device_id, any(user_id) AS linked_user, min(linked_at) AS first_linked, max(linked_at) AS last_linked,
                  any(dictGetOrDefault('device_owner', 'users', (project_id, toString(environment), device_id), toUInt64(1))) AS users,
                  any(dictGetOrDefault('device_owner', 'user_id', (project_id, toString(environment), device_id), '')) AS owner
                FROM device_user_links FINAL
                WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} AND is_deleted = 0
                  AND ${resolveKey('user_id')} = ${p.add(spec.id, 'String')}
                GROUP BY device_id ORDER BY last_linked DESC LIMIT 50`,
      )
      one(
        (p) => `SELECT kv.1 AS type, kv.2 AS id, any(a.name) AS name, max(ev.timestamp) AS last_seen, count() AS events
                FROM (SELECT arrayJoin(CAST(account_ids, 'Array(Tuple(String, String))')) AS kv, timestamp FROM events WHERE ${where(p, projectId, env, null)} AND ${who(p)}) AS ev
                LEFT JOIN (SELECT account_type, account_id, JSONExtractString(argMaxIf(value, set_at, key = 'name')) AS name FROM account_properties FINAL
                           WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} GROUP BY account_type, account_id) AS a
                  ON a.account_type = ev.kv.1 AND a.account_id = ev.kv.2
                GROUP BY type, id ORDER BY last_seen DESC LIMIT 50`,
      )
      one((p) => `SELECT event, count() AS n FROM events WHERE ${where(p, projectId, env, null)} AND ${who(p)} AND event != '$heartbeat' GROUP BY event ORDER BY n DESC LIMIT 50`)
      break
    }
    case 'persons': {
      // 0 rows (51 to know if there is more) · 1 how many in all
      const offset = Math.max(0, Math.trunc(spec.offset ?? 0))
      const q = (spec.search ?? '').trim().slice(0, 200)
      const body = (p: Params) => {
        const people = `SELECT ${PERSON} AS pk, min(timestamp) AS first_seen, max(timestamp) AS last_seen, count() AS events,
                          argMax(toString(country_code), timestamp) AS country, max(user_id != '') AS identified,
                          groupUniqArrayArray(5)(mapValues(account_ids)) AS accounts
                        FROM events WHERE ${where(p, projectId, env, null)} AND (user_id != '' OR tracking_mode = 'identified')
                        GROUP BY pk`
        const profiles = personProps(p, projectId, env)
        const conds: string[] = []
        if (q) conds.push(`(positionCaseInsensitive(pp.pk, ${p.add(q, 'String')}) > 0 OR positionCaseInsensitive(u.props, ${p.add(q, 'String')}) > 0)`)
        const f = spec.filter ?? {}
        const seen = { active_7d: 'pp.last_seen >= now64(3) - INTERVAL 7 DAY', active_30d: 'pp.last_seen >= now64(3) - INTERVAL 30 DAY', quiet_30d: 'pp.last_seen < now64(3) - INTERVAL 30 DAY', new_7d: 'pp.first_seen >= now64(3) - INTERVAL 7 DAY' }
        if (f.seen) {
          if (!seen[f.seen]) throw new QueryError('invalid_filter', 'That filter is not supported.')
          conds.push(seen[f.seen])
        }
        if (f.account === 'any') conds.push('notEmpty(pp.accounts)')
        else if (f.account === 'none') conds.push('empty(pp.accounts)')
        if (f.countries?.length) {
          if (f.countries.length > 50 || !f.countries.every((c) => /^[A-Z]{2}$/.test(c))) throw new QueryError('invalid_filter', 'That country is not supported.')
          conds.push(`pp.country IN ${p.add(f.countries, 'Array(String)')}`)
        }
        const match = conds.length ? `WHERE ${conds.join(' AND ')}` : ''
        // account ids shown by name
        const names = `SELECT account_id, JSONExtractString(argMaxIf(value, set_at, key = 'name')) AS nm FROM account_properties FINAL
                       WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} GROUP BY account_id`
        return `WITH (SELECT groupArray(account_id) FROM (${names})) AS ak, (SELECT groupArray(nm) FROM (${names})) AS an
                SELECT pp.pk AS id, pp.first_seen AS first_seen, pp.last_seen AS last_seen, pp.events AS events, pp.country AS country,
                       pp.identified AS identified, arrayMap(a -> if(indexOf(ak, a) > 0 AND an[indexOf(ak, a)] != '', an[indexOf(ak, a)], a), pp.accounts) AS accounts, u.props AS props
                FROM (${people}) AS pp LEFT JOIN (${profiles}) AS u ON u.user_id = pp.pk ${match}`
      }
      one((p) => `SELECT * FROM (${body(p)}) ORDER BY last_seen DESC, id LIMIT 51 OFFSET ${offset}`)
      one((p) => `SELECT count() AS total FROM (${body(p)})`)
      break
    }
    case 'people_overview': {
      // 0 people, new this week and the week before · 1 active this week and the week before · 2 active each day in range · 3 new each day in range
      const known = "(user_id != '' OR tracking_mode = 'identified')"
      one(
        (p) => `SELECT count() AS total, countIf(f >= now64(3) - INTERVAL 7 DAY) AS new_7d,
                       countIf(f >= now64(3) - INTERVAL 14 DAY AND f < now64(3) - INTERVAL 7 DAY) AS new_prev
                FROM (SELECT ${resolveKey('person')} AS pk, min(first_at) AS f FROM person_first_seen
                      WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} GROUP BY pk)`,
      )
      one(
        (p) => `SELECT uniqExactIf(${PERSON}, timestamp >= now64(3) - INTERVAL 7 DAY) AS active_7d,
                       uniqExactIf(${PERSON}, timestamp >= now64(3) - INTERVAL 14 DAY AND timestamp < now64(3) - INTERVAL 7 DAY) AS active_prev,
                       uniqExact(${PERSON}) AS active_30d
                FROM events WHERE ${where(p, projectId, env, null)} AND ${known} AND timestamp >= now64(3) - INTERVAL 30 DAY`,
      )
      const zone = tz(spec.range)
      one(
        (p) => `SELECT ${bucket('day', zone)} AS t, uniqExact(${PERSON}) AS value
                FROM events WHERE ${where(p, projectId, env, spec.range)} AND ${known}
                GROUP BY t ORDER BY t ${fillClause('day', zone, p.add(ts(spec.range.from, 'start'), "DateTime64(3, 'UTC')"), p.add(ts(spec.range.to, 'end'), "DateTime64(3, 'UTC')"))}`,
      )
      // 3 people seen for the first time each day in range
      one((p) => {
        const from = p.add(ts(spec.range.from, 'start'), "DateTime64(3, 'UTC')")
        const to = p.add(ts(spec.range.to, 'end'), "DateTime64(3, 'UTC')")
        return `SELECT ${bucket('day', zone, 'f')} AS t, count() AS value
                FROM (SELECT ${resolveKey('person')} AS pk, min(first_at) AS f FROM person_first_seen
                      WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} GROUP BY pk)
                WHERE f >= ${from} AND f < ${to}
                GROUP BY t ORDER BY t ${fillClause('day', zone, from, to)}`
      })
      break
    }
    case 'person_countries': {
      // where the people are, most first, for the list's filter
      one(
        (p) => `SELECT c AS country, count() AS n FROM (
                  SELECT ${PERSON} AS pk, argMax(toString(country_code), timestamp) AS c FROM events
                  WHERE ${where(p, projectId, env, null)} AND (user_id != '' OR tracking_mode = 'identified') GROUP BY pk)
                WHERE c != '' AND c != '\\0\\0' GROUP BY c ORDER BY n DESC LIMIT 12`,
      )
      break
    }
    case 'duplicates': {
      // profiles sharing an email that are not already linked to one person
      one(
        (p) => `SELECT em AS email, groupArray(user_id) AS ids, groupArray(JSONExtractString(props, 'name')) AS names
                FROM (SELECT user_id, props, lower(JSONExtractString(props, 'email')) AS em, ${p.add(projectId, 'UInt64')} AS project_id, ${p.add(env, 'String')} AS environment
                      FROM (${personProps(p, projectId, env)}))
                WHERE em != ''
                GROUP BY em HAVING count() > 1 AND uniqExact(${resolveKey('user_id')}) > 1
                ORDER BY em LIMIT 200`,
      )
      break
    }
    case 'account_types': {
      one(
        (p) => `SELECT kv.1 AS type, uniqExact(kv.2) AS accounts
                FROM (SELECT arrayJoin(CAST(account_ids, 'Array(Tuple(String, String))')) AS kv FROM events
                      WHERE ${where(p, projectId, env, null)} AND notEmpty(account_ids) AND timestamp >= now64(3) - INTERVAL 365 DAY)
                GROUP BY type ORDER BY accounts DESC`,
      )
      break
    }
    case 'accounts': {
      // 0 rows · 1 total. Health: members, active members this week, events in 30 days, days since the key event
      if (!ACCOUNT_TYPE.test(spec.type ?? '')) throw new QueryError('invalid_account_type', 'Pick an account type.')
      const offset = Math.max(0, Math.trunc(spec.offset ?? 0))
      const sorts: Record<AccountSort, string> = {
        last_seen: 'last_seen',
        members: 'members',
        active_7d: 'active_7d',
        events_30d: 'events_30d',
        days_since_key: 'days_since_key',
        first_seen: 'first_seen',
        name: 'lower(name)',
      }
      const sort = sorts[spec.sort ?? 'last_seen']
      if (!sort) throw new QueryError('invalid_sort', 'That column cannot be sorted.')
      const q = (spec.search ?? '').trim().slice(0, 200)
      const body = (p: Params) => {
        const key = `account_ids[${p.add(spec.type, 'String')}]`
        const keyEv = spec.keyEvent ? `event = ${p.add(spec.keyEvent, 'String')}` : `event NOT IN ('$pageview', '$pageleave', '$heartbeat', '$identify', '$groupidentify')`
        const acts = `SELECT ${key} AS aid, uniqExact(${PERSON}) AS m, uniqExactIf(${PERSON}, timestamp >= now64(3) - INTERVAL 7 DAY) AS a7,
                        countIf(timestamp >= now64(3) - INTERVAL 30 DAY) AS e30, min(timestamp) AS fs, max(timestamp) AS ls,
                        dateDiff('day', maxIf(timestamp, ${keyEv}), now64(3)) AS dk
                      FROM events WHERE ${where(p, projectId, env, null)} AND ${key} != '' GROUP BY aid`
        const prof = accountProps(p, projectId, env, spec.type)
        const match = q ? `WHERE positionCaseInsensitive(a.aid, ${p.add(q, 'String')}) > 0 OR positionCaseInsensitive(pr.props, ${p.add(q, 'String')}) > 0` : ''
        return `SELECT a.aid AS id, pr.name AS name, pr.props AS props, a.m AS members, a.a7 AS active_7d, a.e30 AS events_30d,
                       a.fs AS first_seen, a.ls AS last_seen, a.dk AS days_since_key
                FROM (${acts}) AS a LEFT JOIN (${prof}) AS pr ON pr.account_id = a.aid ${match}`
      }
      one((p) => `SELECT * FROM (${body(p)}) ORDER BY ${sort} ${spec.desc === false ? 'ASC' : 'DESC'}, id LIMIT 51 OFFSET ${offset}`)
      one((p) => `SELECT count() AS total FROM (${body(p)})`)
      break
    }
    case 'account': {
      // 0 profile · 1 members · 2 timeline · 3 weekly active members (12 weeks)
      if (!ACCOUNT_TYPE.test(spec.type ?? '') || typeof spec.id !== 'string' || !spec.id || spec.id.length > 200) throw new QueryError('invalid_account', 'That account could not be found.')
      const offset = Math.max(0, Math.trunc(spec.offset ?? 0))
      const mine = (p: Params) => `account_ids[${p.add(spec.type, 'String')}] = ${p.add(spec.id, 'String')}`
      one(
        (p) => `SELECT a.name AS name, a.props AS props, s.fs AS first_seen, s.ls AS last_seen, s.m AS members, s.n AS events
                FROM (SELECT min(timestamp) AS fs, max(timestamp) AS ls, uniqExact(${PERSON}) AS m, count() AS n, 1 AS j
                      FROM events WHERE ${where(p, projectId, env, null)} AND ${mine(p)}) AS s
                LEFT JOIN (SELECT name, props, 1 AS j FROM (${accountProps(p, projectId, env, spec.type)}) WHERE account_id = ${p.add(spec.id, 'String')}) AS a ON a.j = s.j`,
      )
      one(
        (p) => `SELECT m.id AS id, m.events AS events, m.last_seen AS last_seen, m.identified AS identified, u.props AS props
                FROM (SELECT ${PERSON} AS id, count() AS events, max(timestamp) AS last_seen, max(user_id != '') AS identified
                      FROM events WHERE ${where(p, projectId, env, null)} AND ${mine(p)} GROUP BY id) AS m
                LEFT JOIN (${personProps(p, projectId, env)}) AS u ON u.user_id = m.id
                ORDER BY last_seen DESC LIMIT 200`,
      )
      one(
        (p) => `SELECT timestamp, event, pathname, session_id, ${PERSON} AS person FROM events
                WHERE ${where(p, projectId, env, null)} AND ${mine(p)} AND event NOT IN ('$heartbeat')
                ORDER BY timestamp DESC LIMIT 201 OFFSET ${offset}`,
      )
      one(
        (p) => `SELECT toStartOfWeek(timestamp, 1) AS t, uniqExact(${PERSON}) AS value FROM events
                WHERE ${where(p, projectId, env, null)} AND ${mine(p)} AND timestamp >= now64(3) - INTERVAL 12 WEEK
                GROUP BY t
                ORDER BY t WITH FILL FROM toStartOfWeek(now() - INTERVAL 12 WEEK, 1) TO toStartOfWeek(now(), 1) + 1 STEP INTERVAL 1 WEEK`,
      )
      break
    }

    case 'funnel_people': {
      const n = spec.steps.length
      const k = Math.trunc(spec.step)
      if (!(k >= 1 && k <= n)) throw new QueryError('invalid_step', `Pick a step between 1 and ${n}.`)
      if (spec.outcome === 'dropped' && k === 1) throw new QueryError('invalid_step', 'Nobody drops off before the first step.')
      const offset = Math.max(0, Math.trunc(spec.offset ?? 0))
      const cond = spec.outcome === 'converted' ? `level >= ${k}` : `level = ${k - 1}`
      one((p) => `SELECT pk AS id, identified, country, last_at, level FROM (${funnelPeople(p, projectId, env, spec)})
                  WHERE ${cond} ORDER BY last_at DESC, pk LIMIT 101 OFFSET ${offset}`)
      break
    }
    case 'event_names': {
      one(
        (p) => `SELECT event, sum(total) AS total, max(last_seen) AS last_seen FROM event_names
                WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')}
                GROUP BY event ORDER BY total DESC LIMIT 500`,
      )
      break
    }
    default:
      throw new QueryError('invalid_query', 'This kind of question is not supported.')
  }
  return out
}

/**
 * One row per (person, cohort): c = the cohort period, key = breakdown at entry,
 * r = for periods 1..N, 1 if they came back (in N, or in N or later).
 * Periods are counted on the project's calendar (Monday weeks), so a return is
 * turned into its period index from the cohort, never by adding seconds.
 * Only people recognisable across days take part.
 */
function retentionRows(p: Params, projectId: number, env: string, s: RetentionSpec) {
  const n = Math.trunc(s.periods)
  if (!(n >= 1 && n <= 52)) throw new QueryError('invalid_periods', 'Show between 1 and 52 periods.')
  if (!['day', 'week', 'month'].includes(s.period)) throw new QueryError('invalid_period', `'${String(s.period)}' is not a supported period.`)
  const start = s.start.events.filter(Boolean)
  if (!start.length || start.length > 10) throw new QueryError('invalid_start', 'Pick between 1 and 10 starting events.')
  const back = s.back.events.filter(Boolean)
  if (back.length > 10) throw new QueryError('invalid_return', 'Pick at most 10 returning events.')
  const zone = tz(s.range)
  const unit = s.unit === 'account' ? unitSql(p, 'account', s.accountType) : PERSON
  const known = s.unit === 'account' ? `${unit} != ''` : "(user_id != '' OR tracking_mode = 'identified')"
  const bd = s.breakdown ? DIMENSIONS[s.breakdown]?.sql : `''`
  if (!bd) throw new QueryError('invalid_breakdown', `There is no breakdown called '${String(s.breakdown)}'.`)
  const b = (col: string) => bucket(s.period, zone, col)
  const from = p.add(ts(s.range.from, 'start'), "DateTime64(3, 'UTC')")
  const to = p.add(ts(s.range.to, 'end'), "DateTime64(3, 'UTC')")
  const startIn = p.add(start, 'Array(String)')
  const P = { day: 'DAY', week: 'WEEK', month: 'MONTH' }[s.period]
  // the period index of a return relative to its cohort, on local dates
  const idx = (c: string, v: string) =>
    s.period === 'week' ? `intDiv(dateDiff('day', toDate(${c}), toDate(${v})), 7)` : `dateDiff('${s.period}', toDate(${c}), toDate(${v}))`
  // a period counts as entry if they did a start event in it; the breakdown is the first value seen
  // that period (channel and referrer live on a visit's first page view, not on the start event)
  const entries = `SELECT ${unit} AS pk, ${b('timestamp')} AS c, argMinIf(${bd}, timestamp, ${bd} != '') AS key
                   FROM events WHERE ${where(p, projectId, env, s.range, s.filters)} AND ${known}
                   GROUP BY pk, c HAVING countIf(event IN ${startIn}) > 0`
  // an account's first time: its first-ever start event across all data, like a person's
  const firstAccount = `SELECT pk, fc AS c, fkey AS key FROM (SELECT pk, min(c) AS fc, argMin(key, c) AS fkey FROM (${entries})
         WHERE pk IN (SELECT ${unit} AS a FROM events WHERE ${where(p, projectId, env, null)} AND ${unit} != '' AND event IN ${startIn}
                      GROUP BY a HAVING min(timestamp) >= ${from})
         GROUP BY pk)`
  const cohorts =
    s.entry === 'first' && s.unit === 'account'
      ? firstAccount
      : s.entry === 'first'
      ? `SELECT pk, fc AS c, fkey AS key FROM (SELECT pk, min(c) AS fc, argMin(key, c) AS fkey FROM (${entries})
         WHERE pk IN (SELECT ${resolveKey('person')} AS who FROM person_first_seen
                      WHERE project_id = ${p.add(projectId, 'UInt64')} AND environment = ${p.add(env, 'String')} AND event IN ${startIn}
                      GROUP BY who HAVING min(first_at) >= ${from})
         GROUP BY pk)`
      : entries
  const backIn = back.length ? `AND event IN ${p.add(back, 'Array(String)')}` : ''
  const returns = `SELECT ${unit} AS pk, groupUniqArray(${b('timestamp')}) AS bs, max(timestamp) AS last_at,
                          argMax(toString(country_code), timestamp) AS country, max(user_id != '') AS identified
                   FROM events WHERE ${where(p, projectId, env, null)} AND ${known}
                     AND timestamp >= ${from} AND timestamp < ${to} + INTERVAL ${n + 1} ${P} ${backIn}
                   GROUP BY pk`
  const hit = s.mode === 'unbounded' ? 'arrayExists(v -> v >= k, ks)' : 'has(ks, k)'
  const body = `SELECT e.pk AS pk, e.c AS c, e.key AS key, x.last_at AS last_at, x.country AS country, x.identified AS identified,
                       arrayMap(v -> ${idx('e.c', 'v')}, x.bs) AS ks,
                       arrayMap(k -> toUInt32(${hit}), range(1, ${n + 1})) AS r
                FROM (${cohorts}) AS e LEFT JOIN (${returns}) AS x ON e.pk = x.pk`
  return { body, n }
}

/** Per step: how many reached it, and the median and p90 seconds from the step before. */
function funnelAgg(n: number) {
  const reached = Array.from({ length: n }, (_, i) => `sum(reached[${i + 1}])`).join(', ')
  const gap = (q: number) =>
    Array.from({ length: n }, (_, i) => (i === 0 ? '0' : `round(quantileIf(${q})(t${i + 1} - t${i}, level >= ${i + 1} AND t${i + 1} >= t${i}))`)).join(', ')
  return `[${reached}] AS steps, [${gap(0.5)}] AS median_s, [${gap(0.9)}] AS p90_s`
}

/**
 * One row per person (or visit): how far they got (level), when they entered,
 * the time they reached each step (t1..tn), the breakdown value of their first
 * step, and `reached`: per step, how many runs got there (0/1 each, or a count
 * of every finished run when conversions = 'every').
 *   ordered modes   windowFunnel; times follow the earliest path in order
 *   any order       the first time of each step; level = how many of the first
 *                   k steps all fall inside one window
 *   exclusions      anyone with an excluded event between their step `from`
 *                   and step `to` (or the window's end) is left out
 * Entry must be inside the range; the scan runs one window past its end,
 * so people entering on the last day can still convert.
 */
function funnelPeople(p: Params, projectId: number, env: string, s: FunnelSpec) {
  const n = s.steps.length
  if (n < 2 || n > 20) throw new QueryError('invalid_steps', 'A funnel needs between 2 and 20 steps.')
  if (!(s.window >= 60 && s.window <= 365 * 86400)) throw new QueryError('invalid_window', 'The conversion window must be between 1 minute and 365 days.')
  const every = s.conversions === 'every'
  if (every && s.order !== 'sequential') throw new QueryError('invalid_conversions', 'Counting every conversion works with steps in order.')
  const W = Math.trunc(s.window)
  const unit = unitSql(p, s.unit, s.accountType)
  const from = p.add(ts(s.range.from, 'start'), "DateTime64(3, 'UTC')")
  const to = p.add(ts(s.range.to, 'end'), "DateTime64(3, 'UTC')")
  const all: string[] = []
  const evIn = (evs: string[], what: string) => {
    const clean = evs.filter(Boolean)
    if (!clean.length || clean.length > 10) throw new QueryError('invalid_steps', `${what} needs between 1 and 10 events.`)
    all.push(...clean)
    return `event IN ${p.add(clean, 'Array(String)')}`
  }
  const plain = s.steps.map((st, i) => evIn(st.events, `Step ${i + 1}`))
  const conds = plain.map((c, i) => (i === 0 ? `(${c} AND timestamp < ${to})` : c))
  const ex = (s.exclusions ?? []).map((e, i) => {
    if (!(e.from >= 1 && e.to > e.from && e.to <= n)) throw new QueryError('invalid_exclusion', `Exclusion ${i + 1} must run from one step to a later one.`)
    return { cond: evIn(e.events, `Exclusion ${i + 1}`), from: Math.trunc(e.from), to: Math.trunc(e.to) }
  })
  if (ex.length > 5) throw new QueryError('invalid_exclusion', 'Use at most 5 exclusions.')
  const base = `${where(p, projectId, env, null, s.filters)} AND timestamp >= ${from} AND timestamp < ${to} + INTERVAL ${W} SECOND AND ${unit} != ''`
  // strict order means no other tracked event in between, so it reads every event
  const scan = s.order === 'strict_order' ? base : `${base} AND event IN ${p.add([...new Set(all)], 'Array(String)')}`
  const bd = s.breakdown ? DIMENSIONS[s.breakdown]?.sql : `''`
  if (!bd) throw new QueryError('invalid_breakdown', `There is no breakdown called '${String(s.breakdown)}'.`)
  const sec = 'toUInt32(toUnixTimestamp(timestamp))'
  const toSec = `toUInt32(toUnixTimestamp(${to}))`
  const arrays = [
    ...conds.map((c, i) => `arraySort(groupArrayIf(1000)(${sec}, ${c})) AS a${i + 1}`),
    ...ex.map((e, i) => `arraySort(groupArrayIf(1000)(${sec}, ${e.cond})) AS x${i + 1}`),
  ].join(',\n         ')
  const sharesAt = (i: number) => s.steps[i].events.some((e) => s.steps[i - 1].events.includes(e))
  // a step that reuses the event before it trips windowFunnel, so in order those funnels walk the events themselves
  const walk = every || (s.order === 'sequential' && s.steps.some((_, i) => i > 0 && sharesAt(i)))
  // every finished run, in order: walk the person's events once, restarting after each finish or expiry
  const fold = walk
    ? `, arraySort(e -> e.1, groupArray(5000)((${sec}, [${plain.map((c) => `toUInt8(${c})`).join(', ')}]))) AS evs`
    : ''
  const meta = `argMinIf(${bd}, timestamp, ${conds[0]}) AS key, max(identified0) AS identified,
         argMax(toString(country_code), timestamp) AS country, max(timestamp) AS last_at`
  const excluded = ex.length
    ? ex.map((e, i) => `arrayExists(x -> x > t${e.from} AND x < if(t${e.to} > 0, t${e.to}, t${e.from} + ${W}), x${i + 1})`).join(' OR ')
    : '0'
  const reachedFirst = `arrayMap(k -> toUInt32(level >= k), range(1, ${n + 1}))`
  // st = the run so far, reset when its window has passed: (reached per step, next step, run start)
  const st = `if(acc.2 > 0 AND e.1 - acc.3 > ${W}, (acc.1, toUInt8(0), toUInt32(0)), acc)`
  const reachedEvery = `(arrayFold((acc, e) ->
        if(e.2[(${st}).2 + 1] = 1 AND ((${st}).2 > 0 OR e.1 < ${toSec}),
           (arrayMap((v, j) -> toUInt32(if(j = (${st}).2 + 1, v + 1, v)), (${st}).1, arrayEnumerate((${st}).1)),
            if((${st}).2 + 1 = ${n}, toUInt8(0), toUInt8((${st}).2 + 1)),
            if((${st}).2 = 0, e.1, (${st}).3)),
           ${st}),
      evs, (arrayWithConstant(${n}, toUInt32(0)), toUInt8(0), toUInt32(0)))).1`

  if (s.order === 'any') {
    const firsts = Array.from({ length: n }, (_, i) => `if(empty(a${i + 1}), 0, a${i + 1}[1])`).join(', ')
    return `SELECT * FROM (
              SELECT pk, key, identified, country, last_at,
                arraySum(arrayMap(k -> arrayAll(x -> x > 0, arraySlice(ts, 1, k)) AND arrayMax(arraySlice(ts, 1, k)) - arrayMin(arraySlice(ts, 1, k)) <= ${W}, range(1, ${n + 1}))) AS level,
                ${reachedFirst} AS reached,
                toDateTime(arrayMin(arrayFilter(x -> x > 0, ts))) AS entered_at,
                ${Array.from({ length: n }, (_, i) => `ts[${i + 1}] AS t${i + 1}`).join(', ')}
                ${ex.map((_, i) => `, x${i + 1}`).join('')}
              FROM (
                SELECT ${unit} AS pk, ${meta}, ${arrays}, [${firsts}] AS ts
                FROM (SELECT *, user_id != '' AS identified0 FROM events WHERE ${scan})
                GROUP BY pk
              ) WHERE a1[1] > 0
            ) WHERE NOT (${excluded})`
  }
  // one event must never count as two steps: when a step shares an event with the step before,
  // the next must come strictly later (windowFunnel's strict_increase, a strict > in the path)
  const shares = sharesAt
  const repeats = s.steps.some((_, i) => i > 0 && shares(i))
  const mode = {
    sequential: repeats ? ", 'strict_increase'" : '',
    strict_order: ", 'strict_order'",
    strict_increase: ", 'strict_increase'",
    strict_dedup: repeats ? ", 'strict_deduplication', 'strict_increase'" : ", 'strict_deduplication'",
  }[s.order]
  if (mode === undefined) throw new QueryError('invalid_order', `'${String(s.order)}' is not a supported ordering.`)
  // earliest in-order path: each step's first time at or after the step before
  const chain = Array.from({ length: n }, (_, i) =>
    i === 0 ? `if(empty(a1), 0, a1[1]) AS t1` : `if(t${i} = 0, 0, arrayFirst(x -> x ${shares(i) || s.order === 'strict_increase' ? '>' : '>='} t${i}, a${i + 1})) AS t${i + 1}`,
  ).join(', ')
  return `SELECT * FROM (
            SELECT pk, key, identified, country, last_at,
                   ${walk ? `${reachedEvery} AS runs, arrayCount(v -> v > 0, runs) AS level, ${every ? 'runs' : 'arrayMap(v -> toUInt32(v > 0), runs)'}` : `wf AS level, ${reachedFirst}`} AS reached,
                   toDateTime(t1) AS entered_at, ${chain}${ex.map((_, i) => `, x${i + 1}`).join('')}
            FROM (
              SELECT ${unit} AS pk, ${meta}, ${arrays}${fold},
                     windowFunnel(${W}${mode})(toDateTime(timestamp), ${conds.join(', ')}) AS wf
              FROM (SELECT *, user_id != '' AS identified0 FROM events WHERE ${scan})
              GROUP BY pk
            ) WHERE level >= 1
          ) WHERE NOT (${excluded})`
}

/** Pick a chart interval for a range, as the PRD asks ("interval auto"). */
export function autoInterval(r: Range): Interval {
  const ms = Date.parse(r.to) - Date.parse(r.from)
  const h = ms / 3_600_000
  if (h <= 1) return 'minute'
  if (h <= 48) return 'hour'
  if (h <= 24 * 92) return 'day'
  if (h <= 24 * 400) return 'week'
  return 'month'
}
export * from './saved'
