---
sidebar_position: 1
title: 升级与恢复
description: 备份控制面、安全升级、配套回滚并恢复故障 Master。
---

# 升级与恢复

备份产物与 BackupX 控制面属于两个不同的恢复域。对象存储中可能仍保留全部归档，但 Master 数据库丢失会同时丢失用户、加密后的存储凭据、计划、记录、节点 Token 和审计历史，因此两者都必须保护。

## 必须遵守的规则

1. 同一个数据目录或 SQLite 数据库只能运行一个活动 Master。
2. 停止 Master 后快照完整数据目录与配置，或使用覆盖整个存储卷的原子快照。
3. 旧应用版本必须与其升级前数据快照配套保留。启动时会执行数据库迁移，只切回旧二进制或旧镜像不是安全回滚。
4. 控制面快照应保存到 Master 主机之外，并定期验证恢复。
5. 停止 Master 前，先等待正在运行的备份、恢复、验证和复制任务结束。

| 部署方式 | 持久化控制面数据 | 配置与版本状态 |
| --- | --- | --- |
| Docker | `backupx-data` 卷中的 `/app/data` | Compose 文件、受保护的 `.env`、固定的镜像标签或摘要 |
| 裸机 | `/opt/backupx/data` | `/etc/backupx`、`/opt/backupx/bin`、`/opt/backupx/web`、systemd unit |

配置未显式提供 JWT 与加密密钥时，自动生成的值保存在 SQLite 数据库中。所有控制面快照都应按敏感数据管理。

## 变更前检查

升级、迁移主机或修改安全密钥前：

- 记录当前 BackupX 版本以及准确的镜像摘要或 Release 校验和。
- 确认 `/ready` 返回 HTTP 200，并检查近期失败记录。
- 等待正在运行的备份、恢复、验证和复制结束。
- 测试至少一个存储目标，并确认 Agent 在线。
- 创建完整控制面快照，校验后复制到异机。
- 可额外导出任务定义供人工审阅。任务导出不包含数据库密码与存储凭据，不能代替数据库快照。
- 开始前确定回滚条件与维护窗口截止时间。

### 重启后核对计划

停服前记下 Master 时区和关键任务下次备份、验证的时间。启动后打开[计划日历](./schedule-calendar)，对照之前的记录核对 UTC 偏移与维护窗口。使用 `@every` 的规则请检查调度器重启后登记的下次触发时间。第一轮定时任务结束后，到 **备份记录** 或 **验证演练** 确认执行结果。

### 升级后核对文件恢复

从 v3.0 升级时，启动迁移会给 `restore_records` 增加 `selected_path_count` 与 `new_directory_only` 两列。旧记录分别默认为 0 和 false，无法从这些默认值反推旧任务当时选择了哪些文件。已有备份产物保留在原位置。

先在[文件恢复](../features/file-recovery)中打开一份熟悉的旧备份，选一个小文件恢复到新目录。差异任务需保留原全量基线，分别检查一个未变文件和一个变更文件。CDC 任务需配套保留快照、索引和分块包。核对文件内容和恢复记录后再投入使用。

旧归档可能缺少精确变更清单、符号链接目标或源目录自身的元数据，升级无法补录。清理旧恢复点前，请先验证一次新的全量备份或 CDC 快照。

### Agent 安装链接

升级 Master 后，请重新生成尚未使用的一次性安装链接。旧链接未绑定签发时的节点令牌，升级后不再接受。已安装的 Agent 可沿用原有令牌。此前导出的嵌入式命令包含长期令牌，链接过期后仍应妥善保管。如果曾分享命令，请核对[令牌轮换方式](../features/multi-node#运维)。

旧版本的访问日志可能包含一次性安装链接的完整路径，包括领取前失败的请求。请限制历史日志访问权限。反向代理和日志采集端应排除或遮蔽 `/install/`、`/api/install/` 路径和授权回调的查询参数。新版 BackupX 的 HTTP 请求和错误日志记录路由模板、状态和错误类型，不写入原始路径参数、异常值或请求报文。

### 任务节点引用

当节点表中不存在编号为 0 的节点时，升级会把 `backup_tasks.node_id` 中未绑定的 0 保存为 SQL `NULL`。自定义查询可用 `COALESCE(node_id, 0)` 兼容新旧数据。默认本机任务和动态节点池的接口仍返回 `nodeId: 0`，可通过节点池标签区分。固定节点编号和历史执行记录保持不变。

### 备份历史

升级会保留旧记录的原始状态，不补写来源。恢复旧备份前请核对原类型、库名或文件路径、执行节点和目标。妥善保留原始配置及密钥。文件差异任务找不到来源一致的快照时，首次运行将重新执行全量备份，请预留时间和空间。任一源路径变动后也会重建全量基线。

### 核对归档路径

v2.6.0 同一任务在一秒内执行两次，可能写入同一路径。新版按备份编号分目录存放新归档，升级会保留旧对象的位置。

1. 切换版本前，在受保护的数据库快照上运行 [`backupx archive-conflicts --check`](../reference/cli#backupx-archive-conflicts)。升级后，在「备份记录」中选择「核对归档路径」。清除任务筛选可一并检查原记录已清理的副本。
2. 保留受影响的记录、对象及其依赖的全量备份。核对对象历史版本和独立副本，逐份比对记录中的 SHA-256，并在隔离目录试恢复。升级无法找回已经被覆盖的内容。
3. 重新创建并验证全量备份，再恢复轮转。删除记录、删除任务和自动轮转都会保护直写路径冲突的备份。

检查只比对存储目标编号和记录中的路径。使用节点本地磁盘时需要核对实际主机。不同目标也可能映射到同一个存储位置。清单为空仍需做完整性验证。

### 核对数据库任务

- 检查 MongoDB 和 SAP HANA 的任务及模板。恢复调度前，将多库配置拆成每个库一项任务。旧版 MongoDB 归档可能包含其他数据库，旧版 SAP HANA 任务可能只备份了第一个库。各库的新备份验证通过前，请保留旧归档。
- 对于 MongoDB，在每台执行主机上检查 `mongodump --version` 和 `mongorestore --version`。使用密码时需要 [Database Tools 100.3.0 或更高版本](../features/backup-types#mongodb)。
- 对于 [SAP HANA](../features/sap-hana)，在各执行主机运行 `hdbsql -h2`，确认支持 `-stdin` 和 `-optionsfile`（HANA Client 2.5 或更高版本）。检查 `backupChannels` 大于 1 的文件备份，修正为单通道或改用 Backint。恢复调度前请确认连接方式，在更新后的主机试跑备份。租户恢复需要系统库连接，并需明确同意清空日志区。

- 同步升级 Master 和 Agent。恢复数据库前，确认原节点仍是任务指定的执行节点或仍在当前节点池内。迁移任务不会转交历史记录的执行权。确认原位恢复前请核对主机、数据库名称和账号。

### 保护已有凭据

旧版任务模板、审计 Webhook 设置和远程命令历史中可能保存着未加密的参数。请限制数据库、日志、配置和快照的访问范围，提供诊断材料前先核对谁能读取。升级后，在控制台重新保存相关模板和审计 Webhook，新写入的配置会使用配置密钥加密。已结束的历史命令和旧快照保持原样。

如有超出预期的访问可能，请与负责人核查相关凭据和会话。保留解密既有备份和配置所需的密钥，变更密钥前先在隔离环境验证恢复。

### 切换版本前检查登录投递

用新版二进制对受保护的现有数据库副本运行 [`backupx otp-channels --check`](../reference/cli#backupx-otp-channels)。旧告警渠道默认不会获准投递验证码。切换版本前，先确保管理员可以通过邮件和短信之外的方式登录，并与渠道负责人核对 SMTP 地址或可信短信网关的完整 URL。

完成表结构升级后，管理员可进入「通知配置」的「登录投递」指定渠道。若没有管理员能登录，参照[离线指定渠道](../reference/cli#backupx-otp-channels)。保留备用登录方式，直到新登录验证成功。重置密码不会关闭多因素认证。

### 存储关联

核对仍引用停用存储的任务，包含副本目标。按实际需要重新启用目标，或从任务草稿移除关联。先暂停任务，再配套升级 Master 和 Agent。停用开关无法撤回已经建立的连接和已下发的凭据。请核对旧版 rclone 私密字段的访问情况，如怀疑泄露，在存储服务侧更换凭据。妥善保留恢复历史备份所需的 BackupX 数据加密密钥。

恢复调度前，请用新的本地用量逐一核对软配额。成功的其他直写和仍关联原备份的副本会计入目标用量。CDC 写入检查按快照逻辑大小计算。以前能通过的写入现在可能超额。Agent 直传需要新版二进制才能检查剩余额度。

升级时尚未完成的 Google Drive 授权需要重新发起，已保存的授权保留。请在 Master 上复测旧版 WebDAV、FTP 和使用密码的 rclone 连接。如原有密码不工作，在新表单中重新输入原始密码，先测试再保存。升级不会自动转换历史密码。新版控制台会隐藏原始连接错误，旧记录仍须按敏感信息保护。

## 快照 Docker 部署

下面的示例无需直接访问 Docker 卷目录，即可生成一致的文件级副本：

~~~bash
snapshot="backupx-control-plane-$(date -u +%Y%m%dT%H%M%SZ)"
install -d -m 0700 "$snapshot"

docker compose stop backupx
docker cp backupx:/app/data "$snapshot/data"
cp docker-compose.yml "$snapshot/"
if [ -f .env ]; then cp .env "$snapshot/"; fi
docker compose start backupx

tar -czf "$snapshot.tar.gz" "$snapshot"
sha256sum "$snapshot.tar.gz" > "$snapshot.tar.gz.sha256"
curl -fsS http://127.0.0.1:8340/ready
~~~

复制失败时，应先恢复已停止的服务，再继续排查。归档中的 `.env` 和数据库可能包含凭据，必须限制访问。如果块存储或云平台快照能原子覆盖整个卷，也可以直接使用。

## 快照裸机部署

~~~bash
snapshot="/var/backups/backupx/backupx-control-plane-$(date -u +%Y%m%dT%H%M%SZ).tar.gz"
sudo install -d -m 0700 /var/backups/backupx

sudo systemctl stop backupx
sudo tar --acls --xattrs -C / -czf "$snapshot" \
  etc/backupx \
  etc/systemd/system/backupx.service \
  opt/backupx/bin \
  opt/backupx/web \
  opt/backupx/data
sudo systemctl start backupx

sudo sha256sum "$snapshot" | sudo tee "$snapshot.sha256"
curl -fsS http://127.0.0.1:8340/ready
~~~

把归档及校验和复制到受保护的异机存储。不要在服务运行时只复制 `backupx.db`。

## 升级 Docker

1. 在 `BACKUPX_IMAGE` 中使用 Release 标签或不可变摘要，受控生产升级不要使用 `latest`。
2. 创建并验证升级前快照。
3. 拉取并重建服务：

~~~bash
docker compose pull backupx
docker compose up -d backupx
docker compose ps
docker compose logs --tail=100 backupx
curl -fsS http://127.0.0.1:8340/ready
~~~

4. 登录后测试存储目标，确认 Agent 心跳，并执行一个小型备份以及一次恢复或验证演练。
5. 观察窗口结束前保留旧镜像引用与快照。

Master 完成后再小批量升级 Agent。除非变更目标就是网络配置，否则不要改动节点专用代理、私有 CA、Token 文件和堡垒机参数。

## 升级裸机

下载目标 Release 与校验和，完成校验后解压。安装器会保留已有的 `/etc/backupx/config.yaml`，替换二进制、前端文件和 systemd unit，并重启服务。

~~~bash
sha256sum -c backupx-vX.Y.Z-linux-amd64.tar.gz.sha256
tar xzf backupx-vX.Y.Z-linux-amd64.tar.gz
cd backupx-vX.Y.Z-linux-amd64
sudo ./install.sh

sudo systemctl status backupx --no-pager
curl -fsS http://127.0.0.1:8340/ready
~~~

运行安装器前必须先创建停服快照。升级后的业务检查与 Docker 相同。

## 回滚

回滚是配套操作：必须同时恢复旧应用版本和紧邻升级前创建的数据快照。

Docker 应保留故障卷用于分析，把快照恢复到新的空卷，Compose 同时指向该卷与旧镜像标签，然后只启动一个 Master。裸机应停止服务并保留故障现场，从同一归档恢复旧配置、二进制、前端、数据目录和 unit，重新加载 systemd 后启动。

回滚后检查：

~~~bash
curl -fsS http://127.0.0.1:8340/health
curl -fsS http://127.0.0.1:8340/ready
~~~

随后验证登录、存储访问、计划、Agent 心跳、一次备份和一次非破坏性恢复演练。在事故原因明确前不要删除故障现场。

## 恢复丢失的 Master

1. 按快照记录准备同架构主机与完全相同的应用版本。
2. 替代主机先与生产流量隔离，并确保旧 Master 无法再次启动。
3. 按原权限恢复配置和完整数据目录。
4. 只启动一个 Master，在本机检查 `/ready`。
5. 本地验证完成后再切换稳定 DNS 名称或虚拟 IP。
6. 检查用户、存储目标、任务、记录、通知和审计历史。
7. 数据库内 Token 与节点一致时，已有 Agent 会自动重连；可能泄露的 Token 必须调查并轮换。
8. 执行小型备份及恢复或验证演练后再结束事故处理。

恢复控制面不会重新生成外部备份产物，它们仍位于原存储目标。反过来，任务 JSON 导出只适合辅助重建计划，不包含密钥、存储定义和部分节点绑定，不能作为完整灾备。

## 验证恢复计划

至少每季度把近期快照恢复到隔离网络，启动快照记录的 BackupX 版本并验证：

- 不接触生产 Master 时，`/ready` 能恢复正常。
- 管理员可登录，已加密的存储配置可读取。
- 任务、节点、记录和审计数量合理。
- 可以测试一个存储目标而不写入生产数据。
- 选定备份可验证，或可恢复到隔离目录。

记录恢复耗时和最新可恢复快照时间，这两个实测值才是控制面的真实 RTO 与 RPO。
