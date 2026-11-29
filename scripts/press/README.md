# Press images

The Vercel Marketplace pictures (`apps/app/web/public/press/vercel-1.png` … `vercel-4.png`,
served at `https://app.clearlook.dev/press/…`), made from the real app and a real Claude Code
session. Run this again after a UI change.

1920×1080 PNG, light app on the brand sky, rendered by Chrome through Playwright at scale 1.
The app inside is captured at 2x and only ever cropped, never redrawn.

## 1. A server with the calm sample

A local Clearlook with a fresh data folder, the calm sample (`PLATFORM_SAMPLE_CLEAN=1`: no
planted problems, releases named by short commit, two goals and a funnel, three checks with a
week of history and one past outage) and no live uptime checks (`PLATFORM_UPTIME_OFF=1`, since
the sample's addresses are made up).

```sh
D=$(mktemp -d)
go build -o "$D/platform" ./cmd/platform
# a demo user (Sam Rivera, sam@tandem.example) in a team called Tandem, with a password and a
# full-access key written to $D/data/.seed (mode 600). Any way of making a user works.
PLATFORM_SAMPLE_CLEAN=1 PLATFORM_UPTIME_OFF=1 "$D/platform" serve -dev \
  -addr 127.0.0.1:8240 -base-url http://localhost:8240 -data-dir "$D/data"
```

Sign in as the demo user and choose **Explore sample data** (or `POST /api/orgs/{id}/demo`).
It fills in about two minutes.

## 2. Wait an hour, then ask Claude Code

The sample's history is sent all at once, so for the first hour Clearlook rightly reports its
events as arriving hours late, and the AI says so. After an hour only live events count.

```sh
# mcp.json: {"mcpServers":{"clearlook":{"type":"http","url":"http://localhost:8240/mcp",
#            "headers":{"Authorization":"Bearer <the key from .seed>"}}}}   (keep it mode 600)
python3 scripts/press/session.py mcp.json
```

It records every byte a real `claude` session draws while answering "Did my last deploy break
anything?" with only the Clearlook tools allowed.

## 3. Pictures

```sh
PRESS_SEED="$D/data/.seed" node scripts/press/shots.mjs   # the app, cropped
node scripts/press/terminal.mjs                           # the session, drawn by xterm.js
node scripts/press/frames.mjs                             # the four frames
```

Intermediate files go to `scripts/press/.out/` (ignored by git). The headlines, lines and
placement of each crop are the `FRAMES` list at the top of `frames.mjs`.
