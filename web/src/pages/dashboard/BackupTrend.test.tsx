import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it } from 'vitest'
import '../../i18n'
import { BackupTrend } from './BackupTrend'

afterEach(cleanup)

it('links each date and status to the same UTC range in the chart and the table', () => {
  render(
    <MemoryRouter>
      <BackupTrend
        failed={false}
        points={[
          { date: '2026-05-31', success: 0, failed: 0, total: 0 },
          { date: '2026-06-01', success: 8, failed: 1, total: 10 },
        ]}
      />
    </MemoryRouter>,
  )
  expect(screen.getByRole('link', { name: /2026-05-31，成功 0/ })).toHaveAttribute(
    'href',
    '/backup/records?from=2026-05-31&to=2026-05-31',
  )
  expect(screen.getByRole('link', { name: '失败 1' })).toHaveAttribute(
    'href',
    '/backup/records?from=2026-05-31&to=2026-06-01&status=failed',
  )
  fireEvent.click(screen.getByRole('button', { name: '明细' }))
  expect(screen.getByRole('link', { name: '2026-06-01' })).toHaveAttribute(
    'href',
    '/backup/records?from=2026-06-01&to=2026-06-01',
  )
})
