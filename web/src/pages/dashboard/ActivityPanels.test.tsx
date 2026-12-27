import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it } from 'vitest'
import '../../i18n'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { UpcomingPanel } from './ActivityPanels'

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
