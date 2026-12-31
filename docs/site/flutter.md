---
title: Flutter
description: Add Clearlook to a Flutter app for Android and iOS, track screens with your router, send your own events, and read Dart crashes as your code.
icon: smartphone
order: 10
---

# Flutter

One package shows who uses your app, which screens they visit, where it crashes or freezes, and who taps to call or WhatsApp you. It works on Android and iOS and sits on the same project as your website. No advertising ID, no device ID and no consent popup needed.

## Install

```
flutter pub add clearlook
```

## Start

Use your project key. The App page in Clearlook shows this with your key filled in.

```dart
import 'package:clearlook/clearlook.dart';

void main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Clearlook.init('pk_live_...');
  runApp(MaterialApp(navigatorObservers: [ClearlookObserver()], home: Home()));
}
```

## Screens

`ClearlookObserver` records each route as a screen, named after the route's name. With go_router, pass the observer to the router: `GoRouter(observers: [ClearlookObserver()], ...)`.

Name any other screen yourself:

```dart
Clearlook.screen('Checkout');
```

## Your own events

```dart
Clearlook.track('order_placed', {'value': 5000, 'currency': 'NGN'});
```

Up to 20 properties an event. Names may use letters, numbers and `_ . : -`.

## Errors

Dart errors are caught on their own (FlutterError.onError and PlatformDispatcher.onError), and so are native crashes and freezes on Android and iOS. Report a handled one with:

```dart
try {
  await pay();
} catch (error, stack) {
  Clearlook.captureError(error, stack);
}
```

## Contact taps

When someone taps to WhatsApp, call, text or email you, Clearlook records the channel and the screen. Never the number, the address or the message.

```dart
await Clearlook.contactTapped(url);   // call it before launchUrl(url)
```

## Check it works

Open the app. The App page in Clearlook shows each event as it arrives. Debug builds are kept apart from your real numbers: switch to Debug builds at the top of the App page to see them.

## Read crashes as your code

Release builds made with `--obfuscate` or `--split-debug-info` print Dart stacks as offsets. Send the symbol files the build wrote, one per platform, and the offsets read as your Dart code:

```
flutter build apk --release --obfuscate --split-debug-info=build/symbols
npx @clearlookhq/cli symbols upload --kind flutter --app com.example.shop --version 2.3.0 --build 230 \
  build/symbols/app.android-arm64.symbols
```

Do the same for `app.ios-arm64.symbols` after `flutter build ipa`.

Make the upload token on the App page under Setup, and keep it in your build settings as `CLEARLOOK_UPLOAD_TOKEN`, never in the app.

## Store forms

For Google Play's Data safety form see [Android](/android#google-play-data-safety). For Apple's App Privacy questions see [iOS](/ios).
