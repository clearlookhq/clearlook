/* Clearlook on Clearlook (admin spec AD-0): an event about our own funnel, for the internal
 * project. The script is only on our hosted app (the server adds it when PLATFORM_SELF_KEY is set),
 * so on any other install this queues into nothing. No personal data in properties. */
export function selfTrack(event: string, props?: Record<string, string | number | boolean>) {
  try {
    type Queue = { push: (...items: unknown[]) => unknown }
    const w = window as unknown as { clearlookq?: Queue }
    const q: Queue = w.clearlookq ?? (w.clearlookq = [] as unknown[] as Queue)
    q.push(['capture', event, props ?? {}])
  } catch {
    /* never in the way of signing up */
  }
}

/* Ties this browser to its account in our own funnel. The script runs consent-free, so the
 * browser's events (signup_started, pageviews) carry only the server's daily visitor hash, while
 * the server's facts (signup_completed, site_added…) carry "u<id>". One $identify with the
 * account id and no device id is hashed exactly like the script's events (same page, IP and
 * browser, same day), so capture's device links make both one person and the funnel joins up.
 * The id is the same "u<id>" the server sends: no email or name. Once per account per day per tab. */
export function selfIdentify(user: { id: number; admin: boolean }) {
  try {
    if (user.admin) return // the install's owners are left out of our funnel, as on the server
    const key = document.querySelector<HTMLScriptElement>('script[data-key][src*="/w.js"]')?.dataset.key
    if (!key) return
    const day = new Date().toISOString().slice(0, 10)
    const mark = `clearlook_self_${user.id}`
    if (sessionStorage.getItem(mark) === day) return
    sessionStorage.setItem(mark, day)
    const body = JSON.stringify({
      sent_at: new Date().toISOString(),
      events: [
        {
          id: crypto.randomUUID(),
          event: '$identify',
          timestamp: new Date().toISOString(),
          user_id: `u${user.id}`,
          properties: { $current_url: location.href },
        },
      ],
    })
    void fetch(`/v1/b?key=${encodeURIComponent(key)}`, { method: 'POST', body, keepalive: true, credentials: 'omit' }).catch(() => {})
  } catch {
    /* never in the way of the app */
  }
}
