<p align="right">
  <strong>English</strong> | <a href="README.zh-CN.md">中文</a>
</p>
<p align="center">
  <h1 align="center">BackupX</h1>
  <p align="center">
    <strong>Self-hosted server backup management</strong><br>
    One binary, one command — manage every backup of every server.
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
    <a href="https://awuqing.github.io/BackupX/"><strong>Docs</strong></a> ·
    <a href="https://github.com/Awuqing/BackupX/releases"><strong>Downloads</strong></a> ·
    <a href="https://hub.docker.com/r/awuqing/backupx"><strong>Docker Hub</strong></a>
  </p>
</p>

---

The screenshots use sample data. Select an image to view it at full size.

<table>
<tr>
<td width="50%"><a href="docs-site/static/img/console/en/dashboard.png"><img src="docs-site/static/img/console/en/dashboard.png" alt="BackupX Dashboard"></a><br><sub>Dashboard · Check the next backup and verification, overdue tasks and offline nodes.</sub></td>
<td width="50%"><a href="docs-site/static/img/console/en/schedule-calendar.png"><img src="docs-site/static/img/console/en/schedule-calendar.png" alt="BackupX Schedule calendar"></a><br><sub>Schedule calendar · Find simultaneous starts and backups outside the maintenance window.</sub></td>
</tr>
<tr>
<td><a href="docs-site/static/img/console/en/file-recovery.png"><img src="docs-site/static/img/console/en/file-recovery.png" alt="BackupX File recovery"></a><br><sub>File recovery · Compare two versions and select the files to restore.</sub></td>
<td><a href="docs-site/static/img/console/en/reports.png"><img src="docs-site/static/img/console/en/reports.png" alt="BackupX Compliance"></a><br><sub>Compliance · Check the last recovery point and verification result for each task.</sub></td>
</tr>
</table>

[Backup tasks](docs-site/static/img/console/en/backup-tasks.png) · [Schedule preview](docs-site/static/img/console/en/schedule-preview.png) · [Storage targets](screenshots/console/storage-targets.png) · [Backup records](screenshots/console/backup-records.png) · [Sign in](screenshots/console/login.png)

<details>
<summary>View mobile screenshots</summary>

[Overview](docs-site/static/img/console/en/mobile-dashboard.png) · [Task filters](docs-site/static/img/console/en/mobile-tasks.png) · [Schedule preview](docs-site/static/img/console/en/mobile-trial.png) · [Reports](docs-site/static/img/console/en/mobile-reports.png) · [Search versions](docs-site/static/img/console/en/mobile-file-history.png) · [Select files](screenshots/console/mobile-contents.png) · [Confirm restore](screenshots/console/mobile-restore.png) · [Restore from a copy](screenshots/console/mobile-replica.png) · [Maintenance windows](screenshots/console/mobile-windows.png) · [Protection policy](screenshots/console/mobile-policy.png)

</details>

## Highlights

| Capability | Details |
|-----------|---------|
| **Backup Types** | Files/directories (multi-source), MySQL, PostgreSQL, MongoDB, SQLite, SQL Server (VDI on Linux or Windows), SAP HANA (hdbsql or Backint) |
| **SAP HANA Backint Agent** | Built-in Backint protocol — HANA's native interface routes data directly to any BackupX storage backend |
| **70+ Storage Backends** | Alibaba OSS, Tencent COS, Qiniu, S3, Google Drive, WebDAV, FTP + SFTP, Azure Blob, Dropbox, OneDrive and dozens more via rclone |
| **Schedule calendar** | Browse the next 28 days of backups and checks by week. Preview a time shift, save a single rule or export the filtered schedule as an .ics file. |
| **Retention** | Keep backups by age, count or calendar period, preview cleanup and lock important copies. |
| **Task management** | Filter by node, storage or tag. Preview dependencies before importing tasks and track each accepted run by record ID. |
| **Recovery and verification** | Search across backups, compare file metadata and restore selected paths to a new directory. Deep checks stage a file restore or validate a SQLite snapshot in isolation. |
| **Reports** | Open a day from the 7, 14 or 30-day trend. Export a CSV filtered by RPO risk and the verification status of each latest backup. |
| **Multi-Node Cluster** | Outbound-only Master-Agent polling with proxy, private-CA, and SSH-bastion support; Agents run tasks locally with no reverse connectivity required |
| **Security** | JWT + bcrypt + AES-256-GCM encrypted config + optional backup encryption + full audit log |
| **Notifications** | Subscribe to events by email, webhook or Telegram. Assign sign-in code delivery separately. |
| **Observability** | Prometheus `/metrics` endpoint + `/health` + `/ready` probes + SLA breach gauge |
| **Audit delivery** | Administrators can forward signed events to a trusted webhook. The receiver URL and secret are encrypted on save. |
| **Flow Control** | Per-node bandwidth cap + per-node concurrency limit — tune big/small nodes independently |
| **Deployment** | Single binary + embedded SQLite; no external control-plane database (database backup tools are required on the execution host) |

## Quick Start

> [!IMPORTANT]
> **Before upgrading**, back up the complete data directory, configuration and encryption keys. If you use email or SMS codes, confirm an administrator has another way to sign in. Run the new `backupx otp-channels --check` against a protected database copy. After migration, assign channels under **Notifications → Sign-in delivery** and test a fresh sign-in. The [upgrade guide](docs-site/docs/operations/upgrade-recovery.md) links to offline assignment instructions.
>
> Save existing database task templates again. If audit forwarding is enabled, verify the receiver and re-enter the URL and signing secret to encrypt the stored configuration. Keep older snapshots private. See [security guidance](docs-site/docs/operations/security.md).

Docker Compose (recommended):

```bash
git clone --depth 1 https://github.com/Awuqing/BackupX.git
cd BackupX
docker compose up -d
```

Prebuilt archive:

```bash
curl -LO https://github.com/Awuqing/BackupX/releases/latest/download/backupx-linux-amd64.tar.gz
curl -LO https://github.com/Awuqing/BackupX/releases/latest/download/backupx-linux-amd64.tar.gz.sha256
sha256sum -c backupx-linux-amd64.tar.gz.sha256
tar xzf backupx-linux-amd64.tar.gz
cd backupx-*-linux-amd64
sudo ./install.sh
```

Build and install on bare metal:

```bash
git clone https://github.com/Awuqing/BackupX.git
cd BackupX
npm --prefix web ci
make build
sudo ./deploy/install.sh
```

For ARM64 hosts, use `backupx-linux-arm64.tar.gz`. The archive contains `backupx`, `web/`, `config.example.yaml`, and `install.sh`; run `install.sh` from the extracted directory.

The Compose quick start defaults to `latest` for evaluation. Pin `BACKUPX_IMAGE` to a release tag or digest and review the security and recovery guides before production.

Open `http://your-server:8340`, choose English or Chinese on the setup screen, create the first administrator account, then follow the [5-minute Quick Start](https://awuqing.github.io/BackupX/docs/getting-started/quick-start).

## Documentation

The full docs live at **https://awuqing.github.io/BackupX/** — Getting Started, Deployment, Operations, SAP HANA, Multi-Node Cluster, API reference, and more. Switch to Chinese via the language dropdown in the top-right nav.

Quick links:

- [Quick Start](https://awuqing.github.io/BackupX/docs/getting-started/quick-start) — first backup in five minutes
- [Installation](https://awuqing.github.io/BackupX/docs/getting-started/installation) — Docker / bare metal / source
- [Schedule calendar](https://awuqing.github.io/BackupX/docs/operations/schedule-calendar) — stagger two backups and check maintenance windows
- [File recovery](https://awuqing.github.io/BackupX/docs/features/file-recovery) — find a deleted file and restore it to a separate directory
- [Upgrade & Recovery](https://awuqing.github.io/BackupX/docs/operations/upgrade-recovery) — snapshots, upgrades, rollback, and disaster recovery
- [Security Hardening](https://awuqing.github.io/BackupX/docs/operations/security) — production exposure, roles, and secrets
- [Monitoring & Alerts](https://awuqing.github.io/BackupX/docs/operations/monitoring) — probes, metrics, and initial alerts
- [Troubleshooting](https://awuqing.github.io/BackupX/docs/operations/troubleshooting) — Master, proxy, Agent, and task diagnostics
- [Multi-Node Cluster](https://awuqing.github.io/BackupX/docs/features/multi-node) — deploy the Agent on remote servers
- [SAP HANA Support](https://awuqing.github.io/BackupX/docs/features/sap-hana) — hdbsql Runner and native Backint
- [API Reference](https://awuqing.github.io/BackupX/docs/reference/api) — REST endpoints

## Development

```bash
git clone https://github.com/Awuqing/BackupX.git && cd BackupX
npm --prefix web ci
make dev-server          # Terminal 1 — backend (:8340)
make dev-web             # Terminal 2 — frontend (Vite HMR)
make test                # run all tests
make build               # produce server/bin/backupx + web/dist
```

See the [development guide](https://awuqing.github.io/BackupX/docs/development/setup) for more.

## Contributing

Issues and pull requests welcome. Please read the [contributing guide](https://awuqing.github.io/BackupX/docs/development/contributing) before opening a PR — commit messages and PRs on this project are written in Chinese.

## Star History

<a href="https://www.star-history.com/?repos=Awuqing%2FBackupX&type=date&legend=top-left">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/chart?repos=Awuqing/BackupX&type=date&theme=dark&legend=top-left" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/chart?repos=Awuqing/BackupX&type=date&legend=top-left" />
   <img alt="Star History Chart" src="https://api.star-history.com/chart?repos=Awuqing/BackupX&type=date&legend=top-left" />
 </picture>
</a>

## License

[Apache License 2.0](LICENSE)
