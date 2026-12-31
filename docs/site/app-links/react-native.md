---
title: React Native and Expo
nav: React Native
description: Open the right screen in a React Native or Expo app from a link, in about ten minutes. Replaces @react-native-firebase/dynamic-links.
icon: smartphone
order: 25.3
---

# App links in React Native and Expo

## Before you start

Add the app under **Links › App links** in Clearlook. Below, swap `go.yourapp.com` for its domain.

## 1. Install

```
npx expo install @clearlookhq/react-native
```

Without Expo: `npm install @clearlookhq/react-native`, then `cd ios && pod install`. Expo Go can't load native code, so use a development build (`npx expo run:ios`, `npx expo run:android`).

## 2. Tell Android and iPhone about the domain

With Expo, in `app.json`:

```json
{
  "expo": {
    "ios": { "associatedDomains": ["applinks:go.yourapp.com"] },
    "android": {
      "intentFilters": [{
        "action": "VIEW", "autoVerify": true, "category": ["BROWSABLE", "DEFAULT"],
        "data": [{ "scheme": "https", "host": "go.yourapp.com" }]
      }]
    }
  }
}
```

Then `npx expo prebuild` once. Without Expo, add the intent filter from the [Android guide](/app-links/android) and the Associated Domains line from the [iOS guide](/app-links/ios).

## 3. Open the screen

```ts
import { Clearlook, ClearlookLinks } from '@clearlookhq/react-native'

Clearlook.init('pk_live_...', { linkDomains: ['go.yourapp.com'] })

const first = await ClearlookLinks.getInitialLink()
if (first) navigation.navigate(first.path)
const stop = ClearlookLinks.onLink((link) => navigation.navigate(link.path))
```

It listens to React Native's own `Linking`, so add nothing else. With Expo Router, use `router.push(link.path)`. With React Navigation's `linking` config, leave the Clearlook domain out of `prefixes`, so a link isn't handled twice.

## 4. Make links

```ts
const url = await ClearlookLinks.createLink({
  domain: 'go.yourapp.com',
  link: 'https://yourapp.com/product/42',
  title: 'New shoes',
  utm: { source: 'app', medium: 'share' },
})
await Share.share({ message: url })
```

To send it on WhatsApp, open the address `whatsAppShareUrl` gives. WhatsApp opens with the message ready and the person picks the chat. Taps count as WhatsApp in Clearlook and open your app on the same screen.

```js
Linking.openURL(Clearlook.whatsAppShareUrl(url, 'These are perfect for you'))
```

## 5. Try it on a phone

Install the build, press **Test my setup** and **Make a test link** under **Links › App links**, and scan the code with each phone. The page shows **Opened the app** within a few seconds.

`await ClearlookLinks.getInstallResult()` gives `{ status: 'attributed', link }`, `{ status: 'organic' }` or `{ status: 'unavailable', reason, message }`. On an emulator or the Simulator the reason is `simulator`. See [Where an install came from](/deep-links#where-an-install-came-from).

## Coming from @react-native-firebase/dynamic-links or Branch

`platform links migrate` ([install it](/cli)) makes these changes for you and opens a pull request.

| Firebase | Clearlook |
|---|---|
| `dynamicLinks().getInitialLink()` | `ClearlookLinks.getInitialLink()` |
| `dynamicLinks().onLink(fn)` (returns unsubscribe) | `ClearlookLinks.onLink(fn)` (returns stop) |
| `link.url` | `link.url`, or `link.path` |
| `dynamicLinks().buildShortLink({ link, domainUriPrefix, android, ios, social })` | `ClearlookLinks.buildShortLink(` the same object `)`, or `ClearlookLinks.createLink({ link, domain, androidPackage, iosBundleId, title, ... })` |
| `branch.subscribe(({ error, params }) => …)` | `ClearlookLinks.branchSubscribe(` the same listener `)`: `params` has Branch's keys |

Leave `@react-native-firebase/auth` as it is: see [Firebase Auth email links](/app-links/auth).
