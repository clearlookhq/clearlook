---
title: iOS apps
description: Add Clearlook to an iOS app with Swift Package Manager, read crashes as your own code with dSYMs, and answer Apple's App Privacy questions.
icon: tablet-smartphone
order: 14
---

# iOS apps

One Swift package shows who uses your app, which screens they visit, where it crashes, hangs or runs out of memory, and who taps to call or WhatsApp you. It sits on the same project as your website. No advertising ID, no device ID, no App Tracking Transparency prompt.

It needs iOS 15 or later and has no other dependencies. It adds about 300 KB to your app.

## Install

In Xcode, choose File › Add Package Dependencies and enter:

```
https://github.com/clearlookhq/clearlook-ios
```

Or in `Package.swift`:

```swift
.package(url: "https://github.com/clearlookhq/clearlook-ios", from: "0.0.2")
```

## Start

Call `start` once, as early as you can.

```swift
import Clearlook
import SwiftUI

@main
struct ShopApp: App {
  init() { Clearlook.start(key: "pk_live_...") }

  var body: some Scene {
    WindowGroup { ContentView().clearlookScreen("Home") }
  }
}
```

With UIKit, call it in `application(_:didFinishLaunchingWithOptions:)`. `start` returns at once: everything else happens off the main thread.

If you host Clearlook yourself, pass your server:

```swift
Clearlook.start(key: "pk_live_...", options: .init(host: "https://clearlook.example.com"))
```

## Screens

SwiftUI: add `.clearlookScreen("Name")` to each screen's view. It records a screen when the view appears, and never twice for the same screen in a row.

```swift
NavigationLink("Checkout") { CheckoutView().clearlookScreen("Checkout") }
```

UIKit: view controllers are recorded on their own, named after their class. To pick the name, or to leave one out, adopt `ClearlookScreenNaming`:

```swift
extension CheckoutViewController: ClearlookScreenNaming {
  var clearlookScreenName: String? { "Checkout" }   // nil leaves it out
}
```

Name any other screen with `Clearlook.screen("Checkout")`.

## Your own events

```swift
Clearlook.track("order_placed", ["value": 5000, "currency": "NGN"])
```

Up to 20 properties an event. Names may use letters, numbers and `_ . : -`. Strings are cut at 512 characters.

Also recorded on their own: first open, app opens and closes, app updates, and sessions (a new one after 30 minutes away).

## Contact taps

When someone taps to WhatsApp, call, text, email, Telegram or Messenger you, Clearlook records the channel and the screen. Never the number, the address or the message.

Links opened with `UIApplication.shared.open`, SwiftUI's `Link` or `openURL` are seen on their own. You can also open them through Clearlook:

```swift
Clearlook.open(URL(string: "https://wa.me/2348012345678")!)
```

## Crashes, hangs and memory

Turned on by `start`, nothing else to add:

- Crashes, including Swift runtime errors such as `fatalError` and force unwraps, and uncaught Objective-C exceptions. The report is written when the app crashes and sent on the next launch.
- App hangs: the main thread blocked for 2 seconds or more. Change it with `hangThresholdMs`.
- Out of memory: the system ended the app in the foreground.
- The last 50 breadcrumbs: screens, events and your own `Clearlook.addBreadcrumb("Paid with card")`.

Report a handled error with `Clearlook.captureError(error)`.

## Check it works

Open the app. The App page in Clearlook shows each event as it arrives. Debug builds are kept apart from your real numbers: switch to Debug builds at the top of the App page to see them.

To check crash reports, call this from a button and open the app again:

```swift
Clearlook.testCrash()
```

Run it without the Xcode debugger attached (stop the app in Xcode, then open it from the home screen), because the debugger catches the crash first. It also works in a release build, which is the best check that your dSYMs arrive.

## Read crashes as your code

An iOS crash arrives as memory addresses. Send each build's dSYM and crashes read `CheckoutView.pay() (CheckoutView.swift:42)`.

1. On the App page, open Setup and make an upload token.
2. Save it in your build settings or CI as `CLEARLOOK_UPLOAD_TOKEN`. Never put it in the app.
3. Make sure Release builds create a dSYM: Build Settings › Debug Information Format › DWARF with dSYM File.
4. Add a Run Script build phase to your app target, after the others:

```sh
if [ "$CONFIGURATION" = "Release" ] && [ -n "$CLEARLOOK_UPLOAD_TOKEN" ]; then
  cd "$DWARF_DSYM_FOLDER_PATH"
  zip -qr "$TMPDIR/clearlook-dsym.zip" "$DWARF_DSYM_FILE_NAME"
  curl -sS -H "Authorization: Bearer $CLEARLOOK_UPLOAD_TOKEN" \
    -F kind=dsym -F app="$PRODUCT_BUNDLE_IDENTIFIER" \
    -F version="$MARKETING_VERSION" -F build="$CURRENT_PROJECT_VERSION" \
    -F file=@"$TMPDIR/clearlook-dsym.zip" \
    https://app.clearlook.dev/api/mobile/v1/symbols
fi
```

For a build from Xcode Organizer or CI, send the dSYMs folder of the archive the same way: zip `YourApp.xcarchive/dSYMs/YourApp.app.dSYM` and post it with `kind=dsym`. Frameworks with their own dSYMs can be sent one by one.

Clearlook keeps the newest 20 builds' files. A crash from a build without its dSYM shows which upload is missing.

## Ask your coding agent

The App page has a ready prompt for Claude Code, Cursor and others: it names your key, adds the package and `start`, adds `.clearlookScreen` to your SwiftUI screens and the dSYM build phase, then checks that the first event arrives.

## Apple App Privacy

The package ships its own privacy manifest (`PrivacyInfo.xcprivacy`): no tracking, no tracking domains, and the reasons for the system APIs it uses. Xcode adds it to your app's privacy report.

In App Store Connect, answer the App Privacy questions like this for what Clearlook collects:

| Data type | Collected | Linked to the user | Used for tracking | Purposes |
| --- | --- | --- | --- | --- |
| Usage Data › Product Interaction | Yes | No | No | Analytics |
| Diagnostics › Crash Data | Yes | No | No | Analytics, App Functionality |
| Diagnostics › Performance Data | Yes | No | No | Analytics, App Functionality |
| Diagnostics › Other Diagnostic Data | Yes | No | No | Analytics, App Functionality |

If you call `Clearlook.identify(userId)`, also declare Identifiers › User ID, linked to the user, not used for tracking. Clearlook never reads the advertising identifier (IDFA) or `identifierForVendor`, so no tracking prompt is needed.

## Privacy

- No advertising ID and no device ID. A random install id changes every day.
- Retention is counted from the day of install the phone keeps to itself.
- The address a request comes from gives the country and is then dropped.
- Emails, phone numbers, card numbers and keys in event properties are masked before anything is stored.
- `Clearlook.optOut()` stops all collection and clears what was waiting on the phone. `Clearlook.isOptedOut()` tells your settings screen where it stands.
- For apps that ask for consent: `Clearlook.setConsent(analytics: true, identify: false)`.
- For apps for children, start with `.init(kidsMode: true)`: no Identify user and no breadcrumbs in crash reports.
