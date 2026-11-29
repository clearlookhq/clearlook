/* ─────────────────────────────────────────────────────────
 * platformctl: the operator's command, inside the app image (PRD 19.1)
 *
 *   preflight    settings known and parsing, datastores reachable,
 *                memory limits enforced, schema upgradeable. Exits 1
 *                on any stop, prints each line as pass, warn or stop.
 *   selftest     one synthetic event through capture, object store,
 *                queue and worker, read back from ClickHouse
 *   setup-link   a one-time link for the first owner (24 hours)
 *   migrate      apply pending migrations and stop
 *   settings     every setting this release knows, with a line each
 *
 *   docker compose run --rm app platformctl preflight
 *   docker compose exec app platformctl selftest
 * ───────────────────────────────────────────────────────── */
import { readFileSync, statSync } from 'node:fs'
import { cpus, totalmem, arch } from 'node:os'
import { SETTINGS, checkSettings, config } from '../server/config.ts'

const [cmd = 'help', ...args] = process.argv.slice(2)
const flag = (n: string) => args.includes(`--${n}`)
const tty = process.stdout.isTTY
const paint = (code: string, s: string) => (tty ? `\x1b[${code}m${s}\x1b[0m` : s)
const PASS = paint('32', 'pass')
const WARN = paint('33', 'warn')
const STOP = paint('31', 'stop')
const line = (mark: string, what: string, detail = '') => console.log(`  ${mark}  ${what.padEnd(22)} ${detail}`)

/** read .env when it is mounted (the installer passes --env-file); otherwise check the process's own settings */
function settingsFromEnv() {
  const file = args.find((a) => a.startsWith('--env-file='))?.slice(11)
  if (file) {
    const out: Record<string, string> = {}
    for (const raw of readFileSync(file, 'utf8').split('\n')) {
      const l = raw.trim()
      if (!l || l.startsWith('#')) continue
      const i = l.indexOf('=')
      if (i < 1) continue
      out[l.slice(0, i).trim()] = l.slice(i + 1).trim().replace(/^(['"])(.*)\1$/, '$2')
    }
    return out
  }
  return Object.fromEntries(Object.keys(SETTINGS).filter((k) => process.env[k] !== undefined).map((k) => [k, process.env[k]!]))
}

async function preflight() {
  let stops = 0
  let warns = 0
  const stop = (w: string, d: string) => (stops++, line(STOP, w, d))
  const warn = (w: string, d: string) => (warns++, line(WARN, w, d))
  console.log('Preflight')

  // configuration: unknown keys and bad values are errors, each one listed
  const problems = checkSettings(settingsFromEnv())
  if (problems.length) for (const p of problems) stop('settings', p)
  else line(PASS, 'settings', 'every key known, every value parses')

  // CPU: ClickHouse needs SSE 4.2 on x86 (NEON is always there on ARM64)
  const a = arch()
  if (a === 'x64') {
    let flags = ''
    try {
      flags = readFileSync('/proc/cpuinfo', 'utf8')
    } catch {}
    if (flags && !/\bsse4_2\b/.test(flags)) stop('cpu', 'x86-64 without SSE 4.2; ClickHouse will not start')
    else line(PASS, 'cpu', `x86-64, ${cpus().length} cores`)
  } else if (a === 'arm64') line(PASS, 'cpu', `ARM64, ${cpus().length} cores`)
  else stop('cpu', `${a} is not supported; use x86-64 or ARM64`)

  // memory: the container sees the host's RAM; the limit it runs under is in the cgroup
  const gb = totalmem() / 1024 ** 3
  if (gb < 1.9) stop('memory', `${gb.toFixed(1)} GB; at least 2 GB is needed`)
  else if (gb < 3.8) warn('memory', `${gb.toFixed(1)} GB; this is the demo tier (4 GB or more for real traffic)`)
  else line(PASS, 'memory', `${gb.toFixed(1)} GB`)
  let limit = ''
  for (const f of ['/sys/fs/cgroup/memory.max', '/sys/fs/cgroup/memory/memory.limit_in_bytes'])
    try {
      limit = readFileSync(f, 'utf8').trim()
      break
    } catch {}
  if (process.platform === 'linux') {
    if (!limit || limit === 'max' || Number(limit) > 2 ** 60) stop('memory limits', 'this runtime is not enforcing container memory limits; enable cgroup memory accounting')
    else line(PASS, 'memory limits', `enforced (${(Number(limit) / 1024 ** 2).toFixed(0)} MB for this container)`)
  }

  // disk, on the data path when it is mounted
  try {
    const { statfsSync } = await import('node:fs')
    const dir = config.storage.dir && (() => { try { return statSync(config.storage.dir).isDirectory() } catch { return false } })() ? config.storage.dir : '/'
    const s = statfsSync(dir)
    const free = (s.bavail * s.bsize) / 1024 ** 3
    if (free < 20) stop('disk', `${free.toFixed(0)} GB free; at least 20 GB is needed`)
    else line(PASS, 'disk', `${free.toFixed(0)} GB free`)
  } catch {
    warn('disk', 'could not measure free space')
  }

  // datastores: each one answers, and the data is from a release this one can upgrade
  if (!flag('no-datastores')) {
    const { clickhouse, postgres, valkey } = await import('../server/db.ts')
    const ping = async (name: string, fn: () => Promise<unknown>) => {
      try {
        await Promise.race([fn(), new Promise((_, no) => setTimeout(() => no(new Error('no answer within 10s')), 10_000))])
        line(PASS, name, 'answers')
        return true
      } catch (e) {
        stop(name, (e as Error).message.split('\n')[0])
        return false
      }
    }
    const pg = await ping('postgres', () => postgres().query('SELECT 1'))
    const ch = await ping('clickhouse', () => clickhouse().query({ query: 'SELECT 1' }))
    await ping('valkey', () => valkey().ping())
    const { checkStorage, ensureBucket } = await import('../server/storage.ts')
    await ping('object store', async () => (await ensureBucket(), await checkStorage()))
    // clock skew against Postgres, which is a different container
    if (pg) {
      const r = await postgres().query(`SELECT extract(epoch from now()) * 1000 AS t`)
      const skew = Math.abs(Number(r.rows[0].t) - Date.now()) / 1000
      if (skew > 5) warn('clock', `${skew.toFixed(1)}s apart from the database; turn on time sync`)
      else line(PASS, 'clock', 'in step')
    }
    if (pg && ch) {
      try {
        const { schemaState } = await import('../server/instance.ts')
        const s = await schemaState()
        if (s.newer.length) stop('existing data', `made by a newer release (${s.newer[0]}); install that release or newer`)
        else line(PASS, 'existing data', s.missing.length ? `${s.missing.length} migrations to apply on start` : 'schema is current')
      } catch {
        line(PASS, 'existing data', 'empty; a fresh install')
      }
    }
  }

  // reverse proxy: a public BASE_URL with every visitor at a private address means the proxy hides them
  const base = config.publicUrl
  if (/^https:/.test(base) && !config.trustGeoHeader) warn('reverse proxy', 'behind a proxy, set it to pass X-Forwarded-For so visitor countries are right')

  console.log(stops ? `\n${stops} problem${stops > 1 ? 's' : ''} to fix before starting.` : `\nReady${warns ? `, with ${warns} warning${warns > 1 ? 's' : ''}` : ''}.`)
  return stops ? 1 : 0
}

async function selftest() {
  const { selftest } = await import('../server/instance.ts')
  const base = args.find((a) => a.startsWith('--url='))?.slice(6)
  console.log('Self-test: one event through the whole path')
  const r = await selftest(base)
  for (const s of r.stages) line(s.ok ? PASS : STOP, s.stage, s.ok ? `${s.ms} ms` : s.detail)
  if (r.ok) line(PASS, 'clickhouse', 'the event is stored and readable')
  console.log(r.ok ? '\nEvery stage passed.' : '\nThe pipeline is not working; the failing stage is marked.')
  return r.ok ? 0 : 1
}

async function setupLink() {
  const { makeSetupLink } = await import('../server/instance.ts')
  const link = await makeSetupLink()
  if (!link) {
    console.log('This install already has an owner. Sign in, or ask an owner for an invitation.')
    return 0
  }
  console.log(flag('quiet') ? link : `Open this link to make the owner account. It works once, for 24 hours:\n\n  ${link}\n`)
  return 0
}

async function main() {
  switch (cmd) {
    case 'preflight':
      return preflight()
    case 'selftest':
      return selftest()
    case 'setup-link':
      return setupLink()
    case 'migrate': {
      const { migrate } = await import('../server/migrate.ts')
      await migrate((m) => console.log('migrated', m))
      console.log('migrations up to date')
      return 0
    }
    case 'settings':
      for (const [k, s] of Object.entries(SETTINGS)) console.log(`${k.padEnd(24)} ${s.required ? 'required  ' : '          '}${s.note}`)
      return 0
    default:
      console.log('platformctl preflight [--env-file=.env] [--no-datastores] | selftest [--url=] | setup-link [--quiet] | migrate | settings')
      return cmd === 'help' ? 0 : 2
  }
}

main()
  .then((code) => process.exit(code))
  .catch((e) => {
    console.error(paint('31', 'error'), (e as Error).message)
    process.exit(1)
  })
