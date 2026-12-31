---
title: Session replay
description: Watch what visitors did on your site, with every word, input and image hidden before it leaves their browser.
icon: circle-play
order: 21
---

# Session replay

Session replay lets you watch what a visitor did on your site: where they clicked, what they scrolled past, where they got stuck. Text, inputs and images stay hidden. The recording is made from the page's structure, not a video, and the hiding happens in the visitor's browser before anything is sent.

## Turn it on

Replay starts switched off. On the Replays page, an admin presses **Turn on replay**. Nothing else to install: the script you already have loads the recorder only for a session that will be recorded.

Clearlook records only visitors who agreed to tracking. Add this line where your consent banner says yes:

```js
clearlook.setConsent('granted')
```

Visitors who haven't agreed are still counted, without a recording. Calling `clearlook.setConsent('denied')` stops the recorder and drops what wasn't sent yet. Browsers that send Do Not Track are never recorded, and neither is a visitor who opted out.

To keep replay off on one site whatever the project says, add `data-replay="false"` to the script tag.

## Settings

Open **Settings** on the Replays page (admins only). Changes reach browsers within a minute.

| Setting | Choices |
|---|---|
| Record sessions | On or off |
| Record | 100%, 50%, 25%, 10% or 1% of sessions. Picked at random per session, the same way in the browser and on the server. |
| Keep recordings | Every length, or 2, 5, 10 or 15 seconds or longer. Shorter visits are dropped in the browser and never sent. New projects start at 5 seconds. |
| Delete recordings after | 7, 30, 90, 180 or 365 days. |
| Never record these pages | One address per line, up to 50. `*` matches anything, like `https://shop.test/account/*` |

The replay settings API also takes `url_triggers`: a list of addresses in the same form. When it has any, a recording only starts on a page whose address matches one of them.

## What is hidden

- Every piece of text is replaced with `*`.
- Every input is masked. A password field, or a card or one-time-code field, stays masked even if you try to show it.
- Images, SVG, video, audio and canvas are blocked.
- Page titles and placeholders are dropped. Query values and fragments in addresses become `*`, except `utm_` tags.

You choose what to show or hide with attributes in your HTML:

```html
<h1 data-replay-unmask>Pricing</h1>          <!-- show this text -->
<section data-replay-mask>...</section>      <!-- hide it again inside an unmasked part -->
<div data-replay-block>...</div>             <!-- leave it out entirely -->
```

The nearest attribute wins, and block beats mask beats unmask. Mention session recording in your privacy policy.

## What else is kept

- Clicks, including rage clicks, dead clicks and slow clicks.
- Console warnings and errors.
- Network requests: address, type, timing, size and status. Never the content.

A recording ends after 60 minutes, or after 15 minutes with nothing happening.

## Watch a recording

The Replays page lists recordings with who, where they landed, how long, clicks, errors and frustrated clicks. Filter by range (24 hours to 90 days), by a page they visited, or by a person's id or email. Sort by newest, longest, most active, most errors or most frustrated.

Open one to play it. The track has one part per page, with dots for events, errors and frustration. You can:

- Jump 10 seconds, play at 0.5x to 8x, and skip quiet parts (press S).
- Read Events, Console, Network and About beside the player.
- Leave comments at a moment for your team.
- Copy a link at the current moment, or share a public link that lasts a day, a week, a month or until turned off.
- Add recordings to a collection, like "Checkout bugs".

A person's profile also shows their recent recordings.

## On the free server

Each site can start 1,000 new recordings a month, and each recording is kept up to 14 days. A longer setting is refused there. Keep your own copy, or run Clearlook yourself, to keep them longer. See [the free server's limits](/limits).
