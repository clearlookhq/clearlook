// Captures Kit illustrations (and the mark) as PNGs for emails: apps/app/web/public/email/<art>.png
// Run with the dev server up: node scripts/email-art.mjs
import { chromium } from 'playwright-core'
const arts = ['mark', 'envelope', 'key', 'invite', 'kpi', 'hourglass', 'lock', 'report', 'satellite', 'radar', 'activity', 'org', 'shredder']
const b = await chromium.launch({ channel: 'chrome' })
const c = await b.newContext({ viewport: { width: 600, height: 400 }, deviceScaleFactor: 2, colorScheme: 'light', reducedMotion: 'reduce' })
const p = await c.newPage()
for (const a of arts) {
  await p.goto(`http://localhost:5180/?preview=email-art&art=${a}`, { waitUntil: 'networkidle' })
  await p.waitForTimeout(a === 'mark' ? 300 : 3500)
  const el = a === 'mark' ? p.locator('#art') : p.locator('#art').locator('..')
  await el.screenshot({ path: `apps/app/web/public/email/${a}.png`, omitBackground: false })
  console.log(a)
}
await b.close()
