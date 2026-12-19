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

## 登录投递

管理员可分别指定一个启用的 SMTP 渠道和一个可信的 HTTPS 短信 Webhook。进入「通知配置 → 登录投递」，选择验证方式和渠道，再次输入已保存的 SMTP 主机和端口或完整短信网关地址，核对后确认。指定渠道不会发送消息。修改普通告警订阅不会改变验证码投递目标。

- 邮件验证码只发送到账号设置的单个邮箱。SMTP 在 465 端口直接使用 TLS，其他端口在服务端声明支持时协商 STARTTLS。投递总超时为 15 秒。
- 短信网关通过 `fields.phone` 和 `fields.code` 获取手机号与验证码，`fields.purpose` 为 `login_otp`。仅选择受控网关，避免将请求体记入访问日志或工单。Webhook 只接受 2xx 响应，不跟随重定向。
- 已绑定的渠道不能直接编辑或删除。变更地址时，先新建并测试替代渠道，再直接切换绑定。仍有账号使用此方式时，不允许单独解除绑定。

旧版实例迁移前请阅读[升级检查清单](../operations/upgrade-recovery)。

## 事件规则

每个渠道可通过 `eventTypes` 单独订阅以下事件。

- 备份与恢复支持 `backup_success`、`backup_failed`、`restore_success` 和 `restore_failed`。
- 验证与复制失败使用 `verify_failed`、`replication_failed`。对应的成功事件可在控制台实时通知中查看。
- 监控告警包括 `sla_violation`、`storage_unhealthy`、`storage_capacity_warning` 和 `agent_outdated`。

编辑时省略 `eventTypes` 会保留原有订阅。传空列表会使用旧版 `onSuccess` 和 `onFailure` 开关，仅控制备份事件。暂停的渠道不计入覆盖范围。连续失败告警阈值在各备份任务中设置。

已保存的密码、Webhook 地址、密钥及机器人令牌会被隐藏。修改 Webhook 地址或 SMTP 主机、端口时，需重新输入对应的已保存凭据，或用 `null` 明确清除可选凭据。请核对订阅并测试预期接收方后再启用。
