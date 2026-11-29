---
name: clearlook-errors-sourcemaps
description: Error tracking with any Sentry SDK, and source map upload, for Clearlook.
---

# Errors and source maps

- **DSN:** from `get_install_config`, or Errors › Set up in the dashboard. Any Sentry SDK accepts it unchanged.
- **Release:** the SDK's `release` is the deploy's commit SHA, the same value used for the upload below.
- **Upload:** `curl -H "Authorization: Bearer $PLATFORM_CLI_TOKEN" -F map=@dist/assets/app.js.map -F release=$SHA -F url='~/assets/app.js' {{BASE}}/api/projects/<id>/sourcemaps`, once per `.map` file, in CI after the build. Maps carrying a `debugId` need no `release` or `url`.
- **Secrets:** `PLATFORM_CLI_TOKEN` is a `pat_` or `svc_` key stored in CI and production secrets, never in client code. A missing secret silently skips uploads, so stacks stay minified.
- **Not public:** `.map` files are uploaded, then removed from the deployed output.
