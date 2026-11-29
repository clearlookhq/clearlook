import { defineConfig } from 'vite'
import sdk from '../sdk-web/package.json' with { type: 'json' }

// The recorder ships next to the core at /s/{core version}/r.js: a neutral name, version-exact,
// loaded by the core with its SRI hash, only for sampled sessions (SR-02).
export default defineConfig({
  build: {
    outDir: `../../apps/app/web/public/s/${sdk.version}`,
    emptyOutDir: false,
    target: 'es2019',
    lib: { entry: 'src/index.ts', formats: ['iife'], name: 'platformReplayLib', fileName: () => 'r.js' },
    minify: true,
  },
})
