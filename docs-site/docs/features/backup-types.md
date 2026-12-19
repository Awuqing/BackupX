---
sidebar_position: 1
title: Backup Types
description: File, MySQL, PostgreSQL, SQLite, SQL Server and SAP HANA — what they back up and what to configure.
---

# Backup Types

BackupX supports the following built-in backup types. Type determines which runner executes the job.

When a task is routed to a remote Agent, the source tools and paths are resolved on that Agent host. Multi-target uploads are still tracked per storage target; if at least one target succeeds, the backup record is marked successful and the per-target result table shows partial failures.

## File / Directory

File tasks offer three backup modes:

- **Full archive** — writes a self-contained tar artifact on every run
- **Differential archive** — writes only changes since the current full baseline and periodically refreshes that baseline
- **CDC repository** — splits content with stable 512 KiB / 1 MiB / 4 MiB boundaries, stores new chunks in immutable 32 MiB packs, and writes a small snapshot manifest for each run

The CDC repository deduplicates identical content across files and snapshots. Restore, selective restore, verification, download-as-tar, retention, and garbage collection all resolve data through the repository index. Compression and encryption are applied per chunk; encrypted repositories use keyed chunk IDs so plaintext hashes are not exposed.

Repository mode currently uses a single-writer index and therefore runs on the Master only. To keep repository copies on multiple backends, select multiple primary storage targets on the task. Object-level replication is intentionally disabled because a snapshot manifest without its shared packs and indexes is not a complete backup.

Common file-task options:

- **Source** accepts multiple paths — one per line in the UI
- **Exclude patterns** accept gitignore-style globs
- Supports following symlinks, preserving permissions
- Full and differential modes output `.tar`, `.tar.gz`, or `.tar.zst` artifacts

## MySQL

Uses `mysqldump` under the hood. Requires `mysqldump` to be on `$PATH` of the host running the task (Master or Agent).

- **Host / port / user / password / database** — multi-database allowed (comma-separated)
- Output: `.sql` or `.sql.gz`
- Default flags: `--single-transaction --routines --triggers --events`

## PostgreSQL

Uses `pg_dump`. Same connection fields as MySQL plus database name.

## SQLite

Copies the database file directly (with a consistency snapshot). No external tool required.

## SAP HANA

Two modes are supported — see the dedicated [SAP HANA](./sap-hana) page.

## Retention and deletion

Use the retention preview when editing a task to see which successful backups the proposed policy would remove. It does not change the policy or access storage. A zero day or count limit disables that limit. Setting any daily, weekly, monthly or yearly count enables tiered retention in place of both simple limits. Locked backups do not consume rotation slots. A full backup stays available while a retained differential depends on it.

The byte estimate uses recorded artifact sizes. Shared chunks, additional targets and cleanup failures can change the actual space recovered. On the Master, rotation follows a successful record write and uploads to all configured primary targets. Check the per-target results even when the run succeeded.

:::warning
Disable a task to keep its history. Deleting a task removes its schedule, backup records and managed artifacts on primary targets. Independent replicas remain. Audit entries follow their own retention policy.
:::

Review the affected tasks and backups before confirming. Downstream dependencies, retention locks and active operations can block deletion. Refresh the preview if the configuration or history changes. Agent cleanup can be queued. If a storage operation fails partway, check the remaining records and storage before retrying. Previously removed files cannot be rolled back.

## SQL Server (VDI)

[SQL Server VDI](./sql-server) requires a native worker on the database host; supports Linux and Windows COPY_ONLY full backups.
