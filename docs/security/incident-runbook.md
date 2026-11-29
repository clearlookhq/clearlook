# Incident runbook

What to do when something goes wrong with Clearlook's security (security PRD section 9). Keep a
copy outside the server and outside GitHub: this is for the day those might be the problem.

## Severity

| Level | Means | Example |
| --- | --- | --- |
| SEV1 | Customer data exposed, or the tracking script changed by someone else | The script watch emails "Tracking script mismatch" |
| SEV2 | A vulnerability being used, no confirmed exposure | Odd admin sign-ins, a burst of cross-project denials |
| SEV3 | A vulnerability, not being used | A report to security@clearlook.dev |

## 1. Write it down (at once)

Open a note with the time in UTC. Every step below gets a line: what, when, who.

## 2. Contain (SEV1 within 1 hour)

From the app: Settings, Server, Incident switches. From a shell on the server, when the app
can't be trusted (`--data-dir /var/lib/platform`, run as the `platform` user):

| Do | Shell |
| --- | --- |
| Turn the tracking script off (sites keep loading, nothing runs) | `platform incident script-off` |
| Stop collecting page views, replays, heatmaps and errors | `platform incident intake-off` |
| Make the app read only | `platform incident read-only` |
| Sign everyone out | `platform incident end-sessions` |
| Cut off every AI app | `platform incident end-ai` |
| Pause sign-ups | Settings, Server, Sign-ups |
| See the switches | `platform incident status` |

Then, as needed: rotate API keys (Settings, Keys), close the AWS security group to everything but
your own address, and take the server off the internet if it is the problem.

Each switch takes effect within 5 seconds. The script switch reaches visitors within an hour
(the script is cached for an hour). Undo with `script-on`, `intake-on`, `read-write`.

## 3. Keep the evidence (before changing the server further)

- Snapshot the EBS volume in the AWS console.
- Copy the logs: `journalctl -u platform --since "-7 days" > incident-logs.txt`, off the box.

## 4. Rebuild and recover (SEV1 within 24 hours)

- A fresh instance from a signed release, not the old disk.
- Rotate every secret (see the rotation runbook).
- Restore from the last backup from before the incident: `platform restore`.

## 5. Work out what happened (within 48 hours)

Which teams, which data, what time window. Pull the exact affected records for each team.

## 6. Tell people (within 72 hours of knowing)

| Who | When | Template |
| --- | --- | --- |
| Nigeria Data Protection Commission | Within 72 hours, when people's rights are at risk (NDPA s.40, GAID Art. 33) | A |
| Affected teams (they are the controllers for their visitors) | Within 24 hours (our DPA's promise) | B |
| Affected people directly | At once where the risk to them is high | B, adapted |
| Everyone | When the facts are firm | C |

## 7. Learn (within 14 days)

A public write-up: timeline, cause, fixes. Facts, no blame.

---

## Template A: notice to the Nigeria Data Protection Commission

> **Subject:** Personal data breach notification: Clearlook ([legal name])
>
> **Controller/processor:** [legal name], [address], operator of Clearlook (clearlook.dev).
> **Contact:** [name], [email], [phone]
>
> **What happened:** On [date, time UTC] we became aware that [plain description]. It began on
> [date] and was contained on [date] by [what we did].
>
> **Data involved:** [kinds of data, e.g. email addresses of account holders; page-view events of
> visitors to customers' websites]. Approximately [number] people and [number] customer accounts.
>
> **Likely consequences:** [e.g. risk of phishing emails to account holders].
>
> **Measures taken:** [containment, rotation, rebuild]. **Measures planned:** [fixes].
>
> **People informed:** [who and when, or why not yet].
>
> We will send further information as our investigation continues.

## Template B: email to affected teams

> **Subject:** Security incident affecting your Clearlook account
>
> Hello,
>
> On [date] we found [plain description]. We want you to know what happened, what it means for
> you and what we've done.
>
> **What happened:** [two or three sentences].
> **What it affected:** [data, projects, time window]. [Or: your visitors' data was not affected.]
> **What we've done:** [containment, fixes].
> **What you should do:** [e.g. sign in again; rotate your API keys in Settings, Keys; nothing].
>
> You are the controller for your visitors' data, so you may need to tell them or your regulator.
> We've attached the details for your project: [file]. Reply to this email with any question;
> a person reads every reply.
>
> [name], Clearlook

## Template C: status page post

> **[Investigating / Identified / Resolved]: [short title]**
>
> [Time UTC]: We are investigating [plain description]. [What is switched off, e.g. "Collection
> is paused; sites keep working."] Next update by [time].
>
> [Time UTC]: Resolved. [What happened in one sentence.] A full write-up follows by [date].

## Getting in

See [server-access.md](server-access.md): Tailscale first (`ssh ubuntu@clearlook-server`), then EC2 Instance Connect or Session Manager from the AWS console.
