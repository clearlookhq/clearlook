---
title: App links
description: Links that open the right screen in your iOS or Android app, or the store when it isn't installed. A free swap for Firebase Dynamic Links.
icon: smartphone-nfc
order: 24
---

# App links

An app link opens your app at the right screen. When the app isn't installed, it goes to the App Store or Google Play, and on Android the app still opens that screen on its first launch. On a computer, it shows a page with a QR code to scan, or goes straight to your website if you set the link's **On computers** to **Go straight to the website** (`"desktop_web": true` in the API). Every click, install and sign-up is counted against the link, free.

Firebase Dynamic Links stop working on 11 January 2027. Clearlook links take their place.

## Two honest limits

- **Old `page.link` addresses break on 11 January, whatever you use.** Google keeps the domains. Update the links your app shares, your emails and your QR codes now. The links you make from today keep working.
- **On iOS, an app installed from a link opens at its home screen.** Apple doesn't allow matching a phone to a click, so we don't. Android passes the link through Google Play and opens the right screen. On iPhone you can turn on one tap that carries the link over (below).

## Set it up

Step by step for your app: [Flutter](/app-links/flutter), [FlutterFlow](/app-links/flutterflow), [React Native and Expo](/app-links/react-native), [Capacitor and Ionic](/app-links/capacitor), [Unity](/app-links/unity), [iOS](/app-links/ios) or [Android](/app-links/android). Moving from Firebase with your own domain: [Move a Firebase custom domain](/app-links/custom-domain). Also [QR codes](/app-links/qr-codes) and [Firebase Auth email links](/app-links/auth). The short version for every platform is below.

### Or in one go

Ask your coding agent: "Set up Clearlook app links in this app." With Clearlook's MCP connected, it reads the app's IDs from its own files, calls `setup_deep_links` to add the app (you confirm first), makes every change it gets back, and runs `test_link_setup`.

From a terminal, in the app's folder ([install the command line](/cli) first, on Mac, Windows or Linux):

```
platform links init     # adds the app, changes the files, adds the SDK (asks first)
platform links test     # Test my setup, from the terminal
```

`links init` works for Flutter, React Native, Expo, Android and iOS apps. It reads the Android package and iOS bundle ID and Team ID from the app's files. It adds the intent filter to the launcher activity and the Associated Domain to the iOS entitlements, making that file and adding it to the Xcode project when there isn't one. For Flutter it also turns off Flutter's own link handling, and for Expo it writes the same keys into `app.json`. Then it prints the start-up code with your key and domain. Running it twice changes nothing. It uses the debug signing key unless you pass `--sha256`, so add your release key before you ship. `--dry-run` shows what would change; `--yes` skips the questions, for coding agents and CI.

### 1. Pick a domain

Use your own, like `go.yourapp.com`: add it under **Links › Domains** with the one DNS record shown. HTTPS is set up for you. If the server offers a free name, you can pick that instead when you add the app. On app.clearlook.dev that is `yourapp.clearlook.link`, the way Firebase gave `yourapp.page.link`.

### 2. Add your app

Open **Links › App links › Add your app** and fill in what you have:

| Field | Where to find it |
|---|---|
| Android package name | `applicationId` in `android/app/build.gradle` |
| SHA-256 signing fingerprints | Your upload key: `keytool -list -v -keystore upload.jks`. The key Google Play signs with: Play Console › Test and release › App integrity. Add both |
| iOS bundle ID | Xcode › your target › General |
| Team ID | developer.apple.com › Account › Membership |
| App Store ID | The number at the end of your App Store address, after `id` |

Clearlook then serves `/.well-known/assetlinks.json` and `/.well-known/apple-app-site-association` on the domain. There's nothing to upload.

### 3. Tell your app about the domain

**Android**, in `AndroidManifest.xml`, inside your main activity:

```xml
<intent-filter android:autoVerify="true">
  <action android:name="android.intent.action.VIEW" />
  <category android:name="android.intent.category.DEFAULT" />
  <category android:name="android.intent.category.BROWSABLE" />
  <data android:scheme="https" android:host="go.yourapp.com" />
</intent-filter>
```

**iOS**: in Xcode, add the **Associated Domains** capability with `applinks:go.yourapp.com`.

**Flutter**: do both of the above in `android/` and `ios/`, and let Clearlook hand you the link instead of Flutter's own router. Add this inside `<activity>` in `AndroidManifest.xml`:

```xml
<meta-data android:name="flutter_deeplinking_enabled" android:value="false" />
```

### 4. Open the screen

**Flutter**

```dart
await Clearlook.init('pk_live_...', const ClearlookOptions(linkDomains: ['go.yourapp.com']));

final first = await ClearlookLinks.instance.getInitialLink();
if (first != null) router.go(first.path);
ClearlookLinks.instance.onLink.listen((link) => router.go(link.path));
```

The names match Firebase Dynamic Links, so moving over is mostly a rename. `getInitialLink()` waits up to six seconds after start, because on Android the install referrer can take a moment on the first launch.

**Android**

```kotlin
Clearlook.init(this, "pk_live_...", ClearlookOptions(linkDomains = listOf("go.yourapp.com")))

ClearlookLinks.getInitialLink { link -> link?.let { navigate(it.path) } }
val sub = ClearlookLinks.onLink { link -> navigate(link.path) } // sub.remove() to stop
```

If your activity uses `singleTop` or `singleTask`, also call `Clearlook.handleIntent(intent)` in `onNewIntent`. The Android SDK reads Google Play's install referrer on the first launch, so add nothing else for that.

**iOS**

```swift
Clearlook.start(key: "pk_live_...", options: .init(linkDomains: ["go.yourapp.com"]))

ClearlookLinks.shared.getInitialLink { link in if let link { router.go(link.path) } }
let sub = ClearlookLinks.shared.onLink { link in router.go(link.path) } // sub.cancel() to stop
```

iOS hands the link to your app, so pass it on. In SwiftUI:

```swift
.onOpenURL { url in ClearlookLinks.shared.handle(url) }
.onContinueUserActivity(NSUserActivityTypeBrowsingWeb) { a in if let url = a.webpageURL { ClearlookLinks.shared.handle(url) } }
```

With a scene delegate, call `handle` from `scene(_:continue:)` and from `scene(_:willConnectTo:options:)` with `connectionOptions.userActivities`. `handle` returns false for links that aren't Clearlook's, so your own code can take them.

**React Native and Expo**

```ts
import { Clearlook, ClearlookLinks } from '@clearlookhq/react-native'

Clearlook.init('pk_live_...', { linkDomains: ['go.yourapp.com'] })

const first = await ClearlookLinks.getInitialLink()
if (first) navigation.navigate(first.path)
const stop = ClearlookLinks.onLink((link) => navigation.navigate(link.path))
```

It listens to React Native's own `Linking`, so add nothing else. Expo Go can't load the native SDK, so links need a development build.

Every SDK hands you the same link: `link.path` is the path of the page the link points to, like `/product/42`. `link.deferred` is true when the app was just installed from the link. `getInitialLink` answers the same every time, and gives nothing after six seconds when the app wasn't opened from a link.

### 5. Make links

From the app, the way `buildShortLink` did:

```dart
final url = await ClearlookLinks.instance.createLink(
  domain: 'go.yourapp.com',
  link: 'https://yourapp.com/product/42',
  title: 'New drop',
);
```

It returns a short link like `https://go.yourapp.com/~ab12…`. If the server can't be reached it returns the long form, which works just the same. The other SDKs have the same call:

```kotlin
ClearlookLinks.createLink(LinkParams("go.yourapp.com", "https://yourapp.com/product/42", title = "New drop")) { url -> share(url) }
```

```swift
ClearlookLinks.shared.createLink(LinkParams(domain: "go.yourapp.com", link: "https://yourapp.com/product/42", title: "New drop")) { url in share(url) }
```

```ts
const url = await ClearlookLinks.createLink({ domain: 'go.yourapp.com', link: 'https://yourapp.com/product/42', title: 'New drop' })
```

In **Links › App links**, press **Make a link** and paste the web address of the same screen, like `https://yourapp.com/product/42`. Or from a script, with a key from Settings › API keys that may write:

```bash
curl -X POST https://app.clearlook.dev/api/projects/1/links \
  -H "Authorization: Bearer $CLEARLOOK_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"destination": "https://yourapp.com/product/42", "slug": "drop",
       "app": {"app_id": "app_…",
               "android": {"min_version": "42"},
               "ios": {"fallback": "https://yourapp.com/get-the-app"},
               "desktop_fallback": "https://yourapp.com/product/42",
               "social": {"title": "New drop", "description": "Out now", "image": "https://yourapp.com/drop.jpg"}}}'
```

Everything under `app` except `app_id` is optional. `min_version` sends people with an older app to the store to update first (Android compares the version code).

### 6. Test my setup

Press **Test my setup** on the app. It fetches both files the way phones do and checks Google's and Apple's own copies. Each problem comes with its fix. These are the common ones:

| What it finds | The fix |
|---|---|
| The file comes back through a redirect | Turn off redirect rules for the link domain at your CDN |
| HTTPS isn't working yet | Wait a few minutes after adding the domain |
| Installs are signed with a key you didn't list | Add the App signing key from Play Console |
| Apple hasn't fetched the file yet | Wait. Apple refreshes it on its own, usually within a day |
| No App Store ID | Add it, or iPhone users without the app go to the web page |
| The certificate is for another name, has expired or is self-signed | Point the domain straight at Clearlook, which gets and renews its own |
| The file names another app | The domain points at another server, or the Team ID or bundle ID is wrong |

Then press **Make a test link** under **Try it on a phone**. Scan the code or send the link to a phone with the app and tap it (from Notes or Messages, not typed into the browser). Each phone shows **Opened the app** when your app reports it, or **Went to the web** with what to fix. The card also gives the lines to make a test phone check again: `adb shell pm verify-app-links --re-verify <package>` on Android, and `applinks:<domain>?mode=developer` in Xcode while testing on an iPhone.

Coding agents run the same checks with the MCP tool `test_link_setup`, which returns each fix in words and as data.

### 7. Daily checks

Once you're set up, Clearlook checks again every day on its own. For each app it fetches both files the way phones do and opens your Google Play and App Store pages. For each link it opens the destination and every fallback page. A failure is checked once more a couple of minutes later, so a slow moment isn't an alert.

What still fails goes to every place under **Alerts › Places**, the same email, Slack or phone alerts you already get. You get one alert per app, and one for all of a project's broken links. Each says what to change. The alert closes by itself when a later check passes.

| What it finds | The fix |
|---|---|
| Google Play or the App Store has no page for your app | The app was removed or renamed. Fix the package or App Store ID, or give links a fallback page |
| A file stopped listing your app, redirects or isn't JSON | Someone changed the domain or put a CDN in front of it. Point it back at Clearlook |
| The certificate expired | Renew it, or point the domain straight at Clearlook |
| A destination answers 404, 410 or a server error | Change where the link goes, or put the page back |
| A destination's domain no longer exists | Point the link at a live page, or renew the domain |
| A link opens a screen the app no longer has | Open the nearest screen it still has, or put the screen back |

A page that's busy or slow that day isn't counted as broken. Sites that turn robots away (403) still reach people, so they pass. The app card shows the last answer under **Daily check**, with **Check now**. The API has `GET /api/v1/links/{id}/health` and `POST` to check straight away. The webhook `link.health_failed` fires for each link that newly fails, and coding agents use the MCP tool `check_link_health`.

**Fixes.** Each failure also gets its cause and one fix, waiting under **Links › App links › Fixes**. Nothing changes until you press **Apply**, and every applied fix has **Undo**.

| What broke | The fix you can apply |
|---|---|
| A destination or fallback page is gone, failing, or its certificate expired | Send taps to a page that works: the link's own fallback, or the site's home page when only the page was removed. When the old page answers again, **Switch back** appears |
| A screen was removed from the app | Open the nearest screen it still has (`/product/42` becomes `/products/42`), keeping the rest of the address |
| The app is gone from Google Play or the App Store | People without the app get each link's web page instead of a dead store page |
| An association file changed, or the domain's certificate is refused | What phones get is compared with what Clearlook serves. Fix what sits in front of the domain, then **Check again** |

A fix nobody applied closes by itself once the check passes. The API has `GET /api/projects/{id}/link-repairs` and `POST …/link-repairs/{id}` with `apply`, `dismiss` or `undo`. Coding agents read them with `list_link_fixes` and apply one with `fix_link`, which asks you first.

**Watching every day.** Every 15 minutes Clearlook compares how often a tap opens the app, for each phone and each place taps come from (Instagram's browser, Safari, Gmail and the rest), with the 7 days before. When one falls well below its usual, your Places get one alert that says what fell, since when, and the likely cause:

> Open rate from Instagram on iPhone fell from 61% to 14% since Tuesday 14:00 UTC. The landing page took over: 86% of taps there now, against 39% usually. Instagram stopped handing links to the app; likely an update to Instagram.

When the daily check is also failing, the alert points at the fix instead. A sudden fall in taps (under a quarter of usual for those hours) gets its own alert. Each closes by itself once things recover. It needs at least 50 taps from that place in the week before, so a quiet link doesn't alarm anyone.

**The Monday summary.** Every Monday morning your chat and email Places get the week in a few lines: taps against the week before, how many opened the app, installs and opens, the most tapped links, where taps came from, and anything still waiting. Pagers and phone alerts never get it. **Links › App links › This week** shows the same numbers every day, and the message as it will read, with the switch to turn it off. The API has `GET /api/projects/{id}/links/week` and `PUT` with `{"weekly": false}`. Coding agents read it with `links_week` and turn it on or off with `set_links_weekly`.

**Tested suggestions.** Clearlook can find a better way for taps from one place to reach your app, and proves it before anything changes. On Android, Instagram, TikTok and the other app browsers get the landing page first; Chrome and other browsers go straight to the app or store. Once a day, installs per person are compared for each place and way over 4 weeks. When the other way does clearly better elsewhere (half again, and at least a point), a test is suggested with those numbers under **Links › App links › Tests**. You can ask for one too.

Press **Start the test** and half of that place's people go the other way. Each phone stays in its half all day, decided from the visitor id the tap already has, so nothing new about the phone is used. An install counts for the tap it came from, because Google Play hands the app the tap's id. The stop rules:

| Rule | What happens |
|---|---|
| Before 7 days, or under 100 people each way | No verdict, whatever the numbers say |
| The halves got very different numbers of people | Stops with no verdict: the split went wrong |
| The sequential test is sure (under a 5% chance of a fluke) | The better way wins. It is safe to look every day |
| 28 days, or 5,000 people each way | No difference: keeping things as they are costs nothing |

The result goes to your chat and email Places. A winning new way changes nothing until you press **Send all of them this way**, and **Undo** puts it back. Tests run on Android only: when a tap goes straight to the App Store, Apple passes nothing to the app, so an iPhone test could only guess. The API has `GET` and `POST /api/projects/{id}/link-tests` and `POST …/link-tests/{id}` with `start`, `stop`, `apply`, `undo` or `dismiss`. Coding agents use `list_link_tests`, `ask_link_test` and `link_test`, which ask you first.

### 8. Only screens your app has

A link to a screen your app doesn't have opens the app and then shows nothing useful. Clearlook can stop those links before anyone taps one. Run this in the app's folder:

```sh
platform links routes
```

It reads your screens from the app's own code, lists them with the file and line where each was found, and saves them after you say yes. `platform links init` offers the same at the end.

| Your app uses | Where the screens come from |
|---|---|
| Flutter with go_router | Every `GoRoute` path, nested routes joined onto their parent |
| Flutter with auto_route | Every `AutoRoute` path, with its children |
| React Native | The `screens` in your React Navigation `linking` config |
| Expo Router | The files in `app/`: `[id]` is a parameter, `(groups)` aren't part of the address |
| Android | The paths in your intent filters, and Navigation `<deepLink>` tags |
| iOS | The paths in the code that handles links, like `onOpenURL` |

From then on, a new link, or a link changed to point somewhere else, must open one of those screens. `/product/42` matches `/product/:id`. Anything else is stopped with the code `unknown_route` and a message that lists the screens you can use:

```text
/products/42 isn't a screen in Shop. Its screens (from go_router) are /, /cart, /product/:id. Point the link at one of them, or if you just added the screen, update the routes: run platform links routes in the app's folder.
```

Links you already have keep working, and so do imports. When you save new screens, Clearlook lists any existing link that matches none of them. Added a screen? Run `platform links routes` again. The app card shows the saved screens under **Screens**. The API has `GET`, `PUT` and `DELETE` on `/api/projects/{id}/link-apps/{app_id}/routes`, where `DELETE` stops the check. Coding agents read the routes themselves and use the MCP tools `save_route_map` and `get_route_map`.

### 9. Check each release

A release that renames or drops a screen breaks every live link that opens it. The release guard catches that in CI, before the build ships. Add one step to the app's workflow:

```yaml
- uses: clearlookhq/links-guard@v1
  with:
    api-key: ${{ secrets.CLEARLOOK_API_KEY }}
    project: "42"
    save: ${{ github.ref == 'refs/heads/main' }}
```

It reads the new build's screens from the code, the same way `platform links routes` does, and checks them against your live links. When the build drops a screen that live links still open, the step fails:

```
✗ /product/:id: 340 live links, 2,100 taps last week   was at lib/router.dart:12
  This release removes /product/:id, used by 340 live links with 2,100 taps last week. Keep the screen, or move the links to /item/:id: platform links move /product/:id /item/:id.
```

Then do one of three things:

| You want to | Do this |
|---|---|
| Keep the links working on the old path | Put the route back, or add one that redirects to the new screen. |
| Send the links to the new screen | Save the new screens (`save` on main, or `platform links routes`), then run `platform links move /product/:id /item/:id`. Each link keeps its values, query, short address and stats. |
| Drop the screen on purpose | Pass it in `allow`, like `allow: /old/:id`. |

The check changes nothing, so a key with any `:read` scope runs it; `save` and `move` need a `:write` scope. Paused links don't count, and links that already opened no screen are listed but don't fail the check. Any other CI runs the same check with `platform links guard` in the app's folder, with `CLEARLOOK_API_KEY` and `CLEARLOOK_PROJECT` set; it exits 1 when it fails. The API is `POST /api/projects/{id}/link-apps/{app_id}/routes/check` and `.../routes/move`, and coding agents use the MCP tools `check_release_screens` and `move_links_to_screen`.

### 10. When a link misbehaves, ask the doctor

Someone says "it opened the website in Instagram on my iPhone". Open **Links › App links › Doctor**, paste the link and say what happened, in your words or with the chips for the phone, the app it was tapped in and what it did. The doctor:

1. Reads the phone, the app and what went wrong from the words, and says them back so you can see it understood.
2. Finds the link, also when it's paused, stopped by the safety check, deleted or mistyped (it names the link one or two letters away).
3. Replays the tap the way that phone would ask, through the same path a real tap takes. Nothing is counted.
4. Checks the two files phones read, what this server serves and Apple's and Google's copies, the app's setup and, when its screens are saved, whether the link's screen exists.
5. Reads that kind of phone's taps on the link over the last week, and whether the app reported opening links.

Then it gives one cause and the fix, and marks it **Found** (the checks prove it), **Most likely**, or **Working as designed** (Apple's rules, an in-app browser, the QR page on a computer). Under it are the receipts: each check the answer rests on and what it saw. Other things worth a look come after, one line each.

It knows the common failures: a mistyped, paused, stopped or deleted link, a domain not live yet, Firebase Auth email links, a plain link where an app link was meant, in-app browsers on iPhone and Android, missing iOS or Android details, unreadable files, an unlisted signing key, Apple's or Google's copy not refreshed, taps from the link's own domain, a phone that chose Safari, an app build that doesn't claim the domain, a minimum version sending people to the store, installs that open the home screen, a screen the app doesn't have, an SDK that isn't reading links, the QR page on computers, and previews that are missing, on http or cached.

A free version for any app link is at [clearlook.dev/link-doctor](https://clearlook.dev/link-doctor). It reads no taps and shows nothing only the project should see. For links made elsewhere it follows the redirects and checks the domain's files from outside, and it says when a link is on Firebase Dynamic Links. The API is `POST /api/projects/{id}/links/doctor` with `{link, said}`, and coding agents use the MCP tool `diagnose_link`.

### 11. Links for AI agents

Your link domain publishes the screens your app has, so ChatGPT, Gemini, Claude, Perplexity and other assistants can send a person to the right one. Two addresses, made from your route map (step 8) and served the moment anyone asks:

- `https://<your link domain>/.well-known/clearlook-links.json`: each screen's id, title, path, the `{params}` to fill in, a link and an example. It follows the schema at `https://clearlook.dev/schemas/clearlook-links/v1.json`.
- `https://<your link domain>/llms.txt`: the same list in plain words.

Each link opens the app at that screen, or the store or your website when the app isn't there, like any of your links. **Links › App links › AI agents** shows both addresses, whether the list passes its checks, and every screen: give it a name an assistant will understand ("See a product" beats "Open product (id)"), a line on when to use it, or switch it off to leave it out. Where in your code a screen was found is only shown to you.

People an assistant sent are people. A tap from chatgpt.com, gemini.google.com, claude.ai or perplexity.ai (by the page it came from, or the `utm_source` assistants add) is a click like any other, with `$ai_referrer` naming the assistant, and each link's page says how many came that way. The assistant fetching your page for someone is not counted: that is `$visitor_class` = `ai_agent`.

When an assistant opens the app itself, the SDK records it if the phone says so. On Android, a link opened by the Gemini, ChatGPT, Claude, Perplexity or Google app is counted as theirs (from the app that opened it). On iPhone, pass the `NSUserActivity` to `ClearlookLinks.shared.handle(_:)` and a Universal Link tapped in an assistant's page counts the same way. For Siri, Shortcuts and App Intents, or an Android App Action, call `assistantOpen` in the code that runs:

```swift
struct OpenOrder: AppIntent {
  func perform() async throws -> some IntentResult {
    Clearlook.assistantOpen(source: "siri", action: "OpenOrder", path: "/orders/\(id)")
    return .result()
  }
}
```

Flutter and React Native have `Clearlook.assistantOpen(source, …)` too. Only names from a fixed list are kept (siri, chatgpt, claude, gemini, perplexity, copilot, google_assistant, alexa, meta_ai, other) and the person's words are never sent. The API has `GET` and `PUT /api/projects/{id}/link-apps/{app}/actions`. Coding agents read the list with `link_actions` and rename or hide screens with `set_link_actions`, which asks you first.

## iPhone installs, one tap (opt in)

Off by default. When it's on, the App Store button on a link's iPhone page reads **Copy and open the App Store**. A tap copies the link, and on the app's first launch the SDK reads it once and opens that screen.

1. In **Links › App links › Edit**, turn on **Open the link after an install**.
2. In the app, turn it on too:

```dart
await Clearlook.init('pk_live_...', const ClearlookOptions(
  linkDomains: ['go.yourapp.com'],
  iosDeferral: true,
));
```

Native iOS apps pass `iosDeferral: true` in `Clearlook.start`'s options; React Native passes `iosDeferral: true` to `Clearlook.init`.

- iOS may ask the person to allow the paste. If they say no, the app opens at its home screen and nothing else happens.
- The SDK looks only on the first launch after install, and only when the clipboard holds something that looks like a web address. It takes only your own links and clears them after reading.
- Nothing about the phone is matched. The link travels only because the person tapped.

## Where an install came from

`getInstallResult()` says whether this install came from a link. It decides once, on the first launch, and gives the same answer on every launch after. It never throws.

```dart
switch (await ClearlookLinks.instance.getInstallResult()) {
  case InstallAttributed(:final link): router.go(link.path);
  case InstallOrganic(): showWelcome();
  case InstallUnavailable(:final reason, :final message): debugPrint('$reason: $message');
}
```

| Answer | When |
|---|---|
| Attributed, with the link | Installed from a Clearlook link |
| Organic | Installed from the store with no link |
| Unavailable `simulator` | An emulator without Google Play, or the iOS Simulator. Test installs on a real phone |
| Unavailable `no_play_services` | The phone has no Google Play Store, or its install referrer didn't answer |
| Unavailable `not_play_install` | Installed from Android Studio, adb or another store. Use a Play testing track |
| Unavailable `ios_deferral_off` | iPhone with [one tap installs](#iphone-installs-one-tap-opt-in) off, so an install from a link can't be told from one without |
| Unavailable `network` | It came from a link, but the server couldn't be reached to read it |
| Unavailable `not_first_launch` | The app had Clearlook before this version, so its first launch has passed |

Each `Unavailable` carries a `message` that says the same in words, with what to do. On Android it's `ClearlookLinks.getInstallResult { r -> }`, on iOS `ClearlookLinks.shared.getInstallResult { r in }`, and in React Native `await ClearlookLinks.getInstallResult()`, which gives `{ status, link }`, `{ status: 'organic' }` or `{ status: 'unavailable', reason, message }`.

The same link handed over twice within two seconds, for example by your router and the SDK both, reaches your code once and is counted once.

## Your old Firebase long links

Long links keep their shape. Swap `yourapp.page.link` for your new domain and they work, with the same parameters: `link`, `apn`, `afl`, `amv`, `ibi`, `ifl`, `ius`, `ipfl`, `ipbi`, `isi`, `imv`, `efr`, `ofl`, `st`, `sd`, `si`, `utm_*`, `at`, `ct`, `mt` and `pt`.

```
https://go.yourapp.com/?link=https://yourapp.com/product/42&apn=com.yourapp&ibi=com.yourapp&isi=1234567890
```

Anyone can write a long link, so it only goes to places your project already sends people: your own sites, the stores, and anything under **Links › App links › Where links may go**. A link to anywhere else shows a page naming where it goes, so nobody can use your domain to send people somewhere you never chose.

## Make links in plain words

Type what you need into the box on **Links**, the same box you paste a page into:

```text
Invite link for Black Friday to the sale screen, with a QR and a WhatsApp message
```

Press **Draft it**. Clearlook reads the request and shows each part it understood: the app, the screen, the campaign, the channel, and anything to add, like a QR code or a WhatsApp message. Hover a part to see which words it came from. Nothing is made until you press **Make the link**, and then the link goes through every usual check.

| You say | It becomes |
|---|---|
| the sale screen, for Black Friday | `/sale/black-friday`, read from your saved screens |
| product 42, order #512, code JOHN10 | the value in the screen's address |
| for Instagram, in the newsletter, on a poster | the channel's UTM tags (a poster also gets a QR code) |
| named bf-poster | the link's short name |
| saying "Doors open at 9" | the WhatsApp message |
| to +234 803 123 4567 | the number the WhatsApp message goes to |
| tag spring and promo | tags |

If something is missing, it asks one question instead of guessing: which screen, which product, or which app. Pick an answer and the draft is filled in. It reads your words with plain rules, so no AI key is needed and nothing you type leaves your server. Coding agents send the same words to the MCP tool `create_deep_link` as `request`. The API is `POST /api/projects/{id}/links/compose` with `{"text": "…"}`.

### Previews from the page

For a link that opens your app, Clearlook reads the page the link opens and copies its preview: the title, text and picture from its share tags, or else its title, first paragraph and first picture. Each part comes from the page and nothing is written for you. You see the preview before you make the link, and can switch it off. In **Make a link**, **Fill from the page** does the same, and you can change any of it. If the page has no picture, the preview has none. Coding agents use `draft_link_preview`. The API is `POST /api/projects/{id}/links/preview-draft` with `{"url": "…"}`.

## Make links from your code

Send a project key (Settings › Keys) as a Bearer token. A key for one project needs nothing else; a personal key also sends `X-Clearlook-Project` with the project's number.

```
curl https://app.clearlook.dev/api/v1/links \
  -H "Authorization: Bearer svc_…" \
  -d '{"app_id":"app_…","deep_link":"https://yourapp.com/product/42",
       "android":{"min_version":"42"},"ios":{"min_version":"3.1"},
       "desktop_fallback":"https://yourapp.com/product/42",
       "social":{"title":"New shoes","description":"Size 9","image":"https://yourapp.com/s.png"},
       "utm":{"source":"app","campaign":"drop"}}'
```

The answer has the link with `short_url`, `qr_url` and `debug_url` (the `?d=1` page). Leave out `app_id` for a plain link with `destination`. An unnamed app link gets 12 random characters, so nobody can guess it; a custom `slug` works on your own domain.

| Call | What it does |
|---|---|
| `POST /api/v1/links` | Make a link |
| `POST /api/v1/links/bulk` | Make up to 10,000 links at once, below |
| `GET /api/v1/links` | List links, newest first. `?limit=` up to 1,000, then `?cursor=` from `next_cursor`. `?app_id=` for one app |
| `GET /api/v1/links/{id}` | One link |
| `GET /api/v1/links/{id}/stats` | Clicks, store redirects, installs, first opens and re-opens, in total and per platform. `?days=` up to 365. Link-preview bots are counted apart as `previews` |
| `GET /api/v1/links/{id}/qr` | Its QR code as SVG, or `?format=png` |
| `GET /api/v1/links/{id}/share` | A WhatsApp message with the link, and the wa.me address that opens it. `?text=` (with `{link}` to place it) and `?to=` for one number |
| `GET /api/v1/links/{id}/health` | The last daily check. `POST` checks now |
| `GET /api/v1/links/export` | Everything, below |
| `POST /api/v1/links/import` | An export back in |

Every error names the field and says what to change, like `{"code":"invalid_link","field":"ios.app_store_id","message":"ios.app_store_id doesn't match Shop's App Store ID (id1234567890). Change it under Links › App links, or leave it out."}`.

### Many links at once

`POST /api/v1/links/bulk` makes up to 10,000 links in one call. Send `{"links": [ … ]}`, each with the same fields as one link, or a CSV with a header row:

```
curl https://app.clearlook.dev/api/v1/links/bulk \
  -H "Authorization: Bearer svc_…" -H "Content-Type: text/csv" \
  --data-binary @links.csv
```

The CSV columns are `deep_link` (or `destination`), then any of `slug`, `domain`, `title`, `campaign`, `tags` (split by `|`), `app_id`, `utm_source`, `utm_medium`, `utm_campaign`, `utm_term`, `utm_content`, `android_fallback`, `ios_fallback`, `ipad_fallback`, `desktop_fallback`, `android_min_version` and `ios_min_version`. In the dashboard, **Links › Many from a CSV** does the same and gives the sheet back with each row's short link.

Every row is checked first, with the same rules as one link. If any row has a problem, nothing is made, and the answer lists each one with its row (as your spreadsheet numbers it, the header being row 1), its field and the fix. Add `?skip_invalid=1` to make the rows that pass, `?dry_run=1` to check without making anything, and `?format=csv` to get the answer as a sheet.

A project with its own domain or app can make 10,000 links an hour this way; one without makes 100. On our server, plain links count toward your team's link allowance and links that open an app don't.

## Share on WhatsApp

Every link's page has **Share on WhatsApp**: write the message, see it as it will look in the chat, then press **Open WhatsApp**. It opens with the message ready and you pick the chat, or add one number to send it straight there. Write `{link}` to put the link inside your words; otherwise it goes on its own line, where WhatsApp shows the link's preview card.

The link in the message carries `?wa=1`, so taps from WhatsApp are counted on their own (**from WhatsApp** on the link's page, `$link_via` = `whatsapp` in events). It still does everything the link does: people with the app go straight to the screen, and the rest go to the store (on Android the app then opens that screen on its first launch; on iPhone too when [one-tap installs](#iphone-installs-one-tap-opt-in) are on). From your app, the SDKs' `whatsAppShareUrl(link, message, to)` builds the same address, and coding agents use the MCP tool `share_on_whatsapp`.

## Take your links anywhere

Your links are yours. `GET /api/v1/links/export` gives one JSON file, `clearlook-links-export-v1-<date>.json`, with your domains, apps, the places links may go and every link with all its settings. `?format=csv&what=events` gives every click, store redirect, first open and re-open (`?days=` up to 3,650).

`?format=csv` gives one row per link with the same 29 columns as Google's Firebase export, in Google's order, then six of Clearlook's: `domain`, `path`, `routes_json` (where each kind of phone goes), `rules_json`, `expires_at` and `taps_total` (every person's tap, all time). So the same file goes back into Clearlook, into tools made for Firebase exports, or into a spreadsheet. `?format=jsonl` gives the same rows as JSON Lines, one link a line.

`POST /api/v1/links/import` takes that file on any Clearlook, yours or ours. Add `?dry_run=1` to see what it would do first. Each link keeps its domain and short name, so printed QR codes and old posts keep working. Domains that aren't live on the new server yet are added with the DNS record to set; run the import again once they are live and the links that waited come in. What's already there is left alone, so running it twice adds nothing.

The file looks like this. Fields may be added in later versions; none will be removed or change meaning while `version` is 1.

```json
{
  "format": "clearlook-links-export",
  "version": 1,
  "exported_at": "2026-12-16T10:00:00Z",
  "source": { "base_url": "https://app.clearlook.dev", "project_id": 12 },
  "domains": [{ "hostname": "go.yourapp.com", "kind": "custom", "state": "live" }],
  "apps": [{ "id": "app_…", "name": "Shop", "domain": "go.yourapp.com",
             "android_package": "com.yourapp", "android_sha256": ["14:6D:…"],
             "ios_bundle_id": "com.yourapp", "ios_team_id": "A1B2C3D4E5",
             "ios_app_store_id": "id1234567890", "ios_deferral": false }],
  "allowed_destinations": [{ "pattern": "yourapp.com", "verified_by": "manual" }],
  "links": [{ "id": "lnk_…", "short_url": "https://go.yourapp.com/shoes",
              "domain": "go.yourapp.com", "slug": "shoes",
              "destination": "https://yourapp.com/product/42", "title": "", "tags": [],
              "campaign": "", "utm": { "source": "app" }, "redirect_type": 302,
              "passthrough": [], "status": "active", "qr_style": {},
              "app": { "app_id": "app_…", "android": { "min_version": "42" }, "ios": {},
                       "desktop_fallback": "", "social": { "title": "New shoes" } },
              "created_at": "2026-12-16T09:00:00Z" }]
}
```

`kind` is `custom` or `clearlook_subdomain`. `status` is `active`, `paused` or `flagged`. A link's `app` is left out for a plain link. Slugs that start with `~` are Firebase long links; they are made again on their first tap, so the import skips them.

## See where a link goes

Add `?d=1` to any link to see where it sends each kind of phone, a computer and a link preview. It is not counted as a click.

## Firebase Auth email links

Clearlook never handles `/__/auth/`. Firebase Auth's email links belong on your Firebase Hosting domain (`ActionCodeSettings.linkDomain`), the apps' files leave those paths out, and the SDKs ignore them. Use separate names, like `go.yourapp.com` for Clearlook and `auth.yourapp.com` for Firebase.

## Safety

- The Android, iPhone, iPad and computer pages of one link must be on the same site as its main page, a store, or a place you listed. One link can't show each phone a different site.
- Every page we show says where the link goes and carries **Report this link**.
- Pages are checked with Google Web Risk when your server has a key (`PLATFORM_WEBRISK_KEY`), and checked again weekly. Its answers are advice: a page is shown as **suspected** phishing or **possible** malware, never as certain, and a link is treated as unsafe only while that answer is under 30 minutes old. Older answers are asked again first.
- Each new site a link goes to is checked once, for the whole server. We read the page, look for warning signs (a name posing as a bank or a brand, look-alike letters, a password form on someone else's site) and ask the server's own model. The link shows **Waiting for a check** until then; most sites clear in under a minute.
- When the check isn't sure, the server's admins decide under **Settings › Server › Link sites to check**, usually within a day. The model only suggests: a person allows or blocks.
- A blocked site stops every link to it, and new links to it are refused with the reason. A site Web Risk lists is blocked straight away, and the block lifts by itself once Web Risk stops listing it; one listed page on a big host stops only that link.
- A project can make 1,000 links an hour, or 100 until it adds its own domain or app. Clicks are never limited.

## What happens when someone opens a link

| Who | What they see |
|---|---|
| Has the app | The app opens at the screen. Clearlook never sees this tap; the app reports it |
| Android, no app | Google Play, then the screen after install |
| iPhone, no app | A page with the App Store button and Apple's app banner. With one-tap installs on, the button copies the link first |
| Inside Instagram, TikTok, Facebook and other apps | A page made for that app's browser. See [Inside other apps](#inside-other-apps) |
| A computer | A QR code to scan with a phone, or straight to the website with **On computers** set to **Go straight to the website** |
| A link preview (WhatsApp, Slack, X) | The title, description and picture you set. Not counted as a click |

### Inside other apps

A link tapped inside Instagram, TikTok, Facebook and similar apps opens in that app's own browser, where links to other apps often do nothing. Each app gets what works inside it:

| App | Android | iPhone |
|---|---|---|
| Instagram, Threads | No **Open in the app** button, since Instagram blocks it. The page shows how to open the link in Chrome, with a small picture of the menu, then Google Play | If the App Store doesn't open within 2 seconds, the page shows how to open the link in Safari |
| TikTok | The same as Instagram | The same as Instagram |
| Facebook, Messenger | **Open in the app**, and how to open it in the browser if nothing happens | The same as Instagram. Facebook's menu is at the bottom right |
| LINE | **Open in the app** opens the link in the phone's own browser, which opens the app | The same |
| Snapchat, LinkedIn, X, Pinterest, Telegram | **Open in the app**, and how to open it in the browser | The App Store button, and how to open it in Safari |
| Gmail | Opens the app directly, as in Chrome | Opens the app directly, as in Safari |

Each tap records which app it came from as `$link_in_app` (`instagram`, `tiktok`, `facebook`, `threads`, `line`, `gmail` and so on). Nothing about the phone is matched to a person: the browser only picks the page.

To check your own app, press **Test my setup**, make a test link, and tap it from each app you care about on each phone. **Tapped from** lists every app and browser with how often the app opened, for example "Instagram, 1 of 2 opened the app". An open the app reports within 3 minutes of a tap on the same kind of phone counts for that tap. **Straight from the tap** means the app caught the link before any page loaded, which is the best case.

## What gets counted

| Event | When |
|---|---|
| `$link_click` | Someone opened the link outside your app. `$link_to` says where they went: `app_or_store`, `landing`, `qr`, `desktop` or `web` |
| `$link_store` | They pressed the store button on our page |
| `$install` | The app's first launch. On Android it carries `$link_id` when it came from a link. The same click used for more installs is marked `$link_replay` and counted once. `$link_referrer` = `deferred_unavailable` when Google Play couldn't say (side-loaded apps, phones without Play) |
| `$deep_link` | The app opened a link, with `$link_id` and `deferred`. `match` = `copied` for an iPhone one-tap install |

Every `$link_click` carries `$visitor_class`: `human`, `preview` (WhatsApp, Slack or X drawing the card), `ai_agent` (ChatGPT, Claude, Perplexity and other assistants fetching the page for someone) or `bot`. Only people count as clicks. Assistants and previews get the link's card, never a jump into a store.

These join the person's later events like any other. Each link's page shows **What it led to**: the people it reached, how many signed in for the first time after it (their device had no sign-in before), how many paid and how much, within 30 days of each person's first tap. For an app link it also shows, per phone, the taps, store visits, installs, first opens and re-opens. The same numbers come from `GET /api/v1/links/{id}/outcomes` and in `outcomes` on the stats call.

## Coming from Firebase

Google turns Firebase Dynamic Links off on 11 January 2027. Four things move over. [Install the command line](/cli), sign in with `platform login`, and in the app's folder `platform links migrate --links <Google's export>` does all four: it imports the links, rewrites the code on a new branch, runs the app's checks and opens a pull request. It never merges, and when a check fails the pull request is a draft that names the failing step.

**Your code that makes links.** Change only the host. `POST /v1/shortLinks` and `GET /v1/{link}/linkStats` take and give Google's own fields, so a server that called `firebasedynamiclinks.googleapis.com` calls your Clearlook instead, with a Clearlook API key where the Firebase Web API key went:

```
curl -X POST "https://app.clearlook.dev/v1/shortLinks?key=YOUR_CLEARLOOK_KEY" \
  -H "Content-Type: application/json" \
  -d '{"dynamicLinkInfo": {"domainUriPrefix": "https://go.yourapp.com",
       "link": "https://yourapp.com/product/42",
       "androidInfo": {"androidPackageName": "com.yourapp"},
       "iosInfo": {"iosBundleId": "com.yourapp", "iosAppStoreId": "1234567890"}},
       "suffix": {"option": "SHORT"}}'
```

The answer is Google's: `shortLink`, `previewLink` and `warning`. Every field Google documented is read: `link`, `androidInfo`, `iosInfo`, `navigationInfo.enableForcedRedirect`, `analyticsInfo`, `socialMetaTagInfo`, `desktopInfo`, `longDynamicLink` and `suffix` (`UNGUESSABLE`, the default, gives 17 characters; `SHORT`; `CUSTOM` with `customSuffix`). A field it doesn't know comes back as a warning, never an error. A `page.link` prefix makes the link on your app's own domain, with a warning saying so. Errors come in Google's shape too, `{"error": {"code", "message", "status"}}`, and say what to change. `managedShortLinks:create` works as well, with `name` as the link's name.

**Your existing links.** Google can export them:

1. In [Google Takeout](https://takeout.google.com), choose **Firebase Dynamic Links**, then **Advanced options**, and tick the option for links made by the SDK and API. Without it, those links are left out.
2. Google can take up to a day. You get one CSV file per domain.
3. Under **Links › App links › Switch**, or with `POST /api/v1/links/import`, send the files (several at once as a form, one `file` each). Add `?dry_run=1` first to see what would happen.

Each link keeps its short name. Links on your own domain stay on it once the domain points here. Links on `yourapp.page.link` can't stay there, because Google owns `page.link`: they move to your app's domain here, with the same short name, and the preview lists every move. Archived links come in switched off. Links for an app you haven't added yet wait for it; add the app under **Links › App links** and run the import again. Running it twice adds nothing. Column names are matched loosely, so a file opened and saved in a spreadsheet still reads.

**Your long links.** They keep working once you swap the domain, as above.

**Your app's code.** In Flutter, change one import: `package:firebase_dynamic_links/firebase_dynamic_links.dart` becomes `package:clearlook/firebase.dart`, which has Firebase's names and shapes on Clearlook. `FirebaseDynamicLinks.instance.getInitialLink()`, `onLink`, `buildShortLink(DynamicLinkParameters(...))` and `PendingDynamicLinkData.link` work as they were; only a `page.link` `uriPrefix` changes to your domain. In React Native, `dynamicLinks()` becomes `ClearlookLinks`, and `buildShortLink` takes the same object. `platform links migrate` makes these changes for you. A call with no one-to-one twin, like native iOS and Android code, is listed by file and line with the exact change, and its file is left as it was so the app still builds. Coding agents get the same rewrite from the MCP tool `plan_link_migration`.

**Your Firebase Auth email links.** Sign in by email link, password reset and email verification stay with Firebase Auth, on a Firebase Hosting domain. `platform links migrate` lists each line that still points them at Dynamic Links, and each Auth SDK too old for `linkDomain`, with the exact change. See [Firebase Auth email links](/app-links/auth).

## Coming from Branch or AppsFlyer

The same move works for Branch and AppsFlyer OneLink.

**Your links.** Under **Links › App links › Switch**, pick Branch or AppsFlyer and send the links: a CSV or JSON Lines file, or long links, one a line. `POST /api/v1/links/import` and the MCP tool `import_links` take the same files. Each link keeps its short name. Links on `yourapp.app.link` or `yourapp.onelink.me` move to your app's domain, because only Branch and AppsFlyer can serve those; links on your own domain stay once it points here.

| Branch | OneLink | Clearlook |
|---|---|---|
| `$canonical_url`, `$desktop_url`, `$fallback_url` | `af_web_dp` | the page the link opens |
| `$deeplink_path` | `af_dp` | the page's path, which the app gets as `link.path` |
| `$ios_url`, `$android_url`, `$ipad_url` | `af_ios_url`, `af_android_url` | the fallback for each phone |
| `$og_title`, `$og_description`, `$og_image_url` | `af_og_title`, `af_og_description`, `af_og_image` | the link's preview |
| `~channel`, `~feature`, `~campaign`, `~stage` | `pid`, `af_channel`, `c`, `af_adset`, `af_ad` | source, medium, campaign, content, term |
| your own keys, like `coupon` | `deep_link_value`, `deep_link_sub1`…`10`, `af_sub1`…`5` | query parameters on the page |

A link that names no page uses the one you give (Branch's default fallback URL, or the OneLink template's web page). Settings Clearlook doesn't have, like `$one_time_use`, are listed in the preview and left out. These column names come from Branch's and AppsFlyer's documented link parameters; headers are matched loosely.

**Your app's code.** `platform links migrate` rewrites Branch's session calls. In Flutter, `FlutterBranchSdk.listSession()` becomes `ClearlookLinks.instance.branchSession()`; in React Native, `branch.subscribe(cb)` becomes `ClearlookLinks.branchSubscribe(cb)`. Both hand your listener the same data Branch did: `+clicked_branch_link`, `+is_first_session`, `$deeplink_path`, `~campaign`, `~channel` and your own keys. `setIdentity` becomes `Clearlook.setUserId`. Making Branch links in code, native iOS and Android code and AppsFlyer's SDK are listed by file and line with the exact change. Keep AppsFlyer if you still use it for ad attribution.

## Fair use on our server

On app.clearlook.dev, app links are unlimited. Each project gets 250,000 taps a month and 50 taps a second. Links never stop working because of a limit. Past 250,000 taps in a month, the project's owners get one email suggesting running Clearlook on your own server, where there is no limit at all. Above 50 taps a second, detailed stats keep one tap in ten (marked `$sample_rate` = 10, and counted as ten in every total). Taps that head to the app or a store are always kept, so installs still match their link. Self-hosted servers have no limits.

## Our promise

If we ever shut down or change the hosted link service in a way that could break your links, we'll tell you at least 12 months ahead by email and in your dashboard. Every link keeps working for that whole time, and you get a one-click export and a guide to run it on your own server. Because Clearlook is open source, links on your own domain can keep working on your own server for good.

## When something breaks

Links never end on an error page. The newest 10,000 links are held in memory from the start, so they keep opening apps and pages if the database stops; the files phones fetch are always served from memory. A link the server can't read just then shows a page that tries again by itself and offers your app's store buttons.

### Errors from Firebase Dynamic Links

Each page says why the error happens and what to change: [links give 404](/app-links/firebase-dynamic-links-404), [page.link not working](/app-links/page-link-not-working), [getDynamicLink returns 400](/app-links/getdynamiclink-400), [short link 403](/app-links/short-link-403), [getInitialLink null after update](/app-links/getinitiallink-null) and [Dynamic Links API 400](/app-links/dynamic-links-api-400).

## Self-hosting

Everything above works on your own server. To give people free names like `yourapp.links.example`, point a wildcard DNS record `*.links.example` at the server and set `PLATFORM_APP_LINK_DOMAIN=links.example`. Our hosted server uses `clearlook.link`; `PLATFORM_APP_LINK_DOMAIN=-` turns free names off.

Checking new sites is on for our hosted server and off on your own. If strangers can sign up to yours, set `PLATFORM_LINK_SCREENING=on`. It uses the model you set up under Settings › AI; with none, only the warning signs are checked. Admins get an email when a site waits for them.
