/// <reference types="node" />
import { spawnSync } from 'node:child_process'
import { describe, expect, it } from 'vitest'
import {
  buildAgentDownloadCommand,
  buildAgentInstallCommand,
  buildEmbeddedAgentInstallCommand,
} from './installCommands'

describe('install command builders', () => {
  it('adds script marker validation and fallback install path', () => {
    const cmd = buildAgentInstallCommand('https://master.example.com/api/install/abc')

    expect(cmd).toContain('BACKUPX_AGENT_INSTALL_V1')
    expect(cmd).toContain("'https://master.example.com/api/install/abc'")
    expect(cmd).toContain("'https://master.example.com/install/abc'")
    expect(cmd).toContain('sh "$tmp"')
  })

  it('uses explicit fallback URL when provided', () => {
    const cmd = buildAgentDownloadCommand(
      'https://master.example.com/api/install/abc',
      'https://master.example.com/install/abc',
    )

    expect(cmd).toContain('mktemp /tmp/bx-agent-install.XXXXXX')
    expect(cmd).toContain("'https://master.example.com/install/abc'")
    expect(cmd).toContain('non-script content')
    expect(cmd).toContain('umask 077')
    expect(cmd).toContain('rm -f "$tmp"')
  })

  it('keeps the one-time URL as the primary install command', () => {
    const cmd = buildAgentInstallCommand(
      'https://master.example.com/api/install/abc',
      'https://master.example.com/install/abc',
    )

    expect(cmd).toContain('https://master.example.com/api/install/abc')
    expect(cmd).toContain('https://master.example.com/install/abc')
  })

  it('binds proxy and private CA settings to installer downloads', () => {
    const cmd = buildAgentInstallCommand('https://master.internal/api/install/abc', undefined, {
      proxyUrl: 'socks5h://127.0.0.1:1080',
      caCertFile: '/etc/backupx-agent/ca.pem',
    })

    expect(cmd).toContain("--proxy 'socks5h://127.0.0.1:1080'")
    expect(cmd).toContain("--cacert '/etc/backupx-agent/ca.pem'")
  })

  it('builds embedded fallback command explicitly', () => {
    const cmd = buildEmbeddedAgentInstallCommand('IyEvYmluL3NoCg==')

    expect(cmd).toContain('base64 -d')
    expect(cmd).toContain('base64 -D')
    expect(cmd).toContain('BACKUPX_AGENT_INSTALL_V1')
    expect(cmd).toContain("'IyEvYmluL3NoCg=='")
  })
})

describe.skipIf(process.platform === 'win32')('isolated shell command', () => {
  function runFixture(response: string, exitCode: number) {
    // 所有下载与执行都由本地函数代替，仅读写 mktemp 生成的文件。
    const command = buildAgentInstallCommand('https://master.invalid/api/install/example')
    return spawnSync('/bin/sh', ['-s'], {
      input: `
        umask 022
        tmp=unchanged
        curl() { printf '%s' "$RESPONSE" > "$tmp"; }
        id() { echo 0; }
        sh() { echo entered; return ${exitCode}; }
        sudo() { exit 90; }
        ${command}
        status=$?
        test "$tmp" = unchanged && test "$(umask)" -eq 22 || exit 91
        exit "$status"
      `,
      env: { ...process.env, RESPONSE: response },
      encoding: 'utf8',
    })
  }
  it('keeps the parent shell intact and returns the original installer exit status', () => {
    const result = runFixture('#!/bin/sh\n# Magic: BACKUPX_AGENT_INSTALL_V1\n', 27)
    expect(result.status).toBe(27)
    expect(result.stdout.trim()).toBe('entered')
  })
  it('does not print or execute an unexpected response containing a marker', () => {
    const result = runFixture('<html>private-error BACKUPX_AGENT_INSTALL_V1</html>', 0)
    expect(result.status).toBe(1)
    expect(result.stdout).toBe('')
    expect(result.stderr).not.toContain('private-error')
  })
})
