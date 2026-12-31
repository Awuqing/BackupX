---
sidebar_position: 4
title: 多节点集群
description: 通过直连 HTTPS、正向代理或 SSH 堡垒机部署 BackupX Agent。
---

# 多节点集群

BackupX 使用一个单活 Master 作为控制面，在每台源服务器运行 Agent。所有连接都由 Agent 主动发起：每 15 秒上报心跳，每 5 秒轮询命令，不需要为 Agent 开放入站端口。

## 架构与边界

```text
[Web 控制台] ────────> [单活 Master + SQLite]
                              ^
                              | Agent 主动 HTTP(S) 轮询
                    +---------+---------+
                    |         |         |
                 [Agent B] [Agent C] [Agent D]
                    |         |         |
                    +----> 存储目标
```

- 每个节点有独立 Agent Token，Agent 不持有 Master 的 JWT 密钥或配置加密密钥。
- Master 超过 45 秒未收到心跳即把节点标记为离线。
- Master 持久化命令，Agent 领取后在本机执行。
- 网络存储通常由 Agent 直传；Master 本地存储可显式启用认证流式中转。

:::warning Master 只能单活
内置 SQLite 不是共享多写数据库。同一个数据目录只能运行一个 Master。控制面高可用应采用主备主机、持久卷快照以及稳定 DNS 或虚拟 IP，故障时确保旧 Master 停止后再启动备用实例。不要让多个 Master 副本同时挂载 `/app/data` 或同一个 `backupx.db`。
:::

BackupX 会设置 5 秒 SQLite busy timeout，并为命令队列建立查询索引，降低 Agent 并发轮询及任务更新时的锁竞争。数据库应位于本地文件系统或块存储。采用文件复制备份控制面时，先停止 Master 再复制整个数据目录；运行期间不要只复制 `backupx.db`。

## 选择网络路径

| 场景 | Agent Master 地址 | Agent 代理 URL | 说明 |
| --- | --- | --- | --- |
| 可路由内网或公网服务 | `https://backup.example.com` | 留空 | 推荐，只需放行出站 TCP 443 |
| 企业正向代理 | `https://backup.example.com` | `http://proxy.internal:3128` | 支持 HTTP(S) 与 SOCKS5(H) |
| 通过堡垒机建立 SSH 动态转发 | `https://backup.internal` | `socks5h://127.0.0.1:1080` | 保留 TLS 主机名，并通过隧道解析内网 DNS |
| SSH 固定本地转发 | `http://127.0.0.1:18340` | 留空 | HTTP 链路位于 SSH 内，只能绑定回环地址 |

私有 PKI 场景请填写目标节点上预置的 PEM CA 证书绝对路径。生产环境不要使用 `--insecure-tls`。

未配置显式代理时，Agent 到 Master 的 HTTP 流量会遵循 `HTTP_PROXY`、`HTTPS_PROXY` 和 `NO_PROXY`。systemd 服务通常不会继承交互式 Shell 环境，因此 systemd 部署应在安装向导或 Agent YAML 中明确配置代理。

## 准备 Master

生成命令前先设置稳定地址：

```yaml title="/etc/backupx/config.yaml"
server:
  external_url: "https://backup.example.com"
  trusted_proxies:
    - "127.0.0.1"
    - "::1"
    # 代理不在本机时，只加入准确的代理 IP 或网段。
    # - "172.18.0.0/16"
```

`external_url` 是默认安装入口和 Agent 运行地址。受限节点可以让目标机侧生成的安装 URL 与 Agent 运行地址同时改用隧道或内网地址，浏览器仍继续访问公网地址。

跨不可信网络必须使用 HTTPS。Master 中转上传还要求反向代理关闭请求缓冲并允许大请求体，详见 [Nginx 反向代理](../deployment/nginx)。

Agent 必须直接配置最终 API 地址，不能依赖 HTTP 跳转到 HTTPS。Agent 会主动拒绝重定向，避免认证 Token 被转发到非预期主机。

## 部署 Agent

打开 **节点管理 → 添加节点**：

1. 每个节点名最多 128 个字符。批量创建时每行一个，最多 50 个，检查数量并修正重复项后再继续。
2. 选择 systemd、Docker 或前台运行，设置一次性链接有效期，填写已发布的 Agent 版本或镜像标签。二进制安装还可选择架构和下载源。源码构建的 `git describe` 字符串通常没有对应的发布包。
3. 选择 **直连** 或 **代理或堡垒机**。受限网络可填写节点专用 Master 地址、代理 URL 或私有 CA 路径。
4. 把生成的命令复制到目标机，以 root 权限执行。

备份和恢复宿主机文件时推荐 systemd，因为 Agent 需要访问任意本地路径。Docker Agent 只能看到显式挂载的目录。分配文件任务前，应使用只读备份源 volume，并为恢复目标单独配置范围受限的可写挂载。

生成的 Docker 和 Compose 配置会禁用镜像中仅供 Master 使用的 HTTP 健康检查。请在节点列表查看 Agent 心跳。手动执行 `docker run` 时，在镜像名之前加上 `--no-healthcheck`。

主命令通过一次性入口下载安装器，并在执行前校验脚本标记。向导会把所选 Agent 地址、显式代理和私有 CA 同时绑定到下载命令与安装后的 Agent 配置。如果目标机无法访问安装入口，可在单节点向导中勾选「同时生成嵌入式备用命令」。该命令包含长期节点令牌，不受一次性链接有效期限制。请保护好命令、浏览器下载文件和终端历史。

在批量结果中，失败或过期的链接可按行补发，原有节点 ID 保持不变。可逐个复制命令，也可下载命令集。命令集包含全部未过期的链接，包括当前筛选隐藏的节点，请只放在管理机。执行命令集本身不会安装 Agent，必须指定一个节点 ID，才会向标准输出写出该节点的脚本。

例如，把下载的命令集命名为 `bundle.sh`。在私有目录中提取节点 7 的安装脚本。

```bash
(umask 077 && sh bundle.sh 7 > agent-7.sh)
```

只将 `agent-7.sh` 传给对应主机，核对后在目标机运行 `sudo sh agent-7.sh`。同一链接只能下载一次，已用或过期后需重新生成。

安装器会：

1. 检测 `linux/amd64` 或 `linux/arm64`。
2. 二进制安装按指定网络路径下载发布包和对应的 `.sha256` 文件，核对归档名和摘要。Docker 模式先检查同名容器 `backupx-agent`，再由 Docker 服务拉取镜像。
3. 以 `0600` 权限写入 `/etc/backupx-agent/config.yaml` 和 `/etc/backupx-agent/agent.token`。
4. 不把 Token 写入 systemd unit 或 Docker 环境元数据。
5. 启动 Agent，并在 30 秒内轮询 `/api/v1/agent/self`。
6. 节点未上线时返回非零状态，并输出 systemd 或 Docker 排查命令。

校验文件不可用或核对失败会停止自动安装。请使用可信发布源，并准备 `sha256sum` 或 `shasum`。没有校验文件的旧版需要独立核验安装包并手动部署。上线探测通过标准输入传递令牌，需要支持 `-H @-` 的 curl 或支持 `--config=/dev/stdin` 的 GNU Wget。显式代理或私有 CA 场景需要 curl。

已有同名容器 `backupx-agent` 时，即使已停止，一键安装也会退出。请使用原部署方式升级，保留自定义挂载。镜像拉取、二进制下载或摘要校验失败时，安装器会在写入 Agent 凭据前停止。

### systemd 安装结果

```yaml title="/etc/backupx-agent/config.yaml"
master: "https://backup.example.com"
tokenFile: "/etc/backupx-agent/agent.token"
heartbeatInterval: "15s"
pollInterval: "5s"
tempDir: "/var/lib/backupx-agent/tmp"
proxyUrl: ""
caCertFile: ""
```

```ini title="/etc/systemd/system/backupx-agent.service"
[Unit]
Description=BackupX Agent
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=300
StartLimitBurst=10

[Service]
Type=simple
ExecStart=/opt/backupx-agent/backupx agent --config /etc/backupx-agent/config.yaml
Restart=on-failure
RestartSec=10s
TimeoutStopSec=30s
UMask=0077
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
```

Agent 以 root 运行，因为文件备份和恢复路径可能属于任意系统用户。应严格限制谁能创建任务，以及谁能修改 root 所有的 Agent 配置。

## SSH 堡垒机示例

内网 Master 使用 HTTPS 时优先采用 SOCKS 隧道，这样 Master 主机名与证书校验保持不变。

先创建专用 SSH 账户，预置私钥和已经人工核对指纹的 `known_hosts`，再创建：

```sshconfig title="/etc/backupx-agent/ssh_config"
Host backupx-bastion
    HostName bastion.example.com
    User backupx-tunnel
    IdentityFile /etc/backupx-agent/tunnel_ed25519
    IdentitiesOnly yes
    BatchMode yes
    UserKnownHostsFile /etc/backupx-agent/known_hosts
    StrictHostKeyChecking yes
    DynamicForward 127.0.0.1:1080
    ExitOnForwardFailure yes
    ServerAliveInterval 30
    ServerAliveCountMax 3
```

```ini title="/etc/systemd/system/backupx-agent-tunnel.service"
[Unit]
Description=BackupX Agent SSH tunnel
After=network-online.target
Wants=network-online.target
Before=backupx-agent.service

[Service]
Type=simple
ExecStart=/usr/bin/ssh -NT -F /etc/backupx-agent/ssh_config backupx-bastion
Restart=always
RestartSec=5s

[Install]
WantedBy=multi-user.target
```

再添加依赖覆写，让隧道不可用时 Agent 关闭失败而不是绕过堡垒机：

```ini title="/etc/systemd/system/backupx-agent.service.d/tunnel.conf"
[Unit]
Requires=backupx-agent-tunnel.service
After=backupx-agent-tunnel.service
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now backupx-agent-tunnel backupx-agent
```

在安装向导中保留内网 HTTPS Master 地址，把代理填写为 `socks5h://127.0.0.1:1080`。启用服务前必须通过独立渠道核对堡垒机 Host Key。

## 集中存储数据路径

| 目标 | 数据路径 |
| --- | --- |
| S3、WebDAV、FTP、云盘或其他网络后端 | Agent 直接流式上传到目标 |
| 启用 **远程备份经 Master 中转** 的 `local_disk` | Agent 通过认证 Master API 流式上传，Master 写入本地挂载 |

中转不会在 Master 上额外创建一份完整临时副本，恢复时走反向流式通道。Nginx 必须关闭请求缓冲，才能保持该特性。

## 运维

```bash
sudo systemctl status backupx-agent
sudo journalctl -u backupx-agent -n 100 --no-pager
sudo /opt/backupx-agent/backupx agent --config /etc/backupx-agent/config.yaml
```

从节点操作菜单轮换令牌。在关闭弹窗前保存新令牌，更新 `/etc/backupx-agent/agent.token`（文件权限 `0600`）并重启 Agent。默认保留 24 小时过渡期。两种方式都会立即作废此前的安装链接。

需要立即停止接受旧凭据时，勾选「立即撤销旧令牌」，检查 Master 是否确认撤销。此前的令牌下次认证会失败，可能中断正在运行的任务。已经通过认证的请求仍可能完成。

建议监控：

- `backupx_agent_command_queue_depth`
- `backupx_agent_command_running`
- `backupx_agent_command_timeout_total`
- `backupx_node_online`

### 远程节点下线

管理员在节点菜单选择「删除」后，会先看到关联检查。可点击列表中的链接，分别核对固定到该节点的任务（包括已停用任务）、历史成功备份、运行中的备份和恢复。排队或已下发的命令也会阻止删除。

迁移任务或更改节点池不会迁移历史备份。保留这些归档期间，请保留原节点和对应的存储访问权限。如果需要隔离某个 Agent，可以轮换令牌并立即撤销旧令牌。所有依赖解除后，重新预览并核对节点名和编号，再确认删除。删除节点不会卸载主机上的 Agent。本机 Master 无法删除。

## CLI 参考

```text
backupx agent --help
  -master string       Master 地址
  -token string        Agent Token
  -token-file string   从文件读取 Agent Token
  -config string       YAML 配置文件路径
  -temp-dir string     本地临时目录
  -proxy-url string    HTTP(S) 或 SOCKS5(H) 代理
  -ca-cert string      用于校验 Master 的 PEM CA 证书
  -insecure-tls        跳过 TLS 校验（仅测试）
```

环境变量：`BACKUPX_AGENT_MASTER`、`BACKUPX_AGENT_TOKEN`、`BACKUPX_AGENT_TOKEN_FILE`、`BACKUPX_AGENT_HEARTBEAT`、`BACKUPX_AGENT_POLL`、`BACKUPX_AGENT_TEMP_DIR`、`BACKUPX_AGENT_PROXY_URL`、`BACKUPX_AGENT_CA_CERT_FILE`、`BACKUPX_AGENT_INSECURE_TLS`。

## 已知限制

- Master 使用内置 SQLite，只支持单活。
- 远程加密备份需同时升级 Master 与 Agent。Agent 只获取当前备份记录的派生密钥，Master 主密钥不下发。新远程归档可在获授权的恢复 Agent 或 Master 解密；旧版 Master BXENC1 加密归档仍需在 Master 恢复。请备份 Master 配置加密密钥，丢失或更换会导致旧加密备份不可读。Agent 通信应使用 HTTPS。
- 远程目录浏览是同步队列 RPC，默认超时 15 秒。
- Agent 领取后长期不更新的命令会由 Master 超时监控处理。
