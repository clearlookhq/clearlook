---
name: set-up-clearlook
description: Sets up Clearlook tracking on a website or app: adds the script or SDK, sets up goals, connects uptime monitoring, and checks events are arriving. Use when the user wants to install, add, connect, or set up Clearlook or analytics on a site.
---

# Set up Clearlook

Project: `{{.Project}}`{{if .Domain}} ({{.Domain}}){{end}}.

1. **Detect the stack** from the user's repository: the framework (Next.js, Nuxt, Astro, plain HTML, WordPress…) and where the root layout or `<head>` lives. Don't search the user's computer outside the project they opened.
2. **Get the tag** with `clearlook:get_install_config` and add it once, in the root layout's `<head>`, exactly as given. The latest tag updates itself; offer the pinned tag with an integrity hash only if the user asks for it.
3. **Propose goals** from the site's pages (sign-up, checkout, contact). Creating a goal is a change: show the list and ask before making them.
4. **Offer an uptime monitor** for the home page, the same way.
5. **Check it works:** after the user deploys, `clearlook:verify_install` with wait_s 120. Say "Tracking works: first visit seen at 14:02", or what to fix.

## Gotchas

- Keep `defer` and `data-key` exactly as given. Don't add the npm package as well as the tag: that counts every visit twice.
- A Content-Security-Policy must allow the Clearlook host in `script-src` and `connect-src`.
- Identifying signed-in users needs the visitor's consent; ask the user how their site handles consent before adding it.
