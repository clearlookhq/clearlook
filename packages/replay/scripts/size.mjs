// Prints the recorder's gzipped size, adds its SRI hash to integrity.json, fails over 60 KB (11.4).
import { readFileSync, writeFileSync, existsSync } from 'node:fs'
import { gzipSync } from 'node:zlib'
import { createHash } from 'node:crypto'
import { publish } from '../../sdk-web/scripts/published.mjs'
const sdk = JSON.parse(readFileSync(new URL('../../sdk-web/package.json', import.meta.url)))
const dir = new URL(`../../../apps/app/web/public/s/${sdk.version}/`, import.meta.url)
const js = readFileSync(new URL('r.js', dir))
const gz = gzipSync(js, { level: 9 }).length
const sri = 'sha384-' + createHash('sha384').update(js).digest('base64')
const f = new URL('integrity.json', dir)
const all = existsSync(f) ? JSON.parse(readFileSync(f, 'utf8')) : {}
all['r.js'] = sri
writeFileSync(f, JSON.stringify(all, null, 2))
publish(sdk.version, 'r.js', sri, new URL('r.js', dir))
const budget = 60 * 1024
console.log(`r.js ${js.length} B, ${gz} B gzipped (budget ${budget} B)  ${sri}`)
if (gz > budget) { console.error('over budget'); process.exit(1) }
