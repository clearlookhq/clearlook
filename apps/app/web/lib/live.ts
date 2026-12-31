import { useCallback, useContext, useSyncExternalStore } from 'react'
import { api, ShareContext, type ApiError } from './api'

/* ─────────────────────────────────────────────────────────
 * LIVE: one question, one answer, everywhere
 * The live chip in the top bar and the Web page's "Right now"
 * card read the same `web_live` answer from one shared poll
 * (every 10 s while anything watches), so they always agree.
 * ───────────────────────────────────────────────────────── */

export type LiveRow = { key: string; visitors: number }
export type LiveData = [{ visitors: number }[], LiveRow[], LiveRow[], LiveRow[], { t: string; value: number }[], { visitors: number }[]]
type State = { data: LiveData | null; error: ApiError | null; loading: boolean }

const REFRESH_MS = 10_000
const EMPTY: State = { data: null, error: null, loading: true }
/** no project: nothing is coming, so nothing is loading */
const OFF: State = { data: null, error: null, loading: false }

type Entry = { state: State; subs: Set<() => void>; timer: ReturnType<typeof setInterval> | null; seq: number }
const entries = new Map<string, Entry>()

function entry(path: string) {
  let e = entries.get(path)
  if (!e) entries.set(path, (e = { state: EMPTY, subs: new Set(), timer: null, seq: 0 }))
  return e
}

function run(path: string) {
  const e = entry(path)
  const n = ++e.seq
  api<{ results: LiveData }>(path, { kind: 'web_live' })
    .then((r) => n === e.seq && set(e, { data: r.results, error: null, loading: false }))
    .catch((err: ApiError) => n === e.seq && set(e, { ...e.state, error: err, loading: false }))
}

function set(e: Entry, s: State) {
  e.state = s
  e.subs.forEach((f) => f())
}

function subscribe(path: string, f: () => void) {
  const e = entry(path)
  e.subs.add(f)
  if (!e.timer) {
    run(path)
    e.timer = setInterval(() => run(path), REFRESH_MS)
  }
  return () => {
    e.subs.delete(f)
    if (!e.subs.size && e.timer) (clearInterval(e.timer), (e.timer = null))
  }
}

/** the live answer for a project, shared by every reader; null projectId reads nothing */
export function useLive(projectId: number | null): State {
  const share = useContext(ShareContext)
  const path = projectId ? (share ? `/api/share/${share}/query` : `/api/projects/${projectId}/query`) : null
  // stable per path, so a re-render never drops and restarts the shared poll
  const sub = useCallback((f: () => void) => (path ? subscribe(path, f) : () => {}), [path])
  const get = useCallback(() => (path ? entry(path).state : OFF), [path])
  return useSyncExternalStore(sub, get)
}
