// A published script never changes, and never disappears (security PRD 3.1, B10).
// internal/scripts/published/ is the archive the server serves from: published.json holds the hash
// of every file under every version that has shipped, and <version>/<file> the file itself.
// A build whose file differs under a shipped version stops and asks for a new version; a new
// version's files are copied in, so every tag ever handed out keeps working.
import { readFileSync, writeFileSync, existsSync, mkdirSync, copyFileSync } from 'node:fs'

const root = new URL('../../../internal/scripts/published/', import.meta.url)
const book = new URL('published.json', root)

export function publish(version, file, sri, built) {
  const all = existsSync(book) ? JSON.parse(readFileSync(book, 'utf8')) : {}
  const was = all[version]?.[file]
  if (was && was !== sri) {
    console.error(`\n${file} changed, but version ${version} has already shipped with ${was}.\nBump "version" in packages/sdk-web/package.json so the new file gets its own address.\n`)
    process.exit(1)
  }
  const dir = new URL(`${version}/`, root)
  mkdirSync(dir, { recursive: true })
  copyFileSync(built, new URL(file, dir))
  if (!was) {
    all[version] = { ...(all[version] ?? {}), [file]: sri }
    writeFileSync(book, JSON.stringify(all, null, 2) + '\n')
  }
}
