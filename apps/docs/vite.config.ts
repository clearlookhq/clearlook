import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { resolve } from 'node:path'

// one small script for the docs: the kit's dot illustrations on the cards (src/art.tsx)
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: 'dist',
    emptyOutDir: false,
    minify: true,
    lib: { entry: resolve(__dirname, 'src/art.tsx'), formats: ['es'], fileName: () => 'art.js' },
    rollupOptions: { output: { chunkFileNames: 'art/[name]-[hash].js' } },
  },
  define: { 'process.env.NODE_ENV': '"production"' },
})
