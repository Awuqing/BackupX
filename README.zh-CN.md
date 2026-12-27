<p align="right">
  <a href="README.md">English</a> | <strong>中文</strong>
</p>
<p align="center">
  <h1 align="center">BackupX</h1>
  <p align="center">
    <strong>自托管服务器备份管理平台</strong><br>
    一个二进制，一条命令，管好你所有服务器的备份。
  </p>
  <p align="center">
    <a href="https://github.com/Awuqing/BackupX/stargazers"><img src="https://img.shields.io/github/stars/Awuqing/BackupX?style=flat-square&color=f5c542" alt="Stars"></a>
    <a href="https://github.com/Awuqing/BackupX/releases"><img src="https://img.shields.io/github/v/release/Awuqing/BackupX?style=flat-square&color=brightgreen" alt="Release"></a>
    <a href="https://github.com/Awuqing/BackupX/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/Awuqing/BackupX/ci.yml?branch=main&style=flat-square" alt="CI"></a>
    <a href="https://github.com/Awuqing/BackupX/actions/workflows/docs.yml"><img src="https://img.shields.io/github/actions/workflow/status/Awuqing/BackupX/docs.yml?branch=main&style=flat-square&label=docs" alt="Docs"></a>
    <img src="https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go" alt="Go">
    <img src="https://img.shields.io/badge/React-18-61DAFB?style=flat-square&logo=react" alt="React">
    <img src="https://img.shields.io/badge/SQLite-embedded-003B57?style=flat-square&logo=sqlite" alt="SQLite">
    <a href="LICENSE"><img src="https://img.shields.io/github/license/Awuqing/BackupX?style=flat-square" alt="License"></a>
  </p>
  <p align="center">
    <a href="https://awuqing.github.io/BackupX/zh-Hans/"><strong>文档</strong></a> ·
    <a href="https://github.com/Awuqing/BackupX/releases"><strong>下载</strong></a> ·
    <a href="https://hub.docker.com/r/awuqing/backupx"><strong>Docker Hub</strong></a>
  </p>
</p>

---

以下截图使用演示数据，点击图片可查看原图。

<table>
<tr>
<td width="50%"><a href="screenshots/console/dashboard.png"><img src="screenshots/console/dashboard.png" alt="BackupX 仪表盘"></a><br><sub><strong>仪表盘</strong> · 按日查找失败备份，查看超过 RPO 的任务和下一次调度。</sub></td>
<td width="50%"><a href="screenshots/console/backup-tasks.png"><img src="screenshots/console/backup-tasks.png" alt="BackupX 备份任务"></a><br><sub><strong>备份任务</strong> · 检查多目标存储、保留规则、维护窗口与下次验证时间。</sub></td>
</tr>
<tr>
<td><a href="screenshots/console/storage-targets.png"><img src="screenshots/console/storage-targets.png" alt="BackupX 存储目标"></a><br><sub><strong>存储目标</strong> · 区分实际磁盘容量与备份配额，查看连接状态和副本记录。</sub></td>
<td><a href="screenshots/console/backup-records.png"><img src="screenshots/console/backup-records.png" alt="BackupX 备份记录"></a><br><sub><strong>备份记录</strong> · 按执行节点、时间、存储和保留锁筛选，打开记录查看文件、日志和恢复选项。</sub></td>
</tr>
<tr>
<td><a href="screenshots/console/file-recovery.png"><img src="screenshots/console/file-recovery.png" alt="BackupX 文件恢复对比两个版本并标出误删的路由配置"></a><br><sub>文件恢复 · 对比两次备份，定位误删前的版本，跨目录核对要恢复的路径。</sub></td>
<td><a href="screenshots/console/reports.png"><img src="screenshots/console/reports.png" alt="BackupX 合规报表"></a><br><sub>合规报表 · 找出缺少恢复点的任务，检查最近一次验证结果。</sub></td>
</tr>
</table>

[登录页](screenshots/console/login.png) · [手机概览](screenshots/console/mobile-dashboard.png) · [任务筛选](screenshots/console/mobile-tasks.png) · [跨版本查找](screenshots/console/mobile-file-history.png) · [勾选文件](screenshots/console/mobile-contents.png) · [确认恢复](screenshots/console/mobile-restore.png) · [副本恢复](screenshots/console/mobile-replica.png) · [维护窗口](screenshots/console/mobile-windows.png) · [保护策略](screenshots/console/mobile-policy.png)

## 功能亮点

| 能力 | 说明 |
|------|------|
| **备份类型** | 文件/目录（多源路径）、MySQL、PostgreSQL、MongoDB、SQLite、SQL Server（VDI，需 Linux/Windows 原生组件）、SAP HANA（hdbsql 或 Backint） |
| **SAP HANA Backint 代理** | 内置 SAP HANA Backint 协议代理，HANA 原生备份接口可直接把数据路由到 BackupX 支持的任意存储后端 |
| **70+ 存储后端** | 内置阿里云 OSS / 腾讯云 COS / 七牛云 / S3 / Google Drive / WebDAV / FTP + 通过 rclone 集成 SFTP、Azure Blob、Dropbox、OneDrive 等 70+ 后端 |
| **自动调度** | Cron 编辑器预览未来 5 次触发，标出维护窗口外的计划。按天数、份数与周期保留历史，支持清理预览和保留锁。 |
| **任务管理** | 按节点、存储与标签筛选。批量导入前可预检依赖关系，批量执行后可逐项追踪记录。 |
| **恢复与验证** | 跨版本查找文件、对比元数据并把选中的路径恢复到新目录。深度验证会隔离恢复文件或检查 SQLite 快照完整性。 |
| **运行报告** | 从 7、14 或 30 天趋势进入当日记录。按 RPO 风险与最新备份的验证结果筛选报表并导出 CSV。 |
| **多节点集群** | Master-Agent 模式，基于 Agent 主动出站的 HTTP 轮询跨服务器管理备份，支持代理、私有 CA 与 SSH 堡垒机，无需反向连通性 |
| **安全** | JWT + bcrypt + AES-256-GCM 加密配置 + 可选备份文件加密 + 完整审计日志 |
| **通知** | 按事件订阅邮件、Webhook 或 Telegram 告警，单独指定登录验证码投递渠道。 |
| **可观测性** | Prometheus `/metrics` 端点 + `/health` + `/ready` 探针 + SLA 违约监控 |
| **审计推送** | 管理员可配置带签名的 Webhook，将新事件转发到可信接收端，接收地址和密钥加密保存。 |
| **流控** | 节点级带宽限速 + 节点级并发控制，大小节点分别配置，避免小内存 Agent 被挤爆 |
| **部署** | 单二进制 + 内嵌 SQLite，无需外部控制面数据库（数据库备份工具需安装在任务执行主机） |

## 快速开始

> [!IMPORTANT]
> **已有实例升级前**，请先备份完整数据目录、配置和加密密钥。使用邮件或短信验证码的实例需确保至少一名管理员有其他登录方式。请用新版 `backupx otp-channels --check` 检查受保护的数据库副本，升级后在「通知配置 → 登录投递」指定渠道并测试登录。[升级与恢复](docs-site/i18n/zh-CN/docusaurus-plugin-content-docs/current/operations/upgrade-recovery.md)包含离线指定步骤的链接。
>
> 升级后请重新保存旧数据库任务模板。如已启用审计推送，请核对接收方，重新填写地址和签名密钥并保存，以加密旧配置。妥善保管历史快照。详见[安全说明](docs-site/i18n/zh-CN/docusaurus-plugin-content-docs/current/operations/security.md)。

Docker Compose（推荐）：

```bash
git clone --depth 1 https://github.com/Awuqing/BackupX.git
cd BackupX
docker compose up -d
```

预编译包：

```bash
curl -LO https://github.com/Awuqing/BackupX/releases/latest/download/backupx-linux-amd64.tar.gz
curl -LO https://github.com/Awuqing/BackupX/releases/latest/download/backupx-linux-amd64.tar.gz.sha256
sha256sum -c backupx-linux-amd64.tar.gz.sha256
tar xzf backupx-linux-amd64.tar.gz
cd backupx-*-linux-amd64
sudo ./install.sh
```

从源码构建并裸机安装：

```bash
git clone https://github.com/Awuqing/BackupX.git
cd BackupX
make build
sudo ./deploy/install.sh
```

ARM64 主机请下载 `backupx-linux-arm64.tar.gz`。预编译包内包含 `backupx`、`web/`、`config.example.yaml` 和 `install.sh`，请在解压后的目录内执行 `install.sh`。

Compose 快速开始为便于体验默认使用 `latest`。生产环境应把 `BACKUPX_IMAGE` 固定到 Release 标签或摘要，并先阅读安全与恢复指南。

打开 `http://your-server:8340`，在初始化页选择中文或 English 并创建首个管理员账户，按 [5 分钟快速开始](https://awuqing.github.io/BackupX/zh-Hans/docs/getting-started/quick-start) 完成首次备份。

## 文档

完整文档见 **https://awuqing.github.io/BackupX/zh-Hans/** — 快速开始、部署、运维、SAP HANA、多节点集群、API 参考等。

快捷链接：

- [快速开始](https://awuqing.github.io/BackupX/zh-Hans/docs/getting-started/quick-start) — 五分钟跑通第一个备份
- [安装](https://awuqing.github.io/BackupX/zh-Hans/docs/getting-started/installation) — Docker / 裸机 / 源码
- [文件恢复](https://awuqing.github.io/BackupX/zh-Hans/docs/features/file-recovery) — 找回误删文件并恢复到独立目录
- [升级与恢复](https://awuqing.github.io/BackupX/zh-Hans/docs/operations/upgrade-recovery) — 快照、升级、回滚与灾难恢复
- [安全加固](https://awuqing.github.io/BackupX/zh-Hans/docs/operations/security) — 生产暴露、角色与密钥
- [监控与告警](https://awuqing.github.io/BackupX/zh-Hans/docs/operations/monitoring) — 探针、指标与初始告警
- [故障排查](https://awuqing.github.io/BackupX/zh-Hans/docs/operations/troubleshooting) — Master、代理、Agent 与任务诊断
- [多节点集群](https://awuqing.github.io/BackupX/zh-Hans/docs/features/multi-node) — 远程服务器部署 Agent
- [SAP HANA 支持](https://awuqing.github.io/BackupX/zh-Hans/docs/features/sap-hana) — hdbsql Runner 与原生 Backint
- [API 参考](https://awuqing.github.io/BackupX/zh-Hans/docs/reference/api) — REST 端点

## 开发

```bash
git clone https://github.com/Awuqing/BackupX.git && cd BackupX
make dev-server          # 终端 1：后端（:8340）
make dev-web             # 终端 2：前端（Vite HMR）
make test                # 运行全部测试
make build               # 产出 server/bin/backupx + web/dist
```

更多细节见 [开发指南](https://awuqing.github.io/BackupX/zh-Hans/docs/development/setup)。

## 贡献

欢迎提交 Issue 与 Pull Request。提交 PR 前请先阅读 [贡献指南](https://awuqing.github.io/BackupX/zh-Hans/docs/development/contributing) — 本项目的 commit message 和 PR 正文均使用中文。

## License

[Apache License 2.0](LICENSE)
