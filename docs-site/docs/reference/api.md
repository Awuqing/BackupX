---
sidebar_position: 1
title: API Reference
description: BackupX REST endpoints, authentication methods, role boundaries, streaming responses, and public probes.
---

# API Reference

The interactive API is rooted at `/api`. Most endpoints accept either a user JWT or an API key; Agent protocol endpoints use a node-specific token. Public probes and one-time installers are listed separately.

## Authentication

### User JWT

Obtain a JWT through `POST /api/auth/login` and send it as a Bearer token:

~~~bash
curl -H "Authorization: Bearer $BACKUPX_TOKEN" \
  https://backup.example.com/api/backup/tasks
~~~

The login flow may require OTP, TOTP, recovery code, a trusted-device token, or WebAuthn depending on account and system settings.

### API key

An administrator creates API keys in the console or through `POST /api/api-keys`. The plaintext `bax_...` value is returned only once.

~~~bash
curl -H "X-Api-Key: $BACKUPX_API_KEY" \
  https://backup.example.com/api/dashboard/stats
~~~

`Authorization: Bearer bax_...` is also accepted. API keys carry an `admin`, `operator`, or `viewer` role and can be disabled or given an expiry.

### Agent token

Agent protocol handlers authenticate the node token supplied in `X-Agent-Token`. This token is not a user credential and must not be used with the interactive resource API.

### Access labels

The tables use these labels:

| Label | Required access |
| --- | --- |
| Public | No JWT or API key; an install route still requires its one-time token |
| Auth | Any authenticated `viewer`, `operator`, or `admin` |
| Operator | `operator` or `admin` |
| Admin | `admin` only |
| Agent | Valid node-specific Agent token |

Viewers can use read endpoints except node filesystem browsing. Operators can run and mutate backup resources. Administrators additionally manage users, API keys, settings, nodes, install tokens, and node-token rotation. A rejected role returns HTTP 403.

## Authentication and account security

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/auth/setup/status` | Public | Check whether first-admin setup is required |
| `POST` | `/api/auth/setup` | Public | Create the first administrator when no user exists |
| `POST` | `/api/auth/login` | Public | Complete password or MFA login and obtain a JWT |
| `POST` | `/api/auth/otp/send` | Public | Send a configured login OTP |
| `POST` | `/api/auth/webauthn/login/options` | Public | Begin passkey login |
| `POST` | `/api/auth/logout` | Auth | Acknowledge local logout. The client must discard its JWT |
| `GET` | `/api/auth/profile` | Auth | Read the current account |
| `PUT` | `/api/auth/password` | Auth | Change the current account password |
| `POST` | `/api/auth/2fa/setup` | Auth | Prepare TOTP enrollment |
| `POST` | `/api/auth/2fa/enable` | Auth | Enable TOTP after verification |
| `POST` | `/api/auth/2fa/recovery-codes` | Auth | Regenerate recovery codes |
| `DELETE` | `/api/auth/2fa` | Auth | Disable TOTP |
| `PUT` | `/api/auth/otp/config` | Auth | Update OTP login configuration |
| `POST` | `/api/auth/webauthn/register/options` | Auth | Begin passkey registration |
| `POST` | `/api/auth/webauthn/register/finish` | Auth | Finish passkey registration |
| `GET` | `/api/auth/webauthn/credentials` | Auth | List passkeys |
| `DELETE` | `/api/auth/webauthn/credentials/:id` | Auth | Delete a passkey |
| `GET` | `/api/auth/trusted-devices` | Auth | List trusted devices |
| `DELETE` | `/api/auth/trusted-devices/:id` | Auth | Revoke a trusted device |

Use an interactive JWT for account security. Once the password is accepted, `AUTH_2FA_REQUIRED` and `AUTH_2FA_INVALID` responses can include the booleans `totp`, `passkey`, `email`, `sms` and `deliveryUnavailable` in `data`. No contact details are included. The trusted-device list marks a matching browser with `current: true`. Removing trust does not revoke an active session. Send an explicit `enabled` boolean for OTP configuration. Disabling a method leaves its contact address in place.

## System and storage targets

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/system/info` | Auth | Version and system information |
| `GET` | `/api/system/update-check` | Auth | Check available releases |
| `GET` | `/api/storage-targets` | Auth | List storage targets |
| `POST` | `/api/storage-targets` | Operator | Create a target |
| `POST` | `/api/storage-targets/test` | Operator | Test an unsaved configuration |
| `GET` | `/api/storage-targets/rclone/backends` | Auth | List available rclone backends |
| `POST` | `/api/storage-targets/google-drive/auth-url` | Operator | Start Google Drive authorization |
| `POST` | `/api/storage-targets/google-drive/complete` | Operator | Complete Google Drive authorization |
| `POST` | `/api/storage-targets/google-drive/cancel` | Operator | Revoke an unused link |
| `GET` | `/api/storage-targets/google-drive/callback` | Operator | Legacy signed-in callback. Prefer `POST /complete` |
| `GET` | `/api/storage-targets/:id` | Auth | Read a target |
| `PUT` | `/api/storage-targets/:id` | Operator | Update a target |
| `GET` | `/api/storage-targets/:id/delete-preview` | Operator | Check dependencies before removing a target |
| `DELETE` | `/api/storage-targets/:id` | Operator | Delete a target |
| `PUT` | `/api/storage-targets/:id/star` | Operator | Toggle favorite state |
| `POST` | `/api/storage-targets/:id/test` | Operator | Test a saved target |
| `POST` | `/api/storage-targets/:id/test-draft` | Operator | Test edits without saving the settings or test result |
| `GET` | `/api/storage-targets/:id/capacity` | Auth | Query physical capacity only |
| `GET` | `/api/storage-targets/:id/usage` | Auth | Read recorded usage and capacity |
| `GET` | `/api/storage-targets/:id/google-drive/profile` | Auth | Read the connected Google Drive profile |

### Usage and removal

Use `GET /api/storage-targets?includeUsage=true` for all local totals in a single request. Each target includes `recorded` with `recordCount` (all primary records), `additionalCount`, `replicaCount`, `primaryBytes`, `additionalBytes`, `replicaBytes` and `totalSize`. Each backup counts once per target. The single-target `/usage` response returns these fields at the top level. The optional `diskUsage` and `capacityError` fields come from the capacity probe. Disabled targets skip that probe.

Before deletion, read `/:id/delete-preview`. Inspect `canDelete`, `taskCount`, `primaryCount`, `additionalCount`, `replicaCount` and `runningCount`. Check `detachedCount` separately for historical copies whose original backup records have been removed. Pass the URL-encoded `updatedAt` from the preview as `expectedUpdatedAt` on `DELETE /api/storage-targets/:id`. A configuration change or new dependency returns HTTP 409. Refresh the preview before retrying. Deletion only removes the local configuration.

### Storage credentials and authorization

For updates and draft tests, send the full target payload with `expectedUpdatedAt` copied from the detail response. Preserve the original timestamp precision. On `409 STORAGE_TARGET_CHANGED`, load the latest detail before retrying. A saved test updates connection status. A draft test still contacts the destination and may create a test directory.

For WebDAV, FTP and rclone password options, set `passwordFormat` to `plain` when supplying newly typed passwords over HTTPS. Omitting this field or setting it to `rclone` retains the existing rclone representation. Never submit the mask as a replacement secret. When the connection identity changes, supply fresh credentials or clear optional ones with JSON `null`.

To connect Google Drive, post the draft with `config.clientId`, `config.clientSecret` and optional `config.folderId` to `/api/storage-targets/google-drive/auth-url`. Include `targetId` and `expectedUpdatedAt` for renewals. Omitting `enabled`, `quotaBytes`, `description` or the folder during renewal preserves its saved value. An empty folder selects the root. The response contains `authUrl`, `flowId` and `expiresAt`.

Use the initiating account or API key for both steps. Post only `state` and `code` to `/api/storage-targets/google-drive/complete`, or `state` to `/api/storage-targets/google-drive/cancel`. The link is single-use for ten minutes. Completion returns the masked target and the same `flowId`. This identifier correlates browser tabs and cannot replace `state`. After an uncertain result, check the target list before restarting.

## Backup tasks

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/backup/tasks` | Auth | List tasks |
| `GET` | `/api/backup/tasks/tags` | Auth | List task tags |
| `GET` | `/api/backup/tasks/calendar` | Auth | List upcoming backup and verification triggers |
| `POST` | `/api/backup/tasks/calendar/preview` | Operator | Preview one schedule change without saving |
| `GET` | `/api/backup/tasks/export` | Auth | Download all task definitions, or select them with `?ids=1,2` |
| `POST` | `/api/backup/tasks/schedule-preview` | Operator | Check the next five triggers against maintenance windows |
| `POST` | `/api/backup/tasks/:id/retention-preview` | Operator | Estimate retention against existing backups |
| `POST` | `/api/backup/tasks/import-preview` | Operator | Validate task definitions and references without creating tasks |
| `POST` | `/api/backup/tasks/import` | Operator | Import task definitions, up to 1 MiB |
| `POST` | `/api/backup/tasks/batch/toggle` | Operator | Enable or disable tasks in bulk |
| `POST` | `/api/backup/tasks/batch/delete-preview` | Operator | Check dependencies, history and retention locks |
| `POST` | `/api/backup/tasks/batch/delete` | Operator | Delete tasks in bulk |
| `POST` | `/api/backup/tasks/batch/run` | Operator | Run tasks in bulk |
| `GET` | `/api/backup/tasks/:id` | Auth | Read a task |
| `POST` | `/api/backup/tasks` | Operator | Create a task |
| `PUT` | `/api/backup/tasks/:id` | Operator | Update a task |
| `PUT` | `/api/backup/tasks/:id/schedule` | Operator | Replace one active backup or verification schedule |
| `DELETE` | `/api/backup/tasks/:id` | Operator | Delete a task |
| `PUT` | `/api/backup/tasks/:id/toggle` | Operator | Enable or disable a task |
| `POST` | `/api/backup/tasks/:id/run` | Operator | Trigger a backup |
| `POST` | `/api/backup/tasks/:id/verify` | Operator | Trigger verification from a task |

### Edit a task without overwriting a newer plan

For `PUT /api/backup/tasks/:id`, add `expectedUpdatedAt` to the full task payload. Copy the exact `updatedAt` string from `GET /api/backup/tasks/:id` when the editor opens, including the offset and fractional seconds. A stale version returns HTTP 409 `BACKUP_TASK_CHANGED`. Read the latest detail and review the changes before saving again. Do not retry the old payload with a new timestamp.

An empty, null or invalid timestamp returns HTTP 400. Older clients can omit the field. In that case the server only detects changes made while it handles the request. To adjust just one schedule, use [the single-rule endpoint](#save-a-single-schedule).

### Schedule calendar

Any authenticated user can call `GET /api/backup/tasks/calendar?taskId=1&offset=1&days=1` to see tomorrow's triggers for task 1. Both calendar endpoints are read-only. They calculate trigger times without saving, registering or running jobs.

| Query parameter | Meaning |
| --- | --- |
| `offset` | Days from today on the Master, 0–27. Defaults to 0. |
| `days` | Consecutive calendar days, 1–7. Defaults to 7. The sum of `offset` and `days` cannot exceed 28. |
| `taskId` | Optional positive task ID. Omit for all tasks. An unmatched ID returns empty task and event arrays. |

The response includes disabled and manual tasks. Only enabled schedules produce events after `generatedAt`, ordered by instant, task ID and kind. For example, a task with a 01:00–04:00 window skips its noon backup. Its 04:30 verification remains scheduled because maintenance windows apply only to backups.

```json
{
  "code": "OK",
  "message": "success",
  "data": {
    "generatedAt": "2026-12-27T21:37:27+08:00",
    "timeZone": "Asia/Shanghai",
    "dates": ["2026-12-28"],
    "tasks": [{
      "id": 1, "name": "orders", "type": "file", "enabled": true,
      "cronExpr": "0 2,12 * * *", "verifyEnabled": true,
      "verifyCronExpr": "30 4 * * *", "verifyMode": "quick",
      "maintenanceWindows": "time=01:00-04:00",
      "nodeId": 0, "tags": "prod", "updatedAt": "2026-12-27T21:37:27.713224+08:00"
    }],
    "events": [
      {"taskId": 1, "kind": "backup", "at": "2026-12-28T02:00:00+08:00", "outsideWindow": false},
      {"taskId": 1, "kind": "verify", "at": "2026-12-28T04:30:00+08:00", "outsideWindow": false},
      {"taskId": 1, "kind": "backup", "at": "2026-12-28T12:00:00+08:00", "outsideWindow": true}
    ],
    "issues": [],
    "truncated": false
  }
}
```

- `dates` lists local dates on the Master, including days with daylight saving changes. `generatedAt` and `at` use RFC 3339 with the applicable Master offset. The scheduler honors seconds and explicit Cron time zones. For an existing `@every` rule it uses the scheduler's next trigger as the starting point.
- A task with a fixed node may include `nodeName` and, for the Master, `nodeLocal: true`. When `nodeId` is zero, a backup uses the pool named by `nodePoolTag` or runs on the Master if that tag is absent. The calendar does not test node availability or predict execution duration.
- The response allows up to 1,500 events per rule per day and 12,000 overall, sharing capacity across rules and dates. When `truncated` is true, narrow the date range or filter by task. Each affected rule has one issue such as `{"taskId":1,"kind":"backup","code":"limit"}`. Other codes are `invalidSchedule`, `invalidWindow` (legacy window parsing still applies) and `missingAnchor` (no known next interval trigger).

#### Try a schedule change

Operators and administrators can send this JSON to `POST /api/backup/tasks/calendar/preview` to move the noon backup to 03:00 in the preview.

```json
{"taskId":1,"kind":"backup","cronExpr":"0 2,3 * * *","offset":1,"days":1}
```

Provide a positive `taskId`, an enabled schedule kind (`backup` or `verify`) and a nonempty `cronExpr` of up to 64 characters. The JSON body is limited to 4 KiB. The date parameters follow the GET rules. The response has the same shape for that task alone. The other rule and saved `updatedAt` stay unchanged. A draft `@every` interval starts at `generatedAt`.

| HTTP status | Error |
| --- | --- |
| 400 | `BACKUP_TASK_CALENDAR_INVALID` for invalid parameters, or `BACKUP_TASK_INVALID` for an invalid Cron expression, time zone or impossible date. |
| 401 / 403 | Authentication required, or viewer access to preview denied. |
| 404 / 409 | Preview returns `BACKUP_TASK_NOT_FOUND` if the task is missing or `BACKUP_TASK_CHANGED` if the task is disabled or lacks the requested active schedule. Refresh the calendar. |
| 500 | `BACKUP_TASK_CALENDAR_FAILED` if reading the task list fails. |

#### Save a single schedule

After reviewing the preview, an operator or administrator can send `PUT /api/backup/tasks/1/schedule`. Submit only the three fields below. Copy `updatedAt` from the preview exactly, including fractional seconds and the UTC offset.

```json
{"kind":"backup","cronExpr":"0 2,3 * * *","updatedAt":"2026-12-27T21:37:27.713224+08:00"}
```

A successful response identifies the saved rule. Refresh the calendar to get its new revision and next trigger.

```json
{"code":"OK","message":"success","data":{"taskId":1,"kind":"backup","cronExpr":"0 2,3 * * *"}}
```

Only the selected schedule changes. The other rule keeps its next trigger, including for `@every`. A changed interval starts when it is registered at save time. Submitting the current expression with the current revision returns success without changing the revision, restarting the interval or logging another change.

An invalid expression, backup window or unsupported verification mode returns 400. A missing task returns 404. If the version changed, the task was disabled or that schedule is no longer active, the server returns 409 `BACKUP_TASK_CHANGED`. Reload and preview again before saving. A 500 `BACKUP_TASK_SCHEDULE_FAILED` during preparation leaves the previous rule active.

### Schedule and retention previews

Send `{"cronExpr":"0 2 * * *","maintenanceWindows":"time=01:00-03:00"}` to the schedule preview. Each item includes an RFC 3339 `at` and an `outsideWindow` flag. An empty expression means manual execution. A task summary may include `nextBackupAt`, `nextBackupOutsideWindow`, `nextVerifyAt` and `verificationSupported`.

Retention preview accepts the same nonnegative limits as task creation. Omitted `retentionDays` and `maxBackups` default to 30 and 10. Explicit zero disables that limit. Any positive `keepDaily`, `keepWeekly`, `keepMonthly` or `keepYearly` selects tiered retention. The result includes `total`, `candidates`, `candidateSize` in bytes, `locked`, `protectedBases`, `protectedShared` (otherwise eligible records held because of a path conflict) and up to three `oldestIds`. The preview examines successful records without touching stored files.

### Task migration

1. Export v2 JSON with an optional comma-separated list of positive `ids`. The file uses names for nodes, storage targets and dependencies. It omits database passwords and storage credentials. Back up the control plane separately.
2. POST the `version` and `tasks` to `import-preview`. The server accepts v1, v2 and older unversioned files. Both requests are limited to 1 MiB. Results follow the input order and include a one-based `position`, `name`, `success` and optional `taskId`, `skipped`, `error` or `needsPassword`. Check each row. Existing names are skipped.
3. Submit the reviewed tasks to `import`. Add `databasePasswords` keyed by task name only in this request. Send `pauseOnImport: true` to disable new tasks, as the console does by default. Omitting the flag preserves the imported enabled state. The server creates dependencies first. Individual rows can fail. Recheck before retrying.

### Batch actions

Submit distinct positive task IDs in `ids`. For `batch/toggle`, include an explicit boolean `enabled`. For `batch/run`, inspect every row in the response. A successful row means the run was accepted. Use its `recordId` to follow execution. If a row has `unconfirmed: true` or the request was interrupted, check backup history before retrying to avoid starting a duplicate.

### Task deletion

Send `{"ids":[7,9]}` to `batch/delete-preview` and inspect each task's `recordCount`, `totalSize`, `runningCount`, `lockedCount`, `sharedCount` (records with a conflicting direct write) and `blockedBy`. Keep the opaque `revision` for each ID. Supply it as `?expectedRevision=…` on single deletion or send `expectedRevisions` keyed by ID alongside `ids` for a batch. On conflict, refresh and review the selection. A batch reports results per task. See [retention and deletion](/docs/features/backup-types) for cleanup scope.

## Backup and restore records

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/backup/records` | Auth | List and filter backup records |
| `POST` | `/api/backup/records/batch-delete` | Operator | Delete records in bulk |
| `GET` | `/api/backup/records/page` | Auth | Page through backup records with status counts |
| `GET` | `/api/backup/records/conflicts` | Auth | Check for shared archive paths |
| `GET` | `/api/backup/records/:id` | Auth | Read a backup record |
| `GET` | `/api/backup/records/:id/logs/stream` | Auth | Stream logs with server-sent events |
| `GET` | `/api/backup/records/:id/download` | Auth | Download an artifact |
| `GET` | `/api/backup/records/:id/contents` | Auth | Browse artifact contents where supported |
| `GET` | `/api/backup/records/file-points` | Auth | List recovery points for a file task |
| `POST` | `/api/backup/records/:id/files` | Auth | Browse, search or compare file metadata |
| `POST` | `/api/backup/records/file-history` | Auth | Find paths across backups |
| `GET` | `/api/backup/records/:id/restore-sources` | Operator | Check alternative storage coverage for a restore |
| `POST` | `/api/backup/records/:id/restore` | Operator | Start a restore |
| `POST` | `/api/backup/records/:id/replicate` | Operator | Replicate an existing artifact |
| `POST` | `/api/backup/records/:id/verify` | Operator | Verify an existing artifact |
| `PUT` | `/api/backup/records/:id/lock` | Operator | Set retention lock state |
| `DELETE` | `/api/backup/records/:id` | Operator | Delete a record and its managed artifact |
| `GET` | `/api/restore/records` | Auth | List restore records |
| `GET` | `/api/restore/records/page` | Auth | Page through restore records with status counts |
| `GET` | `/api/restore/records/:id` | Auth | Read a restore record |
| `GET` | `/api/restore/records/:id/logs/stream` | Auth | Stream restore logs |
| `GET` | `/api/replication/records` | Auth | List replication records |
| `GET` | `/api/replication/records/page` | Auth | Page through replication records with status counts |
| `GET` | `/api/replication/records/:id` | Auth | Read a replication record |
| `GET` | `/api/verify/records` | Auth | List verification records |
| `GET` | `/api/verify/records/page` | Auth | Page through verification records with status counts |
| `GET` | `/api/verify/records/:id` | Auth | Read a verification record |
| `GET` | `/api/verify/records/:id/logs/stream` | Auth | Stream verification logs |

### Paged records

`GET /api/backup/records/conflicts` compares target IDs and stored paths across tasks, then optionally filters by a positive `taskId`. Omit it to include replicas whose original backup is gone. `page` starts at 1 and `pageSize` defaults to 20 (1–100). The result contains `items`, `page`, `pageSize` and `total`. Each reference lists `recordId`, `targetId`, `replica`, one example `otherId` and, when known, `taskId`. `total` counts references, so one shared path can yield multiple rows. See the [upgrade checklist](../operations/upgrade-recovery) for recovery steps.

The four `/records/page` endpoints return `data.items`, `counts`, `total`, `page` and `pageSize` inside the normal envelope. The original list routes still return arrays. Records sort by start time, then ID, newest first. Use the returned page number if the requested page was past the end.

- `page` starts at 1. `pageSize` defaults to 20 and accepts 1–100.
- Filter by `taskId`, `status` (`running`, `success`, `failed`) and inclusive RFC 3339 start times `dateFrom` and `dateTo`. Counts ignore only the status filter.
- Backups accept `locked`, `storageTargetId`, `backupKind` (`full`, `differential`, `repository`, `binlog`) and literal `q` up to 128 characters for filename, checksum or error text.
- The backup list and its paginated endpoint accept `nodeId` for the node that ran the backup. A positive ID matches exactly. Zero matches runs stored with a zero or missing node ID on the Master. Moving the task does not change this filter.
- On `/api/backup/records/page`, `storageTargetId` selects the primary destination. `additionalTargetId` selects successful direct writes to another destination. For asynchronous copies, use `/api/replication/records/page?destTargetId=2`.
- Use `partial=true` on the backup page to find successful jobs with both successful and failed direct writes. Omit `status` or use `success`. List, dashboard and detail responses expose `uploadedTargets` and `failedTargets` when nonzero. Older records may lack this information. Open the detail for the errors in `storageUploadResults`. Asynchronous replicas have their own history.
- The other three lists accept `backupRecordId`. Restores also accept `nodeId` (0 for Master). Replications accept `destTargetId`.

### Archive download

`GET /api/backup/records/:id/download` returns a private, non-cacheable attachment. Authenticate by header and read the response as binary. For ordinary archives the recorded byte count is sent when available. For CDC the length comes from the exported tar. Reject partial transfers. Check ordinary files against the record checksum. A transfer error after streaming starts does not append a JSON error to the payload.

A queued local restore checks the task revision again after obtaining its execution slot. If the task has changed, the restore ends with a failed status before storage is opened. Refresh the task and confirm the destination again.

### File catalogs and history

Use the read-only [file recovery](../features/file-recovery) queries for large manifests. The older `contents` preview returns at most 10,000 entries. Catalog POST bodies are JSON, limited to 64 KiB. Keywords are limited to 1,024 bytes.

1. `GET /api/backup/records/file-points?taskId=7&limit=30` lists successful recovery points in descending ID order. The default limit is 30 and the maximum is 100. For the next page pass `nextBeforeId` back as `beforeId`. A stored manifest (`hasManifest`) may still need its full baseline.
2. `POST /api/backup/records/43/files` lists direct children of `directory`. Omit it for the archive root. Use exact slash-separated relative paths. `openSingleRoot:true` opens a sole nonempty top-level folder on initial browse.
3. For a recursive query, supply a case-insensitive `keyword`, a `kind` of `file`, `directory` or `link`, or a `compareId`. Set `exactName:true` with the unmodified basename as `keyword` for a single entry under `directory`. Sort with `order` set to `path`, `size` or `modified`. Pages start at 1 with 50 entries by default, up to 200.

```json
{"taskId":7,"directory":"website/config","compareId":42,"change":"changed","page":1,"pageSize":20}
```

The example compares #42 to #43. Both records must have the same task, execution node and known source paths. The response includes `point`, `directory`, `entries`, `total`, `page` and `pageSize`. Comparison counts in `changes` precede the optional `change` filter (`added`, `modified`, `removed`, `unchanged` or `changed` for all differences). A removed path belongs to #42. A modified row includes `previous`. A source mismatch returns 409. An unavailable exact catalog returns 422.

For `POST /api/backup/records/file-history`, send either `{"taskId":7,"keyword":"routes.json"}` or `{"taskId":7,"anchorId":42,"path":"website/config/routes.json"}`. Exact paths are scoped to the anchor's original source. Each batch examines up to eight points and returns `items` with a `status` of `present`, `absent`, `unavailable` or `differentSource`, a `total` and up to three `matches`. Continue with `beforeId` when the response includes `nextBeforeId`.

### Recovery operations

Send `{"mode":"quick"}` or `{"mode":"deep"}` for verification. Deep verification supports files and SQLite. Use `{"destTargetId":12}` to replicate an artifact.

New backup details include `source.type` and, as applicable, `source.sourcePaths`, `source.dbPath`, `source.dbName` and `source.hanaKind`. They describe the archive at creation. Read the current task separately for the destination. Confirm its instance, credentials and original execution node. Older records may have only a format inferred from a standard object key or the current task type in `taskType`. If `source` is absent, independently check the original scope. If `sourceInvalid` is true, restore and verification stop.

HTTP 409 can indicate a changed type, database or source path (`RESTORE_TYPE_CHANGED`, `RESTORE_DATABASE_CHANGED`, `RESTORE_PATH_CHANGED`). After a local file or SQLite path change, pass an explicit `targetPath` to restore separately. A database rename requires reviewing the original task scope before retrying. Direct HANA restore only accepts full data backups. Verification uses the recorded format even if the task has changed.

When confirming a restore, pass the task's original `updatedAt` as `expectedTaskUpdatedAt`. Preserve the full timestamp including its fractional seconds. A configuration change after review returns HTTP 409 (`RESTORE_TASK_CHANGED`). Reload the task and review the destination again. The Agent also checks the configuration revision when fetching a queued restore. Normal backup runs leave that revision unchanged.

For an [SAP HANA](../features/sap-hana) tenant, both `expectedTaskUpdatedAt` and `"confirmHanaClearLog":true` are required. Obtain explicit approval to clear the target log area and confirm that the tenant is offline. The restore record includes `hanaClearLogConfirmed`. Omit this option for other databases.

For restores on the Master, `GET /api/backup/records/:id/restore-sources` lists alternative targets from multi-target uploads and successful replication records. A row includes `targetId`, `name`, `type`, `enabled`, `matched`, `required` and `selectable`. The lookup does not read the objects. Submit a selectable ID in the restore body, for example `{"sourceTargetId":12,"targetPath":"/srv/recovery"}` for a file restore. The server checks coverage again and downloads the entire chain from that one storage target. A disabled or incomplete source returns HTTP 409. A later integrity failure stops the job before application. Omit `sourceTargetId` to use each archive's original storage. Remote Agent restores and CDC repository snapshots do not accept a replacement source.

For a file backup on the Master, submit exact archive paths to `POST /api/backup/records/42/restore`. Include the task revision you reviewed in place of the example timestamp.

```json
{"selectedPaths":["website/config/routes.json"],"targetPath":"/srv/recovery/review-42","newDirectoryOnly":true,"expectedTaskUpdatedAt":"2026-12-18T10:30:00Z"}
```

`newDirectoryOnly` requires `true` and an explicit unused absolute directory. An occupied path returns 409 at submission or fails the queued job if occupied later. Omit this field for the existing merge behavior. Selecting a directory includes all descendants. With an exact manifest, redundancies are removed before recording `selectedPathCount`. The restore record also reports `newDirectoryOnly` when enabled.

For local SQLite, use an unused absolute filename as `targetPath`. For a MySQL binlog backup, supply an RFC 3339 `restoreTime` from the baseline time up to, but excluding, the capture time.

:::warning
An empty body or `{}` requests a full restore to the configured location. Omit unused parameters. Unknown or repeated fields, nulls, empty selections and blank destinations are rejected.
:::

## Templates, reports, and dashboard

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/task-templates` | Auth | List task templates |
| `GET` | `/api/task-templates/:id` | Auth | Read a task template |
| `POST` | `/api/task-templates` | Operator | Create a template |
| `PUT` | `/api/task-templates/:id` | Operator | Update a template |
| `DELETE` | `/api/task-templates/:id` | Operator | Delete a template |
| `POST` | `/api/task-templates/:id/apply` | Operator | Create tasks from a template |
| `GET` | `/api/reports/compliance` | Auth | Read compliance evidence |
| `GET` | `/api/reports/compliance/export` | Auth | Export compliance evidence as CSV |
| `GET` | `/api/dashboard/stats` | Auth | Summary statistics |
| `GET` | `/api/dashboard/timeline` | Auth | Recent activity |
| `GET` | `/api/dashboard/sla` | Auth | RPO and SLA status |
| `GET` | `/api/dashboard/cluster` | Auth | Cluster summary |
| `GET` | `/api/dashboard/breakdown` | Auth | Task and record breakdown |
| `GET` | `/api/dashboard/node-performance` | Auth | Per-node performance |

### Template revisions and evidence

For template updates and applications, send the detail response's `updatedAt` unchanged as `expectedUpdatedAt`. A stale revision returns HTTP 409. Applying a template takes 1–100 `variables` entries with unique task names and returns one result per entry. An explicit `sourcePath` replaces all template paths. A non-empty `sourcePaths` list takes priority. Use `dbPath` for SQLite and `nodeId: 0` to select the Master explicitly.

When editing a database task or template, re-enter `dbPassword` if the engine, host, port, user, execution node or pool changes. The same rule applies to a change of SAP HANA instance number, `viaSystemDB` setting, directly connected tenant, SQL Server instance name or certificate trust. A schedule change can reuse the password.

For each application row that changes `dbHost` or the execution location, supply `variables[].dbPassword` in the request body. This includes changing a node pool to `nodeId: 0`. A blank or masked password fails that row. A replacement applies only to its row and never updates the template. Check each result before retrying. The console accepts passwords separately from pasted columns and clears them after submission.

Compliance requests accept `days` from 1 to 365 (default 30). Verification evidence belongs to the latest successful backup of each task. The CSV endpoint also accepts `q`, `risk` (`ok`, `at_risk`, `not_applicable`) and `verification` (`missing`, `no_backup`, `running`, `failed`, `success`). The dashboard timeline supports `?days=14&calendar=true` for UTC calendar days including today and days without runs.

## Notifications, settings, and administration

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/notifications` | Auth | List notification channels |
| `GET` | `/api/notifications/:id` | Auth | Read a channel |
| `POST` | `/api/notifications` | Operator | Create a channel |
| `PUT` | `/api/notifications/:id` | Operator | Update an unassigned channel |
| `PUT` | `/api/notifications/:id/login-otp` | Admin | Assign or remove a sign-in delivery channel |
| `DELETE` | `/api/notifications/:id` | Operator | Delete a channel |
| `POST` | `/api/notifications/test` | Operator | Test an unsaved configuration |
| `POST` | `/api/notifications/:id/test` | Operator | Test a saved channel |
| `GET` | `/api/settings` | Auth | Read system settings |
| `PUT` | `/api/settings` | Admin | Update system settings |
| `GET` | `/api/settings/audit-webhook` | Admin | Read delivery status and revision |
| `PUT` | `/api/settings/audit-webhook` | Admin | Replace or disable audit delivery |
| `GET` | `/api/users` | Admin | List users |
| `POST` | `/api/users` | Admin | Create a user |
| `PUT` | `/api/users/:id` | Admin | Update a user |
| `POST` | `/api/users/:id/revoke-sessions` | Admin | End interactive sessions and clear trusted devices |
| `POST` | `/api/users/:id/2fa/reset` | Admin | Reset a user's second factor |
| `DELETE` | `/api/users/:id` | Admin | Delete a user |
| `GET` | `/api/api-keys` | Admin | List API keys without plaintext values |
| `POST` | `/api/api-keys` | Admin | Create an API key and return its plaintext once |
| `PUT` | `/api/api-keys/:id/toggle` | Admin | Enable or disable an API key |
| `DELETE` | `/api/api-keys/:id` | Admin | Revoke an API key |

The settings response exposes only public console fields (`site_name`, `language`, `timezone`, `backup_notification_enabled`, `bandwidth_limit`, `audit_retention_days`). Audit webhook URL and secret are write-only. API key creation accepts `ttlHours` from 0 to 87600. Zero or omission means no expiry. The console starts with a 30-day viewer key. Revoking a user's sessions leaves independent API keys, the password and MFA configuration in place.

### Audit delivery

`GET /api/settings/audit-webhook` returns `enabled`, `signed`, `encrypted`, `unavailable`, `revision` and an optional `updatedAt`. Both credentials stay private. If decryption fails, `unavailable` is true. Check the configured encryption key before clearing or replacing the stored values.

Send `expectedRevision` from this response with every `PUT` to the same path. HTTP 409 means another change was saved. Refresh the status and review the destination again.

| `mode` | Other fields | Effect |
| --- | --- | --- |
| `signed` | `url`, `secret` | Replace both values and sign new events |
| `unsigned` | `url` | Replace the address and remove the secret |
| `disabled` | None | Stop forwarding and clear both values |

Use a direct HTTPS endpoint. HTTP is supported for local receivers. Never put credentials in the API query string. Settings updates reject null values and duplicate keys. With the legacy `PUT /api/settings`, changing a signed receiver's `audit_webhook_url` also requires `audit_webhook_secret` or an explicit empty string. An empty address disables delivery.

### Sign-in delivery assignment

The channel list includes `loginOtp`. For `PUT /api/notifications/:id/login-otp`, send `enabled` (boolean), `previousId` (the currently assigned ID of the same type, or 0) and `expectedUpdatedAt` (the exact timestamp from the target row). Assignment also requires `endpoint` matching the saved SMTP `host:port` or full HTTPS SMS gateway URL. Send it only in the JSON body. Unassignment uses the current channel ID for both the path and `previousId`.

Changing an assigned channel through ordinary edit or delete, using a stale revision or unassigning a method in use returns HTTP 409. A replacement can switch the assignment directly. See [Notifications](../features/notifications).

## Audit, events, search, and discovery

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/audit-logs` | Auth | List and filter audit records |
| `GET` | `/api/audit-logs/export` | Auth | Export audit records |
| `GET` | `/api/events/stream` | Auth | Stream real-time application events with SSE |
| `GET` | `/api/search` | Auth | Search supported resources |
| `POST` | `/api/database/discover` | Operator | List MySQL or PostgreSQL databases on the chosen node |

Use the same `category`, `action`, `username`, `clientIp`, `targetType`, `targetId`, `keyword`, `dateFrom` and `dateTo` filters for audit lists and exports. Times use RFC 3339. Lists support `limit` and `offset`. CSV export returns up to 10,000 matching entries. Narrow the time range to export longer histories.

Database discovery takes `type` (`mysql` or `postgresql`), `host`, `port` (1–65535), `user`, a fresh `password` and optional `nodeId`. The Master runs the query locally when the node is omitted, zero or the local node. A missing or offline remote node fails the request. Sign in as an administrator or operator. Password masks are invalid.

Remote discovery and directory listings wait up to 15 seconds. Canceling the request withdraws queued work and discards late results. A query already running on a node may finish. The Master encrypts database connection details in the queue and clears the parameters when claimed or expired.

## Nodes

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/api/nodes` | Auth | List nodes |
| `GET` | `/api/nodes/:id` | Auth | Read a node |
| `GET` | `/api/nodes/:id/fs/list` | Operator | Browse the selected node filesystem |
| `POST` | `/api/nodes` | Admin | Create a node |
| `POST` | `/api/nodes/batch` | Admin | Create up to 50 nodes |
| `PUT` | `/api/nodes/:id` | Admin | Update a node |
| `GET` | `/api/nodes/:id/delete-preview` | Admin | Check tasks, historical backups and pending work |
| `DELETE` | `/api/nodes/:id` | Admin | Delete an unreferenced node |
| `POST` | `/api/nodes/:id/install-tokens` | Admin | Create a one-time installer |
| `GET` | `/api/nodes/:id/install-script-preview` | Admin | Preview generated install material |
| `POST` | `/api/nodes/:id/rotate-token` | Admin | Rotate the long-lived node token |

Read `/api/nodes/:id/delete-preview` and inspect `canDelete` before removing a remote node. Check `taskCount`, `backupCount`, `runningCount`, `restoreCount` and `commandCount` separately. Commands can overlap with running jobs. Send the URL-encoded preview name as `expectedName` on `DELETE /api/nodes/:id`. The server checks the name and dependencies again. Refresh the preview on conflict. See [retiring a node](/docs/features/multi-node).

Use `includeEmbedded: false` in the JSON body of `POST /api/nodes/:id/install-tokens` to omit `scriptBase64`. Legacy callers that omit the option still receive this field containing a long-lived credential. A script download and the corresponding Docker Compose URL share one use. An expired, consumed or superseded link returns `410`. Installation and rotation apply to remote nodes only.

`POST /api/nodes/:id/rotate-token` keeps the previous Agent credential valid for 24 hours. Append `?revokePrevious=true` for immediate revocation of both existing credentials. Save the returned `newToken` privately and require `previousRevoked: true` before assuming immediate revocation. Both modes invalidate earlier one-time links.

## Agent protocol

These routes are for the `backupx agent` process and authenticate inside the handler with the node token.

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `POST` | `/api/agent/heartbeat` | Agent | Report liveness and node state |
| `POST` | `/api/agent/commands/poll` | Agent | Claim a pending command |
| `POST` | `/api/agent/commands/:id/result` | Agent | Report a command result |
| `GET` | `/api/agent/tasks/:id` | Agent | Fetch a runnable task specification |
| `POST` | `/api/agent/records/:id` | Agent | Append logs or update backup state |
| `PUT` | `/api/agent/records/:id/artifacts/:targetId` | Agent | Stream a relayed artifact to the Master |
| `GET` | `/api/agent/restores/:id/spec` | Agent | Fetch restore instructions |
| `GET` | `/api/agent/restores/:id/artifact` | Agent | Stream a restore artifact |
| `POST` | `/api/agent/restores/:id` | Agent | Update restore state |
| `GET` | `/api/v1/agent/self` | Agent | Validate node identity during installation |

## Public operational and install routes

| Method | Endpoint | Access | Description |
| --- | --- | --- | --- |
| `GET` | `/health` | Public | Liveness |
| `GET` | `/api/health` | Public | API-prefixed liveness alias |
| `GET` | `/ready` | Public | SQLite readiness |
| `GET` | `/api/ready` | Public | API-prefixed readiness alias |
| `GET` | `/metrics` | Public | Prometheus metrics |
| `GET` | `/install/:token` | Public | Consume a one-time Agent installer token |
| `GET` | `/api/install/:token` | Public | API-prefixed installer route |
| `GET` | `/install/:token/compose.yml` | Public | Render a Docker Agent Compose file |
| `GET` | `/api/install/:token/compose.yml` | Public | API-prefixed Docker Compose route |

Restrict probes and metrics to monitoring networks. Install tokens are single-use, time-limited secrets and must not be written to public logs.

## Response formats

Most JSON successes use:

~~~json
{
  "code": "OK",
  "message": "success",
  "data": {}
}
~~~

Errors use an HTTP 4xx or 5xx status plus a stable application code:

~~~json
{
  "code": "BACKUP_TASK_NOT_FOUND",
  "message": "备份任务不存在"
}
~~~

Clients should branch on the HTTP status and `code`, not the localized `message`.

Artifact downloads, task JSON export, audit or compliance exports, installer responses, and `/metrics` return their native content types instead of the JSON envelope. Log and event streams use `text/event-stream`; reverse proxies must keep response buffering disabled.
