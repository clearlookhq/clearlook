---
name: clearlook-setup
description: How Clearlook analytics, error tracking and uptime are added to a web app, and how to confirm data arrives.
---

# Adding Clearlook to an app

Server: {{BASE}} (this install)

{{PROJECT}}
## What setup involves

1. **Keys.** A project has a write key (prefix `pk_`). It is public: it only sends data in, so it belongs in client code. Personal keys (`pat_`) and service keys (`svc_`) are secrets and never go in client code. Without the project block above, the write key comes from the MCP tool `get_install_config`, or from Settings › Connect your site at {{BASE}}.
2. **The script.** One tag in the `<head>` of every page, exactly as `get_install_config` (or the project block) gives it, with `defer`, `integrity`, `crossorigin` and `data-key` kept: it pins one version with its hash, like
   `<script defer src="{{BASE}}/s/0.3.3/w.js" integrity="sha384-…" crossorigin="anonymous" data-key="pk_…"></script>`
   In a framework it goes in the root layout or `index.html`, once. It records page views by itself, including route changes in single-page apps.
3. **Add it once.** A second copy of the tag (for example in a component that remounts) double counts.
4. **Users (do this when the app has sign-in).** The default mode keeps no ids and sets no cookies, so it needs no consent banner. Identified mode starts after `clearlook.setConsent('granted')`; after that, `clearlook.identify(userId)` takes the app's own user id once someone signs in. Ids come from the app's own users table, never generated on the server. `clearlook.reset()` runs on sign-out. Identified mode needs the visitor's agreement: `setConsent('granted')` is wired to the app's own consent banner or settings when it has one; when it has none, the person is asked how they want to handle it before anything is added.
5. **Custom events (always offered).** The app's code is read for the three or four moments that matter most (signing up, starting a trial, paying, inviting someone), the list is shown to the person, and the ones they keep get `clearlook.capture('Signed up', { plan: 'pro' })` where each happens. Names read as past-tense actions in plain words. Names starting with `$` are reserved for the script.
6. **Errors.** Any Sentry SDK works with the project's DSN. Source maps upload to `POST {{BASE}}/api/projects/<id>/sourcemaps` with a `pat_` or `svc_` key kept in the deploy's secrets (see the `errors-sourcemaps` skill).
Setup is finished when page views arrive and steps 4 and 5 are either done or the person has said they do not apply. The dashboard's setup checklist ticks each one by itself.

7. **Checking it works.** After deploy and one visit to the site, data shows within seconds. The MCP tool `verify_install` (with `wait_s: 60`) and `platform verify` report each check, and the fix for any that fail.

## Known pitfalls

- The key belongs to a different project than the one being looked at (common when an MCP default project differs).
- The script is added in a component instead of the root, so it loads late or twice.
- A Content-Security-Policy blocks `{{BASE}}`: it needs adding to `script-src` and `connect-src`.
- A consent manager holds the script back until accepted.
- `identify` is called without `setConsent('granted')`, so it is ignored.

## Framework skills

{{SKILLS}}
