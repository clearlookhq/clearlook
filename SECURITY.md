# Security

Clearlook runs a script on other people's websites and holds their visitors' data, so we treat
security reports as the most important mail we get.

## Reporting a vulnerability

- Email **security@clearlook.dev**, or use GitHub's **Report a vulnerability** button on this
  repository (private vulnerability reporting).
- Please don't open a public issue, and give us a reasonable time to fix it before you talk about it.
- Include what you found, how to reproduce it, and what an attacker could do with it.

## What to expect

| Step | Target |
| --- | --- |
| We acknowledge your report | Within 2 working days |
| We confirm and rate it | Within 5 working days |
| Critical issues fixed | Within 7 days |
| High issues fixed | Within 30 days |

Every fixed vulnerability gets a GitHub Security Advisory (with a CVE when it qualifies), and the
reporter is credited in the advisory and on the hall of fame at https://clearlook.dev/security,
unless they ask not to be.

## Safe harbour

Good-faith research is welcome. If you follow this policy, we won't take legal action against you
or ask anyone else to. Good faith means:

- only testing accounts and sites you own, or have permission to test;
- not reading, keeping or changing other people's data beyond what you need to show the problem,
  and deleting anything you did get;
- not degrading the service for others (no load testing, no spam, no social engineering of staff);
- stopping and telling us as soon as you find something.

## Scope

In scope: the tracking script (`/s/…/w.js`), app.clearlook.dev, clearlook.dev, the `platform`
binary and Docker images, the npm packages published from this repository, and the MCP server.

Out of scope: reports from automated scanners with no shown impact, missing headers on pages with
no sensitive content, self-XSS, and attacks that need a compromised device.

## Supported versions

The latest release gets security fixes. Self-hosters: run the newest version; the dashboard says
when a security update is out.
