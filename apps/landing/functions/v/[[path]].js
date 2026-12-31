// clearlook.dev/v/{code}: anyone checks a share card here. The app draws the page and the picture
// (internal/sharecards/page.go); this passes the question on and the answer back, and adds nothing.
const APP = 'https://app.clearlook.dev'
const KEEP = ['content-type', 'content-length', 'cache-control', 'x-robots-tag', 'content-security-policy', 'referrer-policy', 'retry-after', 'x-content-type-options', 'cross-origin-resource-policy']

export async function onRequest({ request }) {
  if (request.method !== 'GET' && request.method !== 'HEAD') return new Response('Not here', { status: 405, headers: { allow: 'GET, HEAD' } })
  const url = new URL(request.url)
  if (!/^\/v(\/[A-Za-z0-9-]{1,40}(\.png)?)?\/?$/.test(url.pathname)) return new Response('Not here', { status: 404 })
  const head = request.method === 'HEAD'
  let r
  try {
    r = await fetch(APP + url.pathname.replace(/\/+$/, '') + url.search, {
      method: request.method,
      redirect: 'manual',
      // who is reading decides only whether it counts as an open; no address or cookie goes along
      headers: { 'user-agent': request.headers.get('user-agent') ?? '', accept: request.headers.get('accept') ?? '*/*' },
      signal: AbortSignal.timeout(15000),
    })
  } catch {
    return new Response('This page did not load. Try again in a minute.', { status: 503, headers: { 'retry-after': '30', 'content-type': 'text/plain; charset=utf-8' } })
  }
  const headers = new Headers()
  for (const k of KEEP) if (r.headers.has(k)) headers.set(k, r.headers.get(k))
  const to = r.headers.get('location')
  if (to) headers.set('location', to)
  return new Response(head ? null : r.body, { status: r.status, headers })
}
