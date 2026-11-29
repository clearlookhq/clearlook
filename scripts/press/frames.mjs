// Press shots, step 3: the 1920×1080 frames, from the real screenshots (shots.mjs) and the real
// Claude Code session (terminal.mjs). Layout only: brand sky, a headline and one line, the app in
// a rounded card bleeding off the bottom, and real crops of it floating above, enlarged.
//
//   node scripts/press/frames.mjs [out dir]     (default apps/app/web/public/press)
import { chromium } from 'playwright-core'
import { existsSync, mkdirSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const HERE = path.dirname(fileURLToPath(import.meta.url))
const ROOT = path.resolve(HERE, '../..')
const SHOTS = path.join(HERE, '.out', 'shots')
const OUT = path.resolve(process.argv[2] || path.join(ROOT, 'apps/app/web/public/press'))
mkdirSync(OUT, { recursive: true })
const file = (p) => pathToFileURL(p).href
const font = (pkg, f) => file(path.join(ROOT, 'node_modules/@fontsource-variable', pkg, 'files', f))

/* ─────────────────────────────────────────────────────────
 * FRAME
 *   sky      the landing's night sky: navy at the top, brighter blue where the card rises
 *   head     the Clearlook mark, a headline (one line) and one line under it, centred
 *   card     the app at 2x, in a soft glass rim (radius 30 = 20 + 10), bleeding off the bottom
 *   pops     real crops of the same screens, white, enlarged, with a deeper shadow
 * Sizes are CSS px of the 1920×1080 frame; a crop's `scale` is against its own CSS size
 * (its PNG is 2x).
 * ───────────────────────────────────────────────────────── */
const FRAMES = [
  {
    n: 1,
    head: 'Every deploy becomes a [release]',
    line: 'Each Vercel deploy lands on your charts with its commit.',
    card: { src: 'web.png', from: 268 }, // from: CSS px to skip at the left (the sidebar)
    pops: [{ src: 'web-releases.png', scale: 1.42, x: 330, y: 808, rotate: -2.5 }],
  },
  {
    n: 2,
    head: 'Errors tied to the [deploy] behind them',
    line: 'The release it started with, and the pages, browsers and people it hits.',
    card: { src: 'error.png', from: 452 },
    pops: [{ src: 'error-head.png', scale: 1.3, x: 120, y: 640, rotate: -2 }],
  },
  {
    n: 3,
    head: 'Ask your AI. It reads [Clearlook.]',
    line: 'Claude, Cursor or any MCP app answers from your real data.',
    terminal: 'terminal.png',
    at: { x: 1060, y: 96, scale: 1.15 }, // the question and the calls, small, behind
    pops: [{ src: 'terminal-answer.png', scale: 1.58, x: 884, y: 346, rotate: -1.5, dark: true }], // the answer, large enough at 600 px wide
  },
  {
    n: 4,
    head: 'Know the moment it’s [down]',
    line: 'Checks every few minutes, a week at a glance, and an alert when one fails.',
    card: { src: 'uptime.png', from: 452, top: 100 }, // top: CSS px to skip (the bars a sidebar crop slices)
    pops: [{ src: 'uptime-outage.png', scale: 1.5, x: 96, y: 744, rotate: -2.5 }],
  },
]

const MARK = `<svg viewBox="0 0 20 20" width="24" height="24" aria-hidden><rect x="2.5" y="5" width="15" height="10" rx="5" fill="none" stroke="currentColor" stroke-width="2.4"/><circle cx="12.5" cy="10" r="1.6" fill="currentColor"/></svg>`

/* ─────────────────────────────────────────────────────────
 * FRAME (after the App Store sets: loud colour, heavy type, the product breaking out)
 *   sky      saturated Clearlook blue, lighter at the top left
 *   left     the mark, a heavy headline with its key word in a tilted white pill, one line
 *   right    the app in a thick white bezel (radius 36 = 22 + 14), bleeding off right and bottom
 *   pops     real crops of the same screen, enlarged, tilted a little, crossing the gap
 * ───────────────────────────────────────────────────────── */
function html(f, sizes) {
  const headline = f.head.replace(/\[(.+?)\]/, '<span class="hl">$1</span>')
  const shot = f.card ? f.card.src : f.terminal
  const k = f.at?.scale ?? 1.12
  const w = f.card ? 1440 * k : (sizes[shot].w / 2) * k
  const skip = (f.card?.from ?? 0) * k
  const place = f.at ? `left:${f.at.x}px;top:${f.at.y}px;` : ''
  const card = `<div class="bezel${f.card ? '' : ' dark'}" style="${place}width:${w - skip + 28}px"><div class="screen"><img src="${file(path.join(SHOTS, shot))}" style="width:${w}px;margin-left:${-skip}px;margin-top:${-(f.card?.top ?? 0) * k}px"></div></div>`
  const pops = (f.pops ?? [])
    .map((p) => {
      const pw = (sizes[p.src].w / 2) * p.scale
      return `<div class="pop${p.dark ? ' dark' : ''}" style="left:${p.x}px;top:${p.y}px;width:${pw}px;transform:rotate(${p.rotate ?? 0}deg)"><img src="${file(path.join(SHOTS, p.src))}" style="width:${pw}px"></div>`
    })
    .join('')
  return `<!doctype html><html><head><meta charset="utf-8"><style>
@font-face{font-family:Figtree;src:url(${font('figtree', 'figtree-latin-wght-normal.woff2')}) format('woff2');font-weight:300 900}
*{box-sizing:border-box;margin:0}
html,body{width:1920px;height:1080px;overflow:hidden}
body{font-family:Figtree,system-ui,sans-serif;-webkit-font-smoothing:antialiased;position:relative;color:#fff;
  background:
    radial-gradient(900px 700px at 8% 0%, oklch(0.74 0.14 248 / .9), transparent 70%),
    radial-gradient(1000px 800px at 100% 100%, oklch(0.42 0.2 262 / .9), transparent 70%),
    linear-gradient(150deg, oklch(0.64 0.17 250), oklch(0.53 0.2 257) 55%, oklch(0.46 0.2 262))}
.dots{position:absolute;inset:0;background:radial-gradient(circle, rgb(255 255 255 / .16) 1.2px, transparent 1.8px) 0 0/28px 28px;
  -webkit-mask-image:linear-gradient(100deg, #000 0%, transparent 55%)}
.text{position:absolute;left:104px;top:96px;width:760px}
.brand{display:inline-flex;align-items:center;gap:10px;height:46px;padding:0 20px 0 14px;border-radius:999px;font-size:22px;font-weight:650;letter-spacing:-.01em;
  background:rgb(255 255 255 / .16);box-shadow:inset 0 0 0 1.5px rgb(255 255 255 / .28)}
h1{margin-top:40px;font-size:104px;line-height:.98;font-weight:820;letter-spacing:-.05em;text-wrap:balance;text-shadow:0 2px 24px rgb(0 20 80 / .18)}
.hl{display:inline-block;margin-top:10px;padding:0 26px 10px 22px;border-radius:30px;background:#fff;color:oklch(0.47 0.2 258);transform:rotate(-2.5deg);
  box-shadow:0 18px 36px -12px rgb(0 18 80 / .5);text-shadow:none}
p{margin-top:34px;font-size:30px;line-height:1.3;font-weight:520;letter-spacing:-.015em;color:rgb(255 255 255 / .86);max-width:640px;text-wrap:pretty}
.bezel{position:absolute;left:930px;top:120px;padding:14px;border-radius:36px;background:#fff;
  box-shadow:0 0 0 1px rgb(0 20 80 / .1), 0 70px 120px -30px rgb(0 14 70 / .65), 0 24px 40px -20px rgb(0 14 70 / .4)}
.bezel.dark{background:#22252c}
.screen{border-radius:22px;overflow:hidden;background:#fff;box-shadow:0 0 0 1px rgb(0 0 0 / .08)}
.bezel.dark .screen{background:#16181d}
.screen img,.pop img{display:block}
.pop{position:absolute;border-radius:22px;overflow:hidden;background:#fff;transform-origin:center;
  box-shadow:0 0 0 1px rgb(0 20 80 / .08), 0 44px 80px -20px rgb(0 14 70 / .65), 0 14px 26px -12px rgb(0 14 70 / .4)}
.pop.dark{background:#16181d;box-shadow:0 0 0 1px rgb(255 255 255 / .1), 0 44px 80px -20px rgb(0 10 50 / .75)}
</style></head><body><div class="dots"></div>
<div class="text"><div class="brand">${MARK}Clearlook</div><h1>${headline}</h1><p>${f.line}</p></div>
${card}${pops}</body></html>`
}

const browser = await chromium.launch({ channel: 'chrome' })
const page = await browser.newPage({ viewport: { width: 1920, height: 1080 }, deviceScaleFactor: 1 })
// the natural size of every picture a frame uses
const sizes = {}
for (const f of FRAMES) {
  for (const src of [f.card?.src, f.terminal, ...(f.pops ?? []).map((p) => p.src)].filter(Boolean)) {
    if (!existsSync(path.join(SHOTS, src))) {
      console.warn(`frame ${f.n}: ${src} is missing; skipped`)
      f.skip = true
      continue
    }
    await page.goto(file(path.join(SHOTS, src)))
    sizes[src] = await page.evaluate(() => ({ w: document.images[0].naturalWidth, h: document.images[0].naturalHeight }))
  }
}
if (sizes['terminal.png']) sizes.terminal = sizes['terminal.png']
for (const f of FRAMES) {
  if (f.skip) continue
  const tmp = path.join(HERE, '.out', `frame-${f.n}.html`)
  writeFileSync(tmp, html(f, sizes))
  await page.goto(file(tmp), { waitUntil: 'load' })
  await page.evaluate(() => document.fonts.ready)
  await page.screenshot({ path: path.join(OUT, `vercel-${f.n}.png`) })
  console.log('vercel-' + f.n + '.png')
}
await browser.close()
