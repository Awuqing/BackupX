---
sidebar_position: 5
title: 通知
description: 备份成功或失败时通过邮件、Webhook、Telegram 推送通知。
---

# 通知

在通知配置中可检查哪些告警还没有启用的接收渠道。选择缺失的事件即可预填订阅，再选择渠道并核对接收人。测试会真实发送消息，请确认使用草稿还是已保存的配置。

## 邮件（SMTP）

| 字段 | 说明 |
|------|------|
| SMTP 主机 / 端口 | 如 `smtp.gmail.com:587` |
| 用户名 / 密码 | 建议使用专用应用密码 |
| 发件人地址 | 邮件 `From:` 头 |
| 收件人列表 | 英文逗号分隔 |

## Webhook

BackupX 发送含 `title`、`body` 和 `fields` 的 JSON POST 请求。可选的共享密钥放在 `X-BackupX-Secret` 请求头里。接收端可通过 `fields.eventType` 区分运维事件。下面是一条备份成功通知的结构。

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

| 字段 | 说明 |
|------|------|
| Bot Token | 在 [@BotFather](https://t.me/BotFather) 创建 |
| Chat ID | 数字型，可通过 `/start` 后调 Bot 的 `getUpdates` 获取 |

## 事件规则

每个渠道可通过 `eventTypes` 单独订阅以下事件。

- 备份与恢复支持 `backup_success`、`backup_failed`、`restore_success` 和 `restore_failed`。
- 验证与复制失败使用 `verify_failed`、`replication_failed`。对应的成功事件可在控制台实时通知中查看。
- 监控告警包括 `sla_violation`、`storage_unhealthy`、`storage_capacity_warning` 和 `agent_outdated`。

编辑时省略 `eventTypes` 会保留原有订阅。传空列表会使用旧版 `onSuccess` 和 `onFailure` 开关，仅控制备份事件。暂停的渠道不计入覆盖范围。连续失败告警阈值在各备份任务中设置。

已保存的密码、Webhook 地址、密钥及机器人令牌会被隐藏。修改 Webhook 地址或 SMTP 主机、端口时，需重新输入对应的已保存凭据，或用 `null` 明确清除可选凭据。请核对订阅并测试预期接收方后再启用。
