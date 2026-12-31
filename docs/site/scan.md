---
title: A tracking plan from your code
nav: Tracking plan
description: platform scan reads your app on your machine, suggests what to track and keeps it in sync.
icon: scan-search
order: 32
---

# A tracking plan from your code

`platform scan` reads your app's code on your own machine and writes down what is worth tracking. Nothing is uploaded, and it works offline.

```sh
platform scan            # print the plan
platform scan --write    # save it to clearlook.plan.json
platform scan --apply    # create its goals and funnels in your project (asks first)
platform scan --check    # in CI: fail if tracking was removed
```

## What it finds

- **Your framework and pages:** Next.js, SvelteKit, Nuxt, Astro and plain HTML, with the URL of every page.
- **The flows worth a goal:** product pages, cart, pricing, sign up, onboarding, checkout and the thank-you or payment return page. Dynamic pages like `/shop/[slug]` become `/shop/*`.
- **Tracking already there:** `clearlook.capture` calls are marked tracked; PostHog, Google Analytics, Plausible, Mixpanel, Segment and Amplitude calls are listed with a link to the matching [switch guide](/switching), and their key events are suggested.
- **Payments:** Stripe, Paystack, Paddle, Lemon Squeezy, Polar and Flutterwave. When it finds one, the plan ends its funnel in a confirmed payment.

## The plan file

`clearlook.plan.json` holds `events`, `goals` (a page, an event or a payment) and `funnels` (goal names, in order). Edit it freely: a rescan keeps your goals, funnels and the events you added, and marks a tracked event that left the code as `missing`.

`--apply` compares the plan with your project and adds only what is not there yet, so you can run it as often as you like.

## In CI

```yaml
- run: platform scan --check
```

It fails with the name of each event the plan says is tracked but the code no longer sends.

## With a coding agent

The [tracking plan skill](/skills/tracking-plan/SKILL.md) tells Claude Code, Cursor and other agents to add a capture call for each new feature, update the plan and run the check.
