---
title: getInitialLink null after update
nav: Error: getInitialLink null
description: Why getInitialLink returns null after an app update or after Firebase Dynamic Links shut down, and the four things to check.
icon: unlink
order: 25.95
---

# getInitialLink null after update

**What you see.** The app opens from a link, but `getInitialLink()` gives `null`, so people land on the home screen instead of the page they tapped.

## Why, and the fix

Check these in order. The first one that matches is almost always the cause.

| # | Check | Why it gives null | Fix |
|---|---|---|---|
| 1 | Is the app still calling `FirebaseDynamicLinks.instance.getInitialLink()`? | Since 11 January 2027 Google can't look the link up, so there's nothing to give back | Call `ClearlookLinks.instance.getInitialLink()` instead: [Flutter](/app-links/flutter), [React Native](/app-links/react-native) |
| 2 | Is Flutter's own deep linking still on? | Flutter's router takes the link before your code sees it | Set `flutter_deeplinking_enabled` to `false` in `AndroidManifest.xml` and `FlutterDeepLinkingEnabled` to `false` in `Info.plist` |
| 3 | Is the new domain in the app? | The phone opened the link in the browser, not the app, so the app got nothing | Android: an `intent-filter` with `android:autoVerify="true"` for the domain. iPhone: `applinks:go.yourapp.com` under Associated Domains. Run **Test my setup** to see which one is missing |
| 4 | Was this the first open after installing from the link? | Google Play's install referrer can take a moment | `getInitialLink()` waits up to six seconds for it. On iPhone the first open after install only carries the link with **iPhone installs, one tap** turned on, and it's off by default |

## iPhone only

If the app was installed before you added the Associated Domains line, iOS may not have read it yet. Delete the app and install the new build. If someone once chose **Open in Safari** from a long press, iOS remembers: long press the link and choose **Open in** your app.

## Check it

Add `?d=1` to the link to see where each phone is sent. If it says the app should open and `getInitialLink()` is still null, log `ClearlookLinks.instance.onLink` too: a link that arrives while the app is already running comes there, not to `getInitialLink()`.
