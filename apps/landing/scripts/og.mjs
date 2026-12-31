// Preview images for clearlook.dev (Open Graph and X cards, 1200 × 630), drawn as HTML and
// photographed with Chrome: the same pill language as the X header, on our blue.
// Run: node scripts/og.mjs  (writes public/og/*.png and public/icons)
import { execFileSync } from 'node:child_process'
import { mkdirSync, writeFileSync, readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXTRA_OG, PAGES } from './pages.mjs'

const here = path.dirname(fileURLToPath(import.meta.url))
const pub = path.join(here, '..', 'public')
const si = createRequire(import.meta.url)('simple-icons')
const CHROME = process.env.CHROME ?? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
const tmp = path.join(tmpdir(), 'clearlook-og')
mkdirSync(tmp, { recursive: true })
mkdirSync(path.join(pub, 'og'), { recursive: true })

const icon = (k, s, c) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}"><path d="${si[k].path}" fill="${c ?? '#' + si[k].hex}"/></svg>`
const markSvg = readFileSync(path.join(pub, 'icon.svg'), 'utf8')
const mark = (s) => markSvg.replace('<svg ', `<svg width="${s}" height="${s}" `)
const wash = (h1, h2, l1, l2) => `linear-gradient(90deg, oklch(${l1} 0.13 ${h1}), oklch(${l2} 0.15 ${h2}))`
const ink = 'oklch(0.22 0.02 255)'

function page(title) {
  return `<!doctype html><html><head><meta charset="utf-8">
<link href="https://fonts.googleapis.com/css2?family=Figtree:wght@500;600&display=block" rel="stylesheet">
<style>
*{box-sizing:border-box;margin:0}
html,body{width:1200px;height:630px;overflow:hidden}
body{background:radial-gradient(120% 140% at 30% 0%, oklch(0.6 0.17 255), oklch(0.49 0.165 258));font-family:Figtree,sans-serif;color:#fff;-webkit-font-smoothing:antialiased;position:relative}
body::before{content:"";position:absolute;inset:0;background:radial-gradient(oklch(1 0 0/.2) 1.2px,transparent 1.4px) 0 0/22px 22px;mask:linear-gradient(90deg,#000 0%,transparent 45%,transparent 60%,#000)}
.brand{position:absolute;left:72px;top:64px;display:flex;align-items:center;gap:14px;font-size:30px;font-weight:600;letter-spacing:-0.01em}
h1{position:absolute;left:72px;bottom:72px;width:560px;font-size:74px;line-height:1.02;font-weight:600;letter-spacing:-0.045em;text-wrap:balance}
.side{position:absolute;right:-40px;top:50%;translate:0 -50%;display:flex;flex-direction:column;gap:16px;align-items:flex-start}
.row{display:flex;gap:14px;align-items:center}
.pill{height:96px;border-radius:96px;position:relative;display:flex;align-items:center;overflow:hidden;box-shadow:inset 0 1px 0 oklch(1 0 0/.45)}
.pill::after{content:"";position:absolute;inset:0;background:linear-gradient(180deg,oklch(1 0 0/.28),transparent 55%)}
.dot{width:96px;height:96px;border-radius:50%;display:grid;place-items:center;background:#fff;flex:none;box-shadow:0 12px 26px -14px oklch(0.2 0.1 255/.6)}
.chip{position:relative;z-index:1;display:flex;align-items:center;gap:10px;height:54px;padding:0 18px 0 14px;border-radius:54px;background:oklch(1 0 0/.94);color:${ink};font-size:22px;font-weight:600;box-shadow:0 8px 20px -10px oklch(0 0 0/.3)}
.chip small{font-size:15px;font-weight:500;color:oklch(0.55 0.02 255)}
.logo{width:58px;height:58px;border-radius:50%;background:#fff;display:grid;place-items:center;box-shadow:0 0 0 3px oklch(0.8 0.12 220);position:relative;z-index:1}
.logo+.logo{margin-left:-14px}
</style></head><body>
<div class="brand">${mark(48)} Clearlook</div>
<h1>${title}</h1>
<div class="side">
  <div class="row">
    <div class="dot"><svg width="46" height="46" viewBox="0 0 24 24" fill="none" stroke="oklch(0.55 0.167 255)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Z"/><circle cx="12" cy="12" r="3" fill="oklch(0.55 0.167 255)"/></svg></div>
    <div class="pill" style="width:440px;background:${wash(95, 155, 0.86, 0.76)};padding-left:22px">
      <div class="chip"><svg width="64" height="28" viewBox="0 0 70 30"><path d="M2 24 C 10 22, 14 26, 22 18 S 34 12, 42 15 S 56 5, 68 4" fill="none" stroke="oklch(0.55 0.167 255)" stroke-width="2.6" stroke-linecap="round"/></svg><span>4,691 <small>visitors</small></span><span style="color:oklch(0.55 0.15 155)">+118%</span></div>
    </div>
  </div>
  <div class="row" style="margin-left:60px">
    <div class="pill" style="width:250px;background:${wash(220, 180, 0.8, 0.84)};padding-left:24px">
      <div class="logo">${icon('siGoogle', 30)}</div><div class="logo">${icon('siInstagram', 30)}</div><div class="logo">${icon('siOpenai', 28, '#111')}</div>
    </div>
    <div class="dot"><svg width="40" height="40" viewBox="0 0 24 24" fill="none" stroke="oklch(0.55 0.167 255)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5 10 17 19 7.5"/></svg></div>
  </div>
  <div class="row" style="margin-left:20px">
    <div class="pill" style="width:400px;background:${wash(25, 350, 0.8, 0.78)};padding-left:22px">
      <div class="chip"><span>$12,480</span><small>from 40 sales</small></div>
    </div>
  </div>
</div>
</body></html>`
}

const shoot = (html, out, w, h) => {
  const f = path.join(tmp, path.basename(out) + '.html')
  writeFileSync(f, html)
  execFileSync(CHROME, ['--headless=new', '--disable-gpu', '--hide-scrollbars', `--window-size=${w},${h}`, '--virtual-time-budget=4000', `--screenshot=${out}`, 'file://' + f], { stdio: 'ignore' })
}

const seen = new Set()
const only = process.argv[2] // node scripts/og.mjs check: just that one
for (const p of [...PAGES, ...EXTRA_OG]) {
  if (seen.has(p.og) || (only && p.og !== only)) continue
  seen.add(p.og)
  shoot(page(p.ogTitle), path.join(pub, 'og', p.og + '.png'), 1200, 630)
  console.log('og', p.og)
}

if (only) process.exit(0)
// icons from the mark: browser tab, home screens, the app manifest
mkdirSync(path.join(pub, 'icons'), { recursive: true })
for (const s of [32, 180, 192, 512]) {
  const name = s === 180 ? 'apple-touch-icon.png' : `icon-${s}.png`
  // the home screen icon is full bleed: iOS rounds the corners itself
  const svg = s === 180 ? markSvg.replace('rx="112"', 'rx="0"') : markSvg
  shoot(`<!doctype html><html><body style="margin:0;background:transparent">${svg.replace('<svg ', `<svg width="${s}" height="${s}" `)}</body></html>`, path.join(pub, 'icons', name), s, s)
}
console.log('icons done')
