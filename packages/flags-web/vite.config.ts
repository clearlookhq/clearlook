import { defineConfig } from 'vite'
import sdk from '../sdk-web/package.json' with { type: 'json' }

// The flags module ships next to the core at /s/{core version}/f.js, loaded with its SRI hash only on
// sites whose snippet says data-flags (feature flags PRD, decision on script size)
export default defineConfig({
  build: {
    outDir: `../../apps/app/web/public/s/${sdk.version}`,
    emptyOutDir: false,
    target: 'es2019',
    lib: { entry: 'src/index.ts', formats: ['iife'], name: 'clearlookFlagsLib', fileName: () => 'f.js' },
    minify: true,
  },
})
