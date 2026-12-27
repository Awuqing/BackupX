import { describe, expect, it } from 'vitest'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { nextTriggers, recordRange, summarizeTimeline, triggerPreview } from './overview'

describe('dashboard overview', () => {
  it('excludes running records from the success denominator and keeps zero days accessible', () => {
    expect(
      summarizeTimeline([
        { date: '2026-01-01', success: 7, failed: 1, total: 10 },
        { date: '2026-01-02', success: 0, failed: 0, total: 0 },
      ]),
    ).toEqual({ success: 7, failed: 1, running: 2, completed: 8, rate: 0.875, step: 3 })
    expect(recordRange('2026-01-02')).toBe('/backup/records?from=2026-01-02&to=2026-01-02')
    expect(recordRange('2025-12-31', '2026-01-02')).toBe(
      '/backup/records?from=2025-12-31&to=2026-01-02',
    )
  })

  it('does not report a percentage for an empty period or running-only data', () => {
    expect(summarizeTimeline([])).toMatchObject({ rate: null, step: 1 })
    expect(
      summarizeTimeline([{ date: '2026-01-01', success: 0, failed: 0, total: 1 }]).rate,
    ).toBeNull()
  })

  it('orders both trigger kinds by instant and only flags backups outside their window', () => {
    const task = {
      id: 4,
      name: 'files',
      enabled: true,
      nextBackupOutsideWindow: true,
      verifyEnabled: true,
      nextBackupAt: '2026-01-02T01:00:00Z',
      nextVerifyAt: '2026-01-02T08:35:00+08:00',
    } as BackupTaskSummary
    const items = nextTriggers(
      [
        task,
        { ...task, id: 6, enabled: false },
        { ...task, id: 5, nextBackupAt: 'invalid', verifyEnabled: false },
        { ...task, id: 2, nextBackupAt: '2026-01-01T23:59:59Z' },
      ],
      Date.parse('2026-01-02T00:00:00Z'),
    )
    expect(items.map((item) => [item.taskId, item.kind, item.outsideWindow])).toEqual([
      [2, 'verify', false],
      [4, 'verify', false],
      [4, 'backup', true],
    ])
  })

  it('keeps the next eligible backup visible after early verification and skipped triggers', () => {
    const tasks = Array.from({ length: 6 }, (_, index) => ({
      id: index + 1,
      enabled: true,
      name: 'task-' + index,
      verifyEnabled: true,
      nextVerifyAt: '2026-01-02T01:00:00Z',
      nextBackupAt: '2026-01-02T02:00:00Z',
      nextBackupOutsideWindow: index < 5,
    })) as BackupTaskSummary[]
    const entries = nextTriggers(tasks, Date.parse('2026-01-02T00:00:00Z'))
    expect(triggerPreview(entries)).toEqual([entries[11], entries[0], entries[6]])
    expect(triggerPreview(entries.slice(0, 11))).toEqual([entries[0], entries[6]])
    expect(entries[0].kind).toBe('verify')
    expect(triggerPreview([])).toEqual([])
  })
})
