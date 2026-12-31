---
title: QR codes
nav: QR codes
description: Print a QR code once and change where it goes later. Every link comes with one, counted apart from taps.
icon: qr-code
order: 25.7
---

# QR codes

Every link has a QR code. It holds the short link, not the page, so you can change where the link goes after the code is printed: open the link and change its page under **Settings**. Codes on posters, packaging and receipts keep working.

## Get one

On a link's page, **More › Download QR for print (SVG)** gives a vector file any printer takes, and **Download QR image (PNG)** a picture for screens. Pick colours and round dots under **QR code** on the same page. Clearlook refuses colours too close to read.

From your code:

```
GET /api/v1/links/{id}/qr?project=12              SVG
GET /api/v1/links/{id}/qr?project=12&format=png&size=1024
```

Also `fg` and `bg` (colours like `%23000000`), `shape` (`square` or `round`) and `ec` (error correction `L`, `M`, `Q` or `H`; use `H` when a logo covers part of the code). Each link's API answer carries its `qr_url`.

## Scans are counted apart

The code holds the link with `?qr=1` added, so a scan counts as a **QR scan** on the link's page and in `$link_via` = `qr`. A scan with no campaign tags is tagged `utm_source=qr`, so your site's analytics show it too. Scans open the app like any tap: phones with the app go straight to the screen.

## Sent on WhatsApp instead

To share the same link in chats, use **Share on WhatsApp** on the link's page. Taps from it are counted as WhatsApp, the way scans are counted as QR. See [Share on WhatsApp](/deep-links#share-on-whatsapp).

## On a computer

When someone opens an app link on a computer, Clearlook shows the link's QR code to scan with their phone, unless you set a page for computers.

## Print well

- At least 2 cm (0.8 in) across for something held in a hand, and about one tenth of the reading distance for a poster.
- Leave a white border four dots wide around it.
- Test the printed proof with an iPhone and an Android phone before printing many.
