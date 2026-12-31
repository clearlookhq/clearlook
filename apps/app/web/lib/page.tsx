import { useEffect, useReducer, type ComponentType } from 'react'
import { Loading } from '../components/Loading'

/* ─────────────────────────────────────────────────────────
 * A PAGE BRINGS ITS OWN CODE. The first visit downloads the frame and the page asked for, and
 * nothing else (one file with everything took seconds to arrive, even to sign up).
 *
 *   first time   the house loader, then the page. It stays loaded after that
 *   ahead        load() on hover, and for every page once the screen is idle (warm), so moving
 *                between pages does not wait
 *   a deploy     an open tab asks for files the new version no longer has: reload once to get them
 * ───────────────────────────────────────────────────────── */

export type Page<P> = ComponentType<P> & { load: () => Promise<void> }

const RELOADED = 'app.reloaded'

export function page<P extends object>(get: () => Promise<ComponentType<P>>, size: 'screen' | 'page' | 'none' = 'page'): Page<P> {
  let C: ComponentType<P> | null = null
  let failed: unknown = null
  let going: Promise<void> | null = null
  const load = () =>
    (going ??= get().then(
      (c) => {
        C = c
        failed = null
      },
      (e) => {
        going = null // asked again next time
        failed = e
      },
    ))
  function Lazy(props: P) {
    const [, again] = useReducer((n: number) => n + 1, 0)
    useEffect(() => {
      if (C) return
      let on = true
      void load().then(() => {
        if (!on) return
        if (C) return again()
        const last = Number(sessionStorage.getItem(RELOADED)) || 0
        if (Date.now() - last > 60_000) {
          sessionStorage.setItem(RELOADED, String(Date.now()))
          location.reload()
        } else again()
      })
      return () => {
        on = false
      }
    }, [])
    if (C) return <C {...props} />
    if (size === 'none') return null // a dialog: nothing shows until it can
    if (failed)
      return (
        <div className={`flex items-center justify-center px-6 text-center text-md text-fg-2 ${size === 'screen' ? 'min-h-dvh' : 'py-24'}`}>
          <p>
            This page did not load. Check your connection, then{' '}
            <button type="button" onClick={() => location.reload()} className="text-fg-1 underline underline-offset-2">
              reload
            </button>
            .
          </p>
        </div>
      )
    return <Loading size={size} />
  }
  return Object.assign(Lazy, { load })
}
