import { createContext, useContext, useEffect, useRef, useState } from 'react'
import type { QuerySpec } from '@platform/query'

export type Project = { id: number; name: string; timezone: string; trackingMode: string; org: string; orgId: number; keyPrefix: string | null; role: 'admin' | 'editor' | 'viewer' }
export type Me = { user: { id: number; email: string; name: string | null; admin: boolean; verified: boolean; hasPassword: boolean; profile?: { describes?: string; interests?: string[] } }; organisations: { id: number; name: string; role: 'owner' | 'admin' | 'member'; enforceSso: boolean }[]; projects: Project[] }

export class ApiError extends Error {
  constructor(public code: string, message: string, public field?: string, public status = 0, public data: Record<string, unknown> = {}) {
    super(message)
  }
}

/** Development only: ?slow=5000 in the address delays every request by that many milliseconds, to
 *  see loading states; the tab remembers it until ?slow=0. Production builds leave this out. */
export function devSlow(): number {
  if (!import.meta.env.DEV) return 0
  try {
    const q = new URLSearchParams(location.search).get('slow')
    if (q !== null) {
      const ms = Math.max(0, Math.min(60_000, Number(q) || 0))
      if (ms) sessionStorage.setItem('dev.slow', String(ms))
      else sessionStorage.removeItem('dev.slow')
    }
    return Number(sessionStorage.getItem('dev.slow')) || 0
  } catch {
    return 0
  }
}

/** fetch that turns "the server is not there" into an ApiError, like every other failure */
async function reach(path: string, init?: RequestInit) {
  const slow = devSlow()
  if (slow) await new Promise((r) => setTimeout(r, slow))
  try {
    return await fetch(path, init)
  } catch {
    throw new ApiError('unreachable', 'Check your connection, then try again.')
  }
}

async function answer<T>(r: Response): Promise<T> {
  const j = await r.json().catch(() => ({
    code: r.status >= 500 ? 'server_down' : 'bad_response',
    message: r.status >= 500 ? 'The server is not answering right now. Try again in a moment.' : 'The server sent an unreadable answer.',
  }))
  if (!r.ok) {
    if (r.status === 401 && j.code === 'signed_out') dispatchEvent(new Event('app:signedout'))
    // an admin of real data whose session has no second step (security PRD 4.1): one screen, app-wide
    if (r.status === 403 && (j.code === 'mfa_required' || j.code === 'mfa_step_up')) dispatchEvent(new CustomEvent('app:secondstep', { detail: j.code }))
    throw new ApiError(j.code ?? 'error', j.message ?? 'Something went wrong.', j.field, r.status, j)
  }
  return j as T
}

export async function api<T>(path: string, body?: unknown): Promise<T> {
  return answer<T>(await reach(path, body === undefined ? undefined : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }))
}

/** DELETE with the same error shape as api(). */
export async function del<T>(path: string): Promise<T> {
  return answer<T>(await reach(path, { method: 'DELETE' }))
}

/** set on a shared link's page (/share/{token}): questions go through the link, read-only */
export const ShareContext = createContext<string | null>(null)
export const useShare = () => useContext(ShareContext)

type QueryState<T> = { data: T | null; error: ApiError | null; loading: boolean; ms?: number }

/** Run a typed question; re-runs when the spec changes, keeps the last answer while loading. */
export function useQuery<T = Record<string, unknown>[][]>(projectId: number | null, spec: QuerySpec | null, refreshMs?: number): QueryState<T> {
  const [state, set] = useState<QueryState<T>>({ data: null, error: null, loading: true })
  const key = JSON.stringify(spec)
  const seq = useRef(0)
  const share = useShare()
  const path = share ? `/api/share/${share}/query` : `/api/projects/${projectId}/query`
  useEffect(() => {
    if (!projectId || !spec) return
    let alive = true
    const run = () => {
      const n = ++seq.current
      set((s) => ({ ...s, loading: true }))
      api<{ results: T; ms: number }>(path, spec)
        .then((r) => alive && n === seq.current && set({ data: r.results, error: null, loading: false, ms: r.ms }))
        .catch((e: ApiError) => alive && n === seq.current && set((s) => ({ ...s, error: e, loading: false })))
    }
    run()
    const t = refreshMs ? setInterval(run, refreshMs) : null
    return () => {
      alive = false
      if (t) clearInterval(t)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, key, refreshMs, path])
  return state
}

/** PATCH with the same error shape as api(). */
export async function patch<T>(path: string, body: unknown): Promise<T> {
  return answer<T>(await reach(path, { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }))
}

/** PUT (replace a whole list) with the same error shape as api(). */
export async function put<T>(path: string, body: unknown): Promise<T> {
  return answer<T>(await reach(path, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }))
}

/** GET a JSON resource and keep it fresh: reload() after a change. */
export function useResource<T>(path: string | null) {
  const [state, set] = useState<{ data: T | null; error: ApiError | null; loading: boolean }>({ data: null, error: null, loading: true })
  const [rev, setRev] = useState(0)
  useEffect(() => {
    if (!path) return
    let alive = true
    set((s) => ({ ...s, loading: true }))
    api<T>(path)
      .then((d) => alive && set({ data: d, error: null, loading: false }))
      .catch((e: ApiError) => alive && set((s) => ({ ...s, error: e, loading: false })))
    return () => {
      alive = false
    }
  }, [path, rev])
  return { ...state, reload: () => setRev((v) => v + 1) }
}
