---
title: iOS
nav: iOS
description: Open the right screen in a native iPhone or iPad app from a link, with Swift Package Manager, in about ten minutes.
icon: smartphone
order: 25.4
---

# App links on iOS

## Before you start

Add the app under **Links › App links** in Clearlook, with its bundle ID, Team ID (in your Apple developer account under **Membership**) and App Store ID. Below, swap `go.yourapp.com` for its domain.

## 1. Install

In Xcode, choose **File › Add Package Dependencies** and enter `https://github.com/clearlookhq/clearlook-ios`.

## 2. Trust the domain

Pick your app target, then **Signing & Capabilities › + Capability › Associated Domains**, and add:

```
applinks:go.yourapp.com
```

Clearlook serves the `apple-app-site-association` file for you; there is nothing to upload. Apple's servers fetch it when the app is installed, so delete and reinstall the app after adding the line.

While you build, `applinks:go.yourapp.com?mode=developer` makes the phone fetch the file straight from Clearlook instead of Apple's copy, which can lag by hours. It needs **Settings › Developer › Associated Domains Development** turned on, and only works in builds you run from Xcode.

## 3. Open the screen

```swift
import Clearlook

Clearlook.start(key: "pk_live_...", options: .init(linkDomains: ["go.yourapp.com"]))

ClearlookLinks.shared.getInitialLink { link in if let link { router.go(link.path) } }
let sub = ClearlookLinks.shared.onLink { link in router.go(link.path) } // sub.cancel() to stop
```

iOS hands each link to your app, so pass it on. In SwiftUI, on your root view:

```swift
.onOpenURL { url in ClearlookLinks.shared.handle(url) }
.onContinueUserActivity(NSUserActivityTypeBrowsingWeb) { a in
  if let url = a.webpageURL { ClearlookLinks.shared.handle(url) }
}
```

With a scene delegate, call `handle` from `scene(_:continue:)`, and from `scene(_:willConnectTo:options:)` with `connectionOptions.userActivities`. `handle` returns false for a link that isn't Clearlook's, so your own code can take it.

## 4. Make links

```swift
ClearlookLinks.shared.createLink(LinkParams(domain: "go.yourapp.com", link: "https://yourapp.com/product/42", title: "New shoes")) { url in
  share(url)
}
```

To send it on WhatsApp, open the address `whatsAppShareUrl` gives. WhatsApp opens with the message ready and the person picks the chat. Taps count as WhatsApp in Clearlook and open your app on the same screen.

```swift
if let wa = ClearlookLinks.whatsAppShareUrl(url, message: "These are perfect for you") { UIApplication.shared.open(wa) }
```

## 5. Try it on a phone

Press **Test my setup** and **Make a test link** under **Links › App links**, and scan the code with the iPhone. The page shows **Opened the app** within a few seconds. **Settings › Developer › Universal Links › Diagnostics** on the phone checks any link against the installed app.

Two things iPhones do on purpose: a link typed into Safari's address bar opens the page, not the app; and after someone taps **Open in Safari** on the banner, iOS keeps opening that domain in Safari until they choose **Open** on the banner at the top of a page.

`ClearlookLinks.shared.getInstallResult { r in }` gives `.attributed(link)`, `.organic` or `.unavailable(reason:message:)`. In the Simulator it answers `simulator`, and with one tap installs off it answers `ios_deferral_off`. See [Where an install came from](/deep-links#where-an-install-came-from).

## Coming from Firebase Dynamic Links

| Firebase | Clearlook |
|---|---|
| `DynamicLinks.dynamicLinks().handleUniversalLink(url)` | `ClearlookLinks.shared.handle(url)` |
| `dynamicLink(fromCustomSchemeURL:)` | not needed: links arrive as web addresses |
| `DynamicLinkComponents(link:domainURIPrefix:)` then `shorten` | `createLink(LinkParams(domain:link:...))` |
| `FirebaseDynamicLinksCustomDomains` in `Info.plist` | `linkDomains` in `start`; remove the key |

Firebase Auth email links stay with Firebase: see [Firebase Auth email links](/app-links/auth).
