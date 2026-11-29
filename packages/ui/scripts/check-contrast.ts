import { wcagContrast, formatHex } from 'culori'
import { scales, semantic, DEFAULT_THEME } from '../src/theme/generate.ts'
for (const mode of ['light','dark'] as const) {
  const s = scales(DEFAULT_THEME, mode); const m = semantic(DEFAULT_THEME, mode, s) as any
  console.log('\n==', mode)
  for (const k of ['canvas','panel','surface','fg-1','fg-2','fg-3','fg-4','accent','accent-text','commit-text','forecast-text','link','danger-text','inverse','inverse-fg','inverse-fg-2','inverse-accent']) console.log(k.padEnd(14), formatHex(m[k]))
  const bg = m.panel
  for (const k of ['fg-1','fg-2','fg-3','fg-4','accent-text','commit-text','forecast-text','positive-text','link','danger-text']) console.log('contrast', k.padEnd(14), wcagContrast(m[k], bg).toFixed(2), 'on surface', wcagContrast(m[k], m.surface).toFixed(2))
  console.log('inverse-fg', wcagContrast(m['inverse-fg'], m.inverse).toFixed(2), 'inverse-fg-2', wcagContrast(m['inverse-fg-2'], m.inverse).toFixed(2), 'inverse-accent', wcagContrast(m['inverse-accent'], m.inverse).toFixed(2))
  console.log('white on accent', wcagContrast('#fff', m.accent).toFixed(2), 'on commit', wcagContrast('#fff', m.commit).toFixed(2), 'orange solid', formatHex(m.forecast))
}
