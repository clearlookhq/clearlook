import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { resolve } from 'node:path'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
// @ts-expect-error plain JS list shared with scripts/og.mjs
import { HELD_DOCS, PAGES, SHOW_LINK_PAGES, SITE } from './scripts/pages.mjs'
import docsPages from './scripts/docs-pages.json'
// Clearlook on Clearlook (admin spec AD-0): our own script, with the internal project's public write key
const SELF_KEY = readFileSync(resolve(__dirname, 'scripts/self-key.txt'), 'utf8').trim()

type Page = { path: string; file: string; title: string; description: string; og: string; ogTitle: string; priority: number; ld?: object[] }
const pages = PAGES as Page[]
const esc = (v: string) => v.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;')

/* what search results and link previews read: one block per page, between markers so the copies
 * for /compare/{rival}, /switch/{rival} and /legal/{doc} can swap it */
function head(p: Page) {
  const url = SITE + (p.path === '/' ? '/' : p.path)
  const img = `${SITE}/og/${p.og}.png`
  const ld =
    p.path === '/'
      ? `<script type="application/ld+json">${JSON.stringify([
          { '@context': 'https://schema.org', '@type': 'Organization', name: 'Clearlook', url: SITE, logo: `${SITE}/icons/icon-512.png` },
          { '@context': 'https://schema.org', '@type': 'WebSite', name: 'Clearlook', url: SITE },
          {
            '@context': 'https://schema.org',
            '@type': 'SoftwareApplication',
            name: 'Clearlook',
            applicationCategory: 'BusinessApplication',
            operatingSystem: 'Web, Linux',
            url: SITE,
            description: p.description,
            offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD' },
          },
        ])}</script>`
      : p.ld
        ? `<script type="application/ld+json">${JSON.stringify(p.ld)}</script>`
        : ''
  return `<!--seo-->
    <title>${esc(p.title)}</title>
    <meta name="description" content="${esc(p.description)}" />
    <link rel="canonical" href="${url}" />
    <meta property="og:type" content="website" />
    <meta property="og:site_name" content="Clearlook" />
    <meta property="og:title" content="${esc(p.title)}" />
    <meta property="og:description" content="${esc(p.description)}" />
    <meta property="og:url" content="${url}" />
    <meta property="og:image" content="${img}" />
    <meta property="og:image:width" content="1200" />
    <meta property="og:image:height" content="630" />
    <meta property="og:image:alt" content="${esc(p.ogTitle)}" />
    <meta name="twitter:card" content="summary_large_image" />
    <meta name="twitter:title" content="${esc(p.title)}" />
    <meta name="twitter:description" content="${esc(p.description)}" />
    <meta name="twitter:image" content="${img}" />
    <link rel="icon" href="/icon.svg" type="image/svg+xml" />
    <link rel="icon" href="/icons/icon-32.png" sizes="32x32" type="image/png" />
    <link rel="apple-touch-icon" href="/icons/apple-touch-icon.png" />
    <link rel="manifest" href="/site.webmanifest" />
    <meta name="theme-color" content="#ffffff" />
    <script defer src="https://app.clearlook.dev/s/latest/w.js" data-key="${SELF_KEY}"></script>${ld ? '\n    ' + ld : ''}
    <!--/seo-->`
}
// each built page's own entry: the first in the list that uses its file
const primary = (file: string) => pages.find((p) => p.file === file)

function seo() {
  return {
    name: 'seo',
    transformIndexHtml(html: string, ctx: { filename: string; bundle?: Record<string, unknown> }) {
      const p = primary(ctx.filename.split('/').pop() ?? '')
      if (!p) return html
      // drop what the page set by hand, then add the full block
      const clean = html
        .replace(/\s*<title>[^<]*<\/title>/, '')
        .replace(/\s*<meta (name|property)="(description|og:[a-z:]+|twitter:[a-z]+|theme-color)"[^>]*>/g, '')
        .replace(/\s*<link rel="(canonical|icon|apple-touch-icon|manifest)"[^>]*>/g, '')
      // the page's typeface, asked for with the first bytes instead of after the stylesheet
      const font = Object.keys(ctx.bundle ?? {}).find((f) => /figtree-latin-wght-normal.*\.woff2$/.test(f))
      const pre = font ? `    <link rel="preload" href="/${font}" as="font" type="font/woff2" crossorigin />\n` : ''
      return clean.replace('</head>', `${pre}    ${head(p)}\n  </head>`)
    },
    closeBundle() {
      const dist = resolve(__dirname, 'dist')
      // the words are already in the HTML: the styles and the typeface come first, the script after them
      for (const file of new Set(pages.map((p) => p.file))) {
        const f = resolve(dist, file)
        writeFileSync(f, readFileSync(f, 'utf8').replace(/<(script type="module"|link rel="modulepreload") crossorigin/g, '<$1 fetchpriority="low" crossorigin'))
      }
      // a page of its own for every address that shares a file, so its preview names it
      for (const p of pages) {
        // a page whose address is its file's own name (/pricing is pricing.html) needs no copy
        const own = p.file === 'index.html' ? '/' : '/' + p.file.replace(/\.html$/, '')
        if (p.path === own) continue
        const html = readFileSync(resolve(dist, p.file), 'utf8').replace(/<!--seo-->[\s\S]*?<!--\/seo-->/, head(p))
        // compare/plausible.html, not compare/plausible/index.html: Pages serves it at the exact
        // address, with no redirect to a trailing slash, so it matches the canonical
        mkdirSync(resolve(dist, '.' + p.path, '..'), { recursive: true })
        writeFileSync(resolve(dist, '.' + p.path + '.html'), html)
      }
      const today = new Date().toISOString().slice(0, 10)
      writeFileSync(
        resolve(dist, 'sitemap.xml'),
        `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${pages.map((p) => `  <url><loc>${SITE}${p.path}</loc><lastmod>${today}</lastmod><priority>${p.priority}</priority></url>`).join('\n')}\n${(docsPages as string[]).filter((u) => !HELD_DOCS(u)).map((u) => `  <url><loc>${u}</loc><lastmod>${today}</lastmod><priority>0.6</priority></url>`).join('\n')}\n</urlset>\n`,
      )
      writeFileSync(resolve(dist, 'robots.txt'), `User-agent: *\nAllow: /\n\nSitemap: ${SITE}/sitemap.xml\nSitemap: https://docs.clearlook.dev/sitemap.xml\n`)
      writeFileSync(
        resolve(dist, 'site.webmanifest'),
        JSON.stringify(
          {
            name: 'Clearlook',
            short_name: 'Clearlook',
            start_url: 'https://app.clearlook.dev/',
            display: 'standalone',
            background_color: '#ffffff',
            theme_color: '#ffffff',
            icons: [
              { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png' },
              { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png' },
            ],
          },
          null,
          2,
        ),
      )
    },
  }
}

// clearlook.dev: the homepage and the legal pages, static, built from the app's own components.
// Cloudflare Pages serves dist/; public/_redirects maps /privacy, /terms and /legal/* to legal.html.
export default defineConfig({
  plugins: [
    seo(),
    react(),
    tailwindcss(),
    // the same routes as public/_redirects, so the local site matches clearlook.dev
    {
      name: 'site-routes',
      configureServer(server) {
        server.middlewares.use((req, _res, next) => {
          const path = (req.url ?? '').split('?')[0].replace(/\/+$/, '')
          if (path === '/privacy' || path === '/terms' || path.startsWith('/legal/')) req.url = '/legal.html'
          else if (path === '/self-host') req.url = '/selfhost.html'
          else if (path === '/security') req.url = '/security.html'
          else if (path === '/trust') req.url = '/trust.html'
          else if (path === '/about') req.url = '/about.html'
          else if (path === '/check' || path.startsWith('/check/')) req.url = '/check.html'
          else if (path === '/pricing' || path === '/limits') req.url = '/pricing.html'
          else if (path === '/firebase-dynamic-links-shutdown' || path === '/switch/firebase-dynamic-links' || path === '/compare/deep-links' || path === '/link-doctor') req.url = '/links.html'
          else if (path === '/compare' || path.startsWith('/compare/') || path.startsWith('/switch/')) req.url = '/compare.html'
          next()
        })
      },
    },
  ],
  server: { port: 5190, strictPort: true },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rollupOptions: {
      input: {
        index: resolve(__dirname, 'index.html'),
        legal: resolve(__dirname, 'legal.html'),
        selfhost: resolve(__dirname, 'selfhost.html'),
        security: resolve(__dirname, 'security.html'),
        trust: resolve(__dirname, 'trust.html'),
        about: resolve(__dirname, 'about.html'),
        check: resolve(__dirname, 'check.html'),
        pricing: resolve(__dirname, 'pricing.html'),
        compare: resolve(__dirname, 'compare.html'),
        ...(SHOW_LINK_PAGES ? { links: resolve(__dirname, 'links.html') } : {}),
        notfound: resolve(__dirname, '404.html'),
      },
    },
  },
})
