---
title: getDynamicLink returns 400
nav: Error: getDynamicLink 400
description: Why FirebaseDynamicLinks getDynamicLink fails with a 400 error on Android, and what to change so links open the right screen again.
icon: unlink
order: 25.93
---

# getDynamicLink returns 400

**What you see.** On Android, `FirebaseDynamicLinks.getInstance().getDynamicLink(intent)` fails, and the log shows an error with code 400. The app opens on its home screen instead of the page the link pointed to.

## Why

`getDynamicLink` asks Google's servers what a link means. Google's FAQ says that from 11 January 2027, when Firebase Dynamic Links shut down, the Android SDK's `getDynamicLink` returns 400. Retrying won't help, and neither will a newer Firebase version: the service it calls is gone.

Before 11 January, a 400 usually meant the link's domain wasn't one of your Dynamic Links domains in the Firebase console, or the link was cut short when it was shared.

## Fix

Replace the call with Clearlook's, which works out the link on your own domain and never calls Google.

```kotlin
// before
Firebase.dynamicLinks.getDynamicLink(intent).addOnSuccessListener { it?.link?.let(::open) }

// after
ClearlookLinks.getInitialLink { link -> link?.let { navigate(it.path) } }
ClearlookLinks.onLink { link -> navigate(link.path) }
```

The whole guide, with the `AndroidManifest.xml` lines: [Android](/app-links/android). Flutter apps calling `getInitialLink`: [Flutter](/app-links/flutter). React Native: [React Native](/app-links/react-native).

Then bring your links over, so the addresses people tap resolve here: [Firebase Dynamic Links 404](/app-links/firebase-dynamic-links-404).

## People on an old version

Phones that never update keep the old code, and keep getting 400. Only an app update fixes them. Links on your own domain still send those people to the right store or web page, so nothing dead-ends.
