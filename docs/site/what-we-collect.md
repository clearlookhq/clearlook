---
title: What the script collects
nav: What we collect
description: Every field Clearlook's website script sends, what it never sends, and how a visitor opts out.
icon: list-checks
order: 42
---

# What the script collects

This is everything the website script (`w.js`) sends, field by field. Nothing else leaves the visitor's browser.

## On every event

| Field | What it is |
|---|---|
| `$current_url`, `$pathname`, `$host` | The page address, with tracking and sign-in parameters removed |
| `$title` | The page title, cut at 200 characters |
| `$referrer` | The page that linked here, cleaned the same way |
| `$screen_width`, `$screen_height`, `$viewport_width` | Screen and window size in pixels |
| `$language`, `$timezone` | The browser's language and time zone |
| `$gpc` | Present when the browser sends Global Privacy Control |
| `$release` | The deploy the page came from, if your site sets one |

The server adds the country, region and city from the IP address, then drops the IP. It is never stored. Browser, system and device type come from the user agent.

## Events

| Event | Sent when | Extra fields |
|---|---|---|
| `$pageview` | A page opens, or a single-page app changes route | `$status` when the page failed to load |
| `$pageleave` | A page is left or hidden (once per page) | `$scroll_depth` (0 to 100), `$engaged_ms` (time in view) |
| `$contact` | A tap on a WhatsApp, phone, text, email, Telegram, Messenger or DM link, or a form with an email, phone or message box is sent | `channel`, `link_host` (like `wa.me`), `form` (its id or name) |
| `$web_vitals` | A page is hidden | Page speed in milliseconds |
| Your own events | Your site calls `clearlook.capture()` | What your site sends |

Outbound links, downloads and form names are sent only when you turn them on in the tag.

## Never sent

- No cookies, and no fingerprinting.
- Never the phone number, email address or message from a contact link.
- Never what anyone types into a form.
- No IP address is stored.
- No visitor ID across days, unless your site asks the visitor for consent and calls `setConsent('granted')`.

Replays and heatmaps are off until you turn them on, and replays mask all text and inputs by default.

## Opting out

A visitor can stop being counted on your site in their browser:

- **A link:** any page of your site with `#clearlook-optout` at the end, like `https://example.com/privacy#clearlook-optout`. `#clearlook-optin` undoes it.
- **A button:** call `clearlook.optOut()`, and `clearlook.optIn()` to undo it.

Settings › Privacy has the link for your site and a privacy notice to paste into your own policy.
