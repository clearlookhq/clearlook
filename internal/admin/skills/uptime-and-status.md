---
name: clearlook-uptime-and-status
description: Uptime monitors, heartbeats for cron jobs, and status pages in Clearlook.
---

# Uptime and status pages

- **Monitors:** Uptime › Add, with the address; on the shared instance the shortest interval is 3 minutes. Certificate and domain expiry are checked with them.
- **Heartbeats:** a cron job or worker pings `{{BASE}}/hb/<token>` when it finishes (`curl -fsS -m 10 --retry 3 {{BASE}}/hb/<token>`); `/hb/<token>/start` marks the start and `/hb/<token>/fail` reports a failure. A missed ping alerts after the grace period.
- **Status page:** Status pages › New, picking the monitors to show.
- **Alerts:** Alerts › Add a place.
