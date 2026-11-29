import { useEffect, useState } from 'react'
import { formatHex, parse } from 'culori'

/** Is the page in dark mode right now (manual switch or system)? */
function isDark() {
  const t = document.documentElement.getAttribute('data-theme')
  return t ? t === 'dark' : matchMedia('(prefers-color-scheme: dark)').matches
}

/**
 * Our colours live as OKLCH tokens; a canvas wants plain hex.
 * Resolves `--name` tokens to hex and re-resolves when the theme changes.
 */
export function useTokens<K extends string>(names: readonly K[]): { colors: Record<K, string>; mode: 'light' | 'dark' } {
  const read = () => {
    const css = getComputedStyle(document.documentElement)
    const colors = {} as Record<K, string>
    for (const n of names) {
      const raw = css.getPropertyValue(`--${n}`).trim()
      colors[n] = formatHex(parse(raw) ?? 'gray') ?? '#888888'
    }
    return { colors, mode: isDark() ? ('dark' as const) : ('light' as const) }
  }
  const [state, set] = useState(read)
  useEffect(() => {
    const update = () => requestAnimationFrame(() => set(read()))
    const mo = new MutationObserver(update)
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
    const mq = matchMedia('(prefers-color-scheme: dark)')
    mq.addEventListener('change', update)
    // the live theme style tag can change too (generator)
    const tag = document.getElementById('theme-live')
    if (tag) mo.observe(tag, { childList: true, characterData: true, subtree: true })
    return () => {
      mo.disconnect()
      mq.removeEventListener('change', update)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  return state
}
