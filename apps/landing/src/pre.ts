/* ─────────────────────────────────────────────────────────
 * THE COPY ON SCREEN. scripts/prerender.mjs writes the finished page into the HTML, and it shows
 * at once, long before React is ready. Read once, before React replaces the copy:
 *   shown   the visitor is already reading the copy, so the opening words must not play again
 *   moved   they have also scrolled, so the sections they are on must not fade in again
 * ───────────────────────────────────────────────────────── */
const root = typeof document === 'undefined' ? null : document.getElementById('root')

export const shown = !!root?.childElementCount && getComputedStyle(root).visibility === 'visible'
export const moved = shown && scrollY > 40
export const phone = typeof matchMedia === 'function' && matchMedia('(max-width: 767px)').matches

/** a section's entrance, or none when the visitor is already reading it */
export const enter = <T extends object>(from: T): T | false => (moved ? false : from)
