import { defineConfig } from 'vite'
import { existsSync, readFileSync } from 'node:fs'
import pkg from './package.json' with { type: 'json' }

// the recorder builds first; its SRI hash is baked into the core so a tampered r.js is refused (SR-02)
const integrity = new URL(`../../apps/app/web/public/s/${pkg.version}/integrity.json`, import.meta.url)
const replaySri = existsSync(integrity) ? (JSON.parse(readFileSync(integrity, 'utf8'))['r.js'] ?? '') : ''
// the flags module (f.js) builds first too, for the same reason
const flagsSri = existsSync(integrity) ? (JSON.parse(readFileSync(integrity, 'utf8'))['f.js'] ?? '') : ''

// One self-contained, version-pinned bundle at /s/{version}/w.js (PRD 8.1, PP-12)
export default defineConfig({
  define: { __VERSION__: JSON.stringify(pkg.version), __REPLAY_SRI__: JSON.stringify(replaySri), __FLAGS_SRI__: JSON.stringify(flagsSri) },
  build: {
    outDir: `../../apps/app/web/public/s/${pkg.version}`,
    emptyOutDir: false,
    target: 'es2019',
    lib: { entry: 'src/index.ts', formats: ['iife'], name: 'clearlookSdk', fileName: () => 'w.js' },
    minify: true,
  },
})
