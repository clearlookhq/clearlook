import { createRoot } from 'react-dom/client'
import { Footer, Nav } from './Home'
import './landing.css'
import './card'

/* clearlook.dev's not-found page: Cloudflare Pages serves dist/404.html with a 404 status for any
 * address that has no page, instead of the homepage with a 200 (a "soft 404" to search engines). */

const LINKS = [
  { href: '/', label: 'Home', note: 'What Clearlook does' },
  { href: '/pricing', label: 'Pricing', note: 'Free, with every limit written down' },
  { href: 'https://docs.clearlook.dev', label: 'Docs', note: 'Set up your site or app' },
  { href: 'https://status.clearlook.dev', label: 'Status', note: 'Whether Clearlook is working' },
]

function NotFound() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <p className="font-mono text-[12px] tracking-[0.06em] text-fg-3 uppercase">404</p>
        <h1 className="mt-3 text-[36px] leading-[1.1] font-medium tracking-[-0.03em] text-balance sm:text-[48px]">This page isn't here</h1>
        <p className="mt-4 max-w-[52ch] text-[17px] text-pretty text-fg-2">
          Nothing lives at <span className="font-mono text-[15px] break-all text-fg-1">{location.pathname}</span>. It may have moved, or the link has a typo.
        </p>
        <ul className="mt-10 grid gap-3 sm:grid-cols-2">
          {LINKS.map((l) => (
            <li key={l.href}>
              <a href={l.href} className="press block rounded-[12px] bg-raised px-4 py-3.5 shadow-[inset_0_0_0_1px_var(--neutral-5)] transition-shadow duration-150 hover-fine:shadow-[inset_0_0_0_1px_var(--neutral-7)]">
                <span className="block text-md font-medium text-fg-1">{l.label}</span>
                <span className="block text-sm text-fg-3">{l.note}</span>
              </a>
            </li>
          ))}
        </ul>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<NotFound />)
