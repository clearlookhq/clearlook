# Tracking script versions

The tracking script runs on other people's websites, so a tag that worked once must keep working.

## Two ways to add it

| Tag | Address | Updates | Pin with a hash? |
| --- | --- | --- | --- |
| Latest (the default in Connect your site) | `/s/latest/w.js` | By itself, within an hour of a release | No: the file changes, so a hash would break |
| Pinned (Copy with integrity check) | `/s/<version>/w.js` with `integrity="sha384-…"` and `crossorigin="anonymous"` | Never: you swap the tag to update | Yes: the browser refuses the file if one byte differs |

Both load the same replay file for their version (`/s/<version>/r.js`), always with its hash.

## What never changes

- A file under a version that has shipped never changes. The build refuses (`packages/sdk-web/scripts/published.mjs`), and a change needs a new version number.
- Every shipped version stays served. `internal/scripts/published/` holds each version's files and `published.json` their hashes. The server refuses to start if any is missing or differs, and CI fails the build the same way.

## Caching

| File | Cache |
| --- | --- |
| `w.js` at any address | 1 hour, so a fix or the off switch reaches every visitor within the hour |
| Files a script loads with a hash (`r.js`) and `integrity.json` for a version | 1 year, immutable |

## Retiring a version

- An older version keeps working for at least **12 months** after a newer one ships.
- Before a version is retired, its sites see a notice in Connect your site for **90 days**, and their owners get an email (Settings, Server, Script versions lists them).
- A version with a security problem: turn the script off (Settings, Server, Incident switches) while the fix ships. It reaches every version, as an empty script within the hour, and versions from 0.2.0 also stop at once when the server says so. Then email the owners on that version and point them at the latest tag.

## Seeing who runs what

Every event records the script version that sent it. Connect your site says "Your site uses script 0.1.0" when a newer version is out, and Settings, Server, Script versions lists every site on an older version with its owners.
