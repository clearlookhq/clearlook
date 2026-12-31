---
title: Move a Firebase custom domain
nav: Move your domain
description: Take a custom domain like links.yourapp.com off Firebase Dynamic Links and onto Clearlook, so every link already printed or posted keeps working.
icon: globe
order: 25.6
---

# Move a Firebase custom domain

If your Dynamic Links used your own domain, like `links.yourapp.com`, move it here and every short link already out in the world keeps working, with the same address. Links on `yourapp.page.link` can't move, because Google owns that name; see [Coming from Firebase](/deep-links#coming-from-firebase).

Do it in this order, so no link is ever down.

1. **Export your links from Google.** In [Google Takeout](https://takeout.google.com), choose Firebase Dynamic Links, then **Advanced options**, and tick links made by the SDK and API. It can take up to a day.
2. **Add the app** under **Links › App links**, with `links.yourapp.com` as its domain.
3. **Preview the import.** Under **Links › App links › Import from Firebase**, choose the CSV for that domain. Its links show as waiting until the domain points here. Nothing changes yet.
4. **Add the domain** under **Links › Domains**. Note the DNS record it shows, but don't change DNS yet.
5. **Switch DNS.** In Firebase, remove the domain from **Hosting**. Then, at your DNS provider, replace Firebase's records for `links.yourapp.com` with the record Clearlook showed. Clearlook sees the record and gets HTTPS by itself.
6. **Import again.** The same file now brings every link in. Running it twice adds nothing.
7. **Check.** Add `?d=1` to a few old links to see where each phone goes, and run **Test my setup**.

Apps already installed keep opening these links, because the domain is the same and Clearlook now serves the files phones check. Ship an app update with the Clearlook SDK before Google shuts the service down on 11 January 2027: until then, the old Firebase SDK in installed apps can still read links, and after that it can't.

If Firebase Auth email links use the same domain, give them their own name first: see [Firebase Auth email links](/app-links/auth). Clearlook never answers `/__/auth/`.
