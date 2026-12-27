---
sidebar_position: 1
title: Upgrade and Recovery
description: Back up the control plane, upgrade safely, roll back as a unit, and recover a failed Master.
---

# Upgrade and Recovery

Backup artifacts and the BackupX control plane are different recovery domains. Object storage may still contain every archive while a lost Master database removes users, encrypted storage credentials, schedules, records, node tokens, and audit history. Protect both.

## Non-negotiable rules

1. Run exactly one active Master against a data directory or SQLite database.
2. Snapshot the complete data directory and configuration while the Master is stopped, or use a storage-level atomic snapshot.
3. Keep the old application version and its pre-upgrade data snapshot together. Schema migration happens at startup, so switching only the binary or image back is not a safe rollback.
4. Store control-plane snapshots outside the Master host and test restoring them.
5. Let active backup and restore jobs finish before stopping the Master.

| Deployment | Persistent control-plane data | Configuration and release state |
| --- | --- | --- |
| Docker | `/app/data` in the `backupx-data` volume | Compose file, protected `.env`, pinned image tag or digest |
| Bare metal | `/opt/backupx/data` | `/etc/backupx`, `/opt/backupx/bin`, `/opt/backupx/web`, systemd unit |

The SQLite database contains generated JWT and encryption keys when they are not supplied in configuration. Treat every control-plane snapshot as a secret.

## Change checklist

Before an upgrade, host migration, or security-key change:

- Record the current BackupX version and the exact image digest or release checksum.
- Confirm `/ready` returns HTTP 200 and review recent failures.
- Wait for running backup, restore, verification, and replication work to finish.
- Test at least one storage target and confirm Agents are online.
- Create a full control-plane snapshot and copy it off-host.
- Optionally export task definitions for human review. Task export excludes database passwords and storage credentials, so it is not a replacement for the database snapshot.
- Define the rollback decision and maintenance-window deadline before starting.

### Check schedules after a restart

Before stopping the Master, note its time zone and the next backup and verification times for critical tasks. After startup, open the [Schedule calendar](./schedule-calendar) and compare the UTC offsets and maintenance windows with your notes. For `@every` rules, check the next trigger registered by the restarted scheduler. After the first scheduled run, confirm its result in **Backup Records** or **Verification**.

### File recovery after an upgrade

When upgrading from v3.0, startup adds `selected_path_count` and `new_directory_only` to `restore_records`. Both default to zero or false for older records. Those defaults cannot tell you which files an earlier job restored. Existing backup objects stay in place.

Before relying on the new [File recovery](../features/file-recovery) page, open a known backup and recover a small file to a new directory. For differential tasks, keep the original full baseline and test an unchanged file as well as a changed one. For CDC, keep the index and packs together with the snapshot. Confirm the recovered contents and check the restore record.

Older backups may lack exact change lists, link targets or metadata for the source directory itself. The upgrade cannot reconstruct them. Check a new full backup or CDC snapshot before retiring the previous recovery points.

### Agent installation links

After upgrading Master, regenerate pending one-time installation links. Legacy links have no binding to the credential in effect when the link was issued. Existing Agents can keep their current tokens. Previously exported embedded commands contain long-lived tokens, so protect them even after a one-time link expires. Review the [rotation options](../features/multi-node#operations) if a command was shared.

Older access logs may include the full path of a one-time link, including requests that failed before consumption. Restrict access to historical logs. Exclude or mask both `/install/` and `/api/install/` paths and authorization callback queries at proxies and log collectors. BackupX now logs HTTP route patterns, status and error types without raw URL parameters, exception values or request dumps.

### Task node references

When no actual node has ID 0, the upgrade stores unassigned task references as SQL `NULL` in `backup_tasks.node_id`. Custom queries should use `COALESCE(node_id, 0)` to read both versions. The API still returns `nodeId: 0` for the default Master and dynamic pools. Check the pool tag to distinguish them. Fixed node IDs and historical execution records stay unchanged.

### Backup history

An upgrade leaves historical source metadata empty. Before restoring an older backup, confirm the original type, database or source paths, execution node and destination. Retain your original configuration and keys. The first differential file run without a matching recorded source creates a new full baseline. Allow time and space for that backup. A change to any source path also starts a new baseline.

### Check for shared archive paths

In v2.6.0 two runs of a task in the same second could write to the same path. New archives use a record-specific directory. Upgrading leaves historical objects in place.

1. Run [`backupx archive-conflicts --check`](../reference/cli#backupx-archive-conflicts) on a protected database snapshot before switching. After upgrading, choose **Check paths** in Backup Records. Use the unfiltered check to include replicas of deleted records.
2. Keep affected records, objects and dependent full backups. Inspect object versions and independent replicas. Compare SHA-256 values with each record and test recovery to an isolated directory. The upgrade cannot reconstruct overwritten bytes.
3. Create and verify a new full backup before resuming rotation. Record deletion, task deletion and rotation protect conflicting direct writes.

The check compares target IDs and recorded paths. Confirm the actual host for node-local disks. Two targets can also point to the same underlying storage. An empty list cannot establish that the files are intact.

### Review database jobs

- List MongoDB and SAP HANA tasks and templates. Split multi-database entries into one per database before resuming schedules. Older MongoDB archives may contain additional databases. Previous SAP HANA runs may have covered only the first name. Keep the old archives until each new task has a verified backup.
- For MongoDB, check `mongodump --version` and `mongorestore --version` on every execution host. Password-based jobs require [Database Tools 100.3.0 or later](../features/backup-types#mongodb).
- For [SAP HANA](../features/sap-hana), check `hdbsql -h2` on each execution host for `-stdin` and `-optionsfile` (HANA Client 2.5 or later). Review existing file backups with `backupChannels` above 1. Change them to a single channel or use Backint. Before resuming the schedule, confirm the connection mode and run a backup on the updated host. A tenant restore needs a SYSTEMDB connection and explicit consent to clear the log area.

- Update the Master and Agents together. Before restoring a database, verify that the original node is still assigned to the task or its pool. Moving a task does not transfer access to its earlier records. Review the server, database name and account before confirming any in-place restore.

### Protect existing credentials

Older task templates, audit Webhook settings and historical remote command records may contain unencrypted values. Keep the database, logs, configuration and snapshots private. Review who could access them before sharing any diagnostic data. After upgrading, re-save affected templates and the audit Webhook using the console. New writes use the configuration encryption key. Completed historical commands and old snapshots are left untouched.

If access may have been wider than intended, review affected credentials and sessions with their owners. Preserve the keys required to decrypt existing backups and configurations. Verify recovery in an isolated environment before changing keys.

### Check sign-in delivery before switching versions

Run [`backupx otp-channels --check`](../reference/cli#backupx-otp-channels) with the new binary against a protected copy of the current database. Older alert channels start unassigned. Before switching versions, verify an administrator can sign in independently of email and SMS. Confirm the SMTP address or the full trusted SMS gateway URL with the channel owner.

After schema migration, an administrator can select **Sign-in delivery** under Notifications. If no administrator can sign in, use the [offline assignment procedure](../reference/cli#backupx-otp-channels). Verify fresh sign-in while you still have your fallback. Resetting a password keeps MFA enabled.

### Storage assignments

Review tasks that still reference disabled storage, including replication destinations. Re-enable the intended targets or remove them from the task draft. Pause tasks before updating the Master and Agents together. Connections already open and credentials already issued cannot be recalled by changing the enabled flag. Review historical access to sensitive rclone fields and replace provider credentials if exposure is suspected. Keep the BackupX data encryption key available for restores.

Before resuming schedules, compare each soft quota with the new local totals. Successful additional direct writes and replicas linked to existing backups now count toward usage. CDC uses logical snapshot bytes at write time. This can prevent writes that previously passed the check. Direct Agents need the updated binary to enforce the remaining quota.

Restart any Google Drive authorization in progress after upgrading. Existing saved grants are retained. Check older WebDAV, FTP and rclone password-based connections from the Master. If a saved password fails, enter the original password again in the updated form and test the draft before saving. The upgrade does not reinterpret stored passwords automatically. Treat older connection error records as confidential even though the console now hides raw errors.

## Snapshot a Docker deployment

This example creates a consistent file-level copy without requiring access to Docker's volume directory:

~~~bash
snapshot="backupx-control-plane-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$snapshot"

docker compose stop backupx
docker cp backupx:/app/data "$snapshot/data"
cp docker-compose.yml "$snapshot/"
if [ -f .env ]; then cp .env "$snapshot/"; fi
docker compose start backupx

tar -czf "$snapshot.tar.gz" "$snapshot"
sha256sum "$snapshot.tar.gz" > "$snapshot.tar.gz.sha256"
curl -fsS http://127.0.0.1:8340/ready
~~~

If copying fails, start the stopped service before investigating. Protect the archive because `.env` and the database can contain credentials. A block-volume or storage-provider snapshot is also valid when it is atomic across the whole volume.

## Snapshot a bare-metal deployment

~~~bash
snapshot="/var/backups/backupx/backupx-control-plane-$(date -u +%Y%m%dT%H%M%SZ).tar.gz"
sudo install -d -m 0700 /var/backups/backupx

sudo systemctl stop backupx
sudo tar --acls --xattrs -C / -czf "$snapshot" \
  etc/backupx \
  etc/systemd/system/backupx.service \
  opt/backupx/bin \
  opt/backupx/web \
  opt/backupx/data
sudo systemctl start backupx

sudo sha256sum "$snapshot" | sudo tee "$snapshot.sha256"
curl -fsS http://127.0.0.1:8340/ready
~~~

Copy the archive and checksum to protected off-host storage. Do not copy only `backupx.db` while the service is running.

## Upgrade Docker

1. Put a release tag or immutable digest in `BACKUPX_IMAGE`. Do not use `latest` for a controlled production upgrade.
2. Create and verify the pre-upgrade snapshot.
3. Pull and recreate the service:

~~~bash
docker compose pull backupx
docker compose up -d backupx
docker compose ps
docker compose logs --tail=100 backupx
curl -fsS http://127.0.0.1:8340/ready
~~~

4. Sign in, test a storage target, confirm Agent heartbeats, and run one small backup plus a restore or verification drill.
5. Keep the old image reference and snapshot until the observation window ends.

Upgrade Agents after the Master, in small batches. Keep the node-specific proxy, private-CA, token-file, and bastion configuration unchanged unless that configuration is the purpose of the change.

## Upgrade bare metal

Download the target release and checksum, verify them, then extract the archive. The installer preserves an existing `/etc/backupx/config.yaml`, replaces the binary, web assets, and systemd unit, and restarts the service.

~~~bash
sha256sum -c backupx-vX.Y.Z-linux-amd64.tar.gz.sha256
tar xzf backupx-vX.Y.Z-linux-amd64.tar.gz
cd backupx-vX.Y.Z-linux-amd64
sudo ./install.sh

sudo systemctl status backupx --no-pager
curl -fsS http://127.0.0.1:8340/ready
~~~

Create the stopped-service snapshot before running the installer. Use the same post-upgrade application checks as Docker.

## Roll back

Rollback is a paired operation: restore both the previous application release and the snapshot created immediately before the upgrade.

For Docker, preserve the failed volume for analysis and restore the snapshot into a new empty volume. Point Compose at that volume and the previous image tag, then start exactly one Master. For bare metal, stop the service, preserve the failed state, restore the old configuration, binary, web assets, data directory, and unit from the same archive, reload systemd, and start the service.

After rollback:

~~~bash
curl -fsS http://127.0.0.1:8340/health
curl -fsS http://127.0.0.1:8340/ready
~~~

Then verify login, storage access, schedules, Agent heartbeats, a backup, and a non-destructive restore drill. Do not delete the failed state until the incident is understood.

## Recover a lost Master

1. Provision a replacement host with the same architecture and the exact application version recorded with the snapshot.
2. Keep the replacement isolated from production traffic and ensure the old Master cannot start.
3. Restore configuration and the complete data directory with their original permissions.
4. Start one Master and check `/ready` locally.
5. Move the stable DNS name or virtual IP only after local validation.
6. Confirm users, storage targets, tasks, records, notifications, and audit history.
7. Existing Agents reconnect automatically when the restored database contains their matching tokens. Investigate and rotate tokens that may have been exposed.
8. Run a small backup and a restore or verification drill before ending the incident.

External backup artifacts are not recreated by restoring the control plane; they remain on their configured storage targets. Conversely, task JSON export is useful for rebuilding schedules but omits secrets, storage definitions, and some node bindings. Use it only as an additional recovery aid.

## Test the recovery plan

At least quarterly, restore a recent snapshot into an isolated network, start the recorded BackupX version, and verify:

- `/ready` becomes healthy without contacting the production Master.
- An administrator can sign in and encrypted storage configurations can be read.
- Task, node, record, and audit counts are plausible.
- A storage target can be tested without writing production data.
- A selected backup can be verified or restored to an isolated destination.

Record restore duration and the newest recoverable snapshot time. Those measured values are the real control-plane RTO and RPO.
