---
sidebar_position: 1
title: API 参考
description: BackupX REST 端点、认证方式、角色边界、流式响应和公开探针。
---

# API 参考

交互式 API 以 `/api` 为根路径。大多数端点接受用户 JWT 或 API Key；Agent 协议使用节点专用 Token。公开探针和一次性安装器在文末单列。

## 认证

### 用户 JWT

通过 `POST /api/auth/login` 获取 JWT，并作为 Bearer Token 发送：

~~~bash
curl -H "Authorization: Bearer $BACKUPX_TOKEN" \
  https://backup.example.com/api/backup/tasks
~~~

根据账号和系统设置，登录过程还可能要求邮件或短信 OTP、TOTP、恢复码、可信设备 Token 或 WebAuthn。

### API Key

管理员可在控制台或通过 `POST /api/api-keys` 创建 API Key。明文 `bax_...` 只返回一次。

~~~bash
curl -H "X-Api-Key: $BACKUPX_API_KEY" \
  https://backup.example.com/api/dashboard/stats
~~~

也支持 `Authorization: Bearer bax_...`。API Key 带有 `admin`、`operator` 或 `viewer` 角色，可禁用并可设置有效期。

### Agent Token

Agent 协议 Handler 从 `X-Agent-Token` 验证节点 Token。它不是用户凭据，不能用于交互式资源 API。

### 权限标记

下表使用这些标记：

| 标记 | 所需权限 |
| --- | --- |
| 公开 | 不需要 JWT 或 API Key；安装路由仍要求一次性 Token |
| 已认证 | 任意 `viewer`、`operator` 或 `admin` |
| 运维 | `operator` 或 `admin` |
| 管理员 | 仅 `admin` |
| Agent | 有效的节点专用 Agent Token |

viewer 可使用读取端点，但不能浏览节点文件系统；operator 可以执行和修改备份资源；admin 还可管理用户、API Key、设置、节点、安装令牌和节点 Token 轮换。角色不满足时返回 HTTP 403。

## 认证与账号安全

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/auth/setup/status` | 公开 | 查询是否需要创建首个管理员 |
| `POST` | `/api/auth/setup` | 公开 | 系统无用户时创建首个管理员 |
| `POST` | `/api/auth/login` | 公开 | 完成密码或 MFA 登录并获取 JWT |
| `POST` | `/api/auth/otp/send` | 公开 | 发送已配置的登录 OTP |
| `POST` | `/api/auth/webauthn/login/options` | 公开 | 开始通行密钥登录 |
| `POST` | `/api/auth/logout` | 已认证 | 确认本地登出，客户端需丢弃当前 JWT |
| `GET` | `/api/auth/profile` | 已认证 | 读取当前账号 |
| `PUT` | `/api/auth/password` | 已认证 | 修改当前账号密码 |
| `POST` | `/api/auth/2fa/setup` | 已认证 | 准备 TOTP 注册 |
| `POST` | `/api/auth/2fa/enable` | 已认证 | 验证后启用 TOTP |
| `POST` | `/api/auth/2fa/recovery-codes` | 已认证 | 重新生成恢复码 |
| `DELETE` | `/api/auth/2fa` | 已认证 | 停用 TOTP |
| `PUT` | `/api/auth/otp/config` | 已认证 | 更新 OTP 登录配置 |
| `POST` | `/api/auth/webauthn/register/options` | 已认证 | 开始注册通行密钥 |
| `POST` | `/api/auth/webauthn/register/finish` | 已认证 | 完成通行密钥注册 |
| `GET` | `/api/auth/webauthn/credentials` | 已认证 | 列出通行密钥 |
| `DELETE` | `/api/auth/webauthn/credentials/:id` | 已认证 | 删除通行密钥 |
| `GET` | `/api/auth/trusted-devices` | 已认证 | 列出可信设备 |
| `DELETE` | `/api/auth/trusted-devices/:id` | 已认证 | 撤销可信设备 |

账号安全端点使用交互式 JWT。密码验证通过后，`AUTH_2FA_REQUIRED` 和 `AUTH_2FA_INVALID` 响应可在 `data` 中返回 `totp`、`passkey`、`email`、`sms` 和 `deliveryUnavailable` 五个布尔值，不含联系方式。可信设备列表用 `current: true` 标明与当前浏览器匹配的设备。移除信任不会结束现有会话。配置验证码时需显式传入布尔值 `enabled`，停用后保留原联系方式。

## 系统与存储目标

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/system/info` | 已认证 | 版本与系统信息 |
| `GET` | `/api/system/update-check` | 已认证 | 检查可用 Release |
| `GET` | `/api/storage-targets` | 已认证 | 存储目标列表 |
| `POST` | `/api/storage-targets` | 运维 | 创建目标 |
| `POST` | `/api/storage-targets/test` | 运维 | 测试未保存配置 |
| `GET` | `/api/storage-targets/rclone/backends` | 已认证 | 可用 rclone 后端 |
| `POST` | `/api/storage-targets/google-drive/auth-url` | 运维 | 开始 Google Drive 授权 |
| `POST` | `/api/storage-targets/google-drive/complete` | 运维 | 完成 Google Drive 授权 |
| `POST` | `/api/storage-targets/google-drive/cancel` | 运维 | 撤销未使用的授权链接 |
| `GET` | `/api/storage-targets/google-drive/callback` | 运维 | 兼容旧版回调，建议改用 `POST /complete` |
| `GET` | `/api/storage-targets/:id` | 已认证 | 读取目标 |
| `PUT` | `/api/storage-targets/:id` | 运维 | 更新目标 |
| `GET` | `/api/storage-targets/:id/delete-preview` | 运维 | 查看删除目标前的关联检查 |
| `DELETE` | `/api/storage-targets/:id` | 运维 | 删除目标 |
| `PUT` | `/api/storage-targets/:id/star` | 运维 | 切换收藏 |
| `POST` | `/api/storage-targets/:id/test` | 运维 | 测试已保存目标 |
| `POST` | `/api/storage-targets/:id/test-draft` | 运维 | 测试当前修改，不覆盖已有配置和测试状态 |
| `GET` | `/api/storage-targets/:id/capacity` | 已认证 | 单独查询物理容量 |
| `GET` | `/api/storage-targets/:id/usage` | 已认证 | 读取已记录用量与物理容量 |
| `GET` | `/api/storage-targets/:id/google-drive/profile` | 已认证 | 读取已连接 Google Drive 账号 |

### 用量与删除检查

一次请求 `GET /api/storage-targets?includeUsage=true` 可读取全部目标的本地统计。每个目标的 `recorded` 包含 `recordCount`（所有主存储记录数）、`additionalCount`、`replicaCount`、`primaryBytes`、`additionalBytes`、`replicaBytes` 和 `totalSize`。同一份备份在同一目标只计一次。单目标 `/usage` 直接返回这些字段。容量探测另提供可选的 `diskUsage` 和 `capacityError`。停用目标跳过探测。

删除前先读取 `/:id/delete-preview`，检查 `canDelete`、`taskCount`、`primaryCount`、`additionalCount`、`replicaCount` 和 `runningCount`。另请核对 `detachedCount`，它统计原备份记录已清理的历史副本。将预览中的 `updatedAt` 原样做 URL 编码，作为 `DELETE /api/storage-targets/:id` 的查询参数 `expectedUpdatedAt`。配置改变或新增依赖会返回 HTTP 409，需重新预览。删除仅移除本地配置。

### 存储凭据与授权

更新目标或测试修改时提交完整配置，将详情中的 `updatedAt` 原样传入 `expectedUpdatedAt`，保留时间精度。收到 `409 STORAGE_TARGET_CHANGED` 后先重新读取详情。测试已保存的连接会更新测试状态。测试草稿也会实际连接存储，并可能创建测试目录。

通过 HTTPS 提交新输入的 WebDAV、FTP 或 rclone 密码选项时，请设置 `passwordFormat` 为 `plain`。省略该字段或使用 `rclone` 时沿用旧版 rclone 格式。请勿将掩码当成新密码。连接身份变化时需要重新输入凭据，可用 JSON `null` 清除可选凭据。

向 `/api/storage-targets/google-drive/auth-url` 提交 Google Drive 草稿，包含 `config.clientId`、`config.clientSecret` 及可选的 `config.folderId`。续授权时一并提交 `targetId` 和 `expectedUpdatedAt`。续授权时省略启用状态、配额、描述或文件夹会保留原值，显式传入空文件夹 ID 会切换到根目录。响应返回 `authUrl`、`flowId` 和 `expiresAt`。

使用发起时的同一账号或 API Key。向 `/api/storage-targets/google-drive/complete` 提交 `state` 和 `code`，或向 `/api/storage-targets/google-drive/cancel` 提交 `state` 撤销链接。链接十分钟内仅可使用一次。成功时返回脱敏的目标详情及同一个 `flowId`。该标识用于区分浏览器标签页，不能替代 `state`。若结果不确定，请先核对目标列表再决定是否重新授权。

## 备份任务

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/backup/tasks` | 已认证 | 任务列表 |
| `GET` | `/api/backup/tasks/tags` | 已认证 | 任务标签 |
| `GET` | `/api/backup/tasks/calendar` | 已认证 | 查看未来的备份与验证触发时间 |
| `POST` | `/api/backup/tasks/calendar/preview` | 运维 | 试排一条计划，不保存修改 |
| `GET` | `/api/backup/tasks/export` | 已认证 | 下载全部任务 JSON，或用 `?ids=1,2` 选择任务 |
| `POST` | `/api/backup/tasks/schedule-preview` | 运维 | 试算接下来五次触发及维护窗口匹配情况 |
| `POST` | `/api/backup/tasks/:id/retention-preview` | 运维 | 对现有备份试算保留策略 |
| `POST` | `/api/backup/tasks/import-preview` | 运维 | 预检任务与依赖，不写入任务 |
| `POST` | `/api/backup/tasks/import` | 运维 | 导入任务，最大 1 MiB |
| `POST` | `/api/backup/tasks/batch/toggle` | 运维 | 批量启用或停用 |
| `POST` | `/api/backup/tasks/batch/delete-preview` | 运维 | 预览依赖、历史记录与保留锁 |
| `POST` | `/api/backup/tasks/batch/delete` | 运维 | 批量删除 |
| `POST` | `/api/backup/tasks/batch/run` | 运维 | 批量执行 |
| `GET` | `/api/backup/tasks/:id` | 已认证 | 读取任务 |
| `POST` | `/api/backup/tasks` | 运维 | 创建任务 |
| `PUT` | `/api/backup/tasks/:id` | 运维 | 更新任务 |
| `PUT` | `/api/backup/tasks/:id/schedule` | 运维 | 单独替换已启用的备份或验证计划 |
| `DELETE` | `/api/backup/tasks/:id` | 运维 | 删除任务 |
| `PUT` | `/api/backup/tasks/:id/toggle` | 运维 | 启用或停用 |
| `POST` | `/api/backup/tasks/:id/run` | 运维 | 触发备份 |
| `POST` | `/api/backup/tasks/:id/verify` | 运维 | 从任务触发验证 |

### 编辑任务时保留其他人的修改

调用 `PUT /api/backup/tasks/:id` 时，在完整任务参数中加入 `expectedUpdatedAt`。字段值取自打开编辑页时 `GET /api/backup/tasks/:id` 返回的 `updatedAt`，原样保留时区偏移和秒的小数部分。版本过期返回 HTTP 409 `BACKUP_TASK_CHANGED`。请读取最新详情，对比后重新编辑，避免只替换时间戳重试旧草稿。

空字符串、null 或非法时间会返回 HTTP 400。旧客户端可省略该字段，此时服务端只能检测处理请求期间发生的并发修改。仅调整一项定时计划时，可以直接[保存单条计划](#保存单条计划)。

### 计划日历

所有已认证用户均可调用 `GET /api/backup/tasks/calendar?taskId=1&offset=1&days=1` 查询任务 1 明天的触发时间。查询和试排接口都只读，只计算触发时间，不保存配置、不注册调度，也不执行任务。

| 查询参数 | 含义 |
| --- | --- |
| `offset` | 相对 Master 当地今天的自然日偏移，取值 0–27，默认 0。 |
| `days` | 连续查询 1–7 个自然日，默认 7。`offset` 和 `days` 之和不能超过 28。 |
| `taskId` | 可选的正整数任务编号。省略时查询全部任务，未匹配时任务和事件均返回空数组。 |

任务摘要包含停用和仅手动执行的任务。只有已启用的定时计划会产生晚于 `generatedAt` 的事件，按触发时刻、任务编号、计划类型排序。下例中维护窗口为 01:00–04:00，中午的备份因窗口限制跳过。维护窗口只约束备份，04:30 的验证仍按计划触发。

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

- `dates` 列出 Master 当地日期，按夏令时变化处理每日边界。`generatedAt` 和 `at` 均为 RFC 3339 格式，包含相应时刻的 Master 时区偏移。支持带秒或指定时区的 Cron。已有 `@every` 计划按调度器的下一次实际触发时间起算。
- 固定节点可返回 `nodeName`，绑定本机时还会返回 `nodeLocal: true`。`nodeId` 为 0 时，备份使用 `nodePoolTag` 指定的节点池，未指定节点池时由 Master 执行。日历不检查节点是否在线，也不预测执行时长。
- 每条规则每天最多返回 1,500 个事件，单次请求最多 12,000 个，按规则和日期轮流分配。`truncated` 为真时可缩短日期范围或指定任务。每条被截断的规则会在 `issues` 中出现一次，例如 `{"taskId":1,"kind":"backup","code":"limit"}`。其他提示为 `invalidSchedule`（计划无效）、`invalidWindow`（仍按历史兼容方式解析窗口）和 `missingAnchor`（无法取得下一次间隔触发时间）。

#### 试排计划

运维和管理员可向 `POST /api/backup/tasks/calendar/preview` 提交以下 JSON，试排将中午备份移到 03:00 的效果。

```json
{"taskId":1,"kind":"backup","cronExpr":"0 2,3 * * *","offset":1,"days":1}
```

必填项包括正整数 `taskId`、已启用的计划类型 `kind`（`backup` 或 `verify`）和不超过 64 个字符的非空 `cronExpr`。JSON 请求体上限为 4 KiB，日期参数沿用 GET 的规则。响应结构相同，仅包含该任务，另一条计划及保存时的 `updatedAt` 保持不变。草稿中的 `@every` 从 `generatedAt` 起算。

| HTTP 状态码 | 错误 |
| --- | --- |
| 400 | `BACKUP_TASK_CALENDAR_INVALID` 表示参数无效。`BACKUP_TASK_INVALID` 表示 Cron 表达式、时区错误或日期无法触发。 |
| 401 / 403 | 未通过认证，或查看者无权试排。 |
| 404 / 409 | 试排时任务不存在返回 `BACKUP_TASK_NOT_FOUND`，任务已停用或缺少对应的有效定时计划返回 `BACKUP_TASK_CHANGED`。请刷新日历。 |
| 500 | `BACKUP_TASK_CALENDAR_FAILED` 表示读取任务列表失败。 |

#### 保存单条计划

确认试排结果后，运维或管理员可调用 `PUT /api/backup/tasks/1/schedule`。只提交以下三个字段。`updatedAt` 请从试排结果原样复制，保留小数秒和时区偏移。

```json
{"kind":"backup","cronExpr":"0 2,3 * * *","updatedAt":"2026-12-27T21:37:27.713224+08:00"}
```

成功响应会列出已保存的规则。请刷新日历，读取新版本和下次触发时间。

```json
{"code":"OK","message":"success","data":{"taskId":1,"kind":"backup","cronExpr":"0 2,3 * * *"}}
```

每次只替换选中的计划。另一条规则即使使用 `@every`，下次触发时间也保持不变。修改后的间隔计划从保存时重新登记的时刻起算。使用当前版本提交相同表达式会返回成功，版本和起算点保持不变，也不会重复记录变更审计。

表达式、备份窗口无效或验证模式不受支持时返回 400。任务不存在时返回 404。版本有变化、任务已停用或对应计划不再启用时返回 409 `BACKUP_TASK_CHANGED`，请刷新并重新试排后再保存。调度准备失败时返回 500 `BACKUP_TASK_SCHEDULE_FAILED`，原计划继续生效。

### 调度与保留试算

向调度预览发送 `{"cronExpr":"0 2 * * *","maintenanceWindows":"time=01:00-03:00"}`。每项含 RFC 3339 格式的 `at` 和窗口外标记 `outsideWindow`。留空表示仅手动执行。任务摘要可包含 `nextBackupAt`、`nextBackupOutsideWindow`、`nextVerifyAt` 与 `verificationSupported`。

保留试算接受与创建任务相同的非负参数。省略 `retentionDays` 和 `maxBackups` 时分别默认 30 天和 10 份，显式填 0 可关闭相应限制。只要 `keepDaily`、`keepWeekly`、`keepMonthly`、`keepYearly` 之一大于 0，就启用分层保留。响应包含 `total`、`candidates`、按字节计的 `candidateSize`、`locked`、`protectedBases`、`protectedShared`（原本应淘汰但因路径冲突保留的记录数）和最多三个 `oldestIds`。试算只检查成功记录，不接触存储文件。

### 迁移任务

1. 导出 v2 JSON。可用英文逗号分隔的正整数 `ids` 指定范围。文件按名称引用节点、存储和依赖，排除数据库密码与存储凭据。控制面数据需另行备份。
2. 将 `version` 和 `tasks` 提交到 `import-preview`。支持 v1、v2 和未标版本的旧文件。预检和确认请求各限 1 MiB。结果按输入顺序返回，包含从 1 开始的 `position`、`name`、`success`，以及可选的 `taskId`、`skipped`、`error`、`needsPassword`。请逐行核对，同名任务会跳过。
3. 将确认过的任务提交到 `import`，只在这一步附上以任务名为键的 `databasePasswords`。设置 `pauseOnImport: true` 可停用新任务，控制台默认这样处理。API 省略此项时沿用文件中的启用状态。服务端先创建上游任务，各行可能部分成功，重试前请重新预检。

### 批量操作

`ids` 传入互不重复的正整数任务 ID。调用 `batch/toggle` 时须显式提供布尔值 `enabled`。调用 `batch/run` 后逐条检查结果，`success: true` 只表示任务已受理，使用返回的 `recordId` 追踪实际执行状态。若某行标记 `unconfirmed: true` 或请求中断，先核对备份记录再重试，避免重复触发。

### 删除任务

将 `{"ids":[7,9]}` 提交到 `batch/delete-preview`，核对每项的 `recordCount`、`totalSize`、`runningCount`、`lockedCount`、`sharedCount`（直写路径冲突的记录数）和 `blockedBy`。保留各 ID 对应的 `revision` 原值。单项删除时传入 `?expectedRevision=…`，批量时在 `ids` 之外附上以 ID 为键的 `expectedRevisions`。遇到冲突请刷新并重新核对范围。批量操作逐项返回结果。清理范围详见[保留策略与删除](/docs/features/backup-types)。

## 备份与恢复记录

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/backup/records` | 已认证 | 列出并筛选备份记录 |
| `POST` | `/api/backup/records/batch-delete` | 运维 | 批量删除记录 |
| `GET` | `/api/backup/records/page` | 已认证 | 分页查询备份记录与各状态计数 |
| `GET` | `/api/backup/records/conflicts` | 已认证 | 核对归档路径冲突 |
| `GET` | `/api/backup/records/:id` | 已认证 | 读取备份记录 |
| `GET` | `/api/backup/records/:id/logs/stream` | 已认证 | 通过 SSE 输出日志 |
| `GET` | `/api/backup/records/:id/download` | 已认证 | 下载产物 |
| `GET` | `/api/backup/records/:id/contents` | 已认证 | 浏览支持类型的产物内容 |
| `GET` | `/api/backup/records/file-points` | 已认证 | 分页查询文件任务的恢复点 |
| `POST` | `/api/backup/records/:id/files` | 已认证 | 浏览、查找或对比清单 |
| `POST` | `/api/backup/records/file-history` | 已认证 | 跨版本查找文件和目录 |
| `GET` | `/api/backup/records/:id/restore-sources` | 运维 | 查询恢复链在其他存储上的覆盖情况 |
| `POST` | `/api/backup/records/:id/restore` | 运维 | 启动恢复 |
| `POST` | `/api/backup/records/:id/replicate` | 运维 | 复制已有产物 |
| `POST` | `/api/backup/records/:id/verify` | 运维 | 验证已有产物 |
| `PUT` | `/api/backup/records/:id/lock` | 运维 | 设置保留锁 |
| `DELETE` | `/api/backup/records/:id` | 运维 | 删除记录及受管产物 |
| `GET` | `/api/restore/records` | 已认证 | 恢复记录列表 |
| `GET` | `/api/restore/records/page` | 已认证 | 分页查询恢复记录与各状态计数 |
| `GET` | `/api/restore/records/:id` | 已认证 | 恢复记录详情 |
| `GET` | `/api/restore/records/:id/logs/stream` | 已认证 | 恢复日志 SSE |
| `GET` | `/api/replication/records` | 已认证 | 复制记录列表 |
| `GET` | `/api/replication/records/page` | 已认证 | 分页查询复制记录与各状态计数 |
| `GET` | `/api/replication/records/:id` | 已认证 | 复制记录详情 |
| `GET` | `/api/verify/records` | 已认证 | 验证记录列表 |
| `GET` | `/api/verify/records/page` | 已认证 | 分页查询验证记录与各状态计数 |
| `GET` | `/api/verify/records/:id` | 已认证 | 验证记录详情 |
| `GET` | `/api/verify/records/:id/logs/stream` | 已认证 | 验证日志 SSE |

### 记录分页

`GET /api/backup/records/conflicts` 先跨任务比对存储目标编号和记录中的路径，再按可选正整数 `taskId` 筛选。省略该参数时也会列出原备份记录已清理的副本。`page` 从 1 开始，`pageSize` 默认为 20，范围 1–100。返回 `items`、`page`、`pageSize` 和 `total`。每条引用包含 `recordId`、`targetId`、`replica`、一个冲突示例 `otherId` 和可追溯时的 `taskId`。`total` 统计引用数，同一路径可能有多行。处理步骤见[升级核对清单](../operations/upgrade-recovery)。

四个 `/records/page` 接口均在响应的 `data` 中返回 `items`、`counts`、`total`、`page` 和 `pageSize`。原列表接口仍返回数组。按开始时间和 ID 倒序排列。请求超出末页时，以实际返回的页码为准。

- `page` 从 1 开始。`pageSize` 默认 20，范围 1 至 100。
- 支持 `taskId`、`status`（`running`、`success`、`failed`）和 RFC 3339 格式的开始时间范围 `dateFrom`、`dateTo`，含两端。各状态计数仅忽略状态筛选。
- 备份还支持 `locked`、`storageTargetId`、`backupKind`（`full`、`differential`、`repository`、`binlog`），以及最多 128 字的 `q`，按字面匹配文件名、校验值或错误信息。
- 备份记录列表和分页接口支持用 `nodeId` 筛选实际执行节点。正数精确匹配节点编号，0 匹配节点编号为 0 或空值的本机记录。任务迁移后仍按原节点筛选。
- `/api/backup/records/page` 的 `storageTargetId` 筛选主存储，`additionalTargetId` 筛选成功写入的其他直写目标。异步副本请查询 `/api/replication/records/page?destTargetId=2`。
- 备份分页可用 `partial=true` 查找直写目标有成功也有失败的记录。此时 `status` 留空或传 `success`。列表、仪表盘和详情会返回非零的 `uploadedTargets` 与 `failedTargets`。旧记录可能没有这些数据。各目标的失败原因见详情中的 `storageUploadResults`。异步副本仍单独统计。
- 其他三类记录可按 `backupRecordId` 查询。恢复支持 `nodeId`，0 表示 Master。复制支持 `destTargetId`。

### 下载归档

`GET /api/backup/records/:id/download` 返回禁止缓存的私有附件。通过请求头认证，并按二进制接收。普通归档在已知时返回记录的字节数，CDC 返回实际导出 tar 的长度。应拒绝不完整的传输，并按记录中的摘要核对普通归档。开始传输后发生故障时，接口不会在文件末尾追加 JSON 错误。

本地恢复取得执行槽后会复核任务版本。如果排队期间配置已改变，恢复记录将在读取存储之前进入失败状态。请刷新任务，重新确认目标。

### 文件目录与历史版本

[文件恢复](../features/file-recovery)使用以下只读接口查询大清单。原 `contents` 预览最多返回 10,000 项。目录和历史查询的 POST 请求体为 JSON，上限 64 KiB。关键词最长 1,024 字节。

1. `GET /api/backup/records/file-points?taskId=7&limit=30` 按 ID 降序列出成功的恢复点。默认返回 30 项，最多 100 项。把响应中的 `nextBeforeId` 作为下一页的 `beforeId`。即使已有清单（`hasManifest`），差异版仍可能需要全量基线。
2. `POST /api/backup/records/43/files` 列出 `directory` 的直接子项。省略时从归档根目录开始。相对路径以 `/` 分隔。初次浏览时可设 `openSingleRoot:true`，自动进入唯一且非空的顶层目录。
3. 提供不区分大小写的 `keyword`、类型 `kind`（`file`、`directory`、`link`）或 `compareId` 会递归查询。精确定位时传 `exactName:true` 并把原始文件名作为 `keyword`，只查 `directory` 下的同名项。排序 `order` 支持 `path`、`size`、`modified`。页码从 1 开始，默认每页 50 项，最多 200 项。

```json
{"taskId":7,"directory":"website/config","compareId":42,"change":"changed","page":1,"pageSize":20}
```

示例将 #42 与当前版 #43 对比。两者必须属于同一任务、同一节点且有相同的已知源路径。响应包含 `point`、`directory`、`entries`、`total`、`page` 和 `pageSize`。对比计数 `changes` 在应用 `change` 筛选之前统计。可筛选 `added`、`modified`、`removed`、`unchanged` 或全部变化 `changed`。已删除路径需要从 #42 选取。修改项的原始元数据在 `previous` 中。来源不一致时返回 409，无法提供精确清单时返回 422。

调用 `POST /api/backup/records/file-history` 时传入 `{"taskId":7,"keyword":"routes.json"}` 或 `{"taskId":7,"anchorId":42,"path":"website/config/routes.json"}`。精确路径以锚点版本的原始来源为准。每批最多检查 8 个版本，`items` 中每项返回 `status`（`present`、`absent`、`unavailable`、`differentSource`）、命中总数 `total` 和最多 3 条 `matches`。响应含 `nextBeforeId` 时可传 `beforeId` 继续。

### 恢复相关操作

验证请求可传 `{"mode":"quick"}` 或 `{"mode":"deep"}`。文件与 SQLite 支持深度验证。复制请求使用 `{"destTargetId":12}` 指定目标。

新备份的详情包含创建时的 `source.type`，并按类型提供 `source.sourcePaths`、`source.dbPath`、`source.dbName` 和 `source.hanaKind`。恢复去向从当前任务单独读取，请核对目标实例、账号和原执行节点。旧记录的 `taskType` 可能从标准对象路径推得，也可能沿用当前任务类型。没有 `source` 时，请另行核对原范围。若 `sourceInvalid` 为真，恢复和验证都会停止。

类型、库名或源路径变更可能返回 HTTP 409（`RESTORE_TYPE_CHANGED`、`RESTORE_DATABASE_CHANGED`、`RESTORE_PATH_CHANGED`）。本机文件或 SQLite 路径变更后，可明确传 `targetPath` 另存。库名变更时需先核对原任务范围。HANA 仅支持直接恢复完整数据备份。修改任务类型后，验证仍按记录中的归档格式执行。

确认恢复时，将任务详情的 `updatedAt` 原值作为 `expectedTaskUpdatedAt` 提交，保留完整的小数秒。确认后配置发生变化会返回 HTTP 409（`RESTORE_TASK_CHANGED`），请重新读取任务并核对目标。Agent 领取排队中的恢复任务时也会检查配置版本。正常运行备份不改变此版本。

恢复 [SAP HANA](../features/sap-hana) 租户时必须同时提交 `expectedTaskUpdatedAt` 和 `"confirmHanaClearLog":true`。提交前需确认租户已离线，并取得清空目标日志区的明确授权。恢复记录会返回 `hanaClearLogConfirmed`。其他类型请省略此选项。

Master 本机恢复可用 `GET /api/backup/records/:id/restore-sources` 查询多目标上传和独立复制产生的其他存储。每项包含 `targetId`、`name`、`type`、`enabled`、`matched`、`required` 和 `selectable`。查询不读取存储对象。选择 `selectable` 为真的目标，文件恢复请求示例为 `{"sourceTargetId":12,"targetPath":"/srv/recovery"}`。服务端会重新检查覆盖情况，从同一目标下载整条恢复链。存储已停用或归档不齐时返回 HTTP 409。下载后若校验失败，恢复将在写入前停止。省略 `sourceTargetId` 时沿用每个归档原有的存储。远程 Agent 恢复和 CDC 仓库快照不支持更换来源。

Master 本机的文件备份按归档内的实际路径提交到 `POST /api/backup/records/42/restore`。请把示例时间替换为核对过的任务更新时间。

```json
{"selectedPaths":["website/config/routes.json"],"targetPath":"/srv/recovery/review-42","newDirectoryOnly":true,"expectedTaskUpdatedAt":"2026-12-18T10:30:00Z"}
```

`newDirectoryOnly` 只接受 `true`，必须同时指定未占用的绝对目录路径。提交时已占用返回 409，排队期间被占用则本次恢复失败。省略该字段沿用合并恢复行为。选择目录会包含全部子项。有精确清单时先去重并移除父目录已包含的选择，再记录路径数 `selectedPathCount`。启用新目录限制时恢复记录返回 `newDirectoryOnly`。

本机 SQLite 的 `targetPath` 需为尚未占用的新文件绝对路径。MySQL binlog 备份可用 RFC 3339 格式的 `restoreTime` 指定恢复时间，范围从基线完成到日志归档截止，不含截止秒。

:::warning
空请求体或 `{}` 会触发向配置位置的完整恢复。未使用的字段请直接省略。未知字段、重复字段、空值、空选择列表和空白路径都会被拒绝。
:::

## 模板、报表与仪表盘

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/task-templates` | 已认证 | 任务模板列表 |
| `GET` | `/api/task-templates/:id` | 已认证 | 读取任务模板 |
| `POST` | `/api/task-templates` | 运维 | 创建模板 |
| `PUT` | `/api/task-templates/:id` | 运维 | 更新模板 |
| `DELETE` | `/api/task-templates/:id` | 运维 | 删除模板 |
| `POST` | `/api/task-templates/:id/apply` | 运维 | 从模板创建任务 |
| `GET` | `/api/reports/compliance` | 已认证 | 合规证据 |
| `GET` | `/api/reports/compliance/export` | 已认证 | 导出合规 CSV |
| `GET` | `/api/dashboard/stats` | 已认证 | 汇总统计 |
| `GET` | `/api/dashboard/timeline` | 已认证 | 最近活动 |
| `GET` | `/api/dashboard/sla` | 已认证 | RPO 与 SLA 状态 |
| `GET` | `/api/dashboard/cluster` | 已认证 | 集群概览 |
| `GET` | `/api/dashboard/breakdown` | 已认证 | 任务与记录分布 |
| `GET` | `/api/dashboard/node-performance` | 已认证 | 节点性能 |

### 模板版本与报表证据

更新或应用模板时，可将详情的 `updatedAt` 原样传入 `expectedUpdatedAt`。版本过期返回 HTTP 409。应用模板接受 1 至 100 行 `variables`，请使用不同的任务名。每行单独返回结果。指定 `sourcePath` 会替换模板的全部源路径，非空 `sourcePaths` 列表优先。SQLite 使用 `dbPath`，指定 `nodeId: 0` 可显式选择 Master。

编辑数据库任务或模板时，若更改数据库类型、主机、端口、用户名、执行节点或节点池，请重新提供 `dbPassword`。SAP HANA 实例编号、`viaSystemDB` 连接模式、直连租户库名、SQL Server 实例名称或证书信任设置变更时也需重填。只改执行计划可以沿用原密码。

应用模板时，覆盖 `dbHost` 或更换执行位置的行需在请求体中传入 `variables[].dbPassword`，包括从节点池切换为 `nodeId: 0`。留空或使用掩码会导致该行失败。新密码仅用于当前行，不会修改模板。请核对逐行结果再重试。控制台的表格粘贴不接受密码列，需逐行单独填写，提交后会清空。

合规报表接受 1 至 365 的 `days`，默认 30。验证证据对应每项任务最近一次成功备份。CSV 接口还可传入 `q`、`risk`（`ok`、`at_risk`、`not_applicable`）和 `verification`（`missing`、`no_backup`、`running`、`failed`、`success`）。仪表盘时间线使用 `?days=14&calendar=true` 可按 UTC 自然日查询，包含今天及无执行记录的日期。

## 通知、设置与管理

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/notifications` | 已认证 | 通知渠道列表 |
| `GET` | `/api/notifications/:id` | 已认证 | 读取渠道 |
| `POST` | `/api/notifications` | 运维 | 创建渠道 |
| `PUT` | `/api/notifications/:id` | 运维 | 更新未绑定的渠道 |
| `PUT` | `/api/notifications/:id/login-otp` | 管理员 | 指定或解除登录投递渠道 |
| `DELETE` | `/api/notifications/:id` | 运维 | 删除渠道 |
| `POST` | `/api/notifications/test` | 运维 | 测试未保存配置 |
| `POST` | `/api/notifications/:id/test` | 运维 | 测试已保存渠道 |
| `GET` | `/api/settings` | 已认证 | 读取系统设置 |
| `PUT` | `/api/settings` | 管理员 | 更新系统设置 |
| `GET` | `/api/settings/audit-webhook` | 管理员 | 读取审计推送状态和版本 |
| `PUT` | `/api/settings/audit-webhook` | 管理员 | 替换或停用审计推送 |
| `GET` | `/api/users` | 管理员 | 用户列表 |
| `POST` | `/api/users` | 管理员 | 创建用户 |
| `PUT` | `/api/users/:id` | 管理员 | 更新用户 |
| `POST` | `/api/users/:id/revoke-sessions` | 管理员 | 结束账号登录并清除可信设备 |
| `POST` | `/api/users/:id/2fa/reset` | 管理员 | 重置用户第二因素 |
| `DELETE` | `/api/users/:id` | 管理员 | 删除用户 |
| `GET` | `/api/api-keys` | 管理员 | API Key 列表，不返回明文 |
| `POST` | `/api/api-keys` | 管理员 | 创建 API Key，明文仅返回一次 |
| `PUT` | `/api/api-keys/:id/toggle` | 管理员 | 启用或停用 API Key |
| `DELETE` | `/api/api-keys/:id` | 管理员 | 撤销 API Key |

设置响应仅含控制台可读字段（`site_name`、`language`、`timezone`、`backup_notification_enabled`、`bandwidth_limit`、`audit_retention_days`）。审计 Webhook 的地址和密钥只写。创建 API Key 时 `ttlHours` 范围为 0 至 87600，填 0 或省略表示长期有效。控制台默认选择 30 天的只读密钥。结束用户登录会保留独立 API Key、密码及 MFA 配置。

### 审计推送

`GET /api/settings/audit-webhook` 返回 `enabled`、`signed`、`encrypted`、`unavailable`、`revision` 和可选的 `updatedAt`。接收地址和密钥均不返回。若 `unavailable` 为真，表示无法解密，请先核对加密密钥再决定是否清空或替换。

向同一路径发送 `PUT` 时，须把读取的 `revision` 原样填入 `expectedRevision`。收到 HTTP 409 表示已有其他变更，请重新读取并核对接收方。

| `mode` | 其他必填字段 | 效果 |
| --- | --- | --- |
| `signed` | `url`、`secret` | 替换地址和密钥，对新事件签名 |
| `unsigned` | `url` | 替换地址并清除密钥 |
| `disabled` | 无 | 停用并清空地址和密钥 |

推荐使用可直达的 HTTPS 地址，本机接收端也支持 HTTP。凭据仅放在请求体内。设置更新拒绝空值 `null` 和重复键。兼容接口 `PUT /api/settings` 更换已签名接收端的 `audit_webhook_url` 时，须一并提交 `audit_webhook_secret`，也可用空字符串明确清除密钥。地址为空字符串时停用推送。

### 登录投递绑定

渠道列表返回 `loginOtp`。调用 `PUT /api/notifications/:id/login-otp` 时，传入布尔值 `enabled`、`previousId`（同类型当前绑定 ID，未绑定填 0）和 `expectedUpdatedAt`（目标行原始时间戳）。指定渠道还要提交 `endpoint`，须匹配已保存的 SMTP `主机:端口` 或完整的 HTTPS 短信网关地址。请只在 JSON 请求体中传递地址。解除时，路径 ID 和 `previousId` 都填当前渠道 ID。

普通编辑或删除已绑定渠道、使用过期版本、解除仍有账号使用的绑定均返回 HTTP 409。可以直接指定新渠道完成替换。详见[通知配置](../features/notifications)。

## 审计、事件、搜索与发现

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/audit-logs` | 已认证 | 列出并筛选审计记录 |
| `GET` | `/api/audit-logs/export` | 已认证 | 导出审计记录 |
| `GET` | `/api/events/stream` | 已认证 | 通过 SSE 输出实时应用事件 |
| `GET` | `/api/search` | 已认证 | 搜索支持的资源 |
| `POST` | `/api/database/discover` | 运维 | 在指定节点发现 MySQL 或 PostgreSQL 数据库 |

审计列表与导出共用 `category`、`action`、`username`、`clientIp`、`targetType`、`targetId`、`keyword`、`dateFrom` 和 `dateTo`。时间格式为 RFC 3339。列表支持 `limit` 和 `offset`。CSV 最多导出 10000 条匹配记录，更长的历史请缩短时间区间分批导出。

发现数据库时提交 `type`（`mysql` 或 `postgresql`）、`host`、`port`（1–65535）、`user`、重新填写的 `password` 和可选的 `nodeId`。省略节点、填 0 或指定本机时，由 Master 本地查询。指定的远程节点不存在或离线时，请求直接失败。此操作需要管理员或运维权限，不接受密码掩码。

远程数据库发现和目录浏览最多等待 15 秒。取消请求会撤销排队中的查询并丢弃迟到结果。节点上已开始的查询仍可能执行完毕。Master 对排队中的数据库连接信息加密，节点领取或请求过期后清空参数。

## 节点

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/api/nodes` | 已认证 | 节点列表 |
| `GET` | `/api/nodes/:id` | 已认证 | 节点详情 |
| `GET` | `/api/nodes/:id/fs/list` | 运维 | 浏览所选节点文件系统 |
| `POST` | `/api/nodes` | 管理员 | 创建节点 |
| `POST` | `/api/nodes/batch` | 管理员 | 批量创建最多 50 个节点 |
| `PUT` | `/api/nodes/:id` | 管理员 | 更新节点 |
| `GET` | `/api/nodes/:id/delete-preview` | 管理员 | 检查关联任务、历史备份和未完成的操作 |
| `DELETE` | `/api/nodes/:id` | 管理员 | 删除未被引用的节点 |
| `POST` | `/api/nodes/:id/install-tokens` | 管理员 | 创建一次性安装器 |
| `GET` | `/api/nodes/:id/install-script-preview` | 管理员 | 预览安装材料 |
| `POST` | `/api/nodes/:id/rotate-token` | 管理员 | 轮换长期节点 Token |

删除远程节点前调用 `/api/nodes/:id/delete-preview`，先检查 `canDelete`。分别核对 `taskCount`、`backupCount`、`runningCount`、`restoreCount` 和 `commandCount`，命令可能与运行中的作业重叠。将预览中的节点名做 URL 编码，作为 `DELETE /api/nodes/:id` 的 `expectedName` 查询参数。服务端会再次校验名称和依赖。发生冲突时重新预览。详见[节点下线](/docs/features/multi-node)。

调用 `POST /api/nodes/:id/install-tokens` 时在 JSON 请求体传入 `includeEmbedded: false` 可省略 `scriptBase64`。为兼容旧版，省略此选项时仍返回该字段，内容包含长期凭据。脚本下载和对应的 Docker Compose 地址共享一次使用机会。过期、已使用或已失效的链接返回 `410`。安装和轮换仅适用于远程节点。

`POST /api/nodes/:id/rotate-token` 默认保留旧令牌 24 小时。追加 `?revokePrevious=true` 可立即撤销当前令牌和仍在过渡期内的上一枚令牌。请妥善保存响应中的 `newToken`，仅在收到 `previousRevoked: true` 后认定立即撤销已生效。两种方式都会让此前签发的一次性链接失效。

## Agent 协议

这些路由供 `backupx agent` 使用，Handler 内部通过节点 Token 认证。

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `POST` | `/api/agent/heartbeat` | Agent | 上报心跳与节点状态 |
| `POST` | `/api/agent/commands/poll` | Agent | 领取待执行命令 |
| `POST` | `/api/agent/commands/:id/result` | Agent | 上报命令结果 |
| `GET` | `/api/agent/tasks/:id` | Agent | 获取可执行任务规格 |
| `POST` | `/api/agent/records/:id` | Agent | 追加日志或更新备份状态 |
| `PUT` | `/api/agent/records/:id/artifacts/:targetId` | Agent | 向 Master 流式中转产物 |
| `GET` | `/api/agent/restores/:id/spec` | Agent | 获取恢复指令 |
| `GET` | `/api/agent/restores/:id/artifact` | Agent | 流式读取恢复产物 |
| `POST` | `/api/agent/restores/:id` | Agent | 更新恢复状态 |
| `GET` | `/api/v1/agent/self` | Agent | 安装时校验节点身份 |

## 公开运维与安装路由

| 方法 | 端点 | 权限 | 说明 |
| --- | --- | --- | --- |
| `GET` | `/health` | 公开 | 存活检查 |
| `GET` | `/api/health` | 公开 | 带 API 前缀的存活别名 |
| `GET` | `/ready` | 公开 | SQLite 就绪检查 |
| `GET` | `/api/ready` | 公开 | 带 API 前缀的就绪别名 |
| `GET` | `/metrics` | 公开 | Prometheus 指标 |
| `GET` | `/install/:token` | 公开 | 消费一次性 Agent 安装令牌 |
| `GET` | `/api/install/:token` | 公开 | 带 API 前缀的安装路由 |
| `GET` | `/install/:token/compose.yml` | 公开 | 生成 Docker Agent Compose |
| `GET` | `/api/install/:token/compose.yml` | 公开 | 带 API 前缀的 Docker Compose 路由 |

探针与指标应只对监控网段开放。安装 Token 是单次、限时秘密，不能写入公开日志。

## 响应格式

大多数 JSON 成功响应为：

~~~json
{
  "code": "OK",
  "message": "success",
  "data": {}
}
~~~

错误使用 HTTP 4xx 或 5xx，并带稳定业务码：

~~~json
{
  "code": "BACKUP_TASK_NOT_FOUND",
  "message": "备份任务不存在"
}
~~~

客户端应按 HTTP 状态和 `code` 分支，不要依赖本地化的 `message`。

产物下载、任务 JSON 导出、审计或合规导出、安装器响应和 `/metrics` 使用各自原生 Content-Type，不使用 JSON Envelope。日志与事件流使用 `text/event-stream`，反向代理必须关闭响应缓冲。
