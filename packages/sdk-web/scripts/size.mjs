// Prints the gzipped size and writes integrity.json (SHA-384 SRI), and fails over budget (GL-04, SDK budgets).
import { readFileSync, writeFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'
import { createHash } from 'node:crypto'
import { publish } from './published.mjs'
const pkg = JSON.parse(readFileSync(new URL('../package.json', import.meta.url)))
const dir = new URL(`../../../apps/app/web/public/s/${pkg.version}/`, import.meta.url)
const js = readFileSync(new URL('w.js', dir))
const gz = gzipSync(js, { level: 9 }).length
const sri = 'sha384-' + createHash('sha384').update(js).digest('base64')
{ const f = new URL('integrity.json', dir); let all = {}; try { all = JSON.parse(readFileSync(f, 'utf8')) } catch {} all['w.js'] = sri; writeFileSync(f, JSON.stringify(all, null, 2)) }
// w.js loads r.js with its hash; a w.js built before r.js has none and would load replay unchecked
if (!js.toString().includes('sha384-')) { console.error('w.js has no r.js hash: build @platform/replay first (npm run build:sdk)'); process.exit(1) }
// and f.js the same way: two hashes, the recorder's and the flags module's
if ((js.toString().match(/sha384-/g) || []).length < 2) { console.error('w.js has no f.js hash: build @platform/flags-web first (npm run build:sdk)'); process.exit(1) }
publish(pkg.version, 'w.js', sri, new URL('w.js', dir))
const budget = 12 * 1024
console.log(`w.js ${js.length} B, ${gz} B gzipped (budget ${budget} B)  ${sri}`)
if (gz > budget) { console.error('over budget'); process.exit(1) }
