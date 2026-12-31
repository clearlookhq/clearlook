# @clearlookhq/capacitor

Clearlook app links for Capacitor and Ionic. Open the right screen from a link, find out which link an install came from, and make short links and invites. It replaces Firebase Dynamic Links. No advertising IDs, no device IDs, and no matching on IP address or browser.

Full guide: [docs.clearlook.dev/app-links/capacitor](https://docs.clearlook.dev/app-links/capacitor)

## Install

```
npm install @clearlookhq/capacitor
npx cap sync
```

Capacitor 6 or 7, Android and iOS (CocoaPods or Swift Package Manager). It needs no other plugin, not even `@capacitor/app`.

## Use

```ts
import { Clearlook, ClearlookLinks } from '@clearlookhq/capacitor'

Clearlook.init('pk_live_...', { linkDomains: ['go.yourapp.com'] })

const first = await ClearlookLinks.getInitialLink()
if (first) router.push(first.path)
const stop = ClearlookLinks.onLink((link) => router.push(link.path))
```

| Call | What it gives |
|---|---|
| `ClearlookLinks.getInitialLink()` | The link that opened the app, or null a few seconds after `init` |
| `ClearlookLinks.onLink(fn)` | Every link while the app runs. Returns the way to stop |
| `ClearlookLinks.getInstallResult()` | `{ status: 'attributed', link }`, `{ status: 'organic' }` or `{ status: 'unavailable', reason, message }` |
| `ClearlookLinks.createLink(params)` | A short link, or the long one when the server can't be reached |
| `ClearlookLinks.createInviteLink(params)` | An invite link for the signed in person (`Clearlook.setUserId` first), or null |
| `ClearlookLinks.qualifyReferral('signup')` | The invitee did the thing you reward |
| `ClearlookLinks.buildShortLink(firebaseParams)` | The same object Firebase took, a short link back |

Every call is safe: it never throws into the app. A problem comes back as null, the long link, or an `unavailable` result whose message says what to fix. In a browser (`ionic serve`) the reason is `web`.

iPhone installs from a link are off by default: pass `iosDeferral: true` to turn them on. Then the first launch reads the link copied on its page, once. Nothing else is used.

## For maintainers

`sync-core.sh` copies the Android SDK, the iOS SDK and React Native's link helpers into this package. Run it after changing `sdk/android`, `sdk/ios` or `sdk/react-native/src/links.ts`. `npm test` builds the JavaScript and runs the browser checks. The Android and iOS parts build only inside a Capacitor app.
