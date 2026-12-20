import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Link, MemoryRouter, useLocation } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { downloadComplianceCSV, fetchComplianceReport } from '../../services/reports'
import type { ComplianceReport, ComplianceTaskRow } from '../../types/reports'
import { ReportsPage } from './ReportsPage'

vi.mock('../../services/reports', () => ({
  fetchComplianceReport: vi.fn(),
  downloadComplianceCSV: vi.fn(),
}))

const snapshot: ComplianceTaskRow = {
  taskId: 2,
  taskName: 'Orders',
  type: 'mysql',
  enabled: true,
  nodeName: 'Edge',
  cronExpr: '',
  encrypted: true,
  retentionDays: 30,
  slaHoursRpo: 24,
  totalRuns: 3,
  successes: 1,
  failures: 1,
  successRate: 0.5,
  lastStatus: 'failed',
  lastRecordId: 36,
  lastSuccessId: 25,
  lastSuccessAt: '2026-12-01T06:00:00+08:00',
  protectedBytes: 1024,
  compliant: false,
  risk: 'at_risk',
  riskReason: 'rpo_exceeded',
  verificationMode: 'deep',
  verificationStatus: 'failed',
  verificationId: 19,
}
const report: ComplianceReport = {
  generatedAt: '2026-12-19T06:00:00Z',
  rangeDays: 7,
  summary: {
    totalTasks: 2,
    enabledTasks: 1,
    compliantTasks: 0,
    atRiskTasks: 1,
    encryptedTasks: 1,
    overallSuccessRate: 0.5,
    totalProtectedBytes: 1024,
  },
  tasks: [
    snapshot,
    {
      ...snapshot,
      taskId: 22,
      taskName: 'Site',
      enabled: false,
      encrypted: false,
      risk: 'not_applicable',
      riskReason: undefined,
      totalRuns: 0,
      successes: 0,
      failures: 0,
      lastSuccessId: undefined,
      lastSuccessAt: undefined,
      lastRecordId: undefined,
      protectedBytes: 0,
      verificationId: undefined,
      verificationStatus: undefined,
    },
  ],
}

function Location() {
  return <span data-testid="query">{useLocation().search}</span>
}
function open(search: string) {
  render(
    <MemoryRouter useTransitions={false} initialEntries={['/reports?' + search]}>
      <ReportsPage />
      <Location />
      <Link to="/reports?days=90">90d</Link>
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('keeps aggregate evidence while exporting every match across pages and linking to the correct IDs', async () => {
  vi.mocked(fetchComplianceReport).mockResolvedValue(report)
  open('days=7&risk=at_risk&verification=failed&q=Edge&page=98&pageSize=10')
  expect(await screen.findByRole('link', { name: 'Orders' })).toHaveAttribute(
    'href',
    '/backup/tasks?taskId=2',
  )
  expect(screen.queryByText('Site')).not.toBeInTheDocument()
  expect(screen.getByText('2026-11-30 22:00:00')).toBeInTheDocument()
  expect(screen.getByText('已结束 2 次 · 运行中 1')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '#25' })).toHaveAttribute(
    'href',
    '/backup/records?recordId=25',
  )
  expect(screen.getByRole('link', { name: '最近记录 #36' })).toHaveAttribute(
    'href',
    '/backup/records?recordId=36',
  )
  expect(screen.getByRole('link', { name: '深度验证 #19' })).toHaveAttribute(
    'href',
    '/verify/records?verifyId=19&backupRecordId=25',
  )
  await act(async () => fireEvent.click(screen.getByRole('button', { name: '导出筛选结果' })))
  expect(downloadComplianceCSV).toHaveBeenCalledWith(7, {
    risk: 'at_risk',
    verification: 'failed',
    q: 'Edge',
  })
  fireEvent.click(screen.getByRole('button', { name: '重置筛选' }))
  expect(screen.getByText('Site')).toBeInTheDocument()
  expect(screen.getByTestId('query').textContent).toEqual('?days=7&pageSize=10')
  fireEvent.click(screen.getByRole('button', { name: /有风险/ }))
  fireEvent.change(screen.getByPlaceholderText(/任务名、类型/), { target: { value: 'Site' } })
  expect(screen.getByRole('button', { name: '导出筛选结果' })).toBeDisabled()
  expect(screen.getByTestId('query')).toHaveTextContent('risk=at_risk&q=Site')
  expect(fetchComplianceReport).toHaveBeenCalledTimes(1)
})

it('ignores late responses and disables export while a new period is unavailable', async () => {
  let finish!: (data: ComplianceReport) => void
  vi.mocked(fetchComplianceReport)
    .mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve
      }),
    )
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ ...report, rangeDays: 90, tasks: [] })
  open('days=7')
  fireEvent.click(screen.getByText('90d'))
  expect(await screen.findByText('offline')).toBeInTheDocument()
  expect(vi.mocked(fetchComplianceReport).mock.calls[0][1]?.aborted).toBe(true)
  expect(screen.getByRole('button', { name: '导出 CSV' })).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: '重试' }))
  await waitFor(() => expect(screen.queryByText('offline')).not.toBeInTheDocument())
  await act(async () => finish(report))
  expect(screen.queryByText('Orders')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: '导出 CSV' })).toBeDisabled()
  expect(fetchComplianceReport).toHaveBeenLastCalledWith(90, expect.any(AbortSignal))
})
