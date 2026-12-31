# Backups

Every night at 03:00 UTC the server copies itself to S3-compatible storage (Backblaze B2, R2,
MinIO, AWS S3). Sundays include the event store.

| Copy    | What                                                                             | Kept |
|---------|----------------------------------------------------------------------------------|------|
| Nightly | settings database, last 7 days of the batch log, recordings, source maps, instance key | 7    |
| Weekly  | all of that plus the event store                                                 | 4    |

Each copy is one `.tar.zst.age` file, encrypted to a public key. The server only has the public
key; the private key that opens backups stays with you.

## Set up

1. Make the key pair on your own computer, not the server:

   ```
   platform backup-key --out platform-backup.key
   ```

   Keep `platform-backup.key` safe (a password manager). Without it no backup can be opened.

2. Make a bucket and an application key that can only write to it (Backblaze: Buckets, then
   Application Keys, limited to that bucket).

3. Start the server with:

   ```
   --backup-url=s3://my-bucket/platform
   --backup-endpoint=s3.us-west-004.backblazeb2.com
   --backup-public-key=age1...
   ```

   and in the environment (`/etc/platform/env`, mode 600):

   ```
   PLATFORM_BACKUP_ACCESS_KEY_ID=...
   PLATFORM_BACKUP_SECRET_ACCESS_KEY=...
   ```

The operator's screen (`GET /api/instance/backups`) shows the last run; `POST` starts one now
(`?events=1` includes the event store).

## Restore

On the new machine, into an empty folder:

```
platform restore --list --backup-url=... --backup-endpoint=...
platform restore --data-dir=/var/lib/platform --key=platform-backup.key --backup-url=... --backup-endpoint=...
```

It takes the newest copy (or `--name=`), and the event store from the newest weekly copy at or
before it. Then start the server on that folder as usual. Events between the weekly copy and the
restore are in the batch log; replaying them is a separate step (`platform ingest replay`,
not built yet).

Practise once a month (PRD 34.4.5): restore onto a second machine and check the numbers.

## Restore drill on a second machine (30 Nov 2026)

Exit criterion 7 of the v0.1 release. app.clearlook.dev was restored onto a different machine (a Mac, not the server) from R2 alone, with only the backup private key and the storage key:

| Step | Time |
|---|---|
| `platform restore` of the newest nightly copy (03:00) and the 07:17 settings copy, 51 MB | 7 s |
| Start the server on the restored folder | 2 s |
| Replay the 1,366 batches received after the nightly copy (`platform ingest replay`, then the running server) | 45 s |

Everything came back: 6 sites, 4 users, 15 monitors, 5 status pages, goals, and every site's events up to 06:59 that morning. Since 30 Nov the master key is kept outside the data folder and out of backups, so a restore also needs `master.key` from the password manager (see `docs/security/secrets-runbook.md`); without it, sealed secrets (channel webhooks, OAuth and payment signing secrets) stay closed and are set again.
