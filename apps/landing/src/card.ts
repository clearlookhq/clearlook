/* Someone who came from a share card's page keeps its code on the way to sign-up, so the card is
 * counted. The code says which card, never who; it lives in this tab and goes with it. */
function keepCard() {
  const q = new URLSearchParams(location.search)
  const code = q.get('utm_source') === 'share_card' ? q.get('utm_content') : null
  try {
    if (code && /^[A-Z0-9]{9}$/.test(code)) sessionStorage.setItem('card', code)
  } catch {
    /* storage is off: not counted */
  }
  const tag = (e: Event) => {
    const a = (e.target as Element | null)?.closest?.('a')
    if (!a || !/^https:\/\/app\.clearlook\.dev\/signup/.test(a.href)) return
    let card: string | null = null
    try {
      card = sessionStorage.getItem('card')
    } catch {
      return
    }
    if (!card) return
    const u = new URL(a.href)
    u.searchParams.set('card', card)
    a.href = u.href
  }
  addEventListener('click', tag, true)
  addEventListener('auxclick', tag, true)
}

if (typeof document !== 'undefined') keepCard()

export {}
