---
sidebar_position: 2
title: 存储后端
description: 70+ 存储后端 — 内置云服务商 + 任意 rclone 后端。
---

# 存储后端

BackupX 的目标是接入任何你想放置备份文件的地方。

## 内置后端

| 类型 | 必填字段 |
|------|---------|
| **阿里云 OSS** | Region + AccessKey ID/Secret + Bucket（endpoint 自动组装） |
| **腾讯云 COS** | Region + SecretId/SecretKey + Bucket（格式 `name-appid`） |
| **七牛云 Kodo** | Region + AccessKey/SecretKey + Bucket |
| **S3 兼容** | Endpoint + AccessKey + Bucket |
| **Google Drive** | Client ID/Secret + OAuth 授权 |
| **WebDAV** | 地址 + 用户名/密码 |
| **FTP / FTPS** | 主机 + 端口 + 用户名/密码 |
| **本地磁盘** | 目标目录（绝对路径）+ 可选的远程 Agent 经 Master 中转 |

新建本地磁盘目标默认开启 **远程备份经 Master 中转**。开启时，配置目录属于 Master，挂载到 Master 的存储服务器可集中接收多台源 Agent 的备份；如果该路径本就属于各 Agent，请关闭此选项。升级前已有目标保持原来的 Agent 本机落盘行为，只有显式开启后才会切换。

## 连接或修改存储目标

新建或编辑时可先测试再保存。测试已保存的连接会更新测试状态。测试草稿保留原配置和测试状态，但可能在目标端创建目录。变更主机、账号或桶时，按提示重新输入凭据。高级配置支持按字段名、说明搜索，也可以只显示已配置项。

WebDAV 和 FTP 直接填写原始密码。FTPS 在配置的 FTP 端口上使用显式 TLS。请勿将密码放在地址中。若提示配置已更新，请重新打开目标核对后再操作。

### Google Drive

在 Google 网页应用的重定向地址中填写控制台对外访问的源地址，末尾加上 `/storage-targets/google-drive/callback`。生产环境使用 HTTPS。独立部署前端时，请为该路径设置 `Referrer-Policy: no-referrer` 和 `Cache-Control: no-store`，并从访问日志中排除查询参数。

点击“继续授权”并核对目标名称，随后在新标签页打开 Google。授权通过后将直接保存目标。保持原页面打开，存储列表会更新，任务向导也会自动选中新建且启用的目标。若浏览器无法同步标签页，可刷新存储列表后手动选择。要返回修改草稿，请撤销尚未使用的链接。仅关闭面板不会使链接立即失效。

## 存储容量与备份配额

只有后端返回总容量和已用字节时，才显示真实存储空间使用率。包括 MinIO 在内的 S3 兼容存储不通过标准 S3 API 或 rclone About 能力提供这些数据；未获取到容量不代表容量为零。

此类目标会显示备份记录统计的大小。可在存储目标中设置 **备份配额**，显示备份配额使用率。这是 BackupX 执行的软限额，不是桶配额，也不是 MinIO 集群磁盘总容量；统计不包含其他应用写入的对象或未被记录的对象版本。使用 MinIO 时，可在 S3 存储目标中开启 **查询 MinIO 集群容量**，填写 `mc admin prometheus generate <alias>` 生成的监控 `bearer_token`。只有监控接口已允许匿名访问时才可留空。BackupX 会访问所配置 S3 Endpoint 下的 `/minio/v2/metrics/cluster`，保留反向代理的路径前缀。页面明确标为整个集群的物理容量，使用原始总容量与剩余容量计算；不代表当前桶用量，也不代表扣除纠删码开销后的可用容量。

监控 Token 会加密保存并脱敏展示，仅留在 Master，不随备份或恢复配置下发给 Agent。容量请求有超时限制，并拒绝重定向。权限不足、接口不可达或指标无效时，页面会提示查询失败，不会显示为零容量。未开启此选项的普通 S3 目标仍显示备份记录大小及配额。桶用量和桶配额仍需使用 MinIO 控制台或其他监控工具查询。

接口与鉴权见 [MinIO 指标参考](https://github.com/minio/minio/blob/master/docs/metrics/prometheus/list.md) 和 [监控鉴权说明](https://github.com/minio/minio/blob/master/docs/metrics/prometheus/README.md)。

## Rclone 后端

每一种 [rclone 后端](https://rclone.org/overview/) 都作为一等公民暴露 — SFTP、Azure Blob、Dropbox、OneDrive、Backblaze B2、Wasabi、pCloud、HDFS 等。

- 表单字段分为 **必填** 和 **高级**（高级默认折叠）
- 校验与连接测试复用 rclone 自带的探测

## 一个任务多个目标

常规备份可以并行上传。至少一个目标成功，整条记录就标为 `success`。全部失败时标为 `failed`。打开记录查看各目标结果和错误原因。优先使用写入成功的主目标，否则选第一个成功的其他目标。仅部分写入成功时，本次跳过自动清理。独立的副本复制在备份成功后执行，结果见复制记录。

### 停用存储目标

停用后，该目标停止接收新的备份和复制写入。同一任务仍会使用其他启用的目标。所有目标都停用时，任务在读取备份源之前失败。重新保存或启用任务前，请处理停用或缺失的目标。可在编辑页从草稿中移除不可用目标，历史归档会保留。

读取历史备份、恢复和明确发起的删除仍按原权限执行。停用无法撤回已经下发给 Agent 的凭据或中断已建立的连接。更换存储前请暂停相关任务，等待正在执行的传输结束。

修改服务地址、账号、存储桶或连接选项时，请重新核对凭据。服务端会在测试草稿和保存配置时检查连接变更。请重新填写相关凭据，或明确清除可选密钥。仅修改目标名称时继续使用原连接配置。
