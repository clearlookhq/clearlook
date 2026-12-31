---
title: React Native and Expo
description: Add Clearlook to a React Native or Expo app, track screens with React Navigation or Expo Router, and read JavaScript crashes as your code.
icon: atom
order: 13
---

# React Native and Expo

One package shows who uses your app, which screens they visit, where it crashes or freezes, and who taps to call or WhatsApp you. It uses Clearlook's Android and iOS SDKs underneath, so native crashes and freezes are caught too.

## Install

```
npx expo install @clearlookhq/react-native
```

Without Expo: `npm install @clearlookhq/react-native`, then `cd ios && pod install`.

With Expo, add the plugin to app.json, then make a development build (`npx expo run:android` or `npx expo run:ios`):

```json
{ "expo": { "plugins": [["@clearlookhq/react-native", { "key": "pk_live_..." }]] } }
```

## Start

```ts
import { Clearlook, useClearlookNavigation } from '@clearlookhq/react-native'

Clearlook.init('pk_live_...')

export default function App() {
  const nav = useNavigationContainerRef()
  useClearlookNavigation(nav)
  return <NavigationContainer ref={nav}>...</NavigationContainer>
}
```

With Expo Router, name screens from the path:

```ts
import { usePathname } from 'expo-router'
import { useClearlookPathname } from '@clearlookhq/react-native'

useClearlookPathname(usePathname())
```

## In Expo Go

Expo Go can't load native code, so there Clearlook sends events and screens from JavaScript only. Crashes and freezes need a development or release build. Events from Expo Go count as debug: switch to Debug builds on the App page to see them.

## Your own events and contact taps

```ts
Clearlook.track('order_placed', { value: 5000, currency: 'NGN' })

Clearlook.contactTapped(url)   // before Linking.openURL(url) for wa.me, tel:, sms:, mailto:, t.me
Linking.openURL(url)
```

The channel and the screen are kept. Never the number, the address or the message.

## Errors

Uncaught JavaScript errors and unhandled promise rejections are caught on their own. Report a handled one with `Clearlook.captureError(error)`.

## Read JavaScript crashes as your code

Release builds bundle and compile your JavaScript, so a crash reads `index.android.bundle:1:23456`. Send the bundle's source map for each build:

```
curl -H "Authorization: Bearer $CLEARLOOK_UPLOAD_TOKEN" \
  -F kind=sourcemap -F app=com.example.shop -F version=2.3.0 -F build=230 \
  -F bundle=index.android.bundle \
  -F file=@android/app/build/generated/sourcemaps/react/release/index.android.bundle.map \
  https://app.clearlook.dev/api/mobile/v1/symbols
```

For iOS, use `bundle=main.jsbundle` and the map from your build. Make the upload token on the App page under Setup, and keep it in your build settings, never in the app. Android's own mapping file goes up the same way, see Android and Flutter apps.

## Privacy

The same as every Clearlook SDK: no advertising ID, no device ID, a random install id that changes every day, and `Clearlook.optOut()` for a settings screen.
