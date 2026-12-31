---
title: Feature flags and experiments
description: Turn features on for some people, roll them out slowly, switch them off in seconds, and test which version works better.
icon: toggle-right
order: 23
---

# Feature flags and experiments

A feature flag lets you turn a feature on for some people, roll it out slowly, and switch it off in seconds, without a deploy. An experiment is a flag with a question: split people between versions, pick the number that should move, and get a plain verdict.

## Add a flag

On the Feature flags page, press **Add flag**. Start from a template (Kill switch, Gradual rollout, Team only, Beta group, New visitors only, One country first, Mobile only, Paying customers only, A/B test, Pricing page test, Remote config, Maintenance banner) or start blank. Give it a name and a key: the key is what your code asks for.

Pick a kind:

| Kind | Returns |
|---|---|
| On or off | `true` or `false` |
| Variants | One variant key, like `control` or `test`. For A/B tests. |
| Config | JSON settings your code reads, changeable without a deploy. |

A flag starts switched off, so nobody sees it until you turn it on.

## Rollout and targeting

Under **Targeting**, add rules. Rules are checked top to bottom. The first one that matches and lets the person in decides what they get. Each rule has:

- **Conditions** on a person, an account or a device property, like `email` ends with `@shop.example`.
- **Rollout:** the share of matching people let in.
- **Serve:** the variant they get.

Anyone no rule lets in gets the default variant. With Variants, each variant has a share, and the shares must make 100%.

Properties come from your own code and the visitor's browser:

- **Person:** what you pass to `clearlook.identify(id, traits)`.
- **Account:** what you pass to `clearlook.group(type, key, traits)`.
- **Device:** `language`, `screen_width`, `pathname`, `host`, `referrer`, `country`, and `new_visitor` (first seen on this device in the last 30 minutes).

Conditions can say is, is not, is one of, is none of, contains, does not contain, starts with, ends with, matches pattern, more or less than, before or after, version at least or below, is set and is not set.

**Target groups** name an audience once, like your team or paying customers, so any flag can point at it. Build one from rules, or from a cohort in People (kept in step every 5 minutes).

If something goes wrong, **Kill** the flag with a reason. Everyone gets the default within seconds, whatever the rules say. You can undo it. Every change is kept in the flag's activity and can be reverted. **Test a person** shows what one person gets, and why.

## Read flags in the browser

The script loads flags only on a site that has active flags. When you have them, the tag you copy from the app includes `data-flags="true"`:

```html
<script defer src="https://app.clearlook.dev/s/latest/w.js" data-key="pk_live_..." data-flags="true"></script>
```

Then read a flag anywhere:

```js
if (clearlook.flag('new-checkout')) showNewCheckout()

const variant = clearlook.flag('pricing-test', 'control')   // with a fallback
const settings = clearlook.flagPayload('remote-config')      // a variant's JSON
```

Flags are checked in the browser, so reading one makes no request. Until the rules arrive, `flag()` returns your fallback. Other calls:

| Call | What it does |
|---|---|
| `clearlook.flagsReady(ms)` | Resolves when the rules are in. After `ms` (2000 by default), your fallbacks stand. |
| `clearlook.onFlags(cb)` | Calls `cb` with every flag's value when loaded and whenever one changes. Returns a stop function. |
| `clearlook.allFlags()` | Every flag's value, without counting anyone as having seen them. |
| `clearlook.refreshFlags()` | Fetches the rules again now. |

Flags are worked out again after `identify`, `group` and `reset`. Nothing is stored on the device. Reading a flag records who saw which variant, shown under **Who saw it** for the last 30 days.

## Read flags on a server

`POST /v1/flags/evaluate` works out flags on the server for code that can't run the browser script. Send the key and the visitor:

```
curl -X POST https://app.clearlook.dev/v1/flags/evaluate \
  -H "Content-Type: application/json" \
  -d '{"key":"pk_live_...","device_id":"d_123","user_id":"usr_123","properties":{"person":{"email":"ada@shop.example"}},"flags":["new-checkout"]}'
```

Leave out `flags` to get every flag. The answer has each flag's `variant`, `value`, `payload` (if any) and `reason`.

## Experiments

On the **Experiments** tab, press **New experiment**:

1. Pick a flag with two or more variants. Its rules decide who is in.
2. Name it, and write what you expect (optional).
3. Pick the variant to compare against.
4. Pick **the number that should move**: an event, a goal, or revenue per visitor (confirmed payments after each person saw the flag).
5. Set the smallest change worth finding. Smaller changes need more people before there's a verdict.
6. Add a guardrail if you like. If it gets clearly worse, the verdict says stop.

Starting switches the flag on and counts everyone who sees it. Each person counts from the first time they saw a variant. Results refresh every 6 hours, or press **Refresh now** (at most once every 10 minutes). Checking every day is safe.

The verdict is **Ship**, **Keep running** or **Stop**, in one sentence. It waits until each variant has at least 100 people, and is replaced by the check that failed when something looks wrong, like the split being off.

When you **End** an experiment, record the decision. Shipping a variant gives it to everyone the flag reaches. Stopping changes nothing. You can set a date to take the flag out of the code: after it, the flag shows as stale.

## On the free server

Flags are unlimited. Each site can run 10 experiments at once. End one to start another, or run Clearlook yourself for no limit. See [the free server's limits](/limits).
