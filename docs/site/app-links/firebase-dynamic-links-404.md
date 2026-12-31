---
title: Firebase Dynamic Links 404
nav: Error: links give 404
description: Why Firebase Dynamic Links now answer 404 Not Found, which links can be saved, and how to bring them back in about ten minutes.
icon: unlink
order: 25.91
---

# Firebase Dynamic Links 404

**What you see.** Tapping a link like `yourapp.page.link/spring` or `go.yourapp.com/spring` shows a 404 Not Found page. The app never opens, and the store page never shows.

## Why

Google turned Firebase Dynamic Links off on 11 January 2027. Its FAQ says every link, on `page.link` and on custom domains, answers 404 from that day, and no new links can be made. Nothing is wrong with your app or your domain. The service behind the link is gone. See the [shutdown status page](https://clearlook.dev/firebase-dynamic-links-shutdown) for the date and what Google says about each part.

## Which links can come back

Look at the address of the link that fails.

| The link starts with | Can it work again? |
|---|---|
| Your own domain, like `go.yourapp.com` | **Yes, at the same address.** Point the domain at Clearlook and every old link answers again, printed QR codes included |
| `yourapp.page.link` | **No, not at that address.** Google owns `page.link` and keeps it. Your links come back on a new address with the same short name, like `yourapp.clearlook.link/spring` |

## Fix

1. Ask Google for your links: in [Google Takeout](https://takeout.google.com) choose **Firebase Dynamic Links**, then **Advanced options**, and tick links made by the SDK and API. If you asked before 11 January, use that file. Google deletes link data after the shutdown, so after it the export may be empty. If it is, rebuild your most important links by hand under **Links**.
2. In Clearlook, add your app under **Links › App links**, then **Import from Firebase** with the file. The preview lists every link and its new address before anything moves.
3. Own domain: follow [Move a Firebase custom domain](/app-links/custom-domain). Once DNS points here, old links answer within minutes.
4. Update the app so it opens Clearlook links: [Flutter](/app-links/flutter), [React Native](/app-links/react-native), [iOS](/app-links/ios), [Android](/app-links/android), [FlutterFlow](/app-links/flutterflow). Until people update, links on your own domain still go to the right store or web page.

## Check it

Add `?d=1` to any link, like `go.yourapp.com/spring?d=1`, to see where it sends each phone. Under **Links › App links**, **Test my setup** checks that Android and iPhone trust the domain.
