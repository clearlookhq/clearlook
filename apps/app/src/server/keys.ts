/* Write keys (PRD 8.13.2): pk_{env}_{24 chars}, public by design,
 * stored hashed. Lookups are cached for 60 seconds so a revoked
 * key stops working within a minute. */
import { createHash, randomBytes } from 'node:crypto'
import { postgres } from './db.ts'

export const hashKey = (k: string) => createHash('sha256').update(k).digest()

const ALPHA = 'abcdefghijklmnopqrstuvwxyz0123456789'
export function newWriteKey(env = 'live') {
  const b = randomBytes(24)
  return `pk_${env}_${Array.from(b, (x) => ALPHA[x % ALPHA.length]).join('')}`
}

export type KeyInfo = { projectId: number; allowedOrigins: string[] | null; trackingMode: 'consent_free' | 'identified' }

const cache = new Map<string, { at: number; info: KeyInfo | null }>()

export async function lookupWriteKey(key: string): Promise<KeyInfo | null> {
  if (!/^pk_[a-z]+_[a-z0-9]{24}$/.test(key)) return null
  const hit = cache.get(key)
  if (hit && Date.now() - hit.at < 60_000) return hit.info
  const r = await postgres().query(
    `SELECT k.project_id, k.allowed_origins, p.tracking_mode_default
       FROM api_keys k JOIN projects p ON p.id = k.project_id
      WHERE k.key_hash = $1 AND k.kind = 'write' AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at > now())`,
    [hashKey(key)],
  )
  const row = r.rows[0]
  const info = row ? { projectId: Number(row.project_id), allowedOrigins: row.allowed_origins, trackingMode: row.tracking_mode_default } : null
  cache.set(key, { at: Date.now(), info })
  return info
}

export function keyFromRequest(auth: string | undefined, query: string | undefined, bodyKey: unknown) {
  if (auth?.startsWith('Bearer ')) return auth.slice(7).trim()
  if (auth?.startsWith('Basic ')) return Buffer.from(auth.slice(6), 'base64').toString().split(':')[0]
  if (typeof bodyKey === 'string') return bodyKey
  return query
}
