---
title: Command line
description: Install Clearlook's command line on Mac, Windows or Linux, and what each command does.
icon: terminal
order: 25
---

# Command line

One small program called `platform`. It sets up a site or an app, moves your links from Firebase, and checks releases in CI. It talks to app.clearlook.dev or to your own server.

## Install

Mac and Linux:

```sh
curl -fsSL https://github.com/clearlookhq/clearlook/releases/latest/download/install-cli.sh | sh
```

Windows, in PowerShell:

```powershell
irm https://github.com/clearlookhq/clearlook/releases/latest/download/install-cli.ps1 | iex
```

It needs no administrator rights. Each download is checked against the release's checksums. On Mac and Linux it goes in `~/.local/bin`, and the installer says what to add when your terminal doesn't look there yet. On Windows it goes in `%LOCALAPPDATA%\Clearlook\bin` and is added to your Path. Run the same line again to update. To remove it, delete the file.

You can also download the file for your computer from [the releases page](https://github.com/clearlookhq/clearlook/releases/latest): the names start with `clearlook-cli`.

If you run your own server, the `platform` program on it already has these commands.

## Sign in

```sh
platform login
```

It opens your browser to approve the sign-in. On a computer with no browser, use `platform login --device`. For your own server, add `--host stats.example.com`.

## Commands

| Command | What it does |
|---|---|
| `platform links init` | Sets up [app links](/deep-links) in the app's folder: adds the app, changes its files and adds the SDK. It asks first. |
| `platform links migrate` | Moves an app from Firebase, Branch or OneLink on a new branch. It never merges. |
| `platform links test` | Checks your app links the way phones do. |
| `platform links routes` | Saves the app's screens, so a link can't point at one that doesn't exist. |
| `platform links guard` | In CI: fails a build that drops a screen live links still open. |
| `platform links move` | Points links at a renamed screen. |
| `platform init` | Adds Clearlook to a website's code. |
| `platform verify` | Checks that the site is sending events. |
| `platform scan` | Reads the code and suggests what to [track](/scan). |
| `platform release` | In CI: records a deploy as a [release](/releases). |
| `platform profiles`, `platform logout` | Shows where you are signed in, and signs out. |

Add `--help` to a command to see its options.
