// Press shots, step 1: real screenshots of a running Clearlook, light theme, at 2x.
//
//   node scripts/press/shots.mjs            (see README.md for the server it expects)
//
// Every picture is the app as it is, signed in as the sample's demo user. Nothing on the page is
// edited: a part of a page is a crop of that page (an element's own screenshot), never a redraw.
import { chromium } from 'playwright-core'
import { mkdirSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const HERE = path.dirname(fileURLToPath(import.meta.url))
const OUT = path.join(HERE, '.out', 'shots')
const BASE = process.env.PRESS_URL || 'http://localhost:8240'
const EMAIL = process.env.PRESS_EMAIL || 'sam@tandem.example'
const PASSWORD = process.env.PRESS_PASSWORD || readSeed().PW
const PROJECT = process.env.PRESS_PROJECT || '1'
mkdirSync(OUT, { recursive: true })

function readSeed() {
  const f = process.env.PRESS_SEED
  if (!f) throw new Error('Set PRESS_PASSWORD, or PRESS_SEED to the seed file that holds it.')
  return Object.fromEntries(readFileSync(f, 'utf8').trim().split('\n').map((l) => [l.slice(0, l.indexOf('=')), l.slice(l.indexOf('=') + 1)]))
}

const login = await fetch(BASE + '/api/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email: EMAIL, password: PASSWORD }) })
if (!login.ok) throw new Error('sign-in failed: ' + login.status)
const [cookieName, ...cookieValue] = login.headers.getSetCookie()[0].split(';')[0].split('=')
const api = async (p) => (await fetch(BASE + p, { headers: { Cookie: `${cookieName}=${cookieValue.join('=')}` } })).json()

const browser = await chromium.launch({ channel: 'chrome' })
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: 'light' })
await ctx.addCookies([{ name: cookieName, value: cookieValue.join('='), domain: new URL(BASE).hostname, path: '/' }])
await ctx.addInitScript(() => {
  try {
    localStorage.setItem('ds.appearance', '"light"')
  } catch {}
})

async function open(url) {
  const page = await ctx.newPage()
  await page.goto(BASE + url, { waitUntil: 'networkidle' })
  await page.waitForTimeout(2500) // charts settle
  await page.addStyleTag({ content: '*::-webkit-scrollbar{display:none} html{scrollbar-width:none} *{caret-color:transparent}' })
  return page
}

/** the smallest element whose text holds every one of `words` */
async function holding(page, words, pad = 0) {
  const box = await page.evaluate(
    ({ words, pad }) => {
      let best = null
      for (const el of document.querySelectorAll('main *')) {
        const t = el.textContent || ''
        if (!words.every((w) => t.includes(w))) continue
        const r = el.getBoundingClientRect()
        if (r.width < 4 || r.height < 4) continue
        if (!best || r.width * r.height < best.width * best.height) best = r
      }
      return best && { x: best.x - pad, y: best.y - pad + scrollY, width: best.width + 2 * pad, height: best.height + 2 * pad }
    },
    { words, pad },
  )
  if (!box) throw new Error('nothing on the page holds ' + words.join(' + '))
  return box
}

/** the row a text sits in: its nearest parent that also holds a control (a switch, a button) */
async function rowOf(page, text, pad = 0) {
  const box = await page.evaluate(
    ({ text, pad }) => {
      const leaf = [...document.querySelectorAll('main *')].find((e) => e.children.length === 0 && e.textContent?.trim() === text)
      let el = leaf
      while (el && !el.querySelector('input, button, [role=switch]')) el = el.parentElement
      if (!el) return null
      const r = el.getBoundingClientRect()
      return { x: r.x - pad, y: r.y - pad + scrollY, width: r.width + 2 * pad, height: r.height + 2 * pad }
    },
    { text, pad },
  )
  if (!box) throw new Error('no row for ' + text)
  return box
}

/** an error's head: from its icon to its row of facts */
async function errorHead(page, type, release, pad) {
  return page.evaluate(
    ({ type, release, pad }) => {
      const els = [...document.querySelectorAll('main *')]
      const title = els.find((e) => e.children.length === 0 && e.textContent?.trim() === type)
      let facts = null
      for (const e of els) {
        const t = e.textContent || ''
        if (!t.includes('Since ' + release) || !t.includes('visitors')) continue
        const r = e.getBoundingClientRect()
        if (!facts || r.width * r.height < facts.width * facts.height) facts = r
      }
      const t = title.getBoundingClientRect()
      const col = title.parentElement.getBoundingClientRect()
      const top = t.top - 72 // the icon above the title
      const left = Math.min(facts.left, t.left) - pad
      const right = Math.max(facts.right, col.right) + pad
      return { x: left, y: top - 14 + scrollY, width: right - left, height: facts.bottom + 16 - (top - 14) }
    },
    { type, release, pad },
  )
}

const shot = (page, name, clip) => page.screenshot({ path: path.join(OUT, name + '.png'), clip, fullPage: !!clip, animations: 'disabled' })

// 1 · Web: the page, and its row of releases
{
  const page = await open(`/p/${PROJECT}/web`)
  await shot(page, 'web')
  const releases = await api(`/api/projects/${PROJECT}/releases`).catch(() => null)
  const shas = (releases?.releases ?? []).map((r) => r.version).slice(0, 2)
  await shot(page, 'web-releases', await holding(page, ['Add a note', ...shas], 10))
  await shot(page, 'web-kpis', await holding(page, ['Visitors', 'Visits', 'Pageviews', 'Bounce rate', 'Duration'], 14))
  await page.close()
}

// 2 · Error detail: the error that came with a release
{
  const { issues } = await api(`/api/projects/${PROJECT}/issues`)
  const iss = issues.find((i) => i.first_release && i.substatus === 'new') ?? issues[0]
  const page = await open(`/p/${PROJECT}/errors/${iss.id}`)
  await shot(page, 'error-head', await errorHead(page, iss.type, iss.first_release, 28))
  const w = await holding(page, ['Where it happens', 'Browser', 'Page'], 0)
  const where = { x: w.x - 22, y: w.y + 4, width: w.width + 44, height: w.height + 14 } // inside the divider above it
  await shot(page, 'error-where', where)
  // the page itself, scrolled to how often it happens
  await page.evaluate(() => {
    const h = [...document.querySelectorAll('main h2, main button, main div')].find((e) => e.textContent?.trim().startsWith('How often'))
    const scroller = document.querySelector('main')?.closest('[class*="overflow"]') || document.scrollingElement
    h?.scrollIntoView({ block: 'start' })
    scroller?.scrollBy?.(0, -40)
  })
  await page.waitForTimeout(600)
  await shot(page, 'error')
  await page.close()
}

// 4 · Uptime: the checks, one check's week, and the alert rule for it
{
  let page = await open(`/p/${PROJECT}/uptime`)
  await shot(page, 'uptime-list', await holding(page, ['tandem.example', 'API', 'Sign in', '90 days'], 0))
  await page.close()
  const { monitors } = await api(`/api/projects/${PROJECT}/monitors`).catch(() => ({ monitors: [] }))
  const main = (monitors ?? []).find((m) => m.name === 'tandem.example') ?? monitors?.[0]
  page = await open(`/p/${PROJECT}/uptime/${main?.id ?? ''}`)
  await shot(page, 'uptime', { x: 0, y: 0, width: 1440, height: 1100 }) // taller: its card loses the top bars
  await shot(page, 'uptime-outage', await holding(page, ['502 Bad Gateway', 'Resolved'], 0))
  await page.close()
  page = await open(`/p/${PROJECT}/alerts`)
  await shot(page, 'alert-rule', await rowOf(page, 'My site goes down'))
  await page.close()
}

await browser.close()
console.log('shots in', OUT)
