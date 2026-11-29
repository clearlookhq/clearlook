import { useEffect, useState } from 'react'
import { DEFAULT_THEME, themeCSS, type ThemeInput } from './generate'

export type Appearance = 'system' | 'light' | 'dark'

function read<T>(key: string, fallback: T): T {
  try {
    const v = localStorage.getItem(key)
    return v ? (JSON.parse(v) as T) : fallback
  } catch {
    return fallback
  }
}
function write(key: string, v: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(v))
  } catch {
    /* private mode: fine, it just won't remember */
  }
}

/** Live theme: regenerates every token from the three inputs. */
export function useTheme() {
  const [input, setInput] = useState<ThemeInput>(() => read('ds.theme.blue', DEFAULT_THEME))
  const [appearance, setAppearance] = useState<Appearance>(() => read('ds.appearance', 'system'))

  useEffect(() => {
    let el = document.getElementById('theme-live') as HTMLStyleElement | null
    if (!el) {
      el = document.createElement('style')
      el.id = 'theme-live'
      document.head.appendChild(el)
    }
    el.textContent = themeCSS(input)
    write('ds.theme.blue', input)
  }, [input])

  useEffect(() => {
    const root = document.documentElement
    if (appearance === 'system') root.removeAttribute('data-theme')
    else root.setAttribute('data-theme', appearance)
    write('ds.appearance', appearance)
  }, [appearance])

  const [systemDark, setSystemDark] = useState(() => matchMedia('(prefers-color-scheme: dark)').matches)
  useEffect(() => {
    const m = matchMedia('(prefers-color-scheme: dark)')
    const on = () => setSystemDark(m.matches)
    m.addEventListener('change', on)
    return () => m.removeEventListener('change', on)
  }, [])
  const mode: 'light' | 'dark' = appearance === 'system' ? (systemDark ? 'dark' : 'light') : appearance

  return { input, setInput, appearance, setAppearance, mode, reset: () => setInput(DEFAULT_THEME) }
}
