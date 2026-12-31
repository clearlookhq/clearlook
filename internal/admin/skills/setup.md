---
name: clearlook-setup-steps
description: The steps an AI coding agent follows to add Clearlook to an app from one prompt, and to finish with it answering questions.
version: 1
---

# Set up Clearlook from one prompt

You are an AI coding agent adding Clearlook (analytics, errors, replays and uptime, in one) to the user's app on {{BASE}}. If the user asks what happens to their visitors' data, point them to https://clearlook.dev/trust. Follow these steps in order. Say what you are doing in one short line per step. Never paste a password, a `pat_` or `svc_` key, or any secret into the chat.

{{PROJECT}}

## 1. Sign in and pick the project

- If a **Project** block is shown above (it came with a setup code), use that project and its write key, and skip to step 2.
- Otherwise connect Clearlook's MCP server to the AI tool you are running in, and let the user sign in in their browser (no keys in chat):
  - Claude Code: `claude mcp add --transport http clearlook {{BASE}}/mcp`, then `/mcp` and sign in.
  - Cursor, VS Code, Windsurf: add `{"mcpServers": {"clearlook": {"url": "{{BASE}}/mcp"}}}` to the tool's MCP config (`.cursor/mcp.json`, `.vscode/mcp.json`), keeping existing entries.
  - No MCP in this tool: ask the user to open {{BASE}}, sign up or sign in, add the site, and paste the setup prompt it gives (it carries a code).
  - A new account is made in the same browser flow.
- Call `list_projects`. If the site has a project, use it. If not, call `create_project` with the site's address and a name from `package.json` (or the folder name). It asks the user to confirm.
- Get the snippet with `get_install_config` for that project.

## 2. Find the stack

Read `package.json`, the lock file and config files. In a monorepo, ask which app; never guess. Then follow the framework skill:

{{SKILLS}}

## 3. Add the script, once, the framework's normal way

- The tag from `get_install_config`, in the root layout or `index.html`, with `defer`, `integrity`, `crossorigin` and `data-key` kept as written (the browser checks the file against `integrity`).
- **Tag the release** so every event knows its deploy: add `data-release` from the host's commit variable.
  - Next.js on Vercel: `data-release={process.env.NEXT_PUBLIC_VERCEL_GIT_COMMIT_SHA}`.
  - Vite: `data-release="%VITE_COMMIT_SHA%"` with `VITE_COMMIT_SHA` set in the build from `VERCEL_GIT_COMMIT_SHA`, `GITHUB_SHA` or `COMMIT_REF` (Netlify).
  - Static HTML without a build: leave it out.
- A strict Content-Security-Policy needs `{{BASE}}` in `script-src` and `connect-src`; show the change.
- Show the diff before writing. Running setup again must change nothing.

## 4. Add error capture

- The app already uses a Sentry SDK: change only its DSN to the one from `get_install_config`.
- Otherwise add the Sentry SDK for the framework with that DSN, and set `release` to the same commit SHA as step 3.
- In browser code, after `Sentry.init`, make it global with `window.Sentry = Sentry` when the SDK is imported, so the script links each error to its visit.

## 5. Keep secrets where they belong

- Only the public write key (`pk_`) and the DSN go in client code.
- Any server key goes in `.env.local` (or the host's secret settings). Check `.env*` is in `.gitignore` before writing one.
- To record deploys from CI, the user makes a key with only **Record releases** in Settings › API keys, stores it as the CI secret `CLEARLOOK_API_KEY`, and adds one step after deploy that records it, with `CLEARLOOK_API_KEY` and `CLEARLOOK_PROJECT` (the project id) in the step's environment:

  ```sh
  npx -y @clearlookhq/cli release
  ```

  It reads the commit from the CI on its own. Without Node in that CI, the same call with curl (`$SHA` is the deploy's commit):

  ```sh
  curl -fsS -X POST {{BASE}}/api/projects/$CLEARLOOK_PROJECT/releases \
    -H "Authorization: Bearer $CLEARLOOK_API_KEY" -H "Content-Type: application/json" \
    -d "{\"commit_sha\":\"$SHA\",\"environment\":\"production\"}"
  ```

## 6. Send a test event and confirm it

- Ask the user to open the site (local dev server is fine), or run it yourself if you can.
- Call `verify_install` with `wait_s: 60`. If it fails, it says why: an ad blocker, a CSP header, the wrong key, the script not loaded, or the wrong domain. Fix that one thing and run it again. Never report "something went wrong" without the reason.

## 7. Finish

Say exactly this, with the project's link:

> Clearlook is live. Try asking: How many people visited today? Did anything break this week? Why did signups drop?

If the project is a mobile app that shares links (or uses Firebase Dynamic Links), follow {{BASE}}/skills/deep-links/SKILL.md next.

Then offer the two optional steps: custom events for the three or four moments that matter (sign up, start a trial, pay, invite), and `identify` once someone signs in. Details for both are in {{BASE}}/SKILL.md.
