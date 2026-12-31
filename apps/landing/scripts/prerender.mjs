// Prerender: after `vite build`, open every public page in headless Chrome, let it settle, and write
// what it shows into the built HTML. Search engines, AI search and link unfurlers that do not run
// JavaScript then read the whole page (headings, features, pricing), not an empty <div id="root">.
//
//   visitors   read the copy at once, while the page's own script loads. Then React replaces it
//   tracking   our own analytics script is blocked during the render, so it never counts a visit
//   fails      loudly: a deploy without the copies would quietly drop the site out of search
import { createServer } from 'node:http'
import { existsSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { extname, join, resolve } from 'node:path'
import { chromium } from 'playwright-core'
import { PAGES } from './pages.mjs'

const dist = resolve(import.meta.dirname, '../dist')
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.png': 'image/png', '.json': 'application/json', '.woff2': 'font/woff2', '.webp': 'image/webp', '.jpg': 'image/jpeg' }

// the file each address is built into (vite.config.ts closeBundle writes the copies)
function fileOf(p) {
  const own = p.file === 'index.html' ? '/' : '/' + p.file.replace(/\.html$/, '')
  return p.path === own ? p.file : p.path.slice(1) + '.html'
}

// a static server over dist/ that answers like Cloudflare Pages (/pricing → pricing.html)
const pristine = new Map()
const server = createServer((req, res) => {
  const path = decodeURIComponent((req.url ?? '/').split('?')[0])
  const tries = path === '/' ? ['index.html'] : [path.slice(1), path.slice(1) + '.html']
  for (const t of tries) {
    const f = join(dist, t)
    if (f.startsWith(dist) && existsSync(f) && statSync(f).isFile()) {
      res.writeHead(200, { 'Content-Type': types[extname(f)] ?? 'application/octet-stream' })
      return res.end(pristine.get(t) ?? readFileSync(f))
    }
  }
  res.writeHead(404).end()
})
await new Promise((ok) => server.listen(0, '127.0.0.1', ok))
const base = `http://127.0.0.1:${server.address().port}`

// the copy shows at once, on every screen: waiting for the page's script cost a computer more than
// a second of empty page. An address that only borrows this file
// (/check/example.com) is a different page, so its copy stays hidden everywhere.
const HEAD = (path) =>
  `<style>html.deep #root[data-pre]{visibility:hidden}</style><script>(function(d,p){if((p.replace(/\\/+$/,'')||'/')!=='${path}')d.add('deep')})(document.documentElement.classList,location.pathname)</script>`
// unhide when React first replaces the copy, or after 3 s if the page's script never runs
const TAIL = `<script>(function(){var r=document.getElementById('root');if(!r||!r.hasAttribute('data-pre'))return;var show=function(){r.removeAttribute('data-pre')};new MutationObserver(function(_,o){show();o.disconnect()}).observe(r,{childList:true});setTimeout(show,3000)})()</script>`

// Playwright's own Chromium when installed, else the Chrome on this machine
const browser = await chromium.launch().catch(() => chromium.launch({ channel: 'chrome' }))
const done = []
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, reducedMotion: 'reduce' })
  // never count our own render as a visit
  await ctx.route(/app\.clearlook\.dev/, (r) => r.abort())
  for (const p of PAGES) {
    const file = fileOf(p)
    if (!pristine.has(file)) pristine.set(file, readFileSync(join(dist, file)))
    const page = await ctx.newPage()
    await page.goto(base + p.path, { waitUntil: 'networkidle' })
    // scroll through so anything shown on entering the view is in its final state
    await page.evaluate(async () => {
      for (let y = 0; y < document.body.scrollHeight; y += 600) {
        window.scrollTo(0, y)
        await new Promise((r) => setTimeout(r, 60))
      }
      window.scrollTo(0, 0)
    })
    await page.waitForTimeout(600)
    // the copy is for readers that do not run JavaScript, so it keeps the words and leaves out the
    // weight: decorative layers ([data-pre-drop]), the heavy blocks that load later (their height is
    // kept so the page does not jump) and large inline drawings
    const measure = () => page.evaluate(() => [...document.querySelectorAll('#root [data-later]')].map((el) => Math.round(el.getBoundingClientRect().height)))
    await page.setViewportSize({ width: 390, height: 844 })
    await page.waitForTimeout(500)
    const small = await measure()
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.waitForTimeout(500)
    const wide = await measure()
    const inner = await page.evaluate(([small, wide]) => {
      const root = document.getElementById('root')
      if (!root) return ''
      const copy = root.cloneNode(true)
      copy.querySelectorAll('[data-later]').forEach((el, i) => {
        el.innerHTML = ''
        el.id = el.dataset.later
        el.setAttribute('style', `--h:${wide[i]}px;--hp:${small[i]}px`)
      })
      copy.querySelectorAll('[data-pre-drop]').forEach((el) => el.remove())
      copy.querySelectorAll('svg').forEach((el) => el.outerHTML.length > 1500 && el.remove())
      return copy.innerHTML
    }, [small, wide])
    const text = await page.evaluate(() => document.getElementById('root')?.innerText.trim().length ?? 0)
    await page.close()
    if (text < 200) throw new Error(`${p.path}: only ${text} characters rendered`)
    const html = pristine.get(file).toString()
    if (!html.includes('<div id="root"></div>')) throw new Error(`${file}: no empty root to fill`)
    const out = html
      .replace('</head>', () => `  ${HEAD(p.path)}\n  </head>`)
      .replace('<div id="root"></div>', () => `<div id="root" data-pre>${inner}</div>${TAIL}`)
    done.push([file, out, text])
  }
} finally {
  await browser.close()
  server.close()
}
for (const [file, out, text] of done) {
  writeFileSync(join(dist, file), out)
  console.log(`prerendered ${file} (${text.toLocaleString()} characters of text)`)
}
