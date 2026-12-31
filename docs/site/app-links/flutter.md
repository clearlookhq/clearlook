---
title: Flutter
nav: Flutter
description: Open the right screen in your Flutter app from a link, on Android and iPhone, in about ten minutes. Replaces firebase_dynamic_links.
icon: smartphone
order: 25.1
---

# App links in Flutter

One link that opens the right screen in your app, Google Play or the App Store when the app isn't installed, and the screen again on the first launch after install. About ten minutes.

## Before you start

You need the app added under **Links › App links** in Clearlook, with its Android package and signing key, and its iOS bundle ID and Team ID. The form says where to find each. Its domain is your own, like `go.yourapp.com`, or a free one like `yourapp.clearlook.link`. Below, swap `go.yourapp.com` for yours.

## 1. Install

```
flutter pub add clearlook
```

## 2. Tell Android and iPhone about the domain

In `android/app/src/main/AndroidManifest.xml`, inside your main `<activity>`:

```xml
<intent-filter android:autoVerify="true">
  <action android:name="android.intent.action.VIEW" />
  <category android:name="android.intent.category.DEFAULT" />
  <category android:name="android.intent.category.BROWSABLE" />
  <data android:scheme="https" android:host="go.yourapp.com" />
</intent-filter>
<meta-data android:name="flutter_deeplinking_enabled" android:value="false" />
```

The last line hands links to Clearlook instead of Flutter's own router, so a link isn't handled twice.

In Xcode, open `ios/Runner.xcworkspace`, pick the **Runner** target, then **Signing & Capabilities › + Capability › Associated Domains**, and add `applinks:go.yourapp.com`. In `ios/Runner/Info.plist` add:

```xml
<key>FlutterDeepLinkingEnabled</key>
<false/>
```

## 3. Open the screen

```dart
import 'package:clearlook/clearlook.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await Clearlook.init('pk_live_...', const ClearlookOptions(linkDomains: ['go.yourapp.com']));
  runApp(const MyApp());

  final first = await ClearlookLinks.instance.getInitialLink();
  if (first != null) router.go(first.path);
  ClearlookLinks.instance.onLink.listen((link) => router.go(link.path));
}
```

`link.path` is the path of the page the link points to, like `/product/42`, ready for `go_router` or `Navigator.pushNamed`. `link.deferred` is true on the first launch after someone installed the app from the link. `getInitialLink()` waits up to six seconds, because Google Play's install referrer can take a moment on the first launch.

## 4. Make links in the app

```dart
final url = await ClearlookLinks.instance.createLink(
  domain: 'go.yourapp.com',
  link: 'https://yourapp.com/product/42',
  title: 'New shoes',
  utm: {'source': 'app', 'medium': 'share'},
);
Share.share(url);
```

You get a short link like `https://go.yourapp.com/~a1b2c3`. With no connection it gives the long form, which works the same.

To send it on WhatsApp, open the address `whatsAppShareUrl` gives with `url_launcher`. WhatsApp opens with the message ready and the person picks the chat. Taps count as WhatsApp in Clearlook and open your app on the same screen.

```dart
launchUrl(ClearlookLinks.whatsAppShareUrl(url, message: 'These are perfect for you'));
```

## 5. Try it on a phone

Install a release or profile build (debug builds work too, but Android only trusts the domain when the signing key matches the one you entered). Then under **Links › App links**, press **Test my setup** and **Make a test link**, and scan the code with each phone. The page shows **Opened the app** within a few seconds of each tap.

To check the install path, uninstall the app, tap the link, install from the store page, and open the app: `getInitialLink()` gives the screen with `deferred` true. On iPhone this needs **iPhone installs, one tap** turned on for the app, and it is off by default.

`getInstallResult()` tells you where the install came from, and on an emulator or the Simulator it says so instead of guessing:

```dart
final r = await ClearlookLinks.instance.getInstallResult();
if (r is InstallUnavailable) debugPrint(r.message);
```

See [Where an install came from](/deep-links#where-an-install-came-from) for every answer.

## Coming from firebase_dynamic_links

The quickest way is one import: `package:firebase_dynamic_links/firebase_dynamic_links.dart` becomes `package:clearlook/firebase.dart`, which has Firebase's names on Clearlook, so `FirebaseDynamicLinks.instance`, `PendingDynamicLinkData.link` and `buildShortLink(DynamicLinkParameters(...))` stay as they are. Change a `page.link` `uriPrefix` to your domain. `platform links migrate` ([install it](/cli)) does it for you and opens a pull request. Or move to Clearlook's own names:

| Firebase | Clearlook |
|---|---|
| `FirebaseDynamicLinks.instance.getInitialLink()` | `ClearlookLinks.instance.getInitialLink()` |
| `FirebaseDynamicLinks.instance.onLink` | `ClearlookLinks.instance.onLink` |
| `PendingDynamicLinkData.link` (a `Uri`) | `ClearlookLink.url` (a `String`), or `.path` |
| `buildShortLink(DynamicLinkParameters(...))` | `createLink(domain:, link:, ...)` |
| `AndroidParameters(packageName, fallbackUrl, minimumVersion)` | `androidPackage`, `androidFallback`, `androidMinVersion` |
| `IOSParameters(bundleId, fallbackUrl, appStoreId, minimumVersion)` | `iosBundleId`, `iosFallback`, `appStoreId`, `iosMinVersion` |
| `SocialMetaTagParameters(title, description, imageUrl)` | `title`, `description`, `image` |

Remove `firebase_dynamic_links` from `pubspec.yaml` once nothing imports it. Keep Firebase Auth as it is: see [Firebase Auth email links](/app-links/auth).

## If it doesn't open the app

| What you see | Why, and the fix |
|---|---|
| The store or a web page, with the app installed | The domain isn't trusted yet. Run **Test my setup**: it names the exact fix |
| The app opens on the home screen, not the page | `getInitialLink` or `onLink` isn't wired, or `flutter_deeplinking_enabled` is still true, so Flutter's router took the link |
| Works on Android, not iPhone | The Associated Domains line is missing, or the app was installed before you added it: delete the app and install it again |

See every phone's route for any link by adding `?d=1` to it.
