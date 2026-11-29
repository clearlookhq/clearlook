// Prints the flags module's gzipped size, adds its SRI hash to integrity.json, fails over 4 KB.
import { readFileSync, writeFileSync, existsSync } from 'node:fs'
import { gzipSync } from 'node:zlib'
import { createHash } from 'node:crypto'
import { publish } from '../../sdk-web/scripts/published.mjs'
const sdk = JSON.parse(readFileSync(new URL('../../sdk-web/package.json', import.meta.url)))
const dir = new URL(`../../../apps/app/web/public/s/${sdk.version}/`, import.meta.url)
const js = readFileSync(new URL('f.js', dir))
const gz = gzipSync(js, { level: 9 }).length
const sri = 'sha384-' + createHash('sha384').update(js).digest('base64')
const f = new URL('integrity.json', dir)
const all = existsSync(f) ? JSON.parse(readFileSync(f, 'utf8')) : {}
all['f.js'] = sri
writeFileSync(f, JSON.stringify(all, null, 2))
publish(sdk.version, 'f.js', sri, new URL('f.js', dir))
const budget = 4 * 1024
console.log(`f.js ${js.length} B, ${gz} B gzipped (budget ${budget} B)  ${sri}`)
if (gz > budget) { console.error('over budget'); process.exit(1) }
