import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { listFileHistory } from '../../services/file-recovery'
import { entry, point } from '../../test/recovery'
import { FileHistoryDrawer } from './FileHistoryDrawer'

vi.mock('../../services/file-recovery', () => ({ listFileHistory: vi.fn() }))
const load = vi.mocked(listFileHistory)
afterEach(() => {
  cleanup()
  load.mockReset()
})

it('searches versions only after submission and opens the exact older point', async () => {
  load
    .mockResolvedValueOnce({
      items: [
        { point: point(5), status: 'absent', total: 0 },
        { point: point(4), status: 'unavailable', total: 0 },
      ],
      nextBeforeId: 4,
    })
    .mockResolvedValueOnce({
      items: [
        {
          point: point(3),
          status: 'present',
          sourcePaths: ['/site'],
          matches: [entry('site/说明.txt')],
          total: 7,
        },
      ],
    })
  const open = vi.fn()
  render(<FileHistoryDrawer query={{ taskId: 1, keyword: '' }} onOpen={open} onClose={vi.fn()} />)
  const input = await screen.findByLabelText('文件名或部分路径')
  fireEvent.change(input, { target: { value: '说明' } })
  expect(load).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '搜索' }))
  expect(await screen.findByText('无精确清单')).toBeVisible()
  expect(screen.getByText('无匹配项')).toBeVisible()
  fireEvent.click(screen.getByText('加载更早的恢复点'))
  expect(await screen.findByText('已查 3 个恢复点，1 个有匹配项')).toBeVisible()
  expect(screen.getByText('Master 本机')).toBeVisible()
  expect(screen.getByText('/site')).toBeVisible()
  expect(load).toHaveBeenLastCalledWith({ taskId: 1, keyword: '说明' }, 4, expect.any(AbortSignal))
  fireEvent.click(screen.getByText('site/说明.txt'))
  expect(open).toHaveBeenCalledWith(3, { path: 'site/说明.txt' })
  fireEvent.click(screen.getByText('查看全部 7 项'))
  expect(open).toHaveBeenLastCalledWith(3, { keyword: '说明' })
})

it('anchors exact history to a record and shows a source mismatch separately', async () => {
  load.mockResolvedValue({
    items: [
      {
        point: point(3, { nodeId: 9 }),
        status: 'differentSource',
        sourcePaths: ['/previous/site'],
        total: 0,
      },
    ],
  })
  const query = { taskId: 1, anchorId: 7, path: 'site/logo' }
  render(<FileHistoryDrawer query={query} onOpen={vi.fn()} onClose={vi.fn()} />)
  expect(await screen.findByText('来源不同或无法确认')).toBeVisible()
  expect(screen.getByText('节点 #9')).toBeVisible()
  expect(screen.getByText('/previous/site')).toBeVisible()
  expect(screen.queryByRole('button', { name: /在 #3 中查看/ })).toBeNull()
  expect(load).toHaveBeenCalledWith(query, undefined, expect.any(AbortSignal))
  expect(screen.queryByRole('textbox')).toBeNull()
})
