import { useEffect, useState } from 'react'

/** Tiny URL router: everything that matters lives in the URL, so any view is a shareable link (PRD 9.3). */
export function useLocation() {
  const [loc, setLoc] = useState(() => ({ path: location.pathname, search: location.search }))
  useEffect(() => {
    const on = () => setLoc({ path: location.pathname, search: location.search })
    addEventListener('popstate', on)
    addEventListener('app:navigate', on)
    return () => {
      removeEventListener('popstate', on)
      removeEventListener('app:navigate', on)
    }
  }, [])
  return loc
}

export function navigate(to: string, replace = false) {
  if (to === location.pathname + location.search) return
  history[replace ? 'replaceState' : 'pushState'](null, '', to)
  dispatchEvent(new Event('app:navigate'))
}

export function setParams(patch: Record<string, string | null>) {
  const q = new URLSearchParams(location.search)
  for (const [k, v] of Object.entries(patch)) v === null ? q.delete(k) : q.set(k, v)
  const s = q.toString()
  navigate(location.pathname + (s ? `?${s}` : ''), true)
}
