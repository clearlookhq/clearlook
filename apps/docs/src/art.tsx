// The kit's dot illustrations on docs cards: every element with data-art gets the same DotArt the
// app uses, in our accent, following the page's light or dark theme; it animates when hovered.
import { createRoot } from 'react-dom/client'
import { useEffect, useState } from 'react'
import { DotArt, useArt, type ArtKey } from '@platform/ui/kit/DotArt'

function Art({ k, card }: { k: ArtKey; card: HTMLElement | null }) {
  const ill = useArt(k)
  const [over, setOver] = useState(false)
  useEffect(() => {
    if (!card) return
    const on = () => setOver(true)
    const off = () => setOver(false)
    card.addEventListener('pointerenter', on)
    card.addEventListener('pointerleave', off)
    return () => (card.removeEventListener('pointerenter', on), card.removeEventListener('pointerleave', off))
  }, [card])
  return ill ? <DotArt ill={ill} hover={over} fit={0.95} maxPitch={9} /> : null
}

for (const el of document.querySelectorAll<HTMLElement>('[data-art]')) {
  createRoot(el).render(<Art k={el.dataset.art as ArtKey} card={el.closest<HTMLElement>('.card')} />)
}
