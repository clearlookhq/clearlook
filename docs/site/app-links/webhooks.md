---
title: Link webhooks
nav: Webhooks
description: Signed webhooks for taps, installs, first opens, conversions, invites and broken links, retried when your server is down, with a log of every delivery.
icon: webhook
order: 25.76
---

# Link webhooks

Clearlook posts a JSON message to your server when something happens to your links: a tap, an install, a first open, a sign-up or payment, an invite that counts, or a link that stops working.

## The events

| Event | Sent when |
| --- | --- |
| `link.click` | Someone taps a link. Link previews, bots and AI assistants are left out. |
| `link.install` | The store credits an install to a link: Android's install referrer, or an iPhone whose app turned on opening the link after an install. Once per tap. |
| `link.first_open` | The app's first open came from a link. A replayed install link is not sent again. |
| `link.conversion` | Someone who came from a link signs in for the first time, or pays, within 30 days of their first tap. Sent once per person and payment, within about 5 minutes. |
| `referral.qualified` | A friend someone invited did the rewarded thing ([Referrals](/app-links/referrals)). |
| `link.health_failed` | A link's daily check failed: its page, its store listing, or the files phones read. |

## Add one

In Links, Apps, Webhooks: Add webhook, paste the address, tick the events. Or with a project key (Settings, Keys):

```bash
curl -X POST https://app.clearlook.dev/api/v1/webhooks \
  -H "Authorization: Bearer $CLEARLOOK_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"url": "https://api.yourapp.com/clearlook", "events": ["link.install", "link.conversion"]}'
```

The answer holds the signing secret, `whsec_…`. It is shown once: keep it with your other secrets. The address must be https and on the public internet. Up to 10 webhooks per project.

Change the address or the events with `PATCH /api/v1/webhooks/{id}`, and remove one with `DELETE /api/v1/webhooks/{id}`. The secret stays the same when you change it.

## What a message looks like

Every message has the same envelope. `data` depends on the event:

```json
{
  "type": "link.conversion",
  "id": "msg_4f1c0e2a9b7d3e6f8a1b2c3d",
  "project_id": 42,
  "created_at": "2026-12-16T18:42:33.702Z",
  "data": {
    "link_id": "lnk_01jf3k9x2m",
    "kind": "paid",
    "device_id": "4b1f…",
    "user_id": "user_42",
    "amount_minor": 999,
    "currency": "usd",
    "provider": "stripe",
    "payment_id": "pi_3QK…",
    "at": "2026-12-16T18:40:01Z"
  }
}
```

| Event | `data` |
| --- | --- |
| `link.click` | `link_id`, `click_id`, `slug`, `domain`, `via`, `to`, `os`, `device`, `country`, `referrer`, `at` |
| `link.install` | `link_id`, `slug`, `domain`, `click_id`, `platform` (`android` or `ios`), `at` |
| `link.first_open` | `link_id`, `click_id`, `device_id`, `user_id` when the app set one, `os`, `device`, `country`, `at` |
| `link.conversion` | `link_id`, `kind` (`signed_in` or `paid`), `device_id`, `user_id`; for `paid` also `amount_minor` (less refunds, in the currency's smallest unit), `currency`, `provider`, `payment_id`; `at` |
| `referral.qualified` | `referral_id`, `referrer_user_id`, `invitee_user_id`, `event`, `source`, `link_id`, `joined_at`, `qualified_at` |
| `link.health_failed` | `link_id`, `slug`, `domain`, `failed` (each failed part and what was wrong), `at` |

No message carries an IP address or a raw user agent. `user_id` is your app's own id, from `setUserId` or `identify`.

## Check the signature

Each message carries the Standard Webhooks headers: `webhook-id`, `webhook-timestamp` and `webhook-signature`. The signature is `v1,` and then the base64 HMAC SHA256 of `id.timestamp.body`, keyed with the secret after `whsec_`, base64 decoded. Any Standard Webhooks library checks it:

```ts
import { Webhook } from 'standardwebhooks'
const msg = new Webhook(process.env.CLEARLOOK_WEBHOOK_SECRET.replace('whsec_', '')).verify(rawBody, headers)
```

Answer with any 2xx within 10 seconds: take the message, answer, then do the work. Use `webhook-id` to ignore a message you already handled, because a retry sends the same id.

## Try it

Send test in the dashboard posts a sample of the event to your address now and says how your server answered. With the API:

```bash
curl -X POST https://app.clearlook.dev/api/v1/webhooks/wh_…/test \
  -H "Authorization: Bearer $CLEARLOOK_API_KEY" \
  -d '{"event": "link.conversion"}'
```

A test message has `"test": true` and a `webhook-id` starting `msg_test_`. It is tried once.

## Retries

A message that fails is tried 5 more times: after 1 minute, 5 minutes, 30 minutes, 2 hours and 6 hours, then marked failed. An answer of 404 or 410 stops at once, as does an address that points to a private network.

## The log

Open a webhook in the dashboard to see its last 100 messages, each with its tries, your server's answer and the body. A failed one has Send again. With the API, `GET /api/v1/webhooks/{id}/deliveries` lists them and `POST /api/v1/webhooks/{id}/deliveries/{delivery}/retry` sends a failed one again.

## From an AI agent

The Clearlook MCP server has `list_link_webhooks`, `add_link_webhook`, `change_link_webhook`, `remove_link_webhook` and `test_link_webhook`.
