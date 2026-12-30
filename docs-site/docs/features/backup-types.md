---
sidebar_position: 1
title: Backup Types
description: Choosing a backup type, verifying recovery, and retaining backups safely.
---

# Backup Types

BackupX supports the following built-in backup types. Type determines which runner executes the job.

When a task is routed to a remote Agent, the source tools and paths are resolved on that Agent host. Multi-target uploads are still tracked per storage target; if at least one target succeeds, the backup record is marked successful and the per-target result table shows partial failures.

## Schedule and maintenance windows

In **Backup tasks → New task → Basics**, choose a schedule or enter a Cron expression. Check the next five trigger times and their server UTC offsets. **Maintenance window → Choose times** accepts multiple ranges. Select days and enter start and end times, then choose **Apply**. Cancel leaves the original expression intact. An unrecognized expression is only replaced with your explicit confirmation.

- An empty window allows runs at any time. A run may start inside any configured range, including its start and excluding its end. The server skips scheduled runs and refuses manual starts outside these windows. Verification has a separate schedule.
- The server checks the actual weekday of the trigger. For example, `days=sat,time=22:00-06:00` allows Saturday from midnight to 06:00 and from 22:00 to midnight. To allow Saturday night through Sunday morning, use `days=sat,time=22:00-00:00;days=sun,time=00:00-06:00`.
- Each successful upstream task can trigger a dependent task. A separate Cron schedule will still run. Select manual scheduling when only upstream events or explicit manual starts should launch the task.

Review **Storage & policy** before saving. Switching to CDC with existing replicas requires a choice. Direct writes create a full repository on each destination. Unlinking keeps existing replicas.

After saving, open the [Schedule calendar](../operations/schedule-calendar) to compare this task with other backups and checks. Filter for backups outside their windows to find occurrences the Master will skip.

## File / Directory

File tasks offer three backup modes:

- **Full archive** — writes a self-contained tar artifact on every run
- **Differential archive** — writes only changes since the current full baseline and periodically refreshes that baseline
- **CDC repository** — splits content with stable 512 KiB / 1 MiB / 4 MiB boundaries, stores new chunks in immutable 32 MiB packs, and writes a small snapshot manifest for each run

The CDC repository deduplicates identical content across files and snapshots. Restore, selective restore, verification, download-as-tar, retention, and garbage collection all resolve data through the repository index. Compression and encryption are applied per chunk; encrypted repositories use keyed chunk IDs so plaintext hashes are not exposed.

Repository mode currently uses a single-writer index and therefore runs on the Master only. To keep repository copies on multiple backends, select multiple primary storage targets on the task. Object-level replication is intentionally disabled because a snapshot manifest without its shared packs and indexes is not a complete backup.

Common file-task options:

- **Source** accepts multiple paths — one per line in the UI
- **Exclude patterns** match an entry name or its archive path, including the source directory name. A trailing `/` matches directories only. For example, `cache-*/` skips matching directories at any depth and keeps a file named `cache-notes`. Use `site/temp/` to skip just that subtree. A single `*` stays within one path segment.
- If a differential task's full baseline contains a directory now excluded, the next run creates a fresh full backup. This keeps excluded paths out of the deletion list during a merge restore. Allow space for that full backup.
- Check the contents manifest before restoring. Include the actual directories you need when paths contain symbolic links.
- Full and differential modes output `.tar`, `.tar.gz`, or `.tar.zst` artifacts

## MySQL

Uses `mysqldump` under the hood. Requires `mysqldump` to be on `$PATH` of the host running the task (Master or Agent).

- **Host / port / user / password / database** — separate database names with commas. The list is limited to 255 characters. Omit names that start with a hyphen.
- Output: `.sql` or `.sql.gz`
- Default flags: `--single-transaction --routines --triggers --events`

## PostgreSQL

Enter the host, port, account and password separately. Use comma-separated database names (up to 255 characters total). Omit connection URIs, `key=value` options, semicolons and line breaks. The runner checks for output from `pg_dump` for each database. During restore, `psql` skips startup files and stops on the first script error. Earlier statements may already have taken effect. Inspect the destination before retrying.

## SQLite

BackupX uses the [SQLite Online Backup API](https://www.sqlite.org/backup.html) to produce a consistent snapshot, including committed changes still in the write-ahead log (WAL). The runner uses the embedded SQLite engine and requires read access to the live database and its journal files. It does not invoke a separate SQLite CLI.

For a recovery drill on the Master, choose a new absolute filename such as `/srv/recovery/orders-check.db`. Use a directory that supports hard links. BackupX refuses occupied names and leftover `-wal`, `-shm` or `-journal` files. If a name is in use, choose another file. Keep the original database and its journals together.

Before an in-place restore, stop application writes and keep a separate backup. The runner checks the downloaded database and uses SQLite transactions to restore an existing database. Check application data after restoring.

## MongoDB

Create one task per database. Install [MongoDB Database Tools](https://www.mongodb.com/docs/database-tools/mongodump/) 100.3.0 or later on every eligible execution host. Authenticated tasks pass the password to `mongodump` and `mongorestore` in a temporary configuration file with owner-only permissions on Linux. Protect the temporary directory, including after an unexpected shutdown.

[Restore](https://www.mongodb.com/docs/database-tools/mongorestore/) limits the archive to the configured database using `--nsInclude` and stops on write errors. It still uses `--drop`, which replaces matching collections. Confirm that the database name matches the original archive. An unmatched filter can restore zero documents. Rehearse on an isolated server and verify the expected collections and document counts.

## SAP HANA

Two modes are supported — see the dedicated [SAP HANA](./sap-hana) page.

## Verification and recovery drills

Quick verification checks the artifact format for files, SQLite, standard MySQL dumps, PostgreSQL and SAP HANA. Deep verification restores files to an isolated directory and checks the resulting entries, or runs `PRAGMA integrity_check(1)` on a read-only SQLite copy. Allow enough temporary space for the uncompressed data. For MySQL PITR, SQL Server and MongoDB, perform a separate restore drill.

Use [File recovery](./file-recovery) to find deleted files, compare backups and select paths. Keep **Require a new directory** enabled and check the destination preview. A differential needs its full baseline. If an older differential lacks its change list, choose another recovery point.

Historical restores follow the node recorded on the backup. Moving the task does not move its history. Selective recovery and alternate destinations are available on the Master only.

### Save a backup locally

Open a successful backup record and choose **Download**. In a supported browser on HTTPS or localhost, select the destination first. BackupX streams bytes to the selected file, checks the available length before finishing and shows progress in the drawer. Cancel there, or close the drawer to stop the download. If the browser does not support direct writes, the browser download buffers the entire file in memory. Use this option only for archives that fit.

Regular downloads preserve the stored bytes, including encryption and compression. Compare the downloaded file with the SHA-256 on the record. A differential archive still needs its baseline. A CDC download creates a new tar on the Master and needs additional space. Its size and digest differ from the stored snapshot metadata. An unrelayed Agent-local disk requires access on the original node.

### Recover from another storage target

If the original storage is offline, open the successful backup record and select **Restore → Choose a copy**. A target must be enabled and have a matching write for every archive in the chain. For example, copying only a differential archive leaves one of two required objects missing. Copy its full baseline to the same target while the original is available.

Use a separate output directory for a file drill or a new filename for SQLite. Check the restored contents and the source shown in the restore history. Selecting another source does not change the destination or protect an existing database from replacement.

The list reflects stored metadata. Download and checksum checks run on submission. A failed check stops the job without switching storage. This feature requires the original backup records, task and encryption key. Keep the control-plane database and key with your recovery materials. Older archives without checksums, shared CDC repositories and remote Agent restores continue to use their original storage.

## Retention and deletion

Use the retention preview when editing a task to see which successful backups the proposed policy would remove. It does not change the policy or access storage. A zero day or count limit disables that limit. Setting any daily, weekly, monthly or yearly count enables tiered retention in place of both simple limits. Locked backups do not consume rotation slots. A full backup stays available while a retained differential depends on it.

The byte estimate uses recorded artifact sizes. Shared chunks, additional targets and cleanup failures can change the actual space recovered. On the Master, rotation follows a successful record write and uploads to all configured primary targets. Check the per-target results even when the run succeeded.

:::warning
Disable a task to keep its history. Deleting a task removes its schedule, backup records and managed artifacts on primary targets. Independent replicas remain. Audit entries follow their own retention policy.
:::

Review the affected tasks and backups before confirming. Downstream dependencies, retention locks and active operations can block deletion. Refresh the preview if the configuration or history changes. Agent cleanup can be queued. If a storage operation fails partway, check the remaining records and storage before retrying. Previously removed files cannot be rolled back.

If the retention preview or task deletion reports shared paths, open **Check paths** in Backup Records. Review the affected backups and replicas before resuming rotation. See [upgrade and recovery](../operations/upgrade-recovery).

## SQL Server (VDI)

[SQL Server VDI](./sql-server) requires a native worker on the database host; supports Linux and Windows COPY_ONLY full backups.
