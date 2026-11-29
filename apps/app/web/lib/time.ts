/* Relative time, said the same way everywhere: seconds, minutes, hours up to a day, then days.
 * "34 hours ago" reads "1 day ago". */

const unit = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`

/** a length of time in words: "40 seconds", "5 minutes", "3 hours", "2 days" */
export function span(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000))
  if (s < 60) return unit(s, 'second')
  const m = Math.round(s / 60)
  if (m < 60) return unit(m, 'minute')
  const h = Math.round(m / 60)
  if (h < 24) return unit(h, 'hour')
  return unit(Math.max(1, Math.floor(s / 86400)), 'day')
}

/** how long ago: "5 minutes ago", "1 day ago"; empty (or the fallback) when there is no time */
export const ago = (iso?: string | null, never = ''): string => (iso ? `${span(Date.now() - Date.parse(iso))} ago` : never)
