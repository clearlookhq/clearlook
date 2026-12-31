---
title: Firebase Auth email links
nav: Firebase Auth links
description: Keep Firebase Auth's sign-in and password reset links working after Dynamic Links shuts down, beside Clearlook links.
icon: mail
order: 25.8
---

# Firebase Auth email links

Firebase Auth's email links (sign in by email link, reset password, verify email) used Dynamic Links to reach mobile apps. They don't move to Clearlook: they move to a Firebase Hosting domain, which Firebase supports for this. Clearlook never answers `/__/auth/`, its phone files leave those paths out, and the SDKs ignore them, so the two never clash.

## Set it up

1. **Give Auth its own name.** Use a Firebase Hosting domain, like `yourapp.firebaseapp.com`, or a custom one like `auth.yourapp.com` added under **Firebase › Hosting**. Keep it apart from your Clearlook link domain.
2. **Point Auth's links at it.** In your app's code, set `linkDomain` in the action code settings:

```dart
final settings = ActionCodeSettings(
  url: 'https://yourapp.com/finish-sign-in',
  handleCodeInApp: true,
  linkDomain: 'auth.yourapp.com',
  iOSBundleId: 'com.yourapp',
  androidPackageName: 'com.yourapp',
);
await FirebaseAuth.instance.sendSignInLinkToEmail(email: email, actionCodeSettings: settings);
```

The same field is `linkDomain` on Android, iOS and the web SDKs. Remove `dynamicLinkDomain` if it is there.

3. **Trust that name in the app too.** Add `applinks:auth.yourapp.com` next to your Clearlook domain in Associated Domains, and a second `<data android:host="auth.yourapp.com" />` in the intent filter.
4. **Hand Auth's links to Firebase.** Clearlook's `onLink` never fires for them. Read them the way Firebase shows, for example `FirebaseAuth.instance.isSignInWithEmailLink(link)` on the address your app received.

`platform links migrate` ([install it](/cli)) (and the MCP tool `plan_link_migration`) lists every line of your app that still ties Auth to Dynamic Links, by file and line with the exact change: `dynamicLinkDomain`, `handleCodeInApp` with no `linkDomain`, `page.link` intent filters for `/__/auth`, `FirebaseDynamicLinksCustomDomains`, and Auth SDKs too old to read `linkDomain` (iOS 11.8.0, Android 23.2.0 or BoM 33.9.0, firebase_auth 5.5.0, @react-native-firebase/auth 21.11.0). It renames `dynamicLinkDomain` for you only when the value is already a Hosting domain and the SDK is new enough. App builds already in people's hands lose these links on 11 January 2027, so ship the change before then.

If your Firebase Dynamic Links custom domain also carried Auth links, set up the new Auth name first, ship it, then [move the domain](/app-links/custom-domain).
