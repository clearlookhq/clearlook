---
title: FirebaseDynamicLinks short link 403
nav: Error: short link 403
description: Why making a Firebase Dynamic Links short link fails with 403 Forbidden on iOS or from the API, and how to make short links again.
icon: unlink
order: 25.94
---

# FirebaseDynamicLinks short link 403

**What you see.** Making a short link fails with 403 Forbidden. On iOS, `DynamicLinkComponents.shorten` or `DynamicLinks.dynamicLinks().shortenURL` returns an error with code 403. From a server, `firebasedynamiclinks.googleapis.com/v1/shortLinks` answers `PERMISSION_DENIED`.

## Why

Google's FAQ says that from 11 January 2027, when Firebase Dynamic Links shut down, the iOS SDK gets 403 when it creates links, and the Short Links API answers 400 or 403. No change to your key or project brings it back.

Before 11 January, a 403 usually meant the Web API key was restricted to other APIs or other apps, or the Firebase Dynamic Links API was turned off in the Google Cloud console.

## Fix

**In the app.** Make links with Clearlook's SDK. The fields have the same names Firebase used.

```swift
// before
let link = DynamicLinkComponents(link: url, domainURIPrefix: "https://yourapp.page.link")
link?.shorten { short, _, _ in share(short) }

// after
ClearlookLinks.shared.createLink(LinkParams(domain: "go.yourapp.com", link: url.absoluteString)) { short in
  share(short)
}
```

See [iOS](/app-links/ios), [Flutter](/app-links/flutter) or [Android](/app-links/android) for the rest.

**On a server.** Change only the host and the key. Clearlook takes Google's request body and answers in Google's shape:

```
curl -X POST "https://app.clearlook.dev/v1/shortLinks?key=YOUR_CLEARLOOK_KEY" \
  -H "Content-Type: application/json" \
  -d '{"longDynamicLink": "https://go.yourapp.com/?link=https://yourapp.com/p/42&apn=com.yourapp"}'
```

Details: [Coming from Firebase](/deep-links#coming-from-firebase). A `page.link` prefix makes the link on your app's own domain, with a warning that says so.

## If Clearlook says 403

Clearlook's own 403 names the reason in the message, like a key that may only read. Fix what it says, or ask your AI agent with the `explain_link` MCP tool.
