---
title: page.link not working
nav: Error: page.link not working
description: Why yourapp.page.link links stopped working, why nobody can keep that address, and how to move the links to a new one.
icon: unlink
order: 25.92
---

# page.link not working

**What you see.** Links on `yourapp.page.link` show 404 Not Found, or a blank Google page, on every phone and computer.

## Why

`page.link` belonged to Firebase Dynamic Links, which Google turned off on 11 January 2027. Google keeps the `page.link` name and won't hand out or transfer its subdomains, so `yourapp.page.link` can't be pointed anywhere else. This is the one part nobody can save: not you, not us, not any other service. Anyone who says they keep your `page.link` addresses alive is wrong.

If your links are on your own domain instead, like `go.yourapp.com`, read [Firebase Dynamic Links 404](/app-links/firebase-dynamic-links-404): those can come back at the same address.

## Fix

1. Get a new home for the links. Under **Links › App links** in Clearlook, add the app. You get a free name like `yourapp.clearlook.link`, or use your own domain so this never happens again.
2. Bring the links over with **Import from Firebase** and your Google Takeout file. Each link keeps its short name on the new address: `yourapp.page.link/spring` becomes `yourapp.clearlook.link/spring`.
3. Update the app to open the new address: see the guide for [Flutter](/app-links/flutter), [React Native](/app-links/react-native), [iOS](/app-links/ios) or [Android](/app-links/android).
4. Replace the old address where you control it: your website, emails you still send, social bios, and anything you print from now on.

## What can't be fixed

Links already shared on `page.link`, in old messages, printed flyers and QR codes, will keep giving 404. If a printed code matters, reprint it with the new address: see [QR codes](/app-links/qr-codes).
