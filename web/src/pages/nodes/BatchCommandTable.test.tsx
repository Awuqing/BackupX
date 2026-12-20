import { act, cleanup, render, fireEvent, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { BatchCommandTable } from './BatchCommandTable'
import type { BatchCommandRow } from './batch-export'

afterEach(cleanup)

it('keeps commands private while filtering issues and retries only the selected node', () => {
  const row: BatchCommandRow = {
    nodeId: 1,
    nodeName: 'east',
    status: 'ready',
    expiresAt: '2099-01-01T00:00:00Z',
    command: 'synthetic-link',
  }
  const expired = { ...row, nodeId: 2, nodeName: 'west', expiresAt: 'invalid' }
  const failed: BatchCommandRow = {
    ...row,
    nodeId: 3,
    nodeName: 'north',
    status: 'failed',
    errorMessage: 'fixture failure',
  }
  const retry = vi.fn()
  const { rerender } = render(
    <BatchCommandTable rows={[row, expired, failed]} onRetryNode={retry} />,
  )
  expect(document.body.innerHTML).not.toContain('synthetic-link')
  expect(screen.getAllByText('复制')).toHaveLength(1)
  expect(screen.getByText('fixture failure')).toBeInTheDocument()
  fireEvent.click(screen.getByText('仅看异常（2）'))
  expect(screen.queryByText('#1 · east')).not.toBeInTheDocument()
  fireEvent.click(
    within(screen.getByRole('group', { name: '#2 · west' })).getByText('重新生成链接'),
  )
  expect(retry).toHaveBeenCalledWith(expired)
  expect(retry).toHaveBeenCalledOnce()
  rerender(<BatchCommandTable rows={[row]} onRetryNode={retry} />)
  expect(screen.getByText('#1 · east')).toBeInTheDocument()
})

it('uses the issue time of a replacement and hides the command at the exact expiry', () => {
  vi.useFakeTimers()
  try {
    const row: BatchCommandRow = {
      nodeId: 1,
      nodeName: 'east',
      status: 'ready',
      expiresAt: new Date(Date.now() + 250).toISOString(),
      command: 'temporary-fixture',
    }
    const { rerender } = render(<BatchCommandTable rows={[row]} />)
    fireEvent.click(screen.getByText('显示'))
    expect(screen.getByRole('textbox')).toBeInTheDocument()
    act(() => {
      vi.advanceTimersByTime(250)
    })
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByText('复制')).toBeNull()
    act(() => {
      vi.advanceTimersByTime(500)
    })
    rerender(
      <BatchCommandTable
        rows={[{ ...row, expiresAt: new Date(Date.now() + 900000).toISOString() }]}
      />,
    )
    expect(screen.getByText('15:00')).toBeInTheDocument()
    expect(screen.queryByRole('textbox')).toBeNull()
  } finally {
    vi.useRealTimers()
  }
})
