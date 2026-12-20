---
sidebar_position: 5
title: Notifications
description: Email, webhook, and Telegram notifications on backup success or failure.
---

# Notifications

In Notifications, check which alerts have no enabled channel. Select a missing event to start a subscription, choose the destination and review the recipients. A test sends a real message. Confirm whether to test the draft or the saved settings.

## Email (SMTP)

| Field | Notes |
|-------|-------|
| SMTP host / port | e.g. `smtp.gmail.com:587` |
| Username / password | App-specific password recommended |
| From address | Used in `From:` header |
| Recipients | Comma-separated list |

## Webhook

BackupX sends a JSON POST with `title`, `body` and `fields`. The optional shared secret goes in `X-BackupX-Secret`. Use the event name in `fields.eventType` to route operational notifications. This example shows the shape of a backup success event.

```json
{
  "title": "BackupX 备份成功通知",
  "body": "任务：web-files\n状态：成功\n开始时间：2026-10-12T02:00:00Z\n耗时：12 秒",
  "fields": {
    "eventType": "backup_success",
    "taskName": "web-files",
    "status": "成功",
    "recordId": 42,
    "durationSeconds": 12
  }
}
```

## Telegram

| Field | Notes |
|-------|-------|
| Bot token | From [@BotFather](https://t.me/BotFather) |
| Chat ID | Numeric — obtain via `/start` + bot's `getUpdates` |

## Sign-in delivery

An administrator can assign one enabled SMTP channel for email and one trusted HTTPS Webhook for SMS. In **Notifications → Sign-in delivery**, choose the method and channel. Enter the saved SMTP host and port or the complete SMS gateway URL again, then confirm. Assignment does not send a message. A change to ordinary alert subscriptions cannot redirect login codes.

- Login email uses only the mailbox on the account. SMTP uses implicit TLS on port 465 and negotiates STARTTLS when advertised on other ports. Delivery has a 15-second time limit.
- The SMS endpoint receives the phone number and code in `fields.phone` and `fields.code`, with `fields.purpose` set to `login_otp`. Use a gateway you control. Keep payloads out of access logs and ticketing systems. Webhook delivery accepts only a 2xx response and does not follow redirects.
- Assigned channels cannot be edited or deleted. To change an endpoint, create and test a replacement, then assign it directly. Unassignment is blocked while accounts still use that method.

See the [upgrade checklist](../operations/upgrade-recovery) before migrating older installations.

## Event rules

Set `eventTypes` per channel. Select the events you want to receive.

- Backups and restores support `backup_success`, `backup_failed`, `restore_success` and `restore_failed`.
- Verification and replication failures use `verify_failed` and `replication_failed`. Their success events appear in the live console.
- Monitoring alerts use `sla_violation`, `storage_unhealthy`, `storage_capacity_warning` and `agent_outdated`.

Omitting `eventTypes` when editing keeps the existing subscriptions. An empty list uses the legacy `onSuccess` and `onFailure` switches for backups only. A paused channel does not count toward coverage. The consecutive failure threshold is set on each backup task.

Stored passwords, webhook URLs, secrets and bot tokens are masked. When changing the webhook endpoint or SMTP host or port, re-enter the corresponding saved credential or explicitly clear the optional value with `null`. Review subscriptions and test the intended destination before enabling the channel.
