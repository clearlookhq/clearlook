---
title: Revenue
description: See which sources and posts bring paying customers, from Paystack, Stripe, Flutterwave and more.
icon: banknote
order: 20
---

# Revenue

The Revenue page shows which sources and posts bring paying customers. Each payment is tied to the visit that led to it, so a sale reads "Instagram" or "Google", not just an amount. Clearlook never asks for a secret or API key. It only takes a webhook signing secret, which can check that an event came from your provider and nothing more.

It works with Paystack, Stripe, Flutterwave, Lemon Squeezy, Paddle and Polar. Bank transfers and cash can be added by hand.

## How a payment finds its visit

The script already notices Paystack payments on your pages. When Paystack's popup says a payment succeeded, or a visitor comes back from Paystack's page with `?reference=` in the address, the script records the reference. It also adds the visitor to the checkout's metadata, so Paystack's own signed event names who paid.

The browser never decides how much was paid. An amount seen on the page only shows as "seen on your pages, not yet confirmed". The confirmed amount always comes from the provider's signed webhook.

The script also helps with other checkouts, without code:

- Stripe Payment Links (`buy.stripe.com`) get the visitor as `client_reference_id`. A Checkout return page with `?session_id=cs_...` is noted too.
- Lemon Squeezy buy and checkout links get `checkout[custom][clearlook_vid]`.
- Paddle.js `Paddle.Checkout.open` gets the visitor in `customData`.
- A plain HTML form marked `data-clearlook-checkout` gets a hidden `clearlook_vid` field (and `clearlook_uid` when someone is identified).

If you start payments in your own server code, read the visitor's ids in the browser right before checkout and pass them along:

```js
const ids = window.clearlook?.checkout?.() ?? {}   // { clearlook_vid, clearlook_uid }
```

Then add them where your provider takes extra data:

| Provider | Where the ids go |
|---|---|
| Paystack | `metadata: { clearlook_vid, clearlook_uid }` on `POST /transaction/initialize`. Popup / InlineJS needs nothing. |
| Stripe | `client_reference_id: clearlook_vid` and `metadata: { clearlook_vid, clearlook_uid }` on the Checkout Session. For subscriptions also `subscription_data.metadata`, so renewals carry it. |
| Flutterwave | `meta: { clearlook_vid, clearlook_uid }` in `FlutterwaveCheckout({...})` or the `/payments` call. |
| Lemon Squeezy | `checkout_data.custom: { clearlook_vid, clearlook_uid }` |
| Paddle | `custom_data: { clearlook_vid, clearlook_uid }` |
| Polar | `metadata: { clearlook_vid, clearlook_uid }` |

Never block or delay checkout if Clearlook isn't loaded. When the ids are missing, send nothing extra. Each setup screen also has **Copy prompt for your coding agent**, which writes these steps for you.

A payment is credited to a visit from the 90 days before it. A payment with no source shows as **Unknown**, never "Direct". It often comes from WhatsApp or DMs.

## Connect a provider

On the Revenue page, press **Connect payments** (admins only). Pick the provider, then pick **Test mode** or **Live mode**. Each mode has its own address, so set up both when you are ready. A test mode payment works for checking.

### Paystack

Clearlook asks one question: **Do you already use a Paystack webhook?**

**No.** Use Clearlook's webhook address:

1. Paste the address into Paystack: Settings, API Keys & Webhooks, Test (or Live) Webhook URL.
2. Paste the webhook signing secret into Clearlook. It's under Developers, API configuration, and starts with `whsec_`.

**Yes, my server uses it.** Your server keeps its webhook and forwards each Paystack event to Clearlook with a key that can only record revenue. Press **Make the key**. It is shown once, so keep it in your server's settings. Making a new key stops the old one.

```js
// in your Paystack webhook handler, after your own signature check:
await fetch("<your forward address>", {
  method: "POST",
  headers: { "Authorization": "Bearer <your key>", "Content-Type": "application/json" },
  body: rawBody, // Paystack's body, as it came
})
```

Don't wait for it before answering Paystack, and ignore its errors.

**Past payments.** Upload Paystack's transactions export (Transactions, Export). The last 90 days are added, and the same file twice changes nothing.

### Stripe

1. Add the endpoint Clearlook shows in Stripe: Developers, Webhooks, Add endpoint.
2. Send these events: `checkout.session.completed`, `invoice.paid`, `charge.refunded`, `customer.subscription.deleted`, `invoice.payment_failed`.
3. Paste the endpoint's signing secret (it starts with `whsec_`).

### Flutterwave, Lemon Squeezy, Paddle and Polar

Add the address Clearlook shows in the provider, send the listed events, then paste the signing secret.

| Provider | Where | Events |
|---|---|---|
| Flutterwave | Settings, Webhooks: paste the address and set a Secret hash. Paste the same hash in Clearlook. | `charge.completed` |
| Lemon Squeezy | Settings, Webhooks, add a webhook with a signing secret you choose. | `order_created`, `order_refunded`, `subscription_payment_success`, `subscription_cancelled`, `subscription_payment_failed` |
| Paddle | Developer tools, Notifications, new destination. Copy its secret key (`pdl_ntfset_...`). | `transaction.completed`, `adjustment.created`, `adjustment.updated`, `subscription.canceled`, `transaction.payment_failed` |
| Polar | Settings, Webhooks, add an endpoint (Raw format). Copy its secret. | `order.paid`, `order.refunded`, `subscription.canceled`, `subscription.past_due` |

If you paste an API key by mistake, Clearlook refuses it and asks for the signing secret instead.

### A sale paid another way

**Add a sale** records a bank transfer, cash or anything paid outside a connected provider: amount, currency, date, and where they came from if you know it.

## What the page shows

- **Four cards:** Revenue, Customers, Revenue per visitor and Visitors, each with its change on the period before.
- **Where the money came from:** one row per source, with customers, revenue and share. Click a row to see its campaigns or first pages, its customers, and each customer's path (arrived, came back, paid, renewed, refunded).
- **Found you** or **Closed the sale:** credit goes to where each customer first came from, or to the last source before each payment.
- **Sent visitors, no sales yet:** sources that brought visitors but no payments.
- **After refunds** or **Before refunds**, and **Live** or **Test** payments.
- Renewals, refunds and exact amounts count once a provider is connected.
- **CSV** downloads the payments.

You can also turn on **Ask customers where they heard of you**: one tap right after paying, once per customer. Answers show beside each source, never instead of it.

## Currency

Money is shown in one currency: the one most of your payments came in. Payments in other currencies are converted at each payment's day's rate (rates by Exchange Rate API).
