---
sidebar_position: 2
title: CLI 参考
description: backupx 子命令 — server / agent / backint / archive-conflicts / otp-channels / reset-password。
---

# CLI 参考

`backupx` 二进制内置多个子命令。无子命令时默认启动主服务进程。

以下 Master 示例使用裸机安装的默认目录和服务用户。`--config` 指定配置文件，但默认数据库路径 `./data/backupx.db` 仍相对于当前工作目录解析。请先切换到 systemd 单元的 `WorkingDirectory`，按实际部署调整目录、用户和配置路径。

## `backupx`（默认：服务进程）

```bash
/opt/backupx/bin/backupx --version
cd /opt/backupx && sudo -u backupx ./bin/backupx --config /etc/backupx/config.yaml
```

| 参数 | 说明 |
|------|------|
| `--config <path>` | 显式配置文件路径；省略时使用下方查找路径 |
| `--version` | 打印版本后退出 |

未提供 `--config` 时，服务端依次查找 `./config.yaml`、`./server/config.yaml` 和 `/etc/backupx/config.yaml`。`BACKUPX_*` 环境变量会覆盖对应服务端配置项，详见[配置参考](../deployment/configuration)。

## `backupx agent`

以 Agent 模式运行，连接到 Master。详见 [多节点集群](../features/multi-node)。

```bash
backupx agent --master https://backup.example.com --token-file /etc/backupx-agent/agent.token
```

| 参数 | 说明 |
|------|------|
| `--master <url>` | Master URL |
| `--token <token>` | Agent 认证令牌 |
| `--token-file <path>` | 从文件读取 Agent Token，服务与容器部署推荐使用 |
| `--config <path>` | 加载 Agent YAML；提供后不再加载基于环境变量的 Agent 配置 |
| `--temp-dir <path>` | 本地临时目录（默认 `/var/lib/backupx-agent/tmp`） |
| `--proxy-url <url>` | 显式 HTTP(S) 或 SOCKS5(H) 代理 |
| `--ca-cert <path>` | 用于校验 Master 的 PEM CA 证书 |
| `--insecure-tls` | 跳过 TLS 校验（仅测试用） |

Agent 配置优先级为显式 CLI 参数高于 YAML。未提供 `--config` 时，配置从 `BACKUPX_AGENT_MASTER`、`BACKUPX_AGENT_TOKEN`、`BACKUPX_AGENT_TOKEN_FILE`、`BACKUPX_AGENT_HEARTBEAT`、`BACKUPX_AGENT_POLL`、`BACKUPX_AGENT_TEMP_DIR`、`BACKUPX_AGENT_PROXY_URL`、`BACKUPX_AGENT_CA_CERT_FILE` 和 `BACKUPX_AGENT_INSECURE_TLS` 加载。未设置显式代理时，Agent 还会遵循 `HTTP_PROXY`、`HTTPS_PROXY` 和 `NO_PROXY`。

`--token` 优先于 `--token-file`。长期 Token 应放在仅 root 可读的文件中，不要进入命令历史。私有 CA 与 `--insecure-tls` 不能同时启用。

## `backupx backint`

SAP HANA Backint 协议代理，详见 [SAP HANA 支持](../features/sap-hana)。

```bash
/opt/backupx/bin/backupx backint -f inquire -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
```

| 参数 | 说明 |
|------|------|
| `-f <fn>` | `backup` / `restore` / `inquire` / `delete` |
| `-i <path>` | 输入文件 |
| `-o <path>` | 输出文件 |
| `-p <path>` | 参数文件 |
| `-u / -c / -l / -v` | 接收但忽略（兼容 SAP 约定） |

`-p` 参数文件必须定义 `STORAGE_TYPE`，并提供 `STORAGE_CONFIG_JSON` 或 `STORAGE_CONFIG`。可选项包括 `PARALLEL_FACTOR`、`COMPRESS`、`LOG_FILE`、`CATALOG_DB` 和 `KEY_PREFIX`。

## `backupx archive-conflicts`

使用新版程序，将配置中的数据库路径指向受保护的 v2.6.0 或当前版本快照。命令以只读方式打开已有数据库，不执行迁移。 下面的 `snapshot.yaml` 是单独保存的配置副本。请将其中的 `database.path` 设为受保护快照的绝对路径，并确认服务用户有读取权限。

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx archive-conflicts --config /etc/backupx/snapshot.yaml --check
```

报告列出存储目标和备份编号，并区分直写和副本。命令不下载文件，也不输出对象路径。指定 `--check` 后，发现冲突或检查出错都会返回非零退出码。省略该参数时，检查顺利结束就返回零，即使有冲突。删除对象前请按[升级核对清单](../operations/upgrade-recovery)逐项确认。

## `backupx otp-channels`

用**新版**二进制和 Master 配置检查已有数据库。首次升级前也能运行只读检查。命令按验证方式统计启用账号数，列出邮件和 Webhook 的渠道 ID、名称、启用状态和登录投递绑定情况，不发送验证码。

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx otp-channels --config /etc/backupx/config.yaml --check
```

不加 `--check` 时，缺少绑定会显示警告。加上后，如有启用账号依赖未指定的投递渠道，命令会返回非零状态。检查只覆盖绑定关系，实际收件仍需单独验证。升级前请确认管理员有其他可用登录方式。

新版 Master 首次启动并完成表结构升级后，具备服务器权限的管理员也可离线指定已有的启用渠道。先停止 Master，将示例 ID 换成目标渠道 ID，从受保护的文件读取一行接收地址。邮件填写 `主机:端口`，IPv6 主机加方括号。短信填写可信网关的完整 HTTPS 地址，注意保护其中可能包含的凭据。

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx otp-channels --config /etc/backupx/config.yaml \
  --assign 7 --endpoint-stdin < /run/secrets/backupx-otp-endpoint
```

如需替换同类绑定，追加 `--previous-id` 和当前渠道 ID。输入地址必须与已保存配置一致。命令会同时写入新绑定和 CLI 审计记录。再次运行检查，重启 Master，验证登录成功后再关闭备用会话。

## `backupx reset-password`

使用与实例配套的 Master 程序和配置重置本地账号密码。示例从密钥管理工具提供的受保护文件读取一行密码，请按实际路径替换。命令仅打开已有数据库，不启动服务或执行迁移。

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx reset-password --username admin --password-stdin \
  --config /etc/backupx/config.yaml < /run/secrets/backupx-new-password
```

| 参数 | 说明 |
|------|------|
| `--username` | 目标用户名（默认 `admin`） |
| `--password-stdin` | 从标准输入读取一行密码，移除末尾的 LF 或 CRLF。 |
| `--password` | 兼容原有参数，进程列表或命令历史可能暴露其值。 |
| `--config` | 配置文件路径（用于定位数据库文件） |

两种密码输入方式任选一种。新密码至少 8 个字符，不能全为空白，UTF-8 编码最长 72 字节。重置会结束该账号原有登录并清除可信设备授权，保留角色、启停状态、MFA 配置和独立 API Key。完成后请用新密码重新登录。
