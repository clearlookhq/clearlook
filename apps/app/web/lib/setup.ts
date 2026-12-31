import { useEffect, useState } from 'react'
import { api } from './api'

/** What a project needs to show its pages: the site, the key its snippet uses, and whether any
 *  event has ever arrived. One fetch per project, shared by every page; while nothing has
 *  arrived it looks again every 5 seconds, so a page flips to data on its own. */
export type Setup = { site_url: string; key: string; currency: string; has_data: boolean; /** an event arrived in the last 7 days */ recent_data?: boolean }

/** the site being connected to Cloudflare, so coming back from there opens the right one */
export const PENDING_KEY = 'cf.pending_project'

const cache = new Map<number, Setup>()
const listeners = new Map<number, Set<(s: Setup) => void>>()
const polling = new Set<number>()

async function load(pid: number) {
  try {
    const s = await api<Setup>(`/api/projects/${pid}/connect`)
    cache.set(pid, s)
    listeners.get(pid)?.forEach((f) => f(s))
  } catch {
    /* keep what we had */
  }
}

function poll(pid: number) {
  if (polling.has(pid)) return
  polling.add(pid)
  const t = setInterval(async () => {
    if (!listeners.get(pid)?.size) return
    if (document.visibilityState !== 'visible') return
    await load(pid)
    if (cache.get(pid)?.has_data) (clearInterval(t), polling.delete(pid))
  }, 5000)
}

export function useSetup(pid: number): Setup | null {
  const [s, set] = useState<Setup | null>(cache.get(pid) ?? null)
  useEffect(() => {
    if (!pid) return
    set(cache.get(pid) ?? null)
    let ls = listeners.get(pid)
    if (!ls) listeners.set(pid, (ls = new Set()))
    ls.add(set)
    if (!cache.has(pid)) load(pid)
    if (!cache.get(pid)?.has_data) poll(pid)
    return () => void ls.delete(set)
  }, [pid])
  return s
}

/** after something changes the setup (a site added, the first event), look again now */
export const refreshSetup = (pid: number) => load(pid)
