import '../../i18n'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { listNodeDirectory } from '../../services/nodes'
import { DirectoryPicker } from './DirectoryPicker'

vi.mock('../../services/nodes', () => ({ listNodeDirectory: vi.fn() }))
const list = vi.mocked(listNodeDirectory)
const folder = { name: 'data', path: '/data', isDir: true, size: 0 }
const file = { name: '账本.db', path: '/data/账本.db', isDir: false, size: 1234 }
afterEach(() => {
  cleanup()
  list.mockReset()
})
const press = async (name: string) => fireEvent.click(await screen.findByRole('button', { name }))

it('keeps the original value while navigating and retries a failed listing', async () => {
  list
    .mockRejectedValueOnce(new Error('failure'))
    .mockResolvedValueOnce([folder, file])
    .mockResolvedValueOnce([])
  const onChange = vi.fn()
  render(<DirectoryPicker value="/srv" nodeId={4} onChange={onChange} />)
  await press('浏览')
  expect(list).toHaveBeenCalledWith(4, '/srv', expect.any(AbortSignal))
  expect(await screen.findByRole('alert')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '选择当前目录' })).toBeDisabled()
  await press('重试')
  await press('打开目录 data')
  expect(list).toHaveBeenLastCalledWith(4, '/data', expect.any(AbortSignal))
  expect(await screen.findByText('没有子目录')).toBeInTheDocument()
  expect(screen.queryByText(file.name)).not.toBeInTheDocument()
  expect(onChange).not.toHaveBeenCalled()
  await press('选择当前目录')
  expect(onChange).toHaveBeenCalledWith('/data')
})

it('opens the parent of a SQLite file and cannot confirm a directory or hidden file', async () => {
  list.mockResolvedValueOnce([file]).mockResolvedValueOnce([folder]).mockResolvedValueOnce([file])
  const onChange = vi.fn()
  render(<DirectoryPicker mode="file" value="/data/old.db" nodeId={1} onChange={onChange} />)
  await press('浏览')
  expect(list).toHaveBeenCalledWith(1, '/data', expect.any(AbortSignal))
  await press('上一级')
  const ok = screen.getByRole('button', { name: '选择文件' })
  expect(ok).toBeDisabled()
  await press('打开目录 data')
  expect(ok).toBeDisabled()
  await press('选中文件 账本.db')
  expect(ok).toBeEnabled()
  const filter = screen.getByLabelText('筛选当前目录')
  fireEvent.change(filter, { target: { value: 'missing' } })
  expect(ok).toBeDisabled()
  fireEvent.change(filter, { target: { value: 'DB' } })
  fireEvent.click(ok)
  expect(onChange).toHaveBeenCalledWith(file.path)
})

it('stops browsing on cancel or node change and keeps pool paths manual', async () => {
  list.mockImplementation(() => new Promise(() => {}))
  const props = { value: '/site', nodeId: 1, onChange: vi.fn() }
  const view = render(<DirectoryPicker {...props} />)
  await press('浏览')
  await press('取消')
  expect(list.mock.calls[0][2]?.aborted).toBe(true)
  await press('浏览')
  view.rerender(<DirectoryPicker {...props} nodeId={5} />)
  expect(list.mock.calls[1][2]?.aborted).toBe(true)
  expect(list).toHaveBeenCalledTimes(2)
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  view.rerender(<DirectoryPicker {...props} nodeId={undefined} />)
  expect(screen.queryByRole('button', { name: '浏览' })).not.toBeInTheDocument()
  expect(screen.getByDisplayValue('/site')).toBeInTheDocument()
  expect(props.onChange).not.toHaveBeenCalled()
})
