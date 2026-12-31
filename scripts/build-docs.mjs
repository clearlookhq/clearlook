// docs.clearlook.dev (go-to-market PRD 6.4): static pages from docs/site/*.md plus the framework
// guides the app serves (internal/admin/skills), so the two never drift. Every page is also served
// as Markdown at its address + .md; llms.txt lists them, llms-full.txt holds all of them.
//
//   layout   Linear's docs shape in Clearlook's own design: a sidebar (logo, search, groups with
//            icons, links pinned at the bottom), a top bar (where you are, theme, sign up), and a
//            home page of card grids. Tokens, fonts and icons are the app's own.
//   theme    follows the system; the toggle remembers a choice on this device
//   search   titles and descriptions, in the page; ⌘K or /
//
// Run: node scripts/build-docs.mjs  →  apps/docs/dist (Cloudflare Pages)
import { readFileSync, writeFileSync, mkdirSync, readdirSync, rmSync, statSync } from 'node:fs'
import { join, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import { marked } from 'marked'

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..')
const SRC = join(ROOT, 'docs/site')
const OUT = join(ROOT, 'apps/docs/dist')
const BASE = 'https://app.clearlook.dev'
const SITE = 'https://docs.clearlook.dev'
// a new stamp each build, so browsers never keep an old art.js (it is cached for hours)
const BUILD = Date.now().toString(36)

/* ── icons: the app's own (lucide), inlined ── */
const iconCache = {}
async function icon(name, size = 16) {
  if (!iconCache[name]) {
    const m = await import(join(ROOT, 'node_modules/lucide-react/dist/esm/icons', name + '.mjs'))
    iconCache[name] = m.__iconData.node
      .map(
        ([tag, attrs]) =>
          `<${tag} ${Object.entries(attrs)
            .filter(([k]) => k !== 'key')
            .map(([k, v]) => `${k}="${v}"`)
            .join(' ')}/>`,
      )
      .join('')
  }
  return `<svg class="i" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${iconCache[name]}</svg>`
}

/* ── pages ── */
const front = (text) => {
  const m = text.match(/^---\n([\s\S]*?)\n---\n/)
  const meta = {}
  if (m)
    for (const line of m[1].split('\n')) {
      const i = line.indexOf(':')
      if (i > 0) meta[line.slice(0, i).trim()] = line.slice(i + 1).trim()
    }
  return { meta, body: m ? text.slice(m[0].length) : text }
}
function groupOf(slug) {
  if (slug.startsWith('ai/')) return 'AI apps'
  if (['flutter', 'android', 'react-native', 'ios'].includes(slug)) return 'Mobile apps'
  if (slug === 'deep-links' || slug.startsWith('app-links/')) return 'App links'
  if (['revenue', 'replay', 'heatmaps', 'flags'].includes(slug)) return 'Features'
  if (['releases', 'errors', 'importers'].includes(slug)) return 'Your data'
  if (['limits', 'privacy', 'self-hosting', 'faq', 'changelog'].includes(slug)) return 'Trust and help'
  return 'Getting started'
}
const pages = []
const walk = (dir, prefix = '') => {
  for (const f of readdirSync(dir)) {
    const p = join(dir, f)
    if (statSync(p).isDirectory()) walk(p, prefix + f + '/')
    else if (f.endsWith('.md')) {
      const { meta, body } = front(readFileSync(p, 'utf8'))
      const slug = prefix + f.replace(/\.md$/, '')
      pages.push({ slug: slug === 'index' ? '' : slug, title: meta.title, nav: meta.nav, description: meta.description, icon: meta.icon || 'file-text', order: Number(meta.order ?? 99), group: groupOf(slug), body })
    }
  }
}
walk(SRC)
const FRAMEWORKS = [
  ['nextjs', 'Next.js', 'triangle', 'Frameworks'],
  ['react-vite', 'React with Vite', 'atom', 'Frameworks'],
  ['static-site', 'Static sites', 'file-code-corner', 'Frameworks'],
  ['wordpress', 'WordPress', 'globe', 'Frameworks'],
  ['node-server', 'Node.js server', 'server-cog', 'Frameworks'],
  ['python-server', 'Python server', 'code-xml', 'Frameworks'],
  ['uptime-and-status', 'Uptime and status pages', 'activity', 'Your data'],
  ['short-links', 'Short links', 'link-2', 'Your data'],
]
FRAMEWORKS.forEach(([name, title, ic, group], i) => {
  const { meta, body } = front(readFileSync(join(ROOT, 'internal/admin/skills', name + '.md'), 'utf8'))
  pages.push({ slug: 'frameworks/' + name, title, description: meta.description, icon: ic, order: 2 + i / 10, group, body: body.replaceAll('{{BASE}}', BASE) })
})
pages.sort((a, b) => a.order - b.order)
const GROUPS = ['Getting started', 'Frameworks', 'Mobile apps', 'Features', 'App links', 'AI apps', 'Your data', 'Trust and help']
const bySlug = Object.fromEntries(pages.map((p) => [p.slug, p]))

const slugify = (t) =>
  t
    .toLowerCase()
    .replace(/<[^>]+>/g, '')
    .replace(/&[a-z]+;/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '')
marked.use({
  renderer: {
    heading({ tokens, depth }) {
      const text = this.parser.parseInline(tokens)
      return `<h${depth} id="${slugify(text)}">${text}</h${depth}>`
    },
  },
})
const esc = (s) => String(s ?? '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c])
const href = (slug) => '/' + slug

/* ── the look: Clearlook's tokens (packages/ui/src/styles/tokens.css), light and dark ── */
const CSS = `
:root{--n1:oklch(.991 .001 255);--n2:oklch(.976 .002 255);--n3:oklch(.958 .003 255);--n4:oklch(.94 .004 255);--n5:oklch(.922 .005 255);--n6:oklch(.9 .006 255);--n7:oklch(.868 .008 255);
--fg1:oklch(.345 .034 255);--fg2:oklch(.475 .02 255);--fg3:oklch(.56 .019 255);--fg4:oklch(.62 .017 255);--panel:oklch(.991 .001 255);--raised:oklch(1 0 0);--accent:oklch(.55 .167 255);--ink:oklch(.2 .02 255);--hi:oklch(1 0 0 / .8);--hover:oklch(.2 .017 255 / .05);--line-strong:oklch(.2 .022 255 / .16);color-scheme:light}
@media (prefers-color-scheme:dark){:root:not([data-theme=light]){--n1:oklch(.175 .005 255);--n2:oklch(.2 .007 255);--n3:oklch(.228 .007 255);--n4:oklch(.254 .008 255);--n5:oklch(.278 .009 255);--n6:oklch(.305 .01 255);--n7:oklch(.35 .011 255);
--fg1:oklch(.935 .009 255);--fg2:oklch(.77 .011 255);--fg3:oklch(.64 .013 255);--fg4:oklch(.56 .013 255);--panel:oklch(.175 .005 255);--raised:oklch(.228 .007 255);--accent:oklch(.56 .17 255);--ink:oklch(0 0 0);--hi:oklch(1 0 0 / .04);--hover:oklch(1 0 0 / .065);--line-strong:oklch(1 0 0 / .16);color-scheme:dark}}
:root[data-theme=dark]{--n1:oklch(.175 .005 255);--n2:oklch(.2 .007 255);--n3:oklch(.228 .007 255);--n4:oklch(.254 .008 255);--n5:oklch(.278 .009 255);--n6:oklch(.305 .01 255);--n7:oklch(.35 .011 255);
--fg1:oklch(.935 .009 255);--fg2:oklch(.77 .011 255);--fg3:oklch(.64 .013 255);--fg4:oklch(.56 .013 255);--panel:oklch(.175 .005 255);--raised:oklch(.228 .007 255);--accent:oklch(.56 .17 255);--ink:oklch(0 0 0);--hi:oklch(1 0 0 / .04);--hover:oklch(1 0 0 / .065);--line-strong:oklch(1 0 0 / .16);color-scheme:dark}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}
body{margin:0;background:var(--panel);color:var(--fg1);font:15px/1.6 "Figtree",ui-sans-serif,system-ui,sans-serif;-webkit-font-smoothing:antialiased}
a{color:inherit;text-decoration:none}.i{flex:none}
.shell{display:grid;grid-template-columns:272px minmax(0,1fr);min-height:100dvh}
/* sidebar */
.side{position:sticky;top:0;height:100dvh;display:flex;flex-direction:column;border-right:1px solid var(--n5);background:var(--panel)}
.brand{display:flex;align-items:center;gap:10px;height:60px;padding:0 14px 0 20px;border-bottom:1px solid var(--n5)}
.brand .logo{display:flex;align-items:center;gap:10px;font-weight:600;font-size:16px;color:var(--fg1)}
.brand .beta{display:inline-flex;align-items:center;height:20px;padding:0 6px;border-radius:6px;font-size:11px;font-weight:500;line-height:1;background:color-mix(in oklab,var(--accent) 10%,var(--panel));color:var(--accent-text,var(--accent))}
.brand .sep{width:1px;height:16px;background:var(--n6)}.brand .docs{font-weight:500;color:var(--fg1)}
.iconbtn{display:inline-flex;align-items:center;justify-content:center;width:32px;height:32px;border-radius:6px;border:0;background:transparent;color:var(--fg3);cursor:pointer;position:relative;transition:scale .12s,background-color .12s}
.iconbtn .i{width:18px;height:18px}.iconbtn::after{content:"";position:absolute;inset:-4px}.iconbtn:hover{color:var(--fg1);background:var(--hover)}.iconbtn:active{scale:.96}
.brand .iconbtn{margin-left:auto}
/* the kit's buttons (packages/ui: btn-solid btn-accent, btn-paper), 32 px, radius 6 */
.kbtn{display:inline-flex;align-items:center;gap:8px;height:32px;padding:0 14px;border:0;border-radius:6px;font:500 14px/20px inherit;font-family:inherit;cursor:pointer;white-space:nowrap;transition:scale .12s,filter .12s,box-shadow .12s}
.kbtn:active{scale:.96}.kbtn .i{width:16px;height:16px;opacity:.8}
.solid{--tone:var(--accent);color:oklch(.99 0 0 / .94);text-shadow:0 .5px .5px oklch(from var(--tone) calc(l - .2) c h / .5);background:linear-gradient(180deg,oklch(from var(--tone) calc(l + .06) calc(c * 1.04) h),oklch(from var(--tone) calc(l - .035) c h));
box-shadow:inset 0 0 0 1px oklch(from var(--tone) calc(l - .09) c h),inset 0 1px 0 .5px oklch(1 0 0 / .16),0 1px 2px -.5px oklch(from var(--tone) calc(l - .15) c h / .35),0 4px 10px -4px oklch(from var(--tone) l c h / .5)}
.solid:hover{filter:brightness(1.05) saturate(1.03)}
.paper{color:var(--fg1);background:linear-gradient(180deg,var(--raised),oklch(from var(--raised) calc(l - .012) c h));box-shadow:inset 0 0 0 1px var(--line-strong),inset 0 -1px 0 oklch(from var(--fg1) l c h / .05),0 1px 2px -.5px oklch(from var(--ink) l c h / .1)}
.paper:hover{background:linear-gradient(180deg,color-mix(in oklch,var(--raised),var(--fg1) 4%),color-mix(in oklch,var(--raised),var(--fg1) 6%))}
.split{display:inline-flex;position:relative}.split .kbtn:first-child{border-radius:6px 0 0 6px;padding-left:10px}
.split .kbtn.more{border-radius:0 6px 6px 0;padding:0 8px;margin-left:-1px}.split .kbtn.more .i{opacity:.7}
.pop{position:absolute;right:0;top:calc(100% + 6px);z-index:30;min-width:280px;padding:6px;border-radius:10px;background:var(--raised);box-shadow:0 0 0 1px var(--n5),0 12px 32px -8px oklch(from var(--ink) l c h / .25);display:none}
.pop.on{display:block}.pop a,.pop button{display:flex;gap:10px;align-items:flex-start;width:100%;padding:8px 10px;border:0;background:transparent;border-radius:7px;text-align:left;font:inherit;color:var(--fg1);cursor:pointer}
.pop a:hover,.pop button:hover{background:var(--hover)}.pop .i{margin-top:3px;color:var(--fg3)}.pop small{display:block;color:var(--fg3);font-size:13px}
.nav{flex:1;overflow:auto;padding:18px 12px 24px}
.gl{font-size:13px;color:var(--fg3);padding:0 8px;margin:18px 0 6px}.gl:first-child{margin-top:4px}
.nav a,.foot a{display:flex;align-items:center;gap:10px;height:34px;padding:0 8px;border-radius:8px;color:var(--fg2);font-size:15px}
.nav a .i,.foot a .i{color:var(--fg3);flex:none}
.nav a span{min-width:0;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
.nav a:hover,.foot a:hover{background:var(--n3);color:var(--fg1)}
.nav a[aria-current]{background:var(--n4);color:var(--fg1);font-weight:500}.nav a[aria-current] .i{color:var(--fg1)}
.foot{border-top:1px solid var(--n5);padding:10px 12px 14px}
/* top bar */
.top{position:sticky;top:0;z-index:5;display:flex;align-items:center;gap:10px;height:60px;padding:0 20px 0 32px;border-bottom:1px solid var(--n5);background:color-mix(in oklch,var(--panel) 88%,transparent);backdrop-filter:blur(10px)}
.crumbs{display:flex;align-items:center;gap:8px;font-size:15px;color:var(--fg3);min-width:0}.crumbs b{font-weight:500;color:var(--fg1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.top .right{margin-left:auto;display:flex;align-items:center;gap:10px}
.menu{display:none}
/* content */
main{padding:56px 32px 96px}
.page{display:grid;grid-template-columns:minmax(0,650px) 228px;gap:72px;justify-content:center}
.doc{min-width:0}
.toc{position:sticky;top:112px;align-self:start;font-size:13px;line-height:1.5}
.toc a{display:block;padding:5px 0 5px 14px;color:var(--fg3);border-left:1px solid var(--n5)}.toc a.d3{padding-left:26px}
.toc a:hover{color:var(--fg1)}.toc a.on{color:var(--fg1);border-left-color:var(--fg1)}
.home{max-width:1180px;margin:0 auto}
h1{font-size:32px;line-height:36px;letter-spacing:-.022em;font-weight:600;margin:0;text-wrap:balance}
.home h1{font-size:44px;line-height:1.08}
.lede{margin:24px 0 0;font-size:15px;line-height:24px;color:var(--fg2);text-wrap:pretty}.home .lede{font-size:17px;margin-top:16px}
.tools{display:flex;gap:8px;margin:20px 0 8px}
.tools button,.tools a{display:inline-flex;align-items:center;gap:6px;height:30px;padding:0 12px;border-radius:999px;border:0;background:transparent;box-shadow:inset 0 0 0 1px var(--n5);font:inherit;font-size:13px;color:var(--fg2);cursor:pointer}
.tools button:hover,.tools a:hover{background:var(--n3);color:var(--fg1)}.tools button:active{scale:.96}
.prose{margin-top:8px}.prose h2{font-size:24px;line-height:32px;letter-spacing:-.012em;font-weight:600;margin:56px 0 0;scroll-margin-top:84px}
.prose h3{font-size:17px;line-height:24px;font-weight:600;margin:32px 0 0;scroll-margin-top:84px}
.prose p,.prose li{color:var(--fg2);font-size:15px;line-height:24px;text-wrap:pretty}.prose p{margin:12px 0 0}.prose ul,.prose ol{margin:12px 0 0;padding-left:22px}.prose strong{color:var(--fg1);font-weight:600}
.prose a{color:var(--fg1);text-decoration:underline;text-decoration-color:var(--n7);text-underline-offset:3px}.prose a:hover{text-decoration-color:var(--fg3)}
.prose code{font:13px/1.5 "Geist Mono",ui-monospace,monospace;background:var(--n3);padding:1px 6px;border-radius:6px}
.prose pre{background:var(--n2);padding:16px 18px;border-radius:12px;overflow:auto;box-shadow:inset 0 0 0 1px var(--n5)}.prose pre code{background:none;padding:0;font-size:13px}
.prose table{border-collapse:collapse;width:100%;font-size:14px;margin:14px 0;display:block;overflow-x:auto}
.prose th,.prose td{text-align:left;padding:10px 12px;border-bottom:1px solid var(--n5);vertical-align:top}.prose th{color:var(--fg3);font-weight:500}
.next{display:grid;grid-template-columns:1fr 1fr;gap:12px;margin-top:72px}
.next a{display:flex;align-items:center;gap:12px;min-width:0;padding:14px 16px;border-radius:10px;background:var(--raised);box-shadow:0 0 0 1px var(--n5),inset 0 1px 0 var(--hi),0 1px 2px oklch(from var(--ink) l c h / .05);transition:box-shadow .15s ease}
.next a:hover{box-shadow:0 0 0 1px var(--n7),inset 0 1px 0 var(--hi),0 4px 12px -6px oklch(from var(--ink) l c h / .16)}
.next a.fwd{grid-column:2;justify-content:flex-end;text-align:right}
.next .t{display:flex;flex-direction:column;min-width:0}.next small{color:var(--fg3);font-size:13px;line-height:18px}.next b{font-weight:500;font-size:15px;line-height:22px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.next .i{color:var(--fg3);transition:translate .2s cubic-bezier(.2,0,0,1)}.next a:hover .i{color:var(--fg1)}.next a.back:hover .i{translate:-2px 0}.next a.fwd:hover .i{translate:2px 0}
/* home cards */
.home h2{font-size:24px;letter-spacing:-.02em;font-weight:600;margin:64px 0 24px}
.cards{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:20px}
.card{display:flex;flex-direction:column;border-radius:14px;background:var(--raised);box-shadow:0 0 0 1px var(--n5),inset 0 1px 0 var(--hi),0 1px 2px oklch(from var(--ink) l c h / .05);transition:box-shadow .15s ease,translate .15s ease}
.card:hover{box-shadow:0 0 0 1px var(--n7),inset 0 1px 0 var(--hi),0 6px 18px -6px oklch(from var(--ink) l c h / .14);translate:0 -1px}
.card .art{height:196px;border-bottom:1px solid var(--n5);display:grid;place-items:center;overflow:hidden}
.card .art>div{width:100%;height:100%;display:grid;place-items:center}
.card .txt{padding:18px 22px 22px}.card b{display:block;font-weight:500;font-size:16px}.card p{margin:6px 0 0;color:var(--fg3);font-size:15px;text-wrap:pretty}
/* search */
dialog{border:0;padding:0;border-radius:16px;width:min(620px,calc(100vw - 32px));background:var(--raised);color:var(--fg1);box-shadow:0 0 0 1px var(--n5),0 24px 60px -12px oklch(from var(--ink) l c h / .35)}
dialog::backdrop{background:oklch(from var(--ink) l c h / .35)}
.q{display:flex;align-items:center;gap:10px;padding:0 16px;border-bottom:1px solid var(--n5);color:var(--fg3)}
.q input{flex:1;height:54px;border:0;background:transparent;color:var(--fg1);font:inherit;font-size:16px;outline:none}
.hits{max-height:min(420px,60dvh);overflow:auto;padding:8px}.hits a{display:flex;gap:12px;align-items:flex-start;padding:10px 12px;border-radius:10px}
.hits a:hover,.hits a[aria-selected=true]{background:var(--n3)}.hits small{display:block;color:var(--fg3);font-size:13px}.hits .i{margin-top:3px;color:var(--fg3)}
.empty{padding:20px;color:var(--fg3);font-size:14px}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px;border-radius:6px}
@media (max-width:1100px){.cards{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media (max-width:1180px){.page{grid-template-columns:minmax(0,650px)}.toc{display:none}}
@media (max-width:860px){.shell{grid-template-columns:1fr}.side{position:fixed;inset:0 auto 0 0;width:min(300px,86vw);z-index:20;translate:-100% 0;transition:translate .2s ease;box-shadow:0 0 0 1px var(--n5)}
body.open .side{translate:0 0}body.open::after{content:"";position:fixed;inset:0;background:oklch(from var(--ink) l c h / .3);z-index:15}
.menu{display:inline-flex;margin-left:0}.top{padding:0 16px}main{padding:36px 16px 72px}.home h1{font-size:34px}.cards{grid-template-columns:1fr}.card .art{height:140px}.next{grid-template-columns:1fr}.next a.fwd{grid-column:1}.split .kbtn:first-child span{display:none}}
/* inner pages: Linear's shell around benji.org's reading column and his quiet section list */
main.read{padding:72px 32px 120px}
.essay2{display:grid;grid-template-columns:minmax(0,650px) 200px;gap:88px;justify-content:center}
.otp{position:sticky;top:132px;align-self:start;display:flex;flex-direction:column;gap:9px;font-size:13px;line-height:1.25;font-weight:460}
.otp .nm{color:var(--fg4);margin-bottom:12px}.otp a{color:var(--fg4);transition:color .15s ease}.otp a:hover,.otp a.on{color:var(--fg1)}
@media (max-width:1180px){.essay2{grid-template-columns:minmax(0,650px)}.otp{display:none}}
@media (max-width:860px){main.read{padding:32px 16px 80px}}
/* benji.org's essay shape in our tokens (measured: 550 px column, 14 px / 20 px at
   weight 460, quiet 13 px rail at the left, headings the same size in 600, code on a soft panel) */
.essay{min-height:100dvh;background:var(--panel)}
.rail{position:fixed;top:80px;left:80px;width:180px;font-size:13px;line-height:1.2;font-weight:460}
.rail .back{display:inline-flex;align-items:center;gap:6px;padding:4px 0;font-size:14px;line-height:20px;color:var(--fg4)}
.rail .back:hover,.rail nav a:hover,.rail nav a.on{color:var(--fg1)}.rail .back .i{width:14px;height:14px}
.rail nav{margin-top:68px;display:flex;flex-direction:column;gap:9px}.rail nav a{color:var(--fg4);transition:color .15s ease}.rail nav a.d3{padding-left:10px}
.col{min-width:0;font-size:15px!important;line-height:24px!important;font-size:14px;line-height:20px;font-weight:460;letter-spacing:-.006em;color:var(--fg1)}
.col h1{font-size:32px;line-height:36px;font-weight:600;letter-spacing:-.022em;margin:0;text-wrap:balance}
.meta{display:flex;flex-wrap:wrap;gap:6px 14px;color:var(--fg4);margin-top:10px;font-size:13px;line-height:18px}
.meta button,.meta a{border:0;background:none;padding:0;font:inherit;color:var(--fg4);cursor:pointer}.meta button:hover,.meta a:hover{color:var(--fg1)}
.col .lede{margin:24px 0 0;font-size:15px;line-height:24px;color:var(--fg2)}
.col .prose{margin:0}.col .prose p,.col .prose li{font-size:15px;line-height:24px;color:var(--fg2);font-weight:400;letter-spacing:-.011em}.col .prose p{margin:0;padding-top:12px}
.col .prose ul,.col .prose ol{margin:0;padding:12px 0 0 20px}.col .prose li+li{margin-top:8px}
.col .prose h2{font-size:24px;line-height:32px;font-weight:600;letter-spacing:-.012em;margin:0;padding-top:56px;scroll-margin-top:72px;color:var(--fg1)}
.col .prose h3{font-size:17px;line-height:24px;font-weight:600;margin:0;padding-top:32px;scroll-margin-top:72px;color:var(--fg1)}
.col .prose a{color:var(--fg1);text-decoration:underline;text-decoration-color:var(--n7);text-underline-offset:3px}
.col .prose code{font:13px/1 "Geist Mono",ui-monospace,monospace;background:var(--n3);padding:2px 5px;border-radius:5px;color:var(--fg1)}
.col .prose pre{margin:16px 0 0;box-shadow:inset 0 0 0 1px var(--n5)!important;background:var(--n2);border-radius:8px;box-shadow:none;padding:14px 16px;overflow:auto}.col .prose pre code{font:13px/20px "Geist Mono",ui-monospace,monospace;color:var(--fg1);padding:0;background:none}
.col .prose table{font-size:14px;margin:16px 0 0}.col .prose th,.col .prose td{padding:8px 10px 8px 0;border-bottom:1px solid var(--n5)}
.col .prose strong{font-weight:600}
.pn{display:flex;justify-content:space-between;gap:16px;margin-top:80px;color:var(--fg4);font-size:14px}.pn a{color:var(--fg4);display:inline-flex;gap:6px;align-items:center}.pn a:hover{color:var(--fg1)}.pn .i{width:14px;height:14px}
@media (max-width:1100px){.rail{position:static;width:auto;padding:24px 16px 0}.rail nav{display:none}.col{padding-top:32px}}
@media (prefers-reduced-motion:reduce){*{transition:none!important}}
`

const SCRIPT = (index) => `<script>
(()=>{const r=document.documentElement;
const btn=document.getElementById('theme');const set=t=>{if(t)r.dataset.theme=t;else delete r.dataset.theme};
try{set(localStorage.getItem('docs-theme'))}catch{}
if(btn)btn.addEventListener('click',()=>{const dark=r.dataset.theme?r.dataset.theme==='dark':matchMedia('(prefers-color-scheme: dark)').matches;const t=dark?'light':'dark';set(t);try{localStorage.setItem('docs-theme',t)}catch{}});
document.getElementById('menu')?.addEventListener('click',()=>document.body.classList.toggle('open'));
document.addEventListener('click',e=>{if(document.body.classList.contains('open')&&!e.target.closest('.side,#menu'))document.body.classList.remove('open')});
const c=document.getElementById('copy'),m=document.getElementById('more'),pop=document.getElementById('pop');
if(c){const copy=async()=>{const l=c.querySelector('span');try{await navigator.clipboard.writeText(await(await fetch(c.dataset.md)).text());l.textContent='Copied'}catch{l.textContent='Copy failed'}setTimeout(()=>l.textContent='Copy page',1600)};
c.addEventListener('click',copy);document.getElementById('copy2').addEventListener('click',()=>{pop.classList.remove('on');m.setAttribute('aria-expanded','false');copy()});
m.addEventListener('click',e=>{e.stopPropagation();const on=pop.classList.toggle('on');m.setAttribute('aria-expanded',on)});
document.addEventListener('click',e=>{if(!e.target.closest('.split')){pop.classList.remove('on');m.setAttribute('aria-expanded','false')}});
document.addEventListener('keydown',e=>{if(e.key==='Escape'){pop.classList.remove('on');m.setAttribute('aria-expanded','false')}})}
const toc=[...document.querySelectorAll('.otp a[href^="#"]')];if(toc.length){const hs=toc.map(a=>document.getElementById(a.hash.slice(1))).filter(Boolean);
const mark=()=>{let cur=hs[0];for(const h of hs)if(h.getBoundingClientRect().top<120)cur=h;toc.forEach(a=>a.classList.toggle('on',a.hash.slice(1)===cur.id))};addEventListener('scroll',mark,{passive:true});mark()}
const I=${JSON.stringify(index)};const d=document.getElementById('search'),q=d.querySelector('input'),h=d.querySelector('.hits');let sel=0;
const draw=()=>{const s=q.value.trim().toLowerCase();const xs=I.filter(p=>!s||(p.t+' '+p.d+' '+p.g).toLowerCase().includes(s)).slice(0,12);sel=Math.min(sel,Math.max(xs.length-1,0));
h.innerHTML=xs.length?xs.map((p,i)=>'<a href="'+p.u+'" aria-selected="'+(i===sel)+'">'+p.i+'<span>'+p.t+'<small>'+p.d+'</small></span></a>').join(''):'<div class="empty">No page matches that.</div>'};
const open=()=>{q.value='';sel=0;draw();d.showModal();q.focus()};
document.getElementById('find')?.addEventListener('click',open);
document.addEventListener('keydown',e=>{if((e.key==='k'&&(e.metaKey||e.ctrlKey))||(e.key==='/'&&!/input|textarea/i.test(document.activeElement.tagName))){e.preventDefault();open()}});
q.addEventListener('input',()=>{sel=0;draw()});
q.addEventListener('keydown',e=>{const n=h.querySelectorAll('a').length;if(e.key==='ArrowDown'){sel=(sel+1)%Math.max(n,1);draw();e.preventDefault()}else if(e.key==='ArrowUp'){sel=(sel-1+n)%Math.max(n,1);draw();e.preventDefault()}else if(e.key==='Enter'){const a=h.querySelectorAll('a')[sel];if(a)location.href=a.href}});
d.addEventListener('click',e=>{if(e.target===d)d.close()});})();
</script>`

async function sidebar(current) {
  let out = ''
  for (const g of GROUPS) {
    const items = pages.filter((p) => p.group === g && p.slug !== '')
    if (!items.length) continue
    out += `<div class="gl">${g}</div>`
    // a long title gets a short sidebar label (nav: in its front matter); the full title is the tooltip
    for (const p of items) out += `<a href="${href(p.slug)}"${p.slug === current ? ' aria-current="page"' : ''} title="${esc(p.title)}">${await icon(p.icon)}<span>${esc(p.nav || p.title)}</span></a>`
  }
  return out
}

async function layout(p, inner, index) {
  const title = p.slug === '' ? 'Clearlook Docs' : `${p.title} · Clearlook Docs`
  const md = p.slug === '' ? '/index.md' : `/${p.slug}.md`
  const crumb = p.slug === '' ? '<b>Home</b>' : `<a href="/">Home</a><span>/</span><span>${esc(p.group)}</span><span>/</span><b>${esc(p.title)}</b>`
  return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>${esc(title)}</title><meta name="description" content="${esc(p.description)}"><link rel="alternate" type="text/markdown" href="${md}">
<link rel="canonical" href="${SITE}${href(p.slug)}"><meta property="og:type" content="article"><meta property="og:site_name" content="Clearlook Docs"><meta property="og:title" content="${esc(title)}"><meta property="og:description" content="${esc(p.description)}"><meta property="og:url" content="${SITE}${href(p.slug)}"><meta property="og:image" content="https://clearlook.dev/og/docs.png"><meta property="og:image:width" content="1200"><meta property="og:image:height" content="630"><meta name="twitter:card" content="summary_large_image"><meta name="twitter:image" content="https://clearlook.dev/og/docs.png">
<link rel="icon" href="https://clearlook.dev/icon.svg" type="image/svg+xml">
<script defer src="https://app.clearlook.dev/s/latest/w.js" data-key="${readFileSync(join(ROOT, 'apps/landing/scripts/self-key.txt'), 'utf8').trim()}"></script>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Figtree:wght@400..700&family=Geist+Mono:wght@400..600&display=swap">
<style>${CSS}</style></head><body>
<div class="shell">
<aside class="side" aria-label="Docs">
<div class="brand"><a class="logo" href="/" aria-label="Clearlook Docs home"><svg width="22" height="22" viewBox="0 0 512 512" aria-hidden="true"><rect width="512" height="512" rx="112" fill="currentColor"/><g transform="translate(97 97) scale(15.9)"><rect x="2.5" y="5" width="15" height="10" rx="5" fill="none" stroke="var(--panel)" stroke-width="2.4"/><circle cx="12.5" cy="10" r="1.6" fill="var(--panel)"/></g></svg>Clearlook</a><span class="beta" title="Clearlook is in public beta">Beta</span><span class="sep"></span><span class="docs">Docs</span>
<button class="iconbtn" id="find" type="button" aria-label="Search the docs (⌘K)">${await icon('search')}</button></div>
<nav class="nav">${await sidebar(p.slug)}</nav>
<div class="foot"><a href="/">${await icon('book-open')}<span>Docs</span></a><a href="${BASE}">${await icon('layout-dashboard')}<span>Open Clearlook</span></a><a href="https://clearlook.dev">${await icon('globe')}<span>clearlook.dev</span></a><a href="mailto:hello@clearlook.dev">${await icon('mail')}<span>Contact us</span></a></div>
</aside>
<div>
<header class="top"><button class="iconbtn menu" id="menu" type="button" aria-label="Open the menu">${await icon('menu')}</button><nav class="crumbs" aria-label="You are here">${crumb}</nav>
<div class="right"><button class="iconbtn" id="theme" type="button" aria-label="Switch light or dark">${await icon('sun')}</button>${
    p.slug === ''
      ? ''
      : `<div class="split"><button class="kbtn paper" id="copy" type="button" data-md="${md}">${await icon('copy')}<span>Copy page</span></button><button class="kbtn paper more" id="more" type="button" aria-label="More ways to read this page" aria-expanded="false" aria-haspopup="menu">${await icon('chevron-down')}</button>
<div class="pop" id="pop" role="menu"><button type="button" role="menuitem" id="copy2">${await icon('copy')}<span>Copy page<small>As Markdown, for your AI app</small></span></button><a role="menuitem" href="${md}" target="_blank" rel="noopener">${await icon('file-text')}<span>View as Markdown<small>This page as plain text</small></span></a></div></div>`
  }<a class="kbtn solid" href="${BASE}/signup">Sign up</a></div></header>
<main${p.slug !== '' ? ' class="read"' : ''}>${inner}</main>
</div></div>
<dialog id="search" aria-label="Search the docs"><div class="q">${await icon('search', 18)}<input type="search" placeholder="Search the docs" aria-label="Search the docs"></div><div class="hits"></div></dialog>
${SCRIPT(index)}${p.slug === '' ? '\n<script type="module" src="/art.js?v=' + BUILD + '"></script>' : ''}
</body></html>`
}

const ART = {
  quickstart: 'addtile',
  'ai/connect': 'satellite',
  'ai/investigations': 'radar',
  importers: 'duplicate',
  'frameworks/nextjs': 'dashboard',
  'frameworks/react-vite': 'chart',
  releases: 'streak',
  errors: 'broken',
  flutter: 'dashboard',
  ios: 'kpi',
  revenue: 'chart',
  replay: 'radar',
  flags: 'addtile',
  heatmaps: 'streak',
  'ai/tools': 'kpi',
  limits: 'hourglass',
  privacy: 'lock',
  faq: 'envelope',
}
async function card(slug, desc) {
  const p = bySlug[slug]
  return `<a class="card" href="${href(slug)}"><div class="art"><div data-art="${ART[slug] ?? 'chart'}"></div></div><div class="txt"><b>${esc(p.title)}</b><p>${esc(desc ?? p.description)}</p></div></a>`
}

async function home(p) {
  const popular = [
    ['quickstart', 'Add Clearlook to your site in a few minutes'],
    ['ai/connect', 'Ask your analytics from Claude, Cursor and more'],
    ['ai/investigations', 'How "why did this drop?" gets answered with proof'],
    ['android', 'Add Clearlook to your Android app'],
  ]
  const explore = [
    ['flutter', 'Your Flutter app on Android and iOS'],
    ['ios', 'Your Swift app, with crashes as your code'],
    ['revenue', 'Which visits bring payments, from Paystack and Stripe'],
    ['replay', 'Watch real visits, with inputs hidden'],
    ['flags', 'Turn features on for some people, and test them'],
    ['errors'],
    ['limits'],
    ['privacy'],
  ]
  let a = '',
    b = ''
  for (const [s, d] of popular) a += await card(s, d)
  for (const [s, d] of explore) b += await card(s, d)
  return `<div class="home"><h1>Clearlook Docs</h1><p class="lede">${esc(p.description)} Every page is also plain Markdown for your AI: add .md to its address, or read <a href="/llms.txt" style="text-decoration:underline;text-underline-offset:3px">llms.txt</a>.</p>
<h2>Popular</h2><div class="cards">${a}</div><h2>Explore Clearlook</h2><div class="cards">${b}</div></div>`
}

async function article(p) {
  const md = `/${p.slug}.md`
  const body = marked.parse(p.body.trimStart().replace(/^# .*\n+/, ''))
  // previous and next follow the sidebar: its groups in order, then each group's pages
  const order = GROUPS.flatMap((g) => pages.filter((x) => x.group === g && x.slug !== ''))
  const i = order.findIndex((x) => x.slug === p.slug)
  const prev = order[i - 1],
    next = order[i + 1]
  const heads = [...body.matchAll(/<h([23]) id="([^"]+)">([\s\S]*?)<\/h\1>/g)]
  const otp = heads.map(([, , id, t]) => `<a href="#${id}">${t.replace(/<[^>]+>/g, '')}</a>`).join('')
  return `<div class="essay2"><article class="col"><h1 id="overview">${esc(p.title)}</h1>
<p class="lede">${esc(p.description)}</p>
<div class="prose">${body}</div>
<nav class="pn" aria-label="More pages">${prev ? `<a href="${href(prev.slug)}">${await icon('arrow-left')}${esc(prev.title)}</a>` : '<span></span>'}${next ? `<a href="${href(next.slug)}">${esc(next.title)}${await icon('arrow-right')}</a>` : ''}</nav></article>
${otp ? `<nav class="otp" aria-label="On this page"><a class="nm" href="#overview">${esc(p.title)}</a>${otp}</nav>` : ''}</div>`
}

const index = []
for (const p of pages) index.push({ u: href(p.slug), t: p.slug === '' ? 'Overview' : p.title, d: p.description ?? '', g: p.group, i: await icon(p.icon) })

rmSync(OUT, { recursive: true, force: true })
mkdirSync(OUT, { recursive: true })
for (const p of pages) {
  const file = p.slug === '' ? 'index' : p.slug
  mkdirSync(dirname(join(OUT, file)), { recursive: true })
  writeFileSync(join(OUT, file + '.html'), await layout(p, p.slug === '' ? await home(p) : await article(p), index))
  writeFileSync(join(OUT, file + '.md'), `# ${p.slug === '' ? 'Clearlook docs' : p.title}\n\n> ${p.description ?? ''}\n\n${p.body.trimStart().replace(/^# .*\n+/, '')}`)
}
// not found: Cloudflare Pages serves 404.html with a 404 status for any address without a page,
// instead of the home page with a 200 (a "soft 404" to search engines)
{
  const nf = { slug: '404', title: 'Page not found', description: 'There is no docs page at this address.', group: 'Help' }
  const links = ['quickstart', 'flutter', 'revenue', 'limits'].filter((s) => bySlug[s])
  const inner = `<article class="prose"><p style="font-family:'Geist Mono',ui-monospace,monospace;font-size:12px;letter-spacing:.06em;color:var(--fg3)">404</p><h1>This page isn't here</h1><p class="lede">It may have moved, or the link has a typo. Search with <kbd>/</kbd>, or start from one of these.</p><ul>${links.map((s) => `<li><a href="${href(s)}">${esc(bySlug[s].title)}</a></li>`).join('')}<li><a href="/">All docs</a></li></ul></article>`
  const html = (await layout(nf, inner, index)).replace(/<link rel="canonical"[^>]*>/, '<meta name="robots" content="noindex">').replace(/<meta property="og:url"[^>]*>/, '')
  writeFileSync(join(OUT, '404.html'), html)
}
const list = (g) =>
  pages
    .filter((p) => p.group === g)
    .map((p) => `- [${p.slug === '' ? 'Overview' : p.title}](${SITE}${p.slug === '' ? '/index' : '/' + p.slug}.md): ${p.description ?? ''}`)
    .join('\n')
writeFileSync(
  join(OUT, 'llms.txt'),
  `# Clearlook\n\n> Web and product analytics, session replays, error tracking, uptime and short links in one, with answers your AI can prove. The free server is ${BASE}; its MCP server is ${BASE}/mcp. Setup for coding agents: ${BASE}/setup.md\n\n${GROUPS.map(
    (g) => `## ${g}\n\n${list(g)}`,
  )
    .filter((s) => !s.endsWith('\n\n'))
    .join('\n\n')}\n`,
)
writeFileSync(join(OUT, 'llms-full.txt'), pages.map((p) => `# ${p.slug === '' ? 'Clearlook docs' : p.title}\nSource: ${SITE}/${p.slug}\n\n${p.body.trimStart().replace(/^# .*\n+/, '')}`).join('\n\n---\n\n'))
// for search engines: every page here, and the same list for clearlook.dev's own sitemap
const today = new Date().toISOString().slice(0, 10)
const urls = pages.map((p) => SITE + href(p.slug))
writeFileSync(
  join(OUT, 'sitemap.xml'),
  `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${urls.map((u) => `  <url><loc>${u}</loc><lastmod>${today}</lastmod></url>`).join('\n')}\n</urlset>\n`,
)
writeFileSync(join(OUT, 'robots.txt'), `User-agent: *\nAllow: /\n\nSitemap: ${SITE}/sitemap.xml\n`)
writeFileSync(join(ROOT, 'apps/landing/scripts/docs-pages.json'), JSON.stringify(urls, null, 2) + '\n')
writeFileSync(join(OUT, '_headers'), `/*.md\n  Content-Type: text/markdown; charset=utf-8\n/llms*.txt\n  Content-Type: text/plain; charset=utf-8\n`)
console.log(`docs: ${pages.length} pages → apps/docs/dist`)
