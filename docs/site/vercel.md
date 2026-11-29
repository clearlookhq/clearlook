---
title: Vercel
description: Add Clearlook from the Vercel Marketplace: your keys go into your projects, every deploy becomes a release, and server logs and traces can follow.
icon: triangle
order: 23
---

# Vercel

Add Clearlook from the Vercel Marketplace and sign in (or sign up). Then pick the Clearlook site for each Vercel project.

## What it does

- **Puts your keys in place.** `NEXT_PUBLIC_CLEARLOOK_KEY`, `NEXT_PUBLIC_CLEARLOOK_DSN` and `NEXT_PUBLIC_CLEARLOOK_HOST` are added to each linked project's environment variables. Only public values: the write key and the error DSN can send data in, never read it. Redeploy once to use them.
- **Records every deploy.** Each deployment becomes a [release](/releases) in Clearlook, with its commit, branch and link, so an investigation can name the deploy that changed something.
- **Server logs and traces, on Vercel Pro.** Add the second integration, **Clearlook Logs**, from the Marketplace. It asks only for drains, and creates a log drain and a trace drain to Clearlook ([Logs and traces](/logs)). Vercel bills drains to your team and offers them only on Pro, so they live in their own integration: the main one installs on every plan, Hobby included.

## Permissions it asks for

| | Why |
|---|---|
| Projects (read) | To list your projects so you can link them |
| Project environment variables (read and write) | To add the public key, DSN and host |
| Deployments (read) | To turn deploys into releases |

Clearlook Logs asks for one thing: **Drains (read and write)**, to create and remove its log and trace drains.

## Removing it

Remove the integration in Vercel. Clearlook stops recording deploys at once and forgets the link; your releases stay. The environment variables stay in your projects until you delete them.
