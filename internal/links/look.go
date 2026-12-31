package links

import "html/template"

/* ─────────────────────────────────────────────────────────
 * THE PUBLIC LOOK: every page strangers see on a link domain
 *   rim      a grey rim round a white card (the app's Stage)
 *   poster   soft tinted grid paper holding a small scene made
 *            of real pieces: the link, the app, the QR code
 *   body     title, one line, full-width buttons, the foot
 *
 *   entrance   scene pieces rise in order, 70ms apart, once
 *   arrow      its dashes flow toward the app, slowly
 *   qr         a scan line sweeps the code every 2.8 s
 *   reduced motion: all of it still
 * ───────────────────────────────────────────────────────── */

const lookCSS = `
:root{--bg:#f4f4f5;--rim:#e9e9ec;--card:#fff;--fg:#18181b;--fg2:#3f3f46;--fg3:#71717a;--fg4:#a1a1aa;--line:rgba(0,0,0,.06);--quiet:#f4f4f5;--ink:#18181b;--ink-fg:#fff;--tint:oklch(0.97 0.025 var(--h,250));--grid:oklch(0.9 0.04 var(--h,250));--accent:oklch(0.55 0.17 var(--h,250));--tile:#fff}
@media (prefers-color-scheme:dark){:root{--bg:#0c0c0e;--rim:#1c1c20;--card:#141417;--fg:#f4f4f5;--fg2:#d4d4d8;--fg3:#a1a1aa;--fg4:#71717a;--line:rgba(255,255,255,.07);--quiet:#232327;--ink:#f4f4f5;--ink-fg:#18181b;--tint:oklch(0.22 0.03 var(--h,250));--grid:oklch(0.3 0.05 var(--h,250));--accent:oklch(0.72 0.14 var(--h,250));--tile:#1c1c20}}
*{box-sizing:border-box}
body{margin:0;min-height:100dvh;display:grid;place-items:center;background:var(--bg);color:var(--fg);font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased;padding:24px 16px}
.rim{width:min(420px,100%);padding:3px;border-radius:24px;background:var(--rim)}
.card{background:var(--card);border-radius:21px;overflow:hidden;box-shadow:0 0 0 1px var(--line),0 1px 2px rgba(0,0,0,.04),0 24px 48px -28px rgba(0,0,0,.25)}
.poster{margin:5px;border-radius:17px;padding:30px 18px;background-color:var(--tint);background-image:linear-gradient(var(--grid) 1px,transparent 1px),linear-gradient(90deg,var(--grid) 1px,transparent 1px);background-size:22px 22px;background-position:-1px -1px;display:flex;align-items:center;justify-content:center;gap:10px;min-height:168px;position:relative}
.tile{background:var(--tile);border-radius:14px;box-shadow:0 0 0 1px rgba(0,0,0,.06),0 1px 2px rgba(0,0,0,.06),0 12px 24px -14px rgba(0,0,0,.3)}
.chip{display:flex;align-items:center;gap:6px;padding:8px 11px;border-radius:999px;font-size:12px;color:var(--fg2);max-width:150px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.chip svg{flex:none;color:var(--accent)}
.app{display:flex;flex-direction:column;align-items:center;gap:7px;padding:16px 14px 12px;width:112px}
.icon{width:44px;height:44px;border-radius:28%;display:grid;place-items:center;background:oklch(0.62 0.16 var(--h,250));color:#fff;font-weight:650;font-size:20px;box-shadow:inset 0 1px 0 rgba(255,255,255,.25),0 1px 2px rgba(0,0,0,.2)}
img.icon{object-fit:cover;background:var(--tile);outline:1px solid rgba(0,0,0,.1);outline-offset:-1px}
.app span{font-size:12px;font-weight:550;color:var(--fg);max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.app small{font-size:11px;color:var(--fg3)}
.arrow{width:34px;height:10px;flex:none;color:var(--accent)}
.arrow line{stroke-dasharray:4 4;animation:flow 1.2s linear infinite}
@keyframes flow{to{stroke-dashoffset:-8}}
.cover{position:relative;width:100%;max-width:300px}
.cover img{display:block;width:100%;aspect-ratio:1.91/1;object-fit:cover;border-radius:14px;outline:1px solid rgba(0,0,0,.1);outline-offset:-1px}
@media (prefers-color-scheme:dark){.cover img{outline-color:rgba(255,255,255,.1)}}
.cover .icon{position:absolute;left:12px;bottom:-14px;width:40px;height:40px;font-size:18px;box-shadow:0 0 0 3px var(--tint),0 6px 14px -6px rgba(0,0,0,.4)}
.qrwrap{position:relative;padding:14px;border-radius:18px;overflow:hidden}
.qrwrap svg{display:block;width:168px;height:168px}
.qrwrap .scan{position:absolute;left:8px;right:8px;top:14px;height:2px;border-radius:2px;background:var(--accent);box-shadow:0 0 14px 3px color-mix(in oklch,var(--accent) 45%,transparent);opacity:0;animation:scan 2.8s cubic-bezier(.45,0,.55,1) 1s infinite}
@keyframes scan{0%{opacity:0;transform:translateY(0)}12%{opacity:.9}50%{opacity:.9;transform:translateY(166px)}62%,100%{opacity:0;transform:translateY(166px)}}
.poster.col{flex-direction:column;gap:14px}.cam{max-width:none}
.rise{opacity:0;transform:translateY(8px);filter:blur(4px);animation:rise .45s cubic-bezier(.22,1,.36,1) forwards}
.rise:nth-child(2){animation-delay:.07s}.rise:nth-child(3){animation-delay:.14s}.rise:nth-child(4){animation-delay:.21s}
@keyframes rise{to{opacity:1;transform:none;filter:none}}
.body{padding:20px 22px 22px}
.eyebrow{font-size:13px;color:var(--fg3);margin:0 0 2px}
h1{font-size:20px;line-height:1.3;font-weight:600;letter-spacing:-.015em;margin:0;text-wrap:balance}
.body>p{margin:6px 0 0;color:var(--fg3);text-wrap:pretty}
.acts{display:flex;flex-direction:column;gap:8px;margin-top:18px}
a.btn,button.btn{display:flex;align-items:center;justify-content:center;gap:8px;min-height:46px;border:0;border-radius:13px;font:inherit;font-weight:550;text-decoration:none;cursor:pointer;transition:scale .15s cubic-bezier(.2,0,0,1),background-color .15s}
a.btn:active,button.btn:active{scale:.96}
a.go,button.go{background:var(--ink);color:var(--ink-fg)}a.quiet{background:var(--quiet);color:var(--fg)}
@media (hover:hover){a.quiet:hover{background:color-mix(in oklch,var(--quiet),var(--fg) 6%)}a.go:hover{background:color-mix(in oklch,var(--ink),var(--card) 12%)}}
.note{font-size:13px;color:var(--fg3);margin:14px 0 0;text-wrap:pretty}
.how{margin:16px 0 0;padding:14px;border-radius:14px;background:var(--quiet)}.how b{display:block;font-weight:550;margin:0 0 12px;font-size:14px}.how p{margin:10px 0 0;font-size:13px;color:var(--fg3)}
.pic{position:relative;border-radius:9px;background:var(--card);box-shadow:0 0 0 1px var(--line);padding:8px 10px;display:flex;align-items:center;gap:8px;font-size:12px;color:var(--fg4)}
.pic .url{flex:1;height:8px;border-radius:4px;background:var(--quiet)}.pic .menu{min-width:28px;height:24px;display:grid;place-items:center;border-radius:7px;background:var(--ink);color:var(--ink-fg);font-weight:600;letter-spacing:.05em}
.pic .item{position:absolute;right:8px;top:calc(100% + 6px);padding:7px 12px;border-radius:9px;background:var(--card);color:var(--fg);font-weight:550;box-shadow:0 0 0 1px var(--line),0 6px 16px -6px rgba(0,0,0,.18);white-space:nowrap}.pic.bottom .item{top:auto;bottom:calc(100% + 6px)}
.pics{padding:0 0 40px}.pics.bottom{padding:40px 0 0}
.foot{font-size:12px;color:var(--fg4);margin:0;padding:12px 22px 16px;text-align:center;border-top:1px solid var(--line)}.foot a{color:inherit;text-underline-offset:2px}
form{display:flex;flex-direction:column;gap:10px;margin-top:16px}
input,select,textarea{width:100%;font:inherit;color:var(--fg);padding:11px 13px;border:0;border-radius:12px;background:var(--quiet);outline:none;box-shadow:inset 0 0 0 1px transparent;transition:box-shadow .15s}
input:focus,select:focus,textarea:focus{box-shadow:inset 0 0 0 1.5px var(--accent)}
@media (prefers-reduced-motion:reduce){.rise{animation:none;opacity:1;transform:none;filter:none}.arrow line,.qrwrap .scan{animation:none}a.btn,button.btn{transition:none}}
`

// the link glyph and the dashed arrow, drawn inline (no files to fetch)
const linkGlyph = template.HTML(`<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>`)
const arrowGlyph = template.HTML(`<svg class="arrow" viewBox="0 0 34 10" aria-hidden="true"><line x1="0" y1="5" x2="27" y2="5" stroke="currentColor" stroke-width="1.5"/><path d="M27 1l6 4-6 4z" fill="currentColor"/></svg>`)
