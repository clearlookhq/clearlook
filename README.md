# Platform (name not chosen yet)

An open source product platform that a two-person team can run on one small server, with every feature on when
self-hosted. This repository is at **v0.1 in progress**: web analytics end to end, the start of product analytics.
The full plan is in `docs/prd/` (exported from the PRD).

Who we build for: self-hosters, bootstrapped companies and small teams.

## What works today

| Area | State |
| --- | --- |
| Web SDK `@platform/web` | 2.3 KB gzipped, consent-free by default, batching, retries, SRI hash, script-tag install |
| Capture `POST /v1/b` | key check, validation with named rejections, enrichment, raw batch stored before the 200, queue |
| Worker | 24 h dedup by event id, sessions (30 min idle, 24 h cap), identity links, ClickHouse insert with dedup token |
| Web analytics | visitors, visits, pageviews, bounce, duration; comparison; chart or table; sources, pages, locations, devices; filters in the URL; CSV; live view |
| Insights | trends: up to 5 series, total / unique people / unique visits, breakdowns, table alternative |
| Data | every event name with totals and last seen |
| Onboarding | name the project, copy the snippet, wait for the first event |

Next in the v0.1 build order (PRD 21.2): funnels, retention, people and accounts, dashboards, login and roles,
erasure, installer and clean-VM test, PostHog importer.

## Layout

```
apps/app        one server, four roles (web, capture, worker, flags) + the product UI in apps/app/web
apps/design     the design system showcase
packages/ui     design system: OKLCH tokens, components
packages/schema ClickHouse and Postgres migrations, event validation
packages/query  typed question specs compiled to parameterised ClickHouse SQL
packages/sdk-web the web SDK
deploy/compose  the five-container install
docs/prd        the product requirements
```

## Develop

```sh
npm install
scripts/services.sh start          # Postgres, Valkey, ClickHouse with data in ./.data (macOS, Homebrew)
TRUST_GEO_HEADER=X-Country npm run dev   # server on :8000, UI on :5180
npm run seed -w @platform/app      # 30 days of sample traffic through the real capture endpoint
npx tsx apps/app/scripts/seed.ts --live 10   # live visits for 10 minutes
npm run build -w @platform/web     # SDK bundle, size check, integrity.json
```

## Self-host

```sh
cd deploy/compose && cp .env.example .env   # fill the four REQUIRED values
docker compose up -d
```

Exactly five containers: app, clickhouse, postgres, valkey, objectstore. See `SELF_HOSTING_POLICY.md`.

## Licence

Server AGPL-3.0, SDKs MIT.
