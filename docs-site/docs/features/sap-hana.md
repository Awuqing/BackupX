---
sidebar_position: 3
title: SAP HANA Support
description: Two SAP HANA backup modes — managed hdbsql runner and native Backint protocol agent.
---

# SAP HANA Support

BackupX provides two SAP HANA backup modes. Pick whichever fits your operations workflow.

## Mode 1: hdbsql Runner (console-managed)

Create a SAP HANA backup task in the Web console. The backend invokes `hdbsql` to execute the backup. Use this when BackupX should own the schedule.

Use one tenant or `SYSTEMDB` per task, with letters, digits and underscores. Update the Agent and Master together. The new Master requires the Agent to recognize the connection and recovery options for HANA.

### Connection and backup settings

| Field | Options | Description |
|-------|---------|-------------|
| Backup type | `data` / `log` | Data or log backup |
| Backup level | `full` / `incremental` / `differential` | Auto-disabled for log backups |
| File prefix | `backupChannels: 1` | Use one file prefix. Use Backint for parallel transfers. |
| Connect through SYSTEMDB | `viaSystemDB` | Off by default. Enable only with a system database account and port. |
| Backup attempts | `1 ~ 10` | Includes the initial attempt. A retry waits `5s × attempt²`. |
| Instance number | Optional | A log label inferred from the port when omitted. The host and TCP port determine the connection. |

Direct connections use the database named in the task. Switching the login mode or changing a directly connected tenant requires a new password, including in templates. Install [SAP HANA Client 2.5 or later](https://help.sap.com/doc/d2e913b3fc5d4617bce67da49b2ae348/2.17/en-US/SAP_HANA_Client_Whats_New_Guide_en.pdf#page=29) on each execution host. Confirm that `hdbsql -h2` lists [both login options](https://help.sap.com/docs/r/f1b440ded6144a54ada97ff95dac7adf/2.10/en-US/c24d054bbb571014b253ac5d6943b5bd.html). The runner passes the password to `-stdin` or uses an owner-only temporary `-optionsfile` for whitespace, quotation marks, backslashes and leading hyphens. Passwords cannot contain line breaks or NUL. Protect the working directory, including after an unexpected shutdown. If the client lacks either option the operation stops.

[BACKUP DATA](https://help.sap.com/docs/SAP_HANA_PLATFORM/4fe29514fd584807ac9f2a04f6754767/75a06c444e9a4b3287a46a6a40b4ee69.html) uses a single prefix or a directory and a prefix. For an older task with more than one channel, choose **Use one channel** and save. Check that the HANA service and BackupX can both access the backup directory at the same absolute path. Test access and available space with a small backup first.

### Restoring a tenant

1. Keep a separate copy of the current data. Review the original node, tenant and files. The quick check reads the archive structure. It cannot prove the database will start.
2. For a full tenant backup, configure the SYSTEMDB connection, take the target tenant offline and confirm the log reset. BackupX checks the generated names for a single full set for this tenant and submits [RECOVER DATA](https://help.sap.com/docs/SAP_HANA_PLATFORM/4fe29514fd584807ac9f2a04f6754767/93637a07e3b544398aa02de1541b903c.html) with `CLEAR LOG` once. This clears the target log area. If the connection breaks, check progress in SAP HANA before attempting another restore.
3. Use SAP HANA cockpit or `recoverSys.py` to recover SYSTEMDB offline. Use native recovery tools and the complete chain for delta or log backups. Keep all related files and catalogs until an isolated drill succeeds.

## Mode 2: Backint Protocol Agent (HANA native)

BackupX ships a built-in Backint Agent. SAP HANA calls it via the native `BACKUP DATA USING BACKINT` syntax, and data is routed automatically to any BackupX storage target (S3 / OSS / COS / WebDAV / 70+ backends).

### 1. Parameter file

Give the HANA operating system user that runs Backint read access to the parameter and storage files and write access to the catalog and log directory. The example assumes `/var/lib/backupx-backint` already exists. Restrict access to the storage credentials.

```ini title="/opt/backupx/backint_params.ini"
#STORAGE_TYPE = s3
#STORAGE_CONFIG_JSON = /opt/backupx/storage.json
#PARALLEL_FACTOR = 4
#COMPRESS = true
#KEY_PREFIX = hana-backup
#CATALOG_DB = /var/lib/backupx-backint/backint_catalog.db
#LOG_FILE = /var/lib/backupx-backint/backint.log
```

### 2. Storage config (same schema as storage targets)

```json title="/opt/backupx/storage.json"
{
  "endpoint": "https://s3.amazonaws.com",
  "region": "us-east-1",
  "bucket": "hana-prod",
  "accessKeyId": "AKIA...",
  "secretAccessKey": "..."
}
```

### 3. Install the hdbbackint wrapper

Save the following script as `hdbbackint`. HANA passes options such as `-f` directly. The wrapper inserts the required `backint` subcommand before forwarding those options. Adjust the binary path for a custom installation.

```sh title="hdbbackint"
#!/bin/sh
exec /opt/backupx/bin/backupx backint "$@"
```

Replace `PRD` with your SID. Install the wrapper on each backup host and create the link once in the shared HANA directory. If `hdbbackint` already exists, review the existing configuration first.

```bash
SID=PRD
sudo install -m 0755 ./hdbbackint /opt/backupx/bin/hdbbackint
sudo ln -s /opt/backupx/bin/hdbbackint "/usr/sap/$SID/SYS/global/hdb/opt/hdbbackint"
```

### 4. Enable Backint in HANA `global.ini`

```ini
[backup]
data_backup_using_backint = true
catalog_backup_using_backint = true
log_backup_using_backint = true
data_backup_parameter_file = /opt/backupx/backint_params.ini
log_backup_parameter_file = /opt/backupx/backint_params.ini
```

### 5. Manual CLI invocation (troubleshooting)

```bash
/opt/backupx/bin/backupx backint -f backup  -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
/opt/backupx/bin/backupx backint -f restore -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
/opt/backupx/bin/backupx backint -f inquire -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
/opt/backupx/bin/backupx backint -f delete  -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
```

The Backint Agent maintains an `EBID ↔ object-key` catalog in a local SQLite DB. All operations follow the SAP HANA Backint protocol (`#PIPE` / `#SAVED` / `#RESTORED` / `#BACKUP` / `#NOTFOUND` / `#DELETED` / `#ERROR`).
