// Service worker: alerts arrive as notifications even with the app closed (PRD 28, IN-08), and
// when the server cannot be reached a page load shows the Kit "cannot reach the server" page instead
// of the browser's own error. It caches that one page only; the app always loads from the server.
const OFFLINE = '/offline.html'
// a new name when the page changes, so phones and browsers that kept the old one take the new
const CACHE = 'platform-offline-v2'
// the server is gone: a proxy with nothing behind it (502, 504), or Cloudflare's own 520 to 526 and 530
const DOWN = new Set([502, 504, 520, 521, 522, 523, 524, 525, 526, 530])
self.addEventListener('install', (e) => {
  self.skipWaiting()
  e.waitUntil(caches.open(CACHE).then((c) => c.add(new Request(OFFLINE, { cache: 'reload' }))).catch(() => {}))
})

self.addEventListener('fetch', (e) => {
  if (e.request.mode !== 'navigate') return
  e.respondWith(
    fetch(e.request)
      .then((r) => (DOWN.has(r.status) ? caches.match(OFFLINE).then((o) => o || r) : r))
      .catch(() => caches.match(OFFLINE).then((o) => o || Response.error())),
  )
})
self.addEventListener('activate', (e) =>
  e.waitUntil(
    caches
      .keys()
      .then((ks) => Promise.all(ks.filter((k) => k.startsWith('platform-offline-') && k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  ),
)

self.addEventListener('push', (e) => {
  let m = {}
  try {
    m = e.data ? e.data.json() : {}
  } catch {
    m = { title: e.data ? e.data.text() : 'Alert' }
  }
  e.waitUntil(
    self.registration.showNotification(m.title || 'Alert', {
      body: m.body || '',
      tag: m.tag || undefined, // a newer message about the same thing replaces the older one
      renotify: !!m.tag,
      requireInteraction: !!m.critical, // a critical alert stays until it is dealt with
      icon: '/icon-192.png',
      badge: '/icon-192.png',
      data: { url: m.url || '/', ack: m.ack || '' },
      actions: m.ack ? [{ action: 'ack', title: 'Acknowledge' }] : [],
    }),
  )
})

self.addEventListener('notificationclick', (e) => {
  e.notification.close()
  const { url, ack } = e.notification.data || {}
  const target = e.action === 'ack' && ack ? ack : url || '/'
  e.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
      for (const c of list) {
        if ('focus' in c && new URL(c.url).origin === self.location.origin) {
          c.navigate(target)
          return c.focus()
        }
      }
      return self.clients.openWindow(target)
    }),
  )
})
