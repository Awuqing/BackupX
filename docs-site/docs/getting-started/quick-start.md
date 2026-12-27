---
sidebar_position: 2
title: Quick Start
description: Back up a small folder on the Master, restore a file to a separate directory and check the result.
---

# Quick Start

After [installation](./installation), try a backup and restore with a small test folder on the Master. This example uses `/srv/website` containing a file you recognize, `config/routes.json`. Keep the file unchanged until you have compared it with the restored copy.

## 1. Open the console

Browse to `http://your-server:8340`. The first time, you'll be guided through creating an admin account.

## 2. Add a storage target

Open **Storage targets → New target**. Choose a destination outside the source folder. For a local test, use a writable directory such as `/srv/backups`.

| Type | Fields |
|------|--------|
| Alibaba OSS | Region + AccessKey ID/Secret + Bucket |
| Tencent COS | Region + SecretId/SecretKey + Bucket (format `name-appid`) |
| Qiniu Kodo | Region + AccessKey/SecretKey + Bucket |
| S3-compatible | Endpoint + AccessKey + Bucket |
| Google Drive | Client ID/Secret → click "Authorize" for OAuth flow |
| WebDAV | URL + username/password |
| FTP | Host + port + username/password |
| Local disk | Target directory |
| SFTP / Azure / Dropbox / OneDrive | Type-specific required fields; advanced options collapsed |

:::tip
For mainland China cloud vendors you only fill Region and AccessKey — BackupX assembles the endpoint automatically. Rclone-style providers separate required fields from advanced ones, with advanced collapsed by default.
:::

Save the target and choose **Test Connection**. For Docker, use paths inside the container. Mount the source read-only and give the Master separate writable mounts for local backups and restored files.

## 3. Create a backup task

Open **Backup Tasks → New task**.

1. In **Basics**, name the task, choose **Files and folders** and keep the source on the local Master. Choose **Manual only** for this test.
2. In **Source**, enter `/srv/website`. To use a database instead, follow the instructions for your [backup type](../features/backup-types).
3. In **Storage & policy**, select the tested target and review compression, retention and encryption. Choose **Save task**.

For Agent-routed tasks, encryption must stay off because the Agent never receives the Master's encryption key. BackupX rejects remote-node or node-pool tasks with encryption enabled during create/update.

Choose **Run Now**. Open **Backup Records**, wait for success and note the backup ID. If you selected several targets, check each result. A successful backup may have reached only some of them.

:::warning
Disable the task to keep its history. Deleting it also removes its backup records and managed artifacts. Review [retention and deletion](/docs/features/backup-types) before confirming.
:::

## 4. Recover one file

1. Open **File recovery** for the test task. Match the backup ID, browse to `website/config/routes.json` and select just that file.
2. Choose **Restore selection → Another directory**. Keep **Require a new directory** checked. Use an existing writable parent such as `/srv/recovery` and enter a new path such as `/srv/recovery/test-01`. Leave `test-01` for BackupX to create.
3. Check that the preview points to `/srv/recovery/test-01/website/config/routes.json`. If it points to the original file, cancel. Otherwise choose **Start restore**.
4. Open **Restores**, confirm the job succeeded and compare the recovered file with your test file on the Master. For a retry, choose a fresh directory.

See [File recovery](../features/file-recovery) to find an older version or compare backups.

## 5. Schedule the next run

After checking the restored copy, edit the task and replace **Manual only** with a schedule. Save it, then open the [Schedule calendar](../operations/schedule-calendar). Confirm the next backup falls inside its maintenance window. If you schedule verification, allow time for the backup to finish first.

## 6. Configure notifications (optional)

**Notifications** page supports email, webhook, and Telegram. Configure per-channel rules for success/failure events.

## Next up

- Explore [backup types](/docs/features/backup-types) and [storage backends](/docs/features/storage-backends)
- Before production, review [Security Hardening](/docs/operations/security), [Monitoring and Alerts](/docs/operations/monitoring), and [Upgrade and Recovery](/docs/operations/upgrade-recovery)
- Running SAP HANA? See [SAP HANA Support](/docs/features/sap-hana)
- Managing many servers? See [Multi-Node Cluster](/docs/features/multi-node)
