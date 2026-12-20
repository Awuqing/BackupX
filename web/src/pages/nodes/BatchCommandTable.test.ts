import { describe, expect, it, vi } from 'vitest'
import { spawnSync } from 'node:child_process'
import { buildBatchExport, getExportableBatchRows, type BatchCommandRow } from './batch-export'
import { secondsLeft, formatRemaining } from './command-lifetime'

function row(patch: Partial<BatchCommandRow>): BatchCommandRow {
  return {
    nodeId: 1,
    nodeName: 'prod-a',
    status: 'ready',
    command: 'curl install',
    expiresAt: '2099-01-01T00:00:00Z',
    ...patch,
  }
}

describe('getExportableBatchRows', () => {
  it('excludes failed and expired commands from batch export', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-05-09T00:00:00Z'))
    const rows = [
      row({ nodeId: 1, nodeName: 'ready', expiresAt: '2026-05-09T00:05:00Z' }),
      row({ nodeId: 2, nodeName: 'failed', status: 'failed', errorMessage: 'failed' }),
      row({ nodeId: 3, nodeName: 'expired', expiresAt: '2026-05-08T23:59:59Z' }),
    ]

    expect(getExportableBatchRows(rows).map((item) => item.nodeName)).toEqual(['ready'])

    vi.useRealTimers()
  })
})

it('expires unreadable timestamps and uses the exact expiration boundary', () => {
  const now = Date.parse('2026-05-09T00:00:00Z')
  expect(secondsLeft('', now)).toBe(0)
  expect(secondsLeft('unknown', now)).toBe(0)
  expect(secondsLeft('2026-05-09T00:00:00Z', now)).toBe(0)
  expect(secondsLeft('2026-05-09T00:00:00.001Z', now)).toBe(1)
  expect(formatRemaining(59)).toBe('0:59')
  expect(formatRemaining(3610)).toBe('1:00:10')
  expect(formatRemaining(86400)).toBe('24:00:00')
})

it.skipIf(process.platform === 'win32')(
  'exports a single node script without executing commands on the management host',
  () => {
    const command = "printf '%s' 'fixture-a'"
    const bundle = buildBatchExport([
      row({ nodeId: 12, nodeName: 'east\nexit 72', command }),
      row({ nodeId: 20, nodeName: 'west', command: 'echo fixture-b' }),
      row({ nodeId: 21, command: 'echo outdated', expiresAt: 'bad' }),
      row({ nodeId: 22, status: 'failed', command: 'echo incomplete' }),
      row({ nodeId: 0, command: 'echo invalid' }),
    ])
    expect(bundle).not.toMatch(/outdated|incomplete|invalid/)
    const extract = (...args: string[]) =>
      spawnSync('/bin/sh', ['-s', '--', ...args], { input: bundle, encoding: 'utf8' })
    for (const args of [[], ['99'], ['12', '20'], ['*']]) {
      const result = extract(...args)
      expect(result.status).toBe(2)
      expect(result.stdout).toBe('')
      expect(result.stderr).not.toContain('fixture-')
    }
    expect(extract('12').stdout).toBe('#!/bin/sh\n' + command + '\n')
    expect(extract('20').stdout).toBe('#!/bin/sh\necho fixture-b\n')
    expect(buildBatchExport([row({ command: ' ' })])).toBe('')
  },
)
