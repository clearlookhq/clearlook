/* The Firebase Dynamic Links pages (Deep Links PRD DL-19): the shutdown status page, the switch page
 * and the deep link comparison. Every fact about Google comes from its own FAQ, read on the dates in
 * CHECKS; re-read it every week (DL-20 watch job) and add a row. Prices come from each vendor's own
 * page, read on PRICES_CHECKED. */

export const SHUTDOWN = '2027-01-11T00:00:00Z'
export const FAQ = 'https://firebase.google.com/support/dynamic-links-faq'

/** what Google's FAQ said each time we read it, newest first */
export const CHECKS = [
  { date: '16 December 2026', said: 'Shutdown on 11 January 2027', note: 'No mention of the old 25 August 2025 date. The docs banner says “shutting down soon”, with no date.' },
  { date: '14 December 2026', said: 'Shutdown on 11 January 2027', note: 'The date moved from 25 August 2025 with no note explaining why.' },
]

/** the status board: what stops, and what Google says happens */
export const PARTS: { name: string; after: string; tone: 'off' | 'kept' }[] = [
  { name: 'Links on page.link', after: 'Answer 404. The name can’t be kept or moved.', tone: 'off' },
  { name: 'Links on your own domain', after: 'Answer 404, unless you point the domain somewhere else first.', tone: 'off' },
  { name: 'Short Links API', after: 'Answers 400 or 403. No new links.', tone: 'off' },
  { name: 'Link Stats API', after: 'Answers 400 or 403. Analytics end.', tone: 'off' },
  { name: 'iOS SDK', after: 'Making a link gives 403, reading one gives 400. The app doesn’t crash.', tone: 'off' },
  { name: 'Android SDK', after: 'getDynamicLink gives 400. The app opens on its home screen.', tone: 'off' },
  { name: 'Link data', after: 'Marked for deletion on 11 January. Export it before then.', tone: 'off' },
  { name: 'Auth email links', after: 'Keep working, but only in app builds with a new Firebase Auth SDK.', tone: 'kept' },
]

export const HISTORY: { when: string; what: string }[] = [
  { when: 'June 2016', what: 'Google launches Dynamic Links' },
  { when: '2018', what: 'goo.gl short links move to it' },
  { when: 'May 2023', what: 'Deprecated: “not for new projects”' },
  { when: 'August 2025', what: 'The first shutdown date passes, links keep working' },
  { when: '11 January 2027', what: 'Shutdown, says the FAQ today' },
]

export const SAVE = {
  can: [
    ['Links on your own domain', 'Point the domain at Clearlook and every printed link keeps its address.'],
    ['Your list of links', 'Export it from Google, import the file here. Paused links stay paused.'],
    ['Your app code', 'Same method names, so the switch is mostly a rename.'],
    ['Your server code', 'Same REST body. Change the address and the key, nothing else.'],
  ],
  cant: [
    ['page.link addresses', 'Google keeps the name. Links get a new address, like yourapp.clearlook.link.'],
    ['Old app builds', 'Phones that never update keep the old SDK. Only an app update fixes them.'],
    ['Click history', 'Google’s analytics end with the service. Save what you need now.'],
  ],
}
