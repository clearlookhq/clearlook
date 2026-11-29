---
title: Importers
description: Bring your history from Plausible, Google Analytics, PostHog, Mixpanel and Amplitude.
icon: download
order: 30
---

# Importers

In Settings › Project › Import history, upload an export from your old tool. Imports only fill the days before your Clearlook data begins, so nothing is counted twice, and each import can be undone.

| From | What to upload | What comes in |
|---|---|---|
| Plausible | The zip from its CSV export | Daily totals by page, source, campaign, country, browser and device |
| Google Analytics 4 | CSV reports exported from GA4 (a zip of several is fine) | Daily totals for the reports it recognises |
| PostHog, Mixpanel, Amplitude | Their event exports | Events with their properties |

Imported daily totals are marked as imported, and they are left out while a filter is on, because they can't be filtered the same way. From an AI app, `start_import` gives you a link to this screen.
