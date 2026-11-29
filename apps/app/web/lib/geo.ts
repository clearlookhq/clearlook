/** Flag emoji from an ISO 3166 alpha-2 code; empty when unknown. */
export function flag(cc: string) {
  if (!/^[A-Z]{2}$/.test(cc)) return ''
  return String.fromCodePoint(...[...cc].map((c) => 0x1f1e6 + c.charCodeAt(0) - 65))
}

const names = typeof Intl !== 'undefined' && 'DisplayNames' in Intl ? new Intl.DisplayNames(['en'], { type: 'region' }) : null
export function countryName(cc: string) {
  try {
    return (cc && names?.of(cc)) || cc
  } catch {
    return cc
  }
}
