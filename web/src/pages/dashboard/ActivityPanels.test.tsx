import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it } from 'vitest'
import i18n from '../../i18n'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { ProtectionPanel, UpcomingPanel } from './ActivityPanels'

afterEach(cleanup)

it('keeps the next backup, verification and skipped run visible and expands in time order', () => {
  const tasks = [
    {
      id: 1,
      name: 'reports',
      enabled: true,
      verifyEnabled: true,
      nextVerifyAt: '2026-01-02T01:00:00Z',
      nextBackupAt: '2026-01-02T02:00:00Z',
      nextBackupOutsideWindow: true,
    },
    {
      id: 2,
      name: 'website',
      enabled: true,
      verifyEnabled: true,
      nextVerifyAt: '2026-01-02T03:00:00Z',
      nextBackupAt: '2026-01-02T04:00:00Z',
    },
  ] as BackupTaskSummary[]
  const { container } = render(
    <MemoryRouter>
      <UpcomingPanel tasks={tasks} failed={false} now={Date.parse('2026-01-01T00:00:00Z')} />
    </MemoryRouter>,
  )

  expect(container.querySelectorAll('a[href="/backup/calendar"]')).toHaveLength(1)
  expect(screen.getByRole('link', { name: /website 下次备份/ })).toHaveAttribute(
    'href',
    '/backup/tasks?taskId=2',
  )
  expect(screen.getByRole('link', { name: /reports 下次验证/ })).toBeVisible()
  expect(screen.getByRole('link', { name: /reports 窗口外/ })).toBeVisible()
  const toggle = screen.getByRole('button', { expanded: false })
  fireEvent.click(toggle)
  expect([...container.querySelectorAll('time')].map((item) => item.dateTime)).toEqual([
    '2026-01-02T01:00:00.000Z',
    '2026-01-02T02:00:00.000Z',
    '2026-01-02T03:00:00.000Z',
    '2026-01-02T04:00:00.000Z',
  ])
  fireEvent.click(toggle)
  expect(container.querySelectorAll('time')).toHaveLength(3)
})

const protectedTask = {
  id: 1,
  enabled: true,
  name: 'catalog',
  type: 'file',
  lastStatus: 'success',
  slaHoursRpo: 24,
  verifyEnabled: true,
  verifyCronExpr: '0 4 * * *',
} as BackupTaskSummary

it('keeps actionable and unknown checks visible and exposes zero-count diagnostics on demand', () => {
  render(
    <MemoryRouter>
      <ProtectionPanel
        tasks={[{ ...protectedTask, lastStatus: 'failed' }]}
        violated={0}
        offline={undefined}
        loading={false}
        canConfirm={false}
        onInspect={() => {}}
      />
    </MemoryRouter>,
  )
  expect(screen.getByRole('button', { name: '离线节点 —' })).toBeVisible()
  expect(screen.getByRole('link', { name: '上次备份失败 1' })).toHaveAttribute(
    'href',
    '/backup/tasks?view=failed',
  )
  expect(screen.queryByRole('button', { name: '超过 RPO 时限 0' })).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { expanded: false }))
  expect(screen.getByRole('button', { name: '超过 RPO 时限 0' })).toBeVisible()
  expect(screen.getByRole('link', { name: '未设置 RPO 0' })).toHaveAttribute(
    'href',
    '/backup/tasks?protection=noRpo',
  )
})

it('reports clear checks only for confirmed, enabled tasks with complete protection data', () => {
  const panel = (
    tasks: BackupTaskSummary[],
    canConfirm: boolean,
    offline?: number,
    loading = false,
  ) => (
    <MemoryRouter>
      <ProtectionPanel
        tasks={tasks}
        canConfirm={canConfirm}
        loading={loading}
        offline={offline}
        violated={0}
        onInspect={() => {}}
      />
    </MemoryRouter>
  )
  const message = i18n.t('dashboard.checksClear')
  const { rerender } = render(panel([protectedTask], true, 0))
  expect(screen.getByText(message)).toBeVisible()
  rerender(panel([protectedTask], true, 0, true))
  expect(screen.getByText(i18n.t('common.loading'))).toBeVisible()
  expect(screen.queryByText(message)).not.toBeInTheDocument()
  expect(screen.getByRole('button', { expanded: false })).toBeVisible()
  for (const state of [
    panel([], true, 0),
    panel([{ ...protectedTask, enabled: false }], true, 0),
    panel([protectedTask], false, 0),
    panel([protectedTask], true),
    panel([protectedTask], true, 1),
    panel([{ ...protectedTask, slaHoursRpo: 0 }], true, 0),
  ]) {
    rerender(state)
    expect(screen.queryByText(message)).not.toBeInTheDocument()
  }
})
