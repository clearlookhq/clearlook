# Clearlook for iOS

Who uses your app, which screens they visit, where it crashes or hangs, and who taps to call or
WhatsApp you, next to your website, in [Clearlook](https://clearlook.dev).

Swift Package Manager: add `https://github.com/clearlookhq/clearlook-ios` (iOS 15+).

```swift
@main struct ShopApp: App {
  init() { Clearlook.start(key: "pk_live_...") }
  var body: some Scene { WindowGroup { ContentView().clearlookScreen("Home") } }
}
Clearlook.track("order_placed", ["value": 5000, "currency": "NGN"])
```

Ships a privacy manifest (no tracking). Full guide, dSYM upload and App Privacy answers:
[docs.clearlook.dev/ios](https://docs.clearlook.dev/ios).

## Privacy

No advertising ID, no device ID and no consent popup needed: a random install id that changes every
day, the day of install kept on the phone for retention, and the sender's address used only for the
country. Emails, phone numbers and card numbers in properties are masked before anything is stored.

MIT licensed.
