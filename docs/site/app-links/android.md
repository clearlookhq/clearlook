---
title: Android
nav: Android
description: Open the right screen in a native Android app from a link, including after install from Google Play, in about ten minutes.
icon: smartphone
order: 25.5
---

# App links on Android

## Before you start

Add the app under **Links › App links** in Clearlook, with its package name and SHA-256 signing fingerprint. If Google Play signs your app, use the fingerprint from **Play Console › Test and release › App integrity › App signing**, not your upload key's. Below, swap `go.yourapp.com` for its domain.

## 1. Install

In your app's `build.gradle.kts`:

```kotlin
dependencies { implementation("dev.clearlook:android:0.0.3") }
```

## 2. Trust the domain

In `AndroidManifest.xml`, inside your main activity:

```xml
<intent-filter android:autoVerify="true">
  <action android:name="android.intent.action.VIEW" />
  <category android:name="android.intent.category.DEFAULT" />
  <category android:name="android.intent.category.BROWSABLE" />
  <data android:scheme="https" android:host="go.yourapp.com" />
</intent-filter>
```

Clearlook serves `assetlinks.json` for you. Android checks it when the app is installed.

## 3. Open the screen

```kotlin
Clearlook.init(this, "pk_live_...", ClearlookOptions(linkDomains = listOf("go.yourapp.com")))

ClearlookLinks.getInitialLink { link -> link?.let { navigate(it.path) } }
val sub = ClearlookLinks.onLink { link -> navigate(link.path) } // sub.remove() to stop
```

If the activity uses `singleTop` or `singleTask`, also call `Clearlook.handleIntent(intent)` in `onNewIntent`. The SDK reads Google Play's install referrer on the first launch, so the screen opens after an install with nothing else to add.

## 4. Make links

```kotlin
ClearlookLinks.createLink(LinkParams("go.yourapp.com", "https://yourapp.com/product/42", title = "New shoes")) { url ->
  share(url)
}
```

To send it on WhatsApp, open the address `whatsAppShareUrl` gives. WhatsApp opens with the message ready and the person picks the chat. Taps count as WhatsApp in Clearlook and open your app on the same screen.

```kotlin
startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(ClearlookLinks.whatsAppShareUrl(url, "These are perfect for you"))))
```

## 5. Try it on a phone

Install a build signed with the key you entered, then:

```
adb shell pm verify-app-links --re-verify com.yourapp
adb shell pm get-app-links com.yourapp
```

`verified` next to `go.yourapp.com` means Android trusts it. Then press **Test my setup** and **Make a test link** under **Links › App links**, and scan the code: the page shows **Opened the app**.

To check the install path, uninstall the app, tap the link, and install from Play. Play only passes the referrer for apps installed from Play, so for a sideloaded build `getInitialLink` reports no link and the event carries `$link_referrer` = `deferred_unavailable`.

`ClearlookLinks.getInstallResult { r -> }` gives `Attributed(link)`, `Organic` or `Unavailable(reason, message)`. On an emulator without Google Play it answers `Unavailable` with reason `simulator`; for a sideloaded build, `not_play_install`. See [Where an install came from](/deep-links#where-an-install-came-from).

## Coming from Firebase Dynamic Links

| Firebase | Clearlook |
|---|---|
| `Firebase.dynamicLinks.getDynamicLink(intent)` | `ClearlookLinks.getInitialLink { }` and `onLink { }` |
| `PendingDynamicLinkData.link` | `ClearlookLink.url`, or `.path` |
| `dynamicLink { link; domainUriPrefix; androidParameters { } }` | `LinkParams(domain, link, androidPackage = ..., ...)` |
| `shortLinkAsync { }` | `ClearlookLinks.createLink(params) { url -> }` |

Firebase Auth email links stay with Firebase: see [Firebase Auth email links](/app-links/auth).
