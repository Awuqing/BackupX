import '../../i18n'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { previewRetention } from '../../services/backup-tasks'
import { RetentionFields } from './RetentionFields'

vi.mock('../../services/backup-tasks', () => ({ previewRetention: vi.fn() }))
const policy = {
  retentionDays: 30,
  maxBackups: 10,
  keepDaily: 0,
  keepWeekly: 0,
  keepMonthly: 0,
  keepYearly: 0,
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('only sends policy fields, links to examples, and drops stale estimates when limits change', async () => {
  vi.mocked(previewRetention).mockResolvedValue({
    total: 5,
    candidates: 2,
    candidateSize: 2048,
    locked: 1,
    protectedBases: 1,
    protectedShared: 1,
    oldestIds: [6, 8],
  })
  const draft = { ...policy, dbPassword: 'excluded', sourcePath: '/private/data' }
  const { rerender } = render(<RetentionFields value={draft} taskId={3} onChange={vi.fn()} />)
  expect(previewRetention).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('试算清理范围'))
  expect(await screen.findByRole('link', { name: '#6' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=3&recordId=6',
  )
  expect(previewRetention).toHaveBeenCalledExactlyOnceWith(3, policy, expect.any(AbortSignal))
  expect(screen.getByText(/额外保护 1 份/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /1 份因路径冲突已保留/ })).toHaveAttribute(
    'href',
    '/backup/records?taskId=3&conflicts=1',
  )
  rerender(<RetentionFields value={{ ...draft, keepDaily: 4 }} taskId={3} onChange={vi.fn()} />)
  expect(screen.getByLabelText('保留天数')).toBeDisabled()
  expect(screen.queryByText('#6')).toBeNull()
})

it('aborts a pending request and explains an unlimited policy for new tasks', () => {
  vi.mocked(previewRetention).mockImplementation(() => new Promise(() => {}))
  const { rerender } = render(<RetentionFields value={policy} taskId={3} onChange={vi.fn()} />)
  fireEvent.click(screen.getByText('试算清理范围'))
  const signal = vi.mocked(previewRetention).mock.calls[0][2]
  rerender(
    <RetentionFields value={{ ...policy, maxBackups: 0, retentionDays: 0 }} onChange={vi.fn()} />,
  )
  expect(signal.aborted).toBe(true)
  expect(screen.queryByText('试算清理范围')).toBeNull()
  expect(screen.getByText(/不自动清理/)).toBeInTheDocument()
})

it('shows active tier settings and retains their summary when collapsed', () => {
  const { container } = render(
    <RetentionFields value={{ ...policy, keepDaily: 7, keepMonthly: 3 }} onChange={vi.fn()} />,
  )
  const group = container.querySelector('details')
  expect(group).toHaveAttribute('open')
  expect(screen.getByText('日 7 / 月 3')).toBeInTheDocument()
  fireEvent.click(screen.getByText('分层保留（GFS）'))
  expect(group).not.toHaveAttribute('open')
  expect(screen.getByText('日 7 / 月 3')).toBeVisible()
  expect(screen.getByLabelText('最大保留份数')).toBeDisabled()
})
