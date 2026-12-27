---
sidebar_position: 2
title: 快速开始
description: 在 Master 上备份一个小目录，把文件恢复到独立目录，再核对恢复结果。
---

# 快速开始

完成[安装](./installation)后，先在 Master 本机用一个小目录演练备份和恢复。示例目录 `/srv/website` 里有一份你熟悉的测试文件 `config/routes.json`。对照恢复结果前，先保留原文件不动。

## 1. 打开控制台

浏览器访问 `http://your-server:8340`。首次打开会引导创建管理员账户。

## 2. 添加存储目标

进入 **存储目标 → 新建存储目标**。备份应写到源目录之外。本机测试可以选择本地磁盘，填写可写目录，例如 `/srv/backups`。

| 类型 | 需要填写 |
|------|---------|
| 阿里云 OSS | Region + AccessKey ID/Secret + Bucket |
| 腾讯云 COS | Region + SecretId/SecretKey + Bucket（格式 `name-appid`） |
| 七牛云 Kodo | Region + AccessKey/SecretKey + Bucket |
| S3 兼容 | Endpoint + AccessKey + Bucket |
| Google Drive | Client ID/Secret → 点击「授权」完成 OAuth |
| WebDAV | 服务器地址 + 用户名/密码 |
| FTP | 主机 + 端口 + 用户名/密码 |
| 本地磁盘 | 目标目录路径 |
| SFTP / Azure / Dropbox / OneDrive 等 | 选择对应类型后填写必填项，高级配置默认折叠 |

:::tip
国内云厂商只需填 Region 和 AccessKey，系统自动组装 Endpoint。Rclone 类型的配置项按"必填 / 可选"分层展示，高级选项默认折叠。
:::

保存后点击 **测试连接**。使用 Docker 时填写容器内路径。源目录可只读挂载，本地备份和恢复目录分别挂载到 Master 可写的位置。

## 3. 创建备份任务

进入 **备份任务 → 新建任务**。

1. 在 **基础信息** 中填写任务名称，选择 **文件目录**，保留 Master 本机作为源服务器。本次演练选择 **仅手动执行**。
2. 在 **源配置** 中填写 `/srv/website`。如果要备份数据库，请按对应的[备份类型](../features/backup-types)填写连接信息。
3. 在 **存储与策略** 中选择刚测试过的目标，核对压缩、保留策略和加密设置，点击 **保存任务**。

对于路由到 Agent 的任务，加密必须关闭，因为 Agent 不会拿到 Master 的加密密钥。BackupX 会在创建/更新阶段拒绝开启加密的远程节点或节点池任务。

点击 **立即执行**，在 **备份记录** 中等待成功并记下备份编号。选了多个存储目标时，请逐个查看结果。任务成功时，仍可能有部分目标写入失败。

:::warning
需要保留历史时，请停用任务。删除任务会同时移除备份记录和受管备份文件。确认前请阅读[保留策略与删除](/docs/features/backup-types)。
:::

## 4. 恢复一个文件

1. 进入 **文件恢复**，选择测试任务，按刚记下的编号找到恢复点。进入 `website/config`，只勾选 `routes.json`。
2. 点击 **恢复选中项**，选择 **指定其他目录**，保持勾选 **仅写入新目录**。先准备可写的父目录 `/srv/recovery`，再填写 `/srv/recovery/test-01`。最后一级 `test-01` 留给 BackupX 创建。
3. 核对预览路径应为 `/srv/recovery/test-01/website/config/routes.json`。如指向原文件，先取消。确认无误后点击 **开始恢复**。
4. 在 **恢复记录** 中确认执行成功，回到 Master 对比恢复出的文件和原测试文件。重试时换一个新目录。

如需查找旧版本或比较两份备份，参阅[文件恢复](../features/file-recovery)。

## 5. 安排下一次备份

核对恢复结果后，编辑任务，把 **仅手动执行** 改为定时计划。保存后打开[计划日历](../operations/schedule-calendar)，确认下次备份在维护窗口内。如需定时验证，请在备份和验证之间留足执行时间。

## 6. 配置通知（可选）

**通知配置** 页面支持邮件、Webhook、Telegram 三种方式，可分别配置成功/失败时是否推送。

## 继续阅读

- 了解 [备份类型](/docs/features/backup-types) 和 [存储后端](/docs/features/storage-backends)
- 上线生产前阅读[安全加固](/docs/operations/security)、[监控与告警](/docs/operations/monitoring)和[升级与恢复](/docs/operations/upgrade-recovery)
- 使用 SAP HANA？参考 [SAP HANA 支持](/docs/features/sap-hana)
- 管理多台服务器？参考 [多节点集群](/docs/features/multi-node)
