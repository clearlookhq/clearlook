---
name: clearlook-deep-links
description: Links that open the right screen in a mobile app (a free swap for Firebase Dynamic Links), set up end to end with Clearlook's MCP tools.
---

# Deep links in a mobile app

You are adding Clearlook deep links to a Flutter, React Native, Android or iOS app. Say what you do in one short line per step. Never paste a key or a password into the chat. Never handle `/__/auth/` links: they belong to Firebase Auth.

1. **The app in Clearlook.** Call `test_link_setup` with the project. If it says there is no app, ask the user to add it in the dashboard under Links › App links (Android package and both SHA-256 signing keys: the upload key and the Play App Signing key; iOS bundle ID, Team ID and App Store ID). Read the package from `android/app/build.gradle` (`applicationId`) and the bundle ID from the Xcode project to tell them what to type.
2. **The SDK.** Add the Clearlook SDK the framework's normal way (Flutter `clearlook`, React Native `@clearlookhq/react-native`, Android `dev.clearlook:clearlook`, iOS Swift package `clearlook-ios`) and start it with `linkDomains: ['<the app's link domain>']`.
3. **The domain in the app.**
   - Android: an `<intent-filter android:autoVerify="true">` for `https://<domain>` in the main activity.
   - iOS: the Associated Domains capability with `applinks:<domain>`.
   - Flutter: both, plus `<meta-data android:name="flutter_deeplinking_enabled" android:value="false" />` so links reach the app once.
4. **Open the screen.** Route `getInitialLink()` and `onLink` to the app's router with `link.path`. On iOS pass `onOpenURL` and `onContinueUserActivity` URLs to `ClearlookLinks.shared.handle(url)`. Coming from Firebase Dynamic Links or Branch: find the files (`grep -rlE 'dynamic.?links|page\.link|branch|appsflyer|onelink'`), send them with pubspec.yaml or package.json and the file with `main()` or `index.js` to `plan_link_migration`, and write the files it gives back. Bring the links with `import_links` first, so old short links keep working. Then run the app's checks, commit on a new branch and open a pull request that lists the lines left by hand as a checklist. Never merge it; if a check fails, say which step failed and stop.
5. **Check it.** Run `test_link_setup` again. Fix each line marked FIX exactly as it says; WAIT lines need only time. Then ask the user to press **Make a test link** in Links › App links and tap it on a phone; `test_link_setup` reports which phones opened the app.
6. **A first link.** Offer `create_deep_link` for a real screen. It asks the user to confirm. Use only words from that screen for the preview title. `explain_link` shows where a link sends each phone; `get_link_stats` what it did; `export_links` takes everything out in a format any Clearlook imports.
7. **When something breaks.** `list_link_fixes` shows what the daily check found broken, its cause and the one fix proposed. Tell the user the cause in a sentence and the fix, and apply it with `fix_link` only after they agree; it asks them too. A fix marked as done outside Clearlook (a CDN, a certificate) is theirs to do: give the step, then `fix_link` with apply checks again. If a removed screen was removed by mistake, put it back in the app's code instead and dismiss the fix.
8. **How links are doing.** `links_week` gives the last 7 days against the 7 before, the open link alerts (drops in how often taps open the app, falls in taps) and fixes waiting. Quote its numbers, don't round them into claims, and say which alert you mean. The Monday summary is on by default; `set_links_weekly` turns it off only when the user asks.
9. **Tested suggestions.** `list_link_tests` shows suggested and running A/B tests of how one place's Android taps reach the app, with the numbers. Explain the reason in a sentence and start a test with `link_test` only after the user agrees: half of real people's taps change while it runs. Never call a test early; the stop rules decide. Apply a winner only when the user says so. `ask_link_test` adds one the user asks for.
10. **Links for AI agents.** `link_actions` shows the screens the link domain publishes for AI assistants (llms.txt and /.well-known/clearlook-links.json), whether the list passes its checks, and how many people assistants sent. Suggest clear titles ("See a product") and hiding screens no one should be sent to (settings, admin); change them with `set_link_actions` only after the user agrees. Where the app has App Intents (iOS) or App Actions (Android), add `Clearlook.assistantOpen(source:action:path:)` in their perform code so those opens are counted.

Full guide: https://docs.clearlook.dev/deep-links
