---
title: Android (Kotlin)
description: Add Clearlook to an Android app, read crashes as your own code, and answer Google Play's Data safety form.
icon: smartphone
order: 11
---

# Android (Kotlin)

Building with Flutter? See [Flutter](/flutter). React Native or Expo? See [React Native and Expo](/react-native).

One package shows who uses your app, which screens they visit, where it crashes or freezes, and who taps to call or WhatsApp you. It sits on the same project as your website. No advertising ID, no device ID and no consent popup needed.

## Install and start

```kotlin
// build.gradle.kts (app)
dependencies { implementation("dev.clearlook:android:0.0.1") }

// App.kt
class App : Application() {
  override fun onCreate() {
    super.onCreate()
    Clearlook.init(this, "pk_live_...")
  }
}
```

Activities and AndroidX Fragments are recorded as screens on their own. With Jetpack Navigation (Compose too), add `ClearlookNavigation.track(navController)`. Name any other screen with `Clearlook.screen("Checkout")`.

## Your own events

```kotlin
Clearlook.track("order_placed", mapOf("value" to 5000, "currency" to "NGN"))
```

Up to 20 properties an event. Names may use letters, numbers and `_ . : -`.

## Errors

Crashes and freezes (ANRs) are caught on their own. Report a handled error with:

```kotlin
try { pay() } catch (e: Exception) { Clearlook.captureError(e, mapOf("step" to "pay")) }
```

## Contact taps

When someone taps to WhatsApp, call, text, email, Telegram or Messenger you, Clearlook records the channel and the screen. Never the number, the address or the message.

```kotlin
Clearlook.openContact(context, "https://wa.me/2348012345678")   // Android: records and opens
```

## Check it works

Open the app. The App page in Clearlook shows each event as it arrives. In a debug build, `Clearlook.testCrash()` sends a test crash on the next launch. Debug builds are kept apart from your real numbers: switch to Debug builds at the top of the App page to see them.

## Read crashes as your code

Release builds rename your classes, so a crash reads `a.b.c`. Send each build's mapping file and crashes read `Checkout.pay (Checkout.kt:42)`.

1. On the App page, open Setup and make an upload token.
2. Save it in your build settings as `CLEARLOOK_UPLOAD_TOKEN`. Never put it in the app.
3. Add the Gradle plugin, and every release build sends its mapping on its own:

```kotlin
// build.gradle.kts (app)
plugins { id("dev.clearlook.gradle") version "0.0.1" }
```

Or send it from any build step:

```
curl -H "Authorization: Bearer $CLEARLOOK_UPLOAD_TOKEN" \
  -F kind=proguard -F app=com.example.shop -F version=2.3.0 -F build=230 \
  -F file=@app/build/outputs/mapping/release/mapping.txt \
  https://app.clearlook.dev/api/mobile/v1/symbols
```

Clearlook keeps the newest 20 builds' files.

## Ask your coding agent

The App page has a ready prompt for Claude Code, Cursor and others: it names your key, installs the package, adds screen tracking for your router and the mapping upload step, then checks that the first event arrives.

## Google Play Data safety

Answer the form like this for what Clearlook collects:

| Question | Answer |
| --- | --- |
| Does your app collect or share user data? | Yes, collected |
| Data types | App activity: App interactions. App info and performance: Crash logs, Diagnostics |
| Is it shared with third parties? | No (Clearlook processes it for you) |
| Is it processed ephemerally? | No |
| Is collection required? | Yes, or optional if you add an opt out (`Clearlook.optOut()`) |
| Why is it collected? | Analytics, App functionality |
| Is data encrypted in transit? | Yes |
| Can users ask for deletion? | Yes. Without identify, nothing is linked to a person |

If you call `Clearlook.identify(userId)`, also declare User IDs, linked to the user. Clearlook never reads the advertising ID and removes the AD_ID permission from your app.

## Privacy

- No advertising ID and no device ID. A random install id changes every day.
- Retention is counted from the day of install the phone keeps to itself.
- The address a request comes from gives the country and is then dropped.
- Emails, phone numbers, card numbers and keys in event properties are masked before anything is stored.
- `Clearlook.optOut()` stops all collection and clears what was waiting on the phone.
