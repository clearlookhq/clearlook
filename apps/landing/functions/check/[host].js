// clearlook.dev/check/{domain}: the same page as /check, with this report's own title and picture for
// link previews, which never run the page's script. Reports of sites we don't know the owner of stay
// out of search (noindex). If the app doesn't answer in time, the plain page is served.
const API = 'https://app.clearlook.dev/api/check/'

export async function onRequestGet({ request, env, params }) {
  const url = new URL(request.url)
  const page = await env.ASSETS.fetch(new Request(new URL('/check', url), { headers: { accept: 'text/html' } }))
  const host = String(params.host).toLowerCase()
  const headers = new Headers(page.headers)
  headers.set('X-Robots-Tag', 'noindex')
  headers.set('Cache-Control', 'public, max-age=0, must-revalidate')
  headers.delete('ETag')
  const plain = new Response(page.body, { status: page.status, headers })
  if (!/^[a-z0-9.-]{3,253}$/.test(host)) return plain
  let v = null
  try {
    const r = await fetch(API + host, { signal: AbortSignal.timeout(2500) })
    if (r.ok) v = await r.json()
  } catch {
    /* the plain page */
  }
  const says = v?.state === 'ok' ? v.says : null
  const at = `${url.origin}/check/${host}`
  const set = (value) => ({ element: (e) => e.setAttribute('content', value) })
  const title = says ? `${host}: ${says}` : `Check ${host} · Clearlook`
  const words = says ? 'See what Google and ChatGPT can read there, and check your own site free.' : 'See what Google and ChatGPT can read on a website, free.'
  let out = new HTMLRewriter()
    .on('title', { element: (e) => e.setInnerContent(title) })
    .on('link[rel="canonical"]', { element: (e) => e.setAttribute('href', at) })
    .on('meta[property="og:title"], meta[name="twitter:title"], meta[property="og:image:alt"]', set(title))
    .on('meta[name="description"], meta[property="og:description"], meta[name="twitter:description"]', set(words))
    .on('meta[property="og:url"]', set(at))
  if (says) out = out.on('meta[property="og:image"], meta[name="twitter:image"]', set(`${API}${host}/card.png?v=${encodeURIComponent(v.report.ran_at)}`))
  return out.transform(plain)
}

// some apps ask for the headers first
export const onRequestHead = onRequestGet
