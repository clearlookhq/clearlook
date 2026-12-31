---
title: Dynamic Links API 400 error
nav: Error: API 400
description: Why the Firebase Dynamic Links REST API answers 400 INVALID_ARGUMENT, and how to keep your server's link code working by changing one host.
icon: unlink
order: 25.96
---

# Dynamic Links API 400 error

**What you see.** Your server calls `https://firebasedynamiclinks.googleapis.com/v1/shortLinks` or `/v1/{link}/linkStats` and gets 400 Bad Request with `INVALID_ARGUMENT` or `FAILED_PRECONDITION`.

## Why

Google's FAQ says the Short Links and Link Stats APIs answer 400 or 403 from 11 January 2027, more and more over the following days, until every call fails. Firebase Dynamic Links has shut down, so a valid request fails too.

Before 11 January, a 400 meant the request itself was wrong. The usual causes were a `domainUriPrefix` not set up in the Firebase console, a `link` whose domain wasn't on the allowlist, or a malformed `longDynamicLink`.

## Fix

Keep your code and change the host and the key. Clearlook answers the same two calls, reads every field Google documented and replies in Google's shape: `shortLink`, `previewLink` and `warning`.

```
# before
https://firebasedynamiclinks.googleapis.com/v1/shortLinks?key=AIza...

# after
https://app.clearlook.dev/v1/shortLinks?key=YOUR_CLEARLOOK_KEY
```

Make the key under **Settings › API keys**. Self-hosted, use your own server's address. Stats: `GET /v1/{link}/linkStats?durationDays=7` answers with Google's `linkEventStats`.

A field Clearlook doesn't know comes back as a `warning`, never an error. A real error comes in Google's shape, `{"error": {"code", "message", "status"}}`, and its message says exactly what to change, like a domain that isn't added yet under **Links › App links**.

All the fields and the import of your old links: [Coming from Firebase](/deep-links#coming-from-firebase).
