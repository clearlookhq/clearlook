// Builds apps/app/web/public/offline.html: the page the service worker shows when the server
// cannot be reached. Everything is inline (script and styles), since nothing else can be fetched.
// Run: node scripts/build-offline.mjs
import { build } from 'esbuild'
import { writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import path from 'node:path'

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const out = await build({
  entryPoints: [path.join(root, 'apps/app/web/offline/main.tsx')],
  bundle: true,
  minify: true,
  write: false,
  format: 'iife',
  jsx: 'automatic',
  target: ['es2020'],
  // DotArt's lazy loader (import.meta.glob) is Vite only; this page passes its illustration in directly
  define: { 'process.env.NODE_ENV': '"production"', 'import.meta.glob': 'globalThis.__noGlob' },
  banner: { js: 'globalThis.__noGlob=function(){return {}};' },
  alias: { '@platform/ui': path.join(root, 'packages/ui/src') },
  legalComments: 'none',
})
const js = out.outputFiles[0].text.replace(/<\/script/gi, '<\\/script')

const css = `
:root{--bg:#fff;--fg:#18181b;--fg3:#71717a;--fg4:#a1a1aa;--line:rgba(0,0,0,.08);--panel:#fafafa;--accent:#2f6fe4;--accent-fg:#fff;--soft:#f4f4f5}
@media (prefers-color-scheme:dark){:root{--bg:#0e0f11;--fg:#f4f4f5;--fg3:#a1a1aa;--fg4:#71717a;--line:rgba(255,255,255,.09);--panel:#141518;--accent:#5b8cf0;--soft:#1c1d21}}
*{box-sizing:border-box}
body{margin:0;min-height:100dvh;display:grid;place-items:center;background:var(--bg);color:var(--fg);font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Inter,sans-serif;-webkit-font-smoothing:antialiased}
#root{width:100%;display:flex;justify-content:center}
main{width:min(520px,calc(100% - 32px));display:flex;flex-direction:column;align-items:center;text-align:center;padding:32px 0}
.art{width:220px;height:180px;margin-bottom:24px}
h1{font-size:18px;line-height:24px;font-weight:550;letter-spacing:-.01em;margin:0;text-wrap:balance}
p{color:var(--fg3);margin:6px 0 0;max-width:400px;text-wrap:pretty}
.row{display:flex;gap:8px;margin-top:20px;flex-wrap:wrap;justify-content:center}
button{font:inherit;cursor:pointer;border:0;transition:scale .15s cubic-bezier(.2,0,0,1),background-color .15s,box-shadow .15s}
button:active{scale:.96}
.primary{height:36px;padding:0 14px;border-radius:9px;background:var(--accent);color:var(--accent-fg);font-weight:500}
.ghost{height:36px;padding:0 14px;border-radius:9px;background:var(--bg);color:var(--fg);font-weight:500;box-shadow:0 0 0 1px var(--line),0 1px 2px rgba(0,0,0,.05)}
.ghost:hover{background:var(--soft)}
.game{position:fixed;inset:0;z-index:10;background:var(--bg);animation:in .3s cubic-bezier(.32,.72,0,1)}
@keyframes in{from{opacity:0;filter:blur(4px)}}
.hud{position:absolute;top:16px;left:50%;translate:-50% 0;z-index:2;display:flex;align-items:center;gap:16px;height:40px;padding:0 6px 0 16px;border-radius:12px;background:color-mix(in oklab,var(--bg) 80%,transparent);backdrop-filter:blur(8px);box-shadow:0 0 0 1px var(--line),0 6px 20px -10px rgba(0,0,0,.3);font-size:13px;color:var(--fg3);white-space:nowrap}
.hud b{color:var(--fg);font-weight:600;font-variant-numeric:tabular-nums}
.grow{width:4px}
.lives{display:flex;gap:4px}.lives i{width:7px;height:7px;border-radius:50%;background:var(--line)}.lives i.on{background:var(--accent)}
.quit{width:28px;height:28px;border-radius:8px;background:transparent;color:var(--fg3);font-size:18px;line-height:1}
.quit:hover{background:var(--line);color:var(--fg)}
.court{position:absolute;inset:0}
canvas{display:block;width:100%;height:100%;touch-action:none;cursor:none}
.overlay{position:absolute;inset:0;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:4px;background:color-mix(in oklab,var(--bg) 72%,transparent);backdrop-filter:blur(2px);color:var(--fg)}
.overlay:active{scale:1}
.overlay strong{font-size:17px;font-weight:600}
.overlay span{color:var(--fg3);font-size:14px;max-width:300px}
@media (prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important}}
`.trim().replace(/\n/g, '')

const html = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>Cannot reach the server</title><style>${css}</style></head><body><div id="root"><main><h1>Cannot reach the server</h1><p>It may be restarting, or your connection dropped.</p><button class="primary" style="margin-top:20px" onclick="location.reload()">Try again</button></main></div><script>${js}</script></body></html>`
const file = path.join(root, 'apps/app/web/public/offline.html')
writeFileSync(file, html)
console.log(`offline.html ${(html.length / 1024).toFixed(0)} KB`)
