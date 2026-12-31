## 0.0.3

- Switching from Firebase or Branch: `package:clearlook/firebase.dart` keeps the Firebase Dynamic Links names (`FirebaseDynamicLinks`, `PendingDynamicLinkData`, `DynamicLinkParameters`, `buildShortLink`), and `branchSession()` and `getLatestReferringParams()` keep Branch's.
- Invites: `setUserId`, `createInviteLink` and `qualifyReferral`.
- `getInstallResult()` says whether this install came from a link; `whatsAppShareUrl` makes a WhatsApp share link; `assistantOpen` tells you when an AI assistant opened the app.

- `ClearlookLinks.instance`: `getInitialLink()`, the `onLink` stream and `createLink()`, named as in Firebase Dynamic Links. iPhone links come through `app_links` (new dependency); Android stays native. Firebase Auth links (`/__/auth/`) are left alone.
- `ClearlookOptions(iosDeferral: true)`: opt in, the first launch reads the link copied on its iPhone page once (iOS may ask to allow the paste).
- Android: the install referrer is checked by the server before the link opens; a reused click still opens, counted once.
- App links: `Clearlook.onLink` hands you each Clearlook link that opens the app, with its path, tags and whether the app was just installed from it. On Android the first launch after an install from Google Play gets the link too (install referrer). New option `linkDomains`.

## 0.0.2

- First release published from GitHub Actions. Drops an unneeded import.

## 0.0.1

- First release: events, screens, crashes, freezes and contact taps on Android and iOS.
