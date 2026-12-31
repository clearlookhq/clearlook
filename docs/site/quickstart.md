---
title: Quickstart
description: Add Clearlook to a site in a few minutes, with your AI coding tool or by hand.
icon: rocket
order: 1
---

# Quickstart

Building a mobile app? Start with [Flutter](/flutter), [Android](/android), [iOS](/ios) or [React Native](/react-native).

## With your AI coding tool (recommended)

Paste this into Claude Code, Cursor, VS Code, Windsurf or any coding agent:

```text
Set up Clearlook in this app by following https://app.clearlook.dev/setup.md
```

The agent connects Clearlook to your AI tool (you sign in in your browser; no keys go into the chat), picks or creates the project, finds your framework, adds the script and error tracking, sends a test event and waits for it, then finishes with three questions to try.

Want it tied to one project from the start? In the app, open **Connect your site** and press **Set up with AI**. Its prompt carries a code for that project, valid for 30 minutes.

## By hand

1. Sign up at [app.clearlook.dev](https://app.clearlook.dev) and add your site. You get a write key starting `pk_`. It is public: it can only send data in.
2. Put one tag in the `<head>` of every page, once (in a framework, the root layout or `index.html`):

```html
<script defer src="https://app.clearlook.dev/s/0.3.3/w.js" integrity="sha384-…" crossorigin="anonymous" data-key="pk_live_…" data-release="COMMIT_SHA"></script>
```

Copy the exact tag from the app: it names one version with its `integrity` hash, so the browser refuses the file if a single byte differs. The app tells you when a newer version is out. `data-release` is optional: give it your deploy's commit SHA and Clearlook can tell which deploy changed something (see [Releases](/releases)).

3. Open your site once. The dashboard shows the visit within seconds.

## Next

- Send the events that matter: `clearlook.capture('Signed up', { plan: 'pro' })`.
- When people sign in: `clearlook.setConsent('granted')` from your consent banner, then `clearlook.identify(user.id)`.
- [Connect your AI app](/ai/connect) and ask: "How many people visited today? Did anything break this week?"
