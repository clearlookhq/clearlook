// Service worker: alerts arrive as notifications even with the app closed (PRD 28, IN-08), and
// when the server cannot be reached a page load shows the Kit "cannot reach the server" page instead
// of the browser's own error. It caches that one page only; the app always loads from the server.
const OFFLINE = '/offline.html'
self.addEventListener('install', (e) => {
  self.skipWaiting()
  e.waitUntil(caches.open('platform-offline-v1').then((c) => c.add(OFFLINE)).catch(() => {}))
})

self.addEventListener('fetch', (e) => {
  if (e.request.mode !== 'navigate') return
  e.respondWith(
    fetch(e.request)
      .then((r) => (r.status === 502 || r.status === 504 ? caches.match(OFFLINE).then((o) => o || r) : r)) // a proxy in front with no server behind it
      .catch(() => caches.match(OFFLINE).then((o) => o || Response.error())),
  )
})
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()))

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
