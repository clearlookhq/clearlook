import { createRoot } from 'react-dom/client'
import { LegalPage, LEGAL_DOCS } from '../../app/web/pages/Legal'
import { Footer, Nav } from './Home'
import './landing.css'
import './card'

/* clearlook.dev/privacy, /terms and /legal/{doc}: Linear's legal pages in our nav and footer.
 * One wide reading column, a big title, the effective date in mono, then the other documents. */

const seg = location.pathname.replace(/\/+$/, '').split('/').filter(Boolean)
const doc = seg[0] === 'legal' ? (seg[1] ?? 'terms') : (seg[0] ?? 'terms')
const titles: Record<string, string> = { terms: 'Terms', privacy: 'Privacy', dpa: 'Data processing', subprocessors: 'Sub-processors', 'acceptable-use': 'Acceptable use' }
document.title = `${titles[doc] ?? 'Terms'} · Clearlook`
// who runs Clearlook, as the privacy policy and terms name them
const OPERATOR = 'Clearlook'
const ADDRESS = ''
const href = (id: string) => (id === 'privacy' ? '/privacy' : id === 'terms' ? '/terms' : `/legal/${id}`)

function Legal() {
  return (
    <div className="min-h-dvh bg-panel text-fg-1 antialiased">
      <Nav light />
      <main className="mx-auto w-full max-w-[760px] px-5 pt-40 pb-28 sm:px-8 sm:pt-48">
        <LegalPage site doc={doc} info={{ shared: true, operator: OPERATOR, address: ADDRESS, contact: 'hello@clearlook.dev', privacy: 'privacy@clearlook.dev', region: 'Iowa, United States (Google Cloud, us-central1)' }} />
        <nav aria-label="Other policies" className="mt-20 border-t border-[var(--neutral-4)] pt-8">
          <p className="font-mono text-[12px] tracking-[0.06em] text-fg-3 uppercase">Other policies</p>
          <ul className="mt-4 flex flex-wrap gap-x-6 gap-y-2">
            {LEGAL_DOCS.filter((d) => d.id !== doc).map((d) => (
              <li key={d.id}><a href={href(d.id)} className="text-[16px] text-fg-1 underline decoration-[var(--neutral-6)] underline-offset-[3px] hover-fine:decoration-fg-1">{d.label}</a></li>
            ))}
          </ul>
        </nav>
      </main>
      <Footer />
    </div>
  )
}

createRoot(document.getElementById('root')!).render(<Legal />)
