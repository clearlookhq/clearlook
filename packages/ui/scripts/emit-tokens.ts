// Writes src/styles/tokens.css from the default theme.
// Run after changing src/theme/generate.ts: npm run tokens
import { writeFileSync } from 'node:fs'
import { themeCSS, DEFAULT_THEME } from '../src/theme/generate.ts'

writeFileSync(new URL('../src/styles/tokens.css', import.meta.url), themeCSS(DEFAULT_THEME))
console.log('wrote src/styles/tokens.css')
