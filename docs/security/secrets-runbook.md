# Secrets: where they live and how to rotate them

Security PRD B3 and B8. Kept out of the public repo (`scripts/publish-public.sh` leaves `docs/security/server-access.md` out; this file names no values, so it may be published).

## Where secrets live

| Where | What | Who can read it |
|---|---|---|
| `/etc/platform/secrets.env` on the server | SMTP login, Slack, Google and Vercel client secrets, backup and R2 storage keys, `PLATFORM_MASTER_KEY_FILE` | root; systemd loads it before the service starts |
| `/etc/platform/master.key` on the server | the 32-byte key that seals secrets in the database (channel webhooks, OAuth tokens, authenticator secrets, SSO and payment signing secrets) | the `platform` user only; never in backups |
| `/etc/platform/env` | settings that are not secret (endpoints, bucket names, client IDs) | root |
| The founder's password manager | a copy of `master.key`, the age private key that opens backups, Cloudflare, Google Cloud, GitHub and registrar logins | the founder |

**Never** keep a secret in chat, a document, a ticket, a `.env` committed to git, or a plain file in Documents. If one lands there, treat it as leaked and rotate it.

## Rule for any rotation

1. Make the new secret at the provider, keeping the old one working.
2. On the server, edit `/etc/platform/secrets.env` (`sudo nano /etc/platform/secrets.env`), replace the one line, save.
3. `sudo systemctl restart platform`, then check `https://app.clearlook.dev/healthz` and `sudo journalctl -u platform -n 30`.
4. Test the feature it powers (below).
5. Revoke the old secret at the provider.

## Each secret

| Secret | Make a new one | Test after |
|---|---|---|
| `PLATFORM_GOOGLE_CLIENT_SECRET` | Google Cloud Console › APIs & Services › Credentials › the OAuth client › Add secret | Sign in with Google; Drive copy in Settings › Data |
| `PLATFORM_VERCEL_CLIENT_SECRET` | Vercel › Integrations Console › Clearlook › Client secret › Rotate | Install the integration on a project; a deployment shows on the chart |
| `SLACK_CLIENT_SECRET` | api.slack.com › the app › Basic Information › Regenerate | Alerts › Add a place › Slack |
| `SMTP_URL` (Resend) | Resend › API Keys › Create; the URL is `smtps://resend:<key>@smtp.resend.com:465` | Send yourself a sign-in code |
| `PLATFORM_BACKUP_ACCESS_KEY_ID` / `_SECRET_ACCESS_KEY`, `PLATFORM_R2_*` | Cloudflare › R2 › Manage API tokens › Create (Object Read & Write, these buckets only) | `sudo /usr/local/bin/platform doctor --data-dir=/var/lib/platform` shows the backup lines green |
| Backup age key (`PLATFORM_BACKUP_PUBLIC_KEY`) | `platform backup-key` makes a new pair; put the public half in `/etc/platform/env`, the private half in the password manager | Server settings › Test a restore; keep the old private key until old backups expire |
| `master.key` | Not rotated in place yet: every sealed value would need re-sealing. If it leaks, rotate every secret it protects (reconnect Slack, Drive, payment providers; re-add webhook channels) and then replace the key | Server settings › Test a restore |

## If the server is lost

A restore needs `master.key` from the password manager: put it at `/etc/platform/master.key` (owner `platform`, mode 0400) and set `PLATFORM_MASTER_KEY_FILE` in `secrets.env` before starting the service, or sealed secrets will not open.
