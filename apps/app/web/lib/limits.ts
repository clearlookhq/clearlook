import { useEffect, useState } from 'react'

/* What this server allows (GET /v1/limits): the shared free server has caps, a self-hosted one has
 * none. One fetch per page load, shared by every caller. */
export type Limits = { shared: boolean; monitors: number; monitor_minutes: number; sites: number }

let cached: Limits | null = null
let pending: Promise<Limits | null> | null = null

function load() {
  pending ??= fetch('/v1/limits')
    .then((r) => (r.ok ? (r.json() as Promise<Limits>) : null))
    .then((l) => (cached = l))
    .catch(() => null)
  return pending
}

export function useLimits(): Limits | null {
  const [l, set] = useState(cached)
  useEffect(() => {
    if (!cached) load().then(set)
  }, [])
  return l
}

/** how often uptime checks run here, in words: "every minute" or "every 5 minutes" */
export function checkEvery(l: Limits | null) {
  const m = l?.shared ? l.monitor_minutes : 1
  return m > 1 ? `every ${m} minutes` : 'every minute'
}
