/* Applies the SQL files in packages/schema in order, once each.
 * Migrations are immutable: a shipped file is never edited (PRD 7.8). */
import { readdir, readFile } from 'node:fs/promises'
import { createClient } from '@clickhouse/client'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { config } from './config.ts'
import { clickhouse, postgres } from './db.ts'

const root = fileURLToPath(new URL('../../../../packages/schema/src/', import.meta.url))

async function files(dir: string) {
  return (await readdir(root + dir)).filter((f) => f.endsWith('.sql')).sort()
}

export async function migrate(log = console.log) {
  // ClickHouse: make the database, then a ledger table
  const admin = createClient({ url: config.clickhouse.url, username: config.clickhouse.user, password: config.clickhouse.password })
  await admin.command({ query: `CREATE DATABASE IF NOT EXISTS ${config.clickhouse.database}` })
  await admin.close()
  const ch = clickhouse()
  await ch.command({
    query: `CREATE TABLE IF NOT EXISTS schema_migrations (name String, applied_at DateTime64(3, 'UTC') DEFAULT now64(3)) ENGINE = ReplacingMergeTree ORDER BY name`,
  })
  const done = new Set(
    ((await (await ch.query({ query: 'SELECT name FROM schema_migrations FINAL', format: 'JSONEachRow' })).json()) as { name: string }[]).map((r) => r.name),
  )
  for (const f of await files('clickhouse')) {
    if (done.has(f)) continue
    // dictionaries read tables through their own connection, so they need the names and credentials
    const sql = (await readFile(root + 'clickhouse/' + f, 'utf8'))
      .replaceAll('{{database}}', config.clickhouse.database)
      .replaceAll('{{user}}', config.clickhouse.user)
      .replaceAll('{{password}}', config.clickhouse.password.replaceAll("'", "\\'"))
    // recorded only once every statement has run; a failure names the file and stops start-up (SH-10)
    for (const stmt of sql.split(/;\s*(?:\n|$)/).map((s) => s.trim()).filter((s) => s && !/^(--[^\n]*\n?)+$/.test(s))) {
      try {
        await ch.command({ query: stmt, clickhouse_settings: { allow_experimental_json_type: 1, enable_json_type: 1 } as never })
      } catch (e) {
        throw new Error(`migration clickhouse/${f} failed: ${(e as Error).message.split('\n')[0]}`)
      }
    }
    await ch.insert({ table: 'schema_migrations', values: [{ name: f }], format: 'JSONEachRow' })
    log(`clickhouse  ${f}`)
  }

  // Postgres
  const pg = postgres()
  await pg.query(`CREATE TABLE IF NOT EXISTS schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`)
  const pgDone = new Set((await pg.query('SELECT name FROM schema_migrations')).rows.map((r) => r.name))
  for (const f of await files('postgres')) {
    if (pgDone.has(f)) continue
    const client = await pg.connect()
    try {
      await client.query('BEGIN')
      await client.query(await readFile(root + 'postgres/' + f, 'utf8'))
      await client.query('INSERT INTO schema_migrations (name) VALUES ($1)', [f])
      await client.query('COMMIT')
      log(`postgres    ${f}`)
    } catch (e) {
      await client.query('ROLLBACK')
      throw new Error(`migration postgres/${f} failed: ${(e as Error).message.split('\n')[0]}`)
    } finally {
      client.release()
    }
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  migrate()
    .then(() => (console.log('migrations up to date'), process.exit(0)))
    .catch((e) => (console.error(e), process.exit(1)))
}
