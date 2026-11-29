import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { resolve } from 'node:path'

// clearlook.dev: the homepage and the legal pages, static, built from the app's own components.
// Cloudflare Pages serves dist/; public/_redirects maps /privacy, /terms and /legal/* to legal.html.
export default defineConfig({
  plugins: [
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
          else if (path === '/pricing' || path === '/limits') req.url = '/pricing.html'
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
    rollupOptions: { input: { index: resolve(__dirname, 'index.html'), legal: resolve(__dirname, 'legal.html'), selfhost: resolve(__dirname, 'selfhost.html'), security: resolve(__dirname, 'security.html'), trust: resolve(__dirname, 'trust.html'), pricing: resolve(__dirname, 'pricing.html'), compare: resolve(__dirname, 'compare.html') } },
  },
})
