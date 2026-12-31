# Clearlook release guard

A step for every app build. It reads the screens the new build opens from the app's code (go_router, auto_route, React Navigation, Expo Router, the Android manifest or the iOS link handling) and checks them against your live Clearlook app links. When the build drops a screen that live links still open, the step fails and says how many links and taps last week, and the fix:

```
✗ /product/:id: 340 live links, 2,100 taps last week   was at lib/router.dart:12
  This release removes /product/:id, used by 340 live links with 2,100 taps last week. Keep the screen, or move the links to /item/:id: platform links move /product/:id /item/:id.
```

The check changes nothing. It also writes a table to the job summary.

## Use it

```yaml
name: Release guard
on: [pull_request, push]
jobs:
  guard:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: clearlookhq/links-guard@v1
        with:
          api-key: ${{ secrets.CLEARLOOK_API_KEY }}
          project: "42"
          # keep the new screens once a build reaches main
          save: ${{ github.ref == 'refs/heads/main' }}
```

| Input | What it is |
|---|---|
| `api-key` | A key from **Settings › API keys**. A `:read` scope runs the check; `save` needs a `:write` scope. |
| `project` | The project id, from **Settings › Project**. |
| `host` | Your server, when you run your own. Default `app.clearlook.dev`. |
| `app` | The app's name, id, Android package or iOS bundle ID. Empty reads it from the code. |
| `working-directory` | The app's folder. Default the repo root. |
| `allow` | Screens this release drops on purpose, comma between, like `/old/:id`. |
| `save` | When the check passes, save the new screens, so the next build is checked against them. |
| `version` | The CLI version. Empty takes the latest. |

## Fix a failed check

- **Keep the screen.** Put the route back, or add one that redirects to the new screen.
- **Move the links.** After the new build's screens are saved, `platform links move /product/:id /item/:id` points every live link at the new screen. Each keeps its id and query, its short address and its stats.
- **Drop it on purpose.** Pass the screen in `allow`.

## Other CIs

The same check is one command. Set `CLEARLOOK_API_KEY`, `CLEARLOOK_PROJECT` and, for your own server, `CLEARLOOK_HOST`, then run this in the app's folder:

```
platform links guard
```

It exits 1 when the check fails.
