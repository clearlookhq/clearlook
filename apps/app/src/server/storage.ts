/* ─────────────────────────────────────────────────────────
 * OBJECT STORAGE (PRD 6.3, 19.1 step 8)
 *   raw batches  every accepted batch as zstd NDJSON, written before
 *                the 200, kept 7 days, replayable
 *   reports      subscription PNGs that Slack fetches
 *
 * Two drivers behind one interface:
 *   s3   OBJECT_STORAGE_URL=http://KEY:SECRET@objectstore:8333/platform
 *        path-style, signed with SigV4 by hand (no SDK); TLS only when
 *        the URL says https. The bundle's fifth container (SeaweedFS)
 *        speaks it, and so do S3, R2, MinIO and B2.
 *   fs   a directory on one box, for development
 * ───────────────────────────────────────────────────────── */
import { createHash, createHmac } from 'node:crypto'
import { mkdir, readFile, writeFile, readdir, rm, stat } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { zstdCompressSync, zstdDecompressSync } from 'node:zlib'
import { config } from './config.ts'

export function rawKey(projectId: number, batchId: string, at = new Date()) {
  const p = (n: number) => String(n).padStart(2, '0')
  return `raw/${projectId}/${at.getUTCFullYear()}/${p(at.getUTCMonth() + 1)}/${p(at.getUTCDate())}/${p(at.getUTCHours())}/${batchId}.ndjson.zst`
}

/* ── S3, signed ── */

type S3 = { endpoint: URL; bucket: string; key: string; secret: string; region: string }
let s3cfg: S3 | null | undefined

function s3(): S3 | null {
  if (s3cfg !== undefined) return s3cfg
  if (!config.storage.url) return (s3cfg = null)
  const u = new URL(config.storage.url)
  const bucket = u.pathname.replace(/^\/|\/$/g, '') || 'platform'
  s3cfg = { endpoint: new URL(`${u.protocol}//${u.host}`), bucket, key: decodeURIComponent(u.username), secret: decodeURIComponent(u.password), region: u.searchParams.get('region') ?? 'us-east-1' }
  return s3cfg
}

const hex = (b: Buffer | string) => createHash('sha256').update(b).digest('hex')
const hmac = (k: Buffer | string, d: string) => createHmac('sha256', k).update(d).digest()
const enc = (s: string) => encodeURIComponent(s).replace(/[!'()*]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase())

async function call(method: string, key: string, opts: { body?: Buffer; query?: Record<string, string>; type?: string } = {}) {
  const c = s3()!
  const path = '/' + [c.bucket, ...key.split('/').filter(Boolean)].map(enc).join('/') + (key === '' ? '/' : '')
  const q = Object.entries(opts.query ?? {}).sort(([a], [b]) => (a < b ? -1 : 1)).map(([k, v]) => `${enc(k)}=${enc(v)}`).join('&')
  const body = opts.body ?? Buffer.alloc(0)
  const now = new Date().toISOString().replace(/[:-]|\.\d{3}/g, '')
  const day = now.slice(0, 8)
  const payload = hex(body)
  const headers: Record<string, string> = { host: c.endpoint.host, 'x-amz-content-sha256': payload, 'x-amz-date': now }
  if (opts.type) headers['content-type'] = opts.type
  const names = Object.keys(headers).sort()
  const canonical = [method, path, q, names.map((n) => `${n}:${headers[n]}\n`).join(''), names.join(';'), payload].join('\n')
  const scope = `${day}/${c.region}/s3/aws4_request`
  const toSign = ['AWS4-HMAC-SHA256', now, scope, hex(canonical)].join('\n')
  const kSign = hmac(hmac(hmac(hmac('AWS4' + c.secret, day), c.region), 's3'), 'aws4_request')
  headers.authorization = `AWS4-HMAC-SHA256 Credential=${c.key}/${scope}, SignedHeaders=${names.join(';')}, Signature=${createHmac('sha256', kSign).update(toSign).digest('hex')}`
  const r = await fetch(`${c.endpoint.origin}${path}${q ? '?' + q : ''}`, { method, headers, body: method === 'GET' || method === 'HEAD' || method === 'DELETE' ? undefined : new Uint8Array(body), signal: AbortSignal.timeout(15_000) })
  return r
}

async function expectOk(r: Response, what: string) {
  if (!r.ok) throw new Error(`object store ${what}: ${r.status} ${(await r.text()).slice(0, 200)}`)
  return r
}

/** make the bucket if it is not there (installer step 8); raw batches expire by our own sweep, so no lifecycle rule is required */
export async function ensureBucket() {
  if (!s3()) return mkdir(config.storage.dir, { recursive: true }).then(() => undefined)
  const head = await call('HEAD', '')
  if (head.ok) return
  await expectOk(await call('PUT', ''), 'create bucket')
}

/* ── one interface ── */

export async function putObject(key: string, body: Buffer, type = 'application/octet-stream') {
  if (s3()) return void (await expectOk(await call('PUT', key, { body, type }), `put ${key}`))
  const path = join(config.storage.dir, key)
  await mkdir(dirname(path), { recursive: true })
  await writeFile(path, body)
}

export async function getObject(key: string): Promise<Buffer | null> {
  if (s3()) {
    const r = await call('GET', key)
    if (r.status === 404) return null
    return Buffer.from(await (await expectOk(r, `get ${key}`)).arrayBuffer())
  }
  try {
    return await readFile(join(config.storage.dir, key))
  } catch {
    return null
  }
}

export async function deleteObject(key: string) {
  if (s3()) return void (await call('DELETE', key))
  await rm(join(config.storage.dir, key), { force: true })
}

/** every key under a prefix with its time, oldest pages first */
async function* listObjects(prefix: string): AsyncGenerator<{ key: string; at: number }> {
  if (s3()) {
    let token: string | undefined
    do {
      const r = await expectOk(await call('GET', '', { query: { 'list-type': '2', prefix, ...(token ? { 'continuation-token': token } : {}) } }), 'list')
      const xml = await r.text()
      for (const m of xml.matchAll(/<Contents>([\s\S]*?)<\/Contents>/g)) {
        const key = /<Key>([^<]*)<\/Key>/.exec(m[1])?.[1]
        const at = /<LastModified>([^<]*)<\/LastModified>/.exec(m[1])?.[1]
        if (key) yield { key: key.replace(/&amp;/g, '&'), at: at ? Date.parse(at) : Date.now() }
      }
      token = /<IsTruncated>true<\/IsTruncated>/.test(xml) ? /<NextContinuationToken>([^<]*)<\/NextContinuationToken>/.exec(xml)?.[1] : undefined
    } while (token)
    return
  }
  const walk = async function* (dir: string, rel: string): AsyncGenerator<{ key: string; at: number }> {
    let entries: string[] = []
    try {
      entries = await readdir(dir)
    } catch {
      return
    }
    for (const e of entries) {
      const s = await stat(join(dir, e))
      if (s.isDirectory()) yield* walk(join(dir, e), `${rel}${e}/`)
      else yield { key: `${rel}${e}`, at: s.mtimeMs }
    }
  }
  yield* walk(join(config.storage.dir, prefix), prefix.endsWith('/') ? prefix : prefix + '/')
}

/** write, read back and delete one small object */
export async function checkStorage() {
  const key = `health/${process.pid}-${Date.now()}`
  await putObject(key, Buffer.from('ok'), 'text/plain')
  const back = await getObject(key)
  await deleteObject(key)
  if (back?.toString() !== 'ok') throw new Error('object store wrote but did not read back')
}

/* ── raw batches ── */

export async function putRaw(key: string, lines: unknown[]) {
  await putObject(key, zstdCompressSync(Buffer.from(lines.map((l) => JSON.stringify(l)).join('\n'))), 'application/zstd')
}

export async function getRaw<T>(key: string): Promise<T[]> {
  const buf = await getObject(key)
  if (!buf) throw new Error(`raw batch ${key} is gone`)
  return zstdDecompressSync(buf).toString('utf8').split('\n').filter(Boolean).map((l) => JSON.parse(l) as T)
}

/** delete raw batches older than `days` (default 7), and report images older than 30 */
export async function sweepRaw(days = 7) {
  const sweep = async (prefix: string, d: number) => {
    const cutoff = Date.now() - d * 86_400_000
    for await (const o of listObjects(prefix)) if (o.at < cutoff) await deleteObject(o.key)
  }
  await sweep('raw/', days)
  await sweep('reports/', 30)
}
