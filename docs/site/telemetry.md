---
title: Usage counts
description: The one anonymous heartbeat a self-hosted Clearlook sends each day, every field it carries, and how to turn it off.
icon: activity
order: 43
---

# Usage counts

A self-hosted Clearlook sends one small, anonymous heartbeat a day to Clearlook. It tells us how many copies are running, which versions need a security update, and which setup step people get stuck on. It never carries your domain, your address, your email or anything your visitors did.

The first heartbeat goes a day after your server first starts, so you can read this and turn it off before anything is sent. The hosted service at app.clearlook.dev never sends one.

## Every field it sends

| Field | Example | What it is |
| --- | --- | --- |
| `install` | `5f0c…-9e1d` | A random ID made on first start. It is tied to no account. |
| `version` | `0.1.2` | The Clearlook version. |
| `commit` | `b6cfaba` | The build it came from. |
| `host` | `docker` | Where it runs, guessed from what the host sets: railway, render, fly, cloud-run, cloudflare, kubernetes, docker, vps or other. |
| `uptime_days` | `12` | Days since the server last started. |
| `sites` | `2-5` | Sites, in a range: 0, 1, 2-5, 6-20, 21-100, 100+. |
| `events_per_day` | `1k-10k` | Yesterday's events, in a range: 0, 1-1k, 1k-10k, 10k-100k, 100k-1m, 1m+. |
| `users` | `1` | Accounts, in the same ranges as sites. |
| `features` | `["errors","uptime"]` | Which of errors, uptime, replays, status pages, flags, experiments, short links and backups are in use. |
| `setup` | `ok` | `ok`, or the step setup stopped at: no_owner, no_https, no_site, no_events, no_email. |

That is the whole message. Server settings → Usage counts shows the exact one your server sends.

## What we keep

One row per install per day, with the fields above. The address it came from is never read or stored. We use it only for the totals in our own admin: how many installs are active, which versions and hosts, and which setup step to make easier.

## Turning it off

Any one of these turns it off for good:

- Server settings → Usage counts → switch it off
- Set `CLEARLOOK_TELEMETRY=off` on the server
- Set `DO_NOT_TRACK=1` on the server
