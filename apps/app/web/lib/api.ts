import { createContext, useContext, useEffect, useRef, useState } from 'react'
import type { QuerySpec } from '@platform/query'

export type Project = { id: number; name: string; timezone: string; trackingMode: string; org: string; orgId: number; keyPrefix: string | null; role: 'admin' | 'editor' | 'viewer'; new?: boolean; cards?: boolean }
export type Me = {
  user: { id: number; email: string; name: string | null; admin: boolean; verified: boolean; hasPassword: boolean; profile?: { describes?: string; interests?: string[] } }
  organisations: { id: number; name: string; role: 'owner' | 'admin' | 'member'; enforceSso: boolean }[]
  projects: Project[]
}

export class ApiError extends Error {
  constructor(
    public code: string,
    message: string,
    public field?: string,
    public status = 0,
    public data: Record<string, unknown> = {},
  ) {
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

/** POST files as a form ("file" each), with the same error shape as api(). */
export async function upload<T>(path: string, files: File[]): Promise<T> {
  const form = new FormData()
  for (const f of files) form.append('file', f, f.name)
  return answer<T>(await reach(path, { method: 'POST', body: form }))
}

/** DELETE with the same error shape as api(). */
export async function del<T>(path: string): Promise<T> {
  return answer<T>(await reach(path, { method: 'DELETE' }))
}

/** set on a shared link's page (/share/{token}): questions go through the link, read-only */
export const ShareContext = createContext<string | null>(null)
export const useShare = () => useContext(ShareContext)

type QueryState<T> = { data: T | null; error: ApiError | null; loading: boolean; ms?: number }

/* ── batched questions ──
 * A page like Web asks ~40 questions as it opens. Sent one by one, the browser runs 6 at a time
 * and the rest wait their turn, each paying a round trip. Questions asked within the same few
 * milliseconds go together to /query/batch instead; each still settles on its own answer. A
 * server without the batch route (older self-hosted) gets them one by one, and is remembered. */
type Waiting = { spec: unknown; ok: (v: unknown) => void; no: (e: unknown) => void }
const queued = new Map<string, Waiting[]>()
let noBatch = false

function flush(path: string) {
  const list = queued.get(path) ?? []
  queued.delete(path)
  const one = (w: Waiting) => api(path, w.spec).then(w.ok, w.no)
  if (list.length === 1 || noBatch) return list.forEach(one)
  for (let i = 0; i < list.length; i += 40) {
    const part = list.slice(i, i + 40)
    reach(path + '/batch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ queries: part.map((w) => w.spec) }) })
      .then(async (r) => {
        if (r.status === 404 || r.status === 405 || r.status === 501) {
          noBatch = true
          return part.forEach(one)
        }
        const j = await answer<{ answers: { status: number; body: Record<string, unknown> }[] }>(r)
        part.forEach((w, k) => {
          const a = j.answers[k]
          if (a && a.status < 400) w.ok(a.body)
          else w.no(new ApiError(String(a?.body?.code ?? 'error'), String(a?.body?.message ?? 'Something went wrong.'), a?.body?.field as string | undefined, a?.status ?? 0, a?.body ?? {}))
        })
      })
      .catch((e) => part.forEach((w) => w.no(e)))
  }
}

/** POST a question to a project's /query, sharing one request with any asked in the same moment */
export function askQuery<T>(path: string, spec: unknown): Promise<T> {
  if (!/^\/api\/projects\/\d+\/query$/.test(path)) return api<T>(path, spec)
  return new Promise<T>((ok, no) => {
    let list = queued.get(path)
    if (!list) {
      queued.set(path, (list = []))
      setTimeout(() => flush(path), 8)
    }
    list.push({ spec, ok: ok as (v: unknown) => void, no })
  })
}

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
      askQuery<{ results: T; ms: number }>(path, spec)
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
