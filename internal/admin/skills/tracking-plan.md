---
name: clearlook-tracking-plan
description: Keep an app's Clearlook tracking in sync with its code, using clearlook.plan.json and platform scan.
---

# Keep tracking in sync

The app's tracking plan lives in `clearlook.plan.json` at its root: the events it sends, the goals made from them and the funnels made from those goals. `platform scan` builds and checks it on this machine; no code is sent anywhere.

## When you build or change a feature

1. Add a `window.clearlook.capture('event_name', { ... })` call where the thing happens (signed up, started a trial, paid, invited someone). Use snake_case, past tense, and only properties that are not personal data.
2. Run `platform scan --write`. The new event appears in the plan as `tracked`, with the file and line. If it is a step people care about, add a goal for it to the plan's `goals` (kind `event`, match the event name), and to a funnel's `steps` if it belongs in one.
3. Run `platform scan --check`. It fails when an event the plan lists as tracked is no longer sent; put the call back, or remove the event from the plan if that is on purpose.
4. When the person agrees, run `platform scan --apply` to create the new goals and funnels in the project. It shows what it will add and asks first; a second run adds nothing.

## Rules

- Never remove or rename a tracked event without saying so: dashboards, goals and funnels depend on its name.
- Payments are counted from the payment provider, not from a browser event: pass `window.clearlook.checkout()` to the checkout and use a goal of kind `payment`.
- If the code also sends to PostHog, Google Analytics, Plausible or Mixpanel, keep those calls unless the person asks to move over; `platform scan` lists them and links the switch guide.
- In CI, add `platform scan --check` so removed tracking fails the build with a clear message.
