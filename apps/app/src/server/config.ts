/* Every setting the app reads, with its default (PRD 6.11, PP-26).
 * The config reference in the docs is generated from this list. */

export type Role = 'web' | 'capture' | 'worker' | 'flags'

const env = (k: string, d: string) => process.env[k] ?? d

export const config = {
  /** which roles this process runs; one image, four roles (PRD 6.1) */
  roles: env('APP_ROLES', 'web,capture,worker').split(',').map((s) => s.trim()) as Role[],
  port: Number(env('PORT', '8000')),
  env: env('APP_ENV', 'development') as 'development' | 'production',
  /** public URL of this instance, used in snippets and links (BASE_URL in the bundle; PUBLIC_URL is the old name) */
  publicUrl: env('BASE_URL', env('PUBLIC_URL', 'http://localhost:8000')),
  /** where people open the app, for links in emails; in development the UI runs on its own port */
  appUrl: env('APP_URL', env('APP_ENV', 'development') === 'development' ? 'http://localhost:5180' : env('BASE_URL', env('PUBLIC_URL', 'http://localhost:8000'))),
  clickhouse: {
    url: env('CLICKHOUSE_URL', 'http://localhost:8123'),
    user: env('CLICKHOUSE_USER', 'default'),
    password: env('CLICKHOUSE_PASSWORD', ''),
    database: env('CLICKHOUSE_DB', 'platform'),
  },
  postgresUrl: env('DATABASE_URL', 'postgres://localhost:5432/platform'),
  valkeyUrl: env('VALKEY_URL', 'redis://localhost:6379'),
  /** raw batches and report images: an S3 URL (the bundle's objectstore container), or a directory when unset */
  storage: {
    url: env('OBJECT_STORAGE_URL', '') || null,
    dir: env('OBJECTSTORE_DIR', './.data/objects'),
  },
  /** back-pressure (PRD 6.3.2) */
  limits: {
    queueDepth: Number(env('INGEST_MAX_QUEUE_DEPTH', '50000')),
    inFlight: Number(env('INGEST_MAX_IN_FLIGHT', '256')),
    perProjectRps: Number(env('INGEST_PROJECT_RPS', '1000')),
  },
  /** trust a reverse proxy's country header (e.g. CF-IPCountry) instead of the local geo database */
  trustGeoHeader: env('TRUST_GEO_HEADER', '') || null,
  workerConcurrency: Number(env('WORKER_CONCURRENCY', '20')),
  /** outgoing email for subscriptions, e.g. smtp://user:pass@smtp.example.com:587; unset means email reports are off */
  smtpUrl: env('SMTP_URL', '') || null,
  smtpFrom: env('SMTP_FROM', 'Reports <reports@localhost>'),
}

/* ── every setting the app knows, so a typo is an error and not a silent default (PRD 19.2 fault 5, SH-13) ──
 * kind: how the value must parse. Keys used only by the bundle (Compose, memory) are listed too. */
type Kind = 'url' | 'int' | 'text' | 'roles' | 'secret' | 'email' | 'bool' | 'enum'
export const SETTINGS: Record<string, { kind: Kind; required?: boolean; values?: string[]; note: string }> = {
  BASE_URL: { kind: 'url', required: true, note: 'Where people reach this install, e.g. https://analytics.example.com' },
  SECRET_KEY: { kind: 'secret', required: true, note: 'Signs sessions and seals SSO secrets; 32 or more random characters' },
  POSTGRES_PASSWORD: { kind: 'secret', required: true, note: 'Password for the bundled Postgres' },
  CLICKHOUSE_PASSWORD: { kind: 'secret', required: true, note: 'Password for the bundled ClickHouse' },
  OBJECTSTORE_SECRET: { kind: 'secret', note: 'Secret for the bundled object store (made by the installer)' },
  APP_ROLES: { kind: 'roles', note: 'Which roles this container runs: web, capture, worker' },
  APP_ENV: { kind: 'enum', values: ['production', 'development'], note: 'production needs a setup link for the first owner' },
  APP_URL: { kind: 'url', note: 'Where the UI is, when it is not BASE_URL' },
  PUBLIC_URL: { kind: 'url', note: 'Old name for BASE_URL' },
  PORT: { kind: 'int', note: 'Port the app listens on (default 8000)' },
  CLICKHOUSE_URL: { kind: 'url', note: 'ClickHouse HTTP URL' },
  CLICKHOUSE_USER: { kind: 'text', note: 'ClickHouse user' },
  CLICKHOUSE_DB: { kind: 'text', note: 'ClickHouse database' },
  DATABASE_URL: { kind: 'url', note: 'Postgres URL' },
  VALKEY_URL: { kind: 'url', note: 'Valkey URL; rediss:// turns TLS on' },
  OBJECT_STORAGE_URL: { kind: 'url', note: 'S3 URL with key and secret; https turns TLS on' },
  OBJECTSTORE_DIR: { kind: 'text', note: 'Directory for objects when there is no OBJECT_STORAGE_URL' },
  INGEST_MAX_QUEUE_DEPTH: { kind: 'int', note: 'Capture answers 429 above this many waiting batches' },
  INGEST_MAX_IN_FLIGHT: { kind: 'int', note: 'Requests capture handles at once' },
  INGEST_PROJECT_RPS: { kind: 'int', note: 'Events per second per project before 429' },
  TRUST_GEO_HEADER: { kind: 'text', note: 'Read the country from this proxy header, e.g. CF-IPCountry' },
  WORKER_CONCURRENCY: { kind: 'int', note: 'Batches a worker processes at once' },
  SMTP_URL: { kind: 'url', note: 'Outgoing email, e.g. smtp://user:pass@smtp.example.com:587' },
  SMTP_FROM: { kind: 'text', note: 'From address for email' },
  SESSION_IDLE_DAYS: { kind: 'int', note: 'Sign out after this many idle days (14)' },
  SESSION_ABSOLUTE_DAYS: { kind: 'int', note: 'Sign out after this many days at most (30)' },
  BREAK_GLASS_PASSWORD: { kind: 'secret', note: 'Lets an instance admin in with a password when SSO is enforced' },
  TELEMETRY: { kind: 'bool', note: 'Anonymous daily count of version and tier; off unless you say yes' },
  MEMORY_PROFILE: { kind: 'enum', values: ['demo', 'small', 'medium', 'large'], note: 'Memory limits, chosen by the installer from RAM' },
  APP_VERSION: { kind: 'text', note: 'Image tag; set by the release bundle' },
  HTTP_PORT: { kind: 'int', note: 'Port published on the host (default 8000)' },
  COMPOSE_PROJECT_NAME: { kind: 'text', note: 'Compose project name' },
}

/** check a set of settings: unknown keys and values that do not parse are errors */
export function checkSettings(values: Record<string, string>) {
  const problems: string[] = []
  for (const [k, v] of Object.entries(values)) {
    const s = SETTINGS[k]
    if (!s) {
      problems.push(`${k} is not a setting this release knows`)
      continue
    }
    if (v === '') continue
    const bad = (why: string) => problems.push(`${k} ${why}`)
    if (s.kind === 'url') {
      try {
        new URL(v)
      } catch {
        bad('is not a URL')
      }
    } else if (s.kind === 'int' && !/^\d+$/.test(v)) bad('must be a whole number')
    else if (s.kind === 'bool' && !/^(true|false|yes|no|1|0)$/i.test(v)) bad('must be yes or no')
    else if (s.kind === 'enum' && !s.values!.includes(v)) bad(`must be one of ${s.values!.join(', ')}`)
    else if (s.kind === 'roles' && !v.split(',').every((r) => ['web', 'capture', 'worker', 'flags'].includes(r.trim()))) bad('lists a role that does not exist (web, capture, worker)')
    else if (s.kind === 'secret' && (v.length < 24 || /\s/.test(v) || /^(change-?me|secret|password)/i.test(v))) bad('must be 24 or more random characters with no spaces')
  }
  for (const [k, s] of Object.entries(SETTINGS)) if (s.required && !values[k]) problems.push(`${k} is required: ${s.note}`)
  return problems
}
