---
sidebar_position: 3
title: SAP HANA 支持
description: 两种 SAP HANA 备份模式 — 控制台托管的 hdbsql Runner 和原生 Backint 协议代理。
---

# SAP HANA 支持

BackupX 提供两种 SAP HANA 备份模式，按实际运维流程选择。

## 模式一：hdbsql Runner（控制台托管）

通过 Web 控制台创建 SAP HANA 备份任务，后端调用 `hdbsql` 执行备份。适合希望 BackupX 来管理调度的场景。

每项任务填写一个租户库名或 `SYSTEMDB`，只用字母、数字和下划线。请同步更新 Agent 和 Master。新版 Master 只向支持 HANA 连接与恢复选项的 Agent 下发 HANA 任务。

### 连接与备份设置

| 字段 | 可选值 | 说明 |
|------|--------|------|
| 备份类型 | `data` / `log` | 数据备份或日志备份 |
| 备份级别 | `full` / `incremental` / `differential` | 日志备份时自动禁用 |
| 文件前缀 | `backupChannels: 1` | 使用单一路径前缀。并行传输可用 Backint。 |
| 通过 SYSTEMDB 连接 | `viaSystemDB` | 默认关闭，启用时需填写系统库账号与端口。 |
| 备份尝试次数 | `1 ~ 10` | 包含首次执行。重试前等待 `5s × 本次尝试序号²`。 |
| 实例编号 | 可选 | 仅用作日志标识，留空时从端口推断。实际连接使用主机和 TCP 端口。 |

直连模式使用任务中的数据库。切换连接方式或更改直连租户时需要重填密码，模板同样适用。每个执行主机需安装 [SAP HANA Client 2.5 或更高版本](https://help.sap.com/doc/d2e913b3fc5d4617bce67da49b2ae348/2.17/en-US/SAP_HANA_Client_Whats_New_Guide_en.pdf#page=29)。用 `hdbsql -h2` 查看[登录参数](https://help.sap.com/docs/r/f1b440ded6144a54ada97ff95dac7adf/2.10/en-US/c24d054bbb571014b253ac5d6943b5bd.html)。执行器通过 `-stdin` 传入密码，遇到空白、引号、反斜杠或开头的短横线时使用临时 `-optionsfile`，Linux 文件权限为 `0600`。密码不能含换行或 NUL。请保护工作目录，异常停机后检查残留。缺少任一参数时任务会在发出命令前停止。

[BACKUP DATA](https://help.sap.com/docs/SAP_HANA_PLATFORM/4fe29514fd584807ac9f2a04f6754767/75a06c444e9a4b3287a46a6a40b4ee69.html) 接受一个完整前缀，也可以分别传入目录和前缀。旧任务的通道数大于 1 时，点击“改为单通道”后保存。确认 HANA 服务和 BackupX 能够通过相同的绝对路径访问备份目录。先用小型备份验证访问权限和可用空间。

### 恢复租户

1. 单独保留当前数据副本，核对原节点、租户和文件。快速验证只能确认归档结构，仍需独立演练数据库恢复。
2. 恢复完整的租户备份时，配置系统库连接，让目标租户离线，再确认清空日志区。BackupX 会检查备份卷文件名，要求来自同一租户、同一前缀的完整备份，然后仅提交一次带 `CLEAR LOG` 的 [RECOVER DATA](https://help.sap.com/docs/SAP_HANA_PLATFORM/4fe29514fd584807ac9f2a04f6754767/93637a07e3b544398aa02de1541b903c.html)。该操作会清空目标日志区。如果连接中断，请先在 SAP HANA 中核实恢复进度。
3. 通过 SAP HANA cockpit 或 `recoverSys.py` 离线恢复 SYSTEMDB。增量、差异和日志备份需使用原生工具和完整备份链。隔离恢复演练成功前请保留所有相关文件和目录信息。

## 模式二：Backint 协议代理（HANA 原生接口）

BackupX 内置 Backint Agent，SAP HANA 通过原生 `BACKUP DATA USING BACKINT` 语法调用，数据自动路由到任意 BackupX 存储目标（S3 / OSS / COS / WebDAV / 70+ 后端）。

### 1. 参数文件

确保运行 Backint 的 HANA 系统用户可读取参数和存储配置，并可写入目录数据库和日志所在目录。以下示例使用预先创建的 `/var/lib/backupx-backint`。限制其他用户读取存储凭据。

```ini title="/opt/backupx/backint_params.ini"
#STORAGE_TYPE = s3
#STORAGE_CONFIG_JSON = /opt/backupx/storage.json
#PARALLEL_FACTOR = 4
#COMPRESS = true
#KEY_PREFIX = hana-backup
#CATALOG_DB = /var/lib/backupx-backint/backint_catalog.db
#LOG_FILE = /var/lib/backupx-backint/backint.log
```

### 2. 存储配置（与存储目标 schema 相同）

```json title="/opt/backupx/storage.json"
{
  "endpoint": "https://s3.amazonaws.com",
  "region": "us-east-1",
  "bucket": "hana-prod",
  "accessKeyId": "AKIA...",
  "secretAccessKey": "..."
}
```

### 3. 安装 hdbbackint 包装脚本

将下面的脚本保存为 `hdbbackint`。HANA 直接传入 `-f` 等参数，脚本负责先指定 BackupX 的 `backint` 子命令。自定义安装需调整可执行文件路径。

```sh title="hdbbackint"
#!/bin/sh
exec /opt/backupx/bin/backupx backint "$@"
```

将 `PRD` 替换为实际 SID。在每个执行备份的主机上安装脚本，并在共享 HANA 目录中创建一次链接。如果已有 `hdbbackint`，请先确认现有配置。

```bash
SID=PRD
sudo install -m 0755 ./hdbbackint /opt/backupx/bin/hdbbackint
sudo ln -s /opt/backupx/bin/hdbbackint "/usr/sap/$SID/SYS/global/hdb/opt/hdbbackint"
```

### 4. 在 HANA `global.ini` 中启用

```ini
[backup]
data_backup_using_backint = true
catalog_backup_using_backint = true
log_backup_using_backint = true
data_backup_parameter_file = /opt/backupx/backint_params.ini
log_backup_parameter_file = /opt/backupx/backint_params.ini
```

### 5. CLI 手动调用（用于排查）

```bash
/opt/backupx/bin/backupx backint -f backup  -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
/opt/backupx/bin/backupx backint -f restore -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
/opt/backupx/bin/backupx backint -f inquire -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
/opt/backupx/bin/backupx backint -f delete  -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
```

Backint Agent 使用本地 SQLite 维护 `EBID ↔ 对象键` 目录，所有操作遵循 SAP HANA Backint 协议（`#PIPE` / `#SAVED` / `#RESTORED` / `#BACKUP` / `#NOTFOUND` / `#DELETED` / `#ERROR`）。
