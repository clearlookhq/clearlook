---
title: Capacitor and Ionic
nav: Capacitor
description: Open the right screen in a Capacitor or Ionic app from a link, in about ten minutes. Replaces Firebase Dynamic Links in Capacitor apps.
icon: smartphone
order: 25.35
---

# App links in Capacitor and Ionic

## Before you start

Add the app under **Links › App links** in Clearlook. Below, swap `go.yourapp.com` for its domain. Capacitor 6 or 7.

## 1. Install

```
npm install @clearlookhq/capacitor
npx cap sync
```

It works with CocoaPods and with Swift Package Manager. It needs nothing else, not even `@capacitor/app`.

## 2. Tell Android and iPhone about the domain

On Android, add this inside the main activity in `android/app/src/main/AndroidManifest.xml`, next to its other intent filters:

```xml
<intent-filter android:autoVerify="true">
  <action android:name="android.intent.action.VIEW" />
  <category android:name="android.intent.category.DEFAULT" />
  <category android:name="android.intent.category.BROWSABLE" />
  <data android:scheme="https" android:host="go.yourapp.com" />
</intent-filter>
```

`android:autoVerify="true"` makes Android open the app straight away, without asking which app to use. Clearlook serves the `assetlinks.json` file Android checks. Capacitor's template already has `launchMode="singleTask"`, so a link that arrives while the app runs reaches Clearlook too.

On iPhone, open `ios/App/App.xcworkspace` (or `App.xcodeproj` with Swift Package Manager), pick the **App** target, then **Signing & Capabilities › + Capability › Associated Domains**, and add `applinks:go.yourapp.com`. Capacitor's `AppDelegate` already passes links on, so there is no code to add there.

## 3. Open the screen

```ts
import { Clearlook, ClearlookLinks } from '@clearlookhq/capacitor'

Clearlook.init('pk_live_...', { linkDomains: ['go.yourapp.com'] })

const first = await ClearlookLinks.getInitialLink()
if (first) router.push(first.path)
const stop = ClearlookLinks.onLink((link) => router.push(link.path))
```

Call `init` once, as the app starts. Use your own router: `router.push` in Vue and Angular, `navigate` in React Router. If you also listen to `appUrlOpen` from `@capacitor/app`, skip your Clearlook domain there, so a link isn't handled twice.

Capacitor draws every screen in one web view, so call `Clearlook.screen(name)` from your router when you want screens in analytics.

## 4. Make links

```ts
import { Share } from '@capacitor/share'

const url = await ClearlookLinks.createLink({
  domain: 'go.yourapp.com',
  link: 'https://yourapp.com/product/42',
  title: 'New shoes',
  utm: { source: 'app', medium: 'share' },
})
await Share.share({ url })
```

`@capacitor/share` is only an example. Any way of sharing text works. When the server can't be reached, `createLink` gives the long form of the link, which opens the same screen.

To send it on WhatsApp, open the address `ClearlookLinks.whatsAppShareUrl(url, 'These are perfect for you')` gives. WhatsApp opens with the message ready and the person picks the chat.

## 5. Invites

```ts
Clearlook.setUserId(user.id) // after log in: your app's own id, never an email
const invite = await ClearlookLinks.createInviteLink({ domain: 'go.yourapp.com', link: 'https://yourapp.com/invite' })
if (invite) await Share.share({ url: invite })

// on the invitee's phone, when they do the thing you reward
ClearlookLinks.qualifyReferral('signup')
```

The same person and page always get the same invite link. See [Referrals](/app-links/referrals).

## 6. Try it on a phone

Install the build, press **Test my setup** and **Make a test link** under **Links › App links**, and scan the code with each phone. The page shows **Opened the app** within a few seconds.

`await ClearlookLinks.getInstallResult()` gives `{ status: 'attributed', link }`, `{ status: 'organic' }` or `{ status: 'unavailable', reason, message }`. On an emulator or the Simulator the reason is `simulator`. In a browser (`ionic serve`) it is `web`: app links work only in the Android and iOS builds. See [Where an install came from](/deep-links#where-an-install-came-from).

iPhone installs from a link are off by default. To turn them on, pass `iosDeferral: true` to `Clearlook.init` and read [iPhone installs, one tap](/deep-links#iphone-installs-one-tap-opt-in).

## Coming from Firebase Dynamic Links or Branch

| Before | Clearlook |
|---|---|
| The Firebase plugin's initial link | `ClearlookLinks.getInitialLink()` |
| The Firebase plugin's link listener | `ClearlookLinks.onLink(fn)` (returns stop) |
| `link.url` | `link.url`, or `link.path` |
| `buildShortLink({ link, domainUriPrefix, android, ios, social })` | `ClearlookLinks.buildShortLink(` the same object `)`, or `ClearlookLinks.createLink({ link, domain, androidPackage, iosBundleId, title, ... })` |
| `BranchDeepLinks.addListener('init', (e) => use(e.referringParams))` | `ClearlookLinks.branchSubscribe((s) => use(s.params))`: `params` has Branch's keys |

Remove the old plugin and run `npx cap sync`. Leave Firebase Auth as it is: see [Firebase Auth email links](/app-links/auth).
