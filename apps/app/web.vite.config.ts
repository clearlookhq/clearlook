import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// npm run dev: the UI on localhost:5180, everything else on the Go binary (localhost:8100).
// npm run dev:node (LEGACY_NODE=1): the old Node server for the parts it served, until it is removed.
const go = 'http://localhost:8100'
const legacy = process.env.LEGACY_NODE === '1'

export default defineConfig({
  root: 'web',
  plugins: [react(), tailwindcss()],
  server: {
    port: 5180,
    strictPort: true,
    proxy: legacy
      ? {
          '^/api/projects/\\d+/(monitors|channels|alerts|status-pages|issues|errors|sourcemaps|links|link-domains)': go,
          '^/(hb|a|status|l|_pl)/': go,
          '^/api/\\d+/(envelope|store)/': go,
          '/api': 'http://localhost:8000',
          '/v1': 'http://localhost:8000',
          '^/s/': 'http://localhost:8000',
        }
      : // /s/{version}/w.js and r.js (the SDK and the recorder) come from web/public in dev; the built server embeds them
        { '/manifest.webmanifest': go, '/api': go, '/v1': go, '^/(hb|a|status|l|_pl|skills)/': go, '^/(SKILL\.md|llms\.txt|mcp)(\\?|$)': go, '^/oauth/(authorize|token|register|revoke|device_authorization|google/callback)': go, '^/downloads/': go, '^/\.well-known/': go },
  },
  // pages.json lists each page's files, so the server can ask for the right ones early (internal/server/first.go)
  build: {
    outDir: '../../../web/dist',
    emptyOutDir: true,
    manifest: 'pages.json',
    rolldownOptions: {
      output: {
        chunkFileNames: (c) => (c.name.startsWith('shared') ? 'assets/shared-[hash].js' : 'assets/[name]-[hash].js'),
        // a few files, not sixty: the libraries (the same from one release to the next), the app's
        // frame, then what several pages share, kept apart by which pages use it
        codeSplitting: {
          groups: [
            { name: 'libs', test: /node_modules[\\/](react|react-dom|scheduler|motion|motion-dom|motion-utils|framer-motion)[\\/]/, priority: 3 },
            { name: 'frame', tags: ['$initial'], priority: 2 },
            { name: 'icons', test: /node_modules[\\/]lucide-react[\\/]/, priority: 2 },
            { name: 'shared', test: /^(?!.*[\\/]web[\\/]pages[\\/])/, minShareCount: 2, entriesAware: true, priority: 1 },
          ],
        },
      },
    },
  },
})
