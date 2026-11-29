# Clearlook on Railway (YC-16)

Railway templates are made once in the Railway dashboard (Templates, New template), not from a file.
Use exactly these settings; the "Deploy on Railway" button then points at the template's link
(`https://railway.com/deploy/clearlook`), which goes in `SELF_HOST` in
`apps/app/web/components/SelfHost.tsx`.

| Setting | Value |
|---|---|
| Service | One service from the Docker image `ghcr.io/clearlookhq/clearlook:latest` (pin a version tag per release) |
| Volume | Mounted at `/data` |
| Public networking | Generate a domain (Railway passes it as `RAILWAY_PUBLIC_DOMAIN`; Clearlook uses it as its address) |
| Port | Railway's `PORT` (Clearlook listens on it by itself) |
| Health check | `/health` |
| `PLATFORM_SETUP_CODE` | `${{secret(32)}}`: the owner's one-time setup code, shown under Variables |
| `PLATFORM_DATA_DIR` | `/data` |
| `TLS_MODE` | `off` (Railway serves HTTPS) |
| `SMTP_URL`, `SMTP_FROM` | Optional, with a description: outgoing email for alerts and invites |

Retention for Railway's Hobby plan (5 GB of storage): 30 days of full detail, 13 months of totals,
replays kept 7 days. Clearlook's disk meter shows use in Settings, Server.

Cost line on the card: "Railway's Hobby plan is $5 a month and includes $5 of usage. Hobby allows
up to 5 GB of storage, which suits small sites."

Test before publishing: a fresh Railway account deploys, the setup code opens the owner screen, the
first event arrives within 5 minutes, and a redeploy keeps the data.
