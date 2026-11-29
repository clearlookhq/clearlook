// Pre-compresses the built UI (PRD 32.11.3): writes .br and .gz next to every text asset larger
// than 1 KB, so the binary sends them without compressing on each request.
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { brotliCompressSync, gzipSync, constants } from 'node:zlib'

const root = process.argv[2] ?? 'web/dist'
const text = /\.(js|css|html|svg|json|txt|map|wasm)$/
let n = 0, before = 0, after = 0
const walk = (dir) => {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p)
    else if (text.test(name) && statSync(p).size > 1024) {
      const buf = readFileSync(p)
      const br = brotliCompressSync(buf, { params: { [constants.BROTLI_PARAM_QUALITY]: 11, [constants.BROTLI_PARAM_SIZE_HINT]: buf.length } })
      writeFileSync(p + '.br', br)
      writeFileSync(p + '.gz', gzipSync(buf, { level: 9 }))
      n++, (before += buf.length), (after += br.length)
    }
  }
}
walk(root)
console.log(`compressed ${n} files: ${(before / 1024).toFixed(0)} KB → ${(after / 1024).toFixed(0)} KB brotli`)
