---
sidebar_position: 2
title: CLI Reference
description: backupx subcommands — server, agent, backint, archive-conflicts, otp-channels, reset-password.
---

# CLI Reference

The `backupx` binary ships several subcommands. Running `backupx` with no subcommand starts the main server process.

The Master examples use the default bare-metal installation and service account. `--config` selects a configuration file. The default database path `./data/backupx.db` still resolves from the current working directory. Start in the systemd unit’s `WorkingDirectory` and adapt the paths and user to your deployment.

## `backupx` (default: server)

```bash
/opt/backupx/bin/backupx --version
cd /opt/backupx && sudo -u backupx ./bin/backupx --config /etc/backupx/config.yaml
```

| Flag | Description |
|------|-------------|
| `--config <path>` | Explicit config YAML path; omitted uses the search paths below |
| `--version` | Print version and exit |

When `--config` is omitted, the server searches `./config.yaml`, `./server/config.yaml`, and `/etc/backupx/config.yaml`. `BACKUPX_*` environment variables override matching server configuration keys. See [Configuration Reference](../deployment/configuration).

## `backupx agent`

Run in Agent mode, connecting to a Master. See [Multi-Node Cluster](../features/multi-node).

```bash
backupx agent --master https://backup.example.com --token-file /etc/backupx-agent/agent.token
```

| Flag | Description |
|------|-------------|
| `--master <url>` | Master URL |
| `--token <token>` | Agent auth token |
| `--token-file <path>` | Read the Agent Token from a file; preferred for services and containers |
| `--config <path>` | Load Agent YAML; when present, environment-based Agent config is not loaded |
| `--temp-dir <path>` | Local temp directory (default `/var/lib/backupx-agent/tmp`) |
| `--proxy-url <url>` | Explicit HTTP(S) or SOCKS5(H) proxy |
| `--ca-cert <path>` | PEM CA certificate used to verify the Master |
| `--insecure-tls` | Skip TLS verification (testing only) |

Agent precedence is explicit CLI flags over a YAML file. If `--config` is not supplied, Agent settings are loaded from `BACKUPX_AGENT_MASTER`, `BACKUPX_AGENT_TOKEN`, `BACKUPX_AGENT_TOKEN_FILE`, `BACKUPX_AGENT_HEARTBEAT`, `BACKUPX_AGENT_POLL`, `BACKUPX_AGENT_TEMP_DIR`, `BACKUPX_AGENT_PROXY_URL`, `BACKUPX_AGENT_CA_CERT_FILE`, and `BACKUPX_AGENT_INSECURE_TLS`. When no explicit proxy URL is set, the Agent also honors `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY`.

`--token` overrides `--token-file`. Keep long-lived tokens in a root-readable file rather than command history. A private CA and `--insecure-tls` cannot be enabled together.

## `backupx backint`

SAP HANA Backint protocol agent. See [SAP HANA Support](../features/sap-hana).

```bash
/opt/backupx/bin/backupx backint -f inquire -i input.txt -o output.txt -p /opt/backupx/backint_params.ini
```

| Flag | Description |
|------|-------------|
| `-f <fn>` | `backup` / `restore` / `inquire` / `delete` |
| `-i <path>` | Input file |
| `-o <path>` | Output file |
| `-p <path>` | Parameter file |
| `-u / -c / -l / -v` | Accepted and ignored for SAP compatibility |

The `-p` file must define `STORAGE_TYPE` and either `STORAGE_CONFIG_JSON` or `STORAGE_CONFIG`. Optional keys include `PARALLEL_FACTOR`, `COMPRESS`, `LOG_FILE`, `CATALOG_DB`, and `KEY_PREFIX`.

## `backupx archive-conflicts`

Use the new binary with a config pointing to a protected snapshot of the v2.6.0 or current database. The command opens the existing database read-only and performs no migrations. Prepare a separate configuration copy such as `snapshot.yaml` below. Set its `database.path` to the absolute path of the protected snapshot and check that the service user can read it.

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx archive-conflicts --config /etc/backupx/snapshot.yaml --check
```

A report lists target and backup IDs and distinguishes direct writes from replicas. The command never downloads an object or prints its path. With `--check`, conflicts and inspection errors both produce a nonzero exit status. Without it, a successful inspection exits zero even if it finds conflicts. Follow the [upgrade checklist](../operations/upgrade-recovery) before removing any object.

## `backupx otp-channels`

Check the existing database with the **new** binary and the Master configuration. This read-only command works before the first upgrade. It reports active account counts by method and lists email and Webhook channel IDs, names, enabled state and sign-in assignments. It does not send a code.

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx otp-channels --config /etc/backupx/config.yaml --check
```

Without `--check`, missing assignments produce a warning. With `--check`, a missing assignment needed by an enabled account produces a nonzero exit status. This checks routing, not delivery. Arrange another working administrator sign-in method before upgrading.

After the upgraded Master has initialized its schema, an administrator with server access can also assign an existing enabled channel offline. Stop the Master first. Substitute the intended ID and supply its endpoint on a single line from a protected file. For email, use `host:port` (bracket IPv6 hosts). For SMS, use the full trusted HTTPS gateway URL. A URL can contain credentials.

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx otp-channels --config /etc/backupx/config.yaml \
  --assign 7 --endpoint-stdin < /run/secrets/backupx-otp-endpoint
```

To replace an existing assignment of that type, add `--previous-id` with the current ID. The endpoint must match the saved configuration. The new binding and the CLI audit entry are written together. Repeat the check, restart the Master and verify sign-in before closing your other session.

## `backupx reset-password`

Use the matching Master binary and configuration to reset a local account. The example reads a single line from a protected file provisioned by your secret manager. Replace the path with your own. The command opens an existing database without starting the server or running migrations.

```bash
cd /opt/backupx && sudo -u backupx ./bin/backupx reset-password --username admin --password-stdin \
  --config /etc/backupx/config.yaml < /run/secrets/backupx-new-password
```

| Flag | Description |
|------|-------------|
| `--username` | Target username (default: `admin`) |
| `--password-stdin` | Read one password from standard input. A final LF or CRLF is removed. |
| `--password` | Legacy argument. Process listings or shell history may expose its value. |
| `--config` | Config path (used to locate the database file) |

Choose one password source. The new password must have at least 8 characters, contain a non-whitespace character, and fit in 72 UTF-8 bytes. A reset ends existing login sessions and clears trusted devices. The account's role, enabled state, MFA configuration and independent API keys stay unchanged. Sign in again with your new password.
