import { createClient, type ClickHouseClient } from '@clickhouse/client'
import pg from 'pg'
import { Redis } from 'ioredis'
import { config } from './config.ts'

let ch: ClickHouseClient | null = null
export function clickhouse() {
  ch ??= createClient({
    url: config.clickhouse.url,
    username: config.clickhouse.user,
    password: config.clickhouse.password,
    database: config.clickhouse.database,
    clickhouse_settings: { date_time_output_format: 'iso', output_format_json_quote_64bit_integers: 0 },
  })
  return ch
}

let pool: pg.Pool | null = null
export function postgres() {
  pool ??= new pg.Pool({ connectionString: config.postgresUrl, max: 10 })
  return pool
}

let redis: Redis | null = null
export function valkey() {
  redis ??= new Redis(config.valkeyUrl, { maxRetriesPerRequest: null })
  return redis
}

/** BullMQ wants its own connection options */
export const queueConnection = () => {
  const u = new URL(config.valkeyUrl)
  return { host: u.hostname, port: Number(u.port || 6379), password: u.password || undefined, maxRetriesPerRequest: null }
}
