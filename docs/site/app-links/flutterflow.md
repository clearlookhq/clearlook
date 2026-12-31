---
title: FlutterFlow
nav: FlutterFlow
description: App links in a FlutterFlow app, with no code outside FlutterFlow. Replaces FlutterFlow's Firebase Dynamic Links setting.
icon: smartphone
order: 25.2
---

# App links in FlutterFlow

FlutterFlow builds a Flutter app, so this is the [Flutter guide](/app-links/flutter) done inside FlutterFlow's screens. About ten minutes. Menu names below are FlutterFlow's as of December 2026; if one has moved, search its settings for the words in bold.

## Before you start

Add the app under **Links › App links** in Clearlook first. Below, swap `go.yourapp.com` for its domain.

## 1. Turn on deep links

In FlutterFlow, open **App Settings › App Details › Deep Linking & Routing**. Turn deep linking on and enter `go.yourapp.com` as the domain. FlutterFlow adds the Android intent filter and the iPhone Associated Domains line for you.

If you used FlutterFlow's **Firebase Dynamic Links** setting, turn it off; it stops working when Google shuts the service down.

## 2. Add Clearlook

Open **Custom Code › + Add › Action** and name it `clearlookStart`. Under its dependencies add `clearlook`. Paste:

```dart
import 'package:clearlook/clearlook.dart';

bool _clearlookStarted = false;

Future clearlookStart(BuildContext context) async {
  if (_clearlookStarted) return;
  _clearlookStarted = true;
  await Clearlook.init('pk_live_...', const ClearlookOptions(linkDomains: ['go.yourapp.com']));
  final first = await ClearlookLinks.instance.getInitialLink();
  if (first != null && context.mounted) context.go(first.path);
  ClearlookLinks.instance.onLink.listen((link) {
    if (context.mounted) context.go(link.path);
  });
}
```

Then open your first page (the one the app starts on), and in its **Actions › On Page Load** add the custom action `clearlookStart`. It runs once, however often the page loads.

## 3. Make the paths match your pages

A link to `https://yourapp.com/product/42` opens the path `/product/42`. In each page's **Route Settings**, give it a route that matches, like `product/:id`, and read `id` as a page parameter.

## 4. Make links

Add a second custom action, `clearlookCreateLink`, with arguments `page` (String) and `title` (String), returning a String:

```dart
import 'package:clearlook/clearlook.dart';

Future<String> clearlookCreateLink(String page, String title) =>
    ClearlookLinks.instance.createLink(domain: 'go.yourapp.com', link: page, title: title);
```

Use it in a Share button's action chain, then pass its result to FlutterFlow's **Share** action.

## 5. Try it

Build with **Run on device** or download the build, then follow **Try it on a phone** in the [Flutter guide](/app-links/flutter#5-try-it-on-a-phone). FlutterFlow's web preview can't open app links: phones only send them to installed apps.
