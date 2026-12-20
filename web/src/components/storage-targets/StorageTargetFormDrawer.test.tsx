import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { StorageTargetFormDrawer } from './StorageTargetFormDrawer'
import type { StorageTargetDetail, StorageTester } from '../../types/storage-targets'

vi.mock('../../services/rclone', () => ({ listRcloneBackends: async () => [] }))
afterEach(cleanup)

function open(initialValue: StorageTargetDetail | null = null) {
  const props = {
    visible: true,
    loading: false,
    initialValue,
    onCancel: vi.fn(),
    onSubmit: vi.fn(),
    onTest: vi.fn<StorageTester>(async () => ({ success: true, message: '已完成测试' })),
    onGoogleDriveAuth: vi.fn(),
  }
  render(<StorageTargetFormDrawer {...props} />)
  return props
}

it('shows a single set of form controls and keeps validation close to the save action', async () => {
  const props = open()
  fireEvent.click(await screen.findByRole('button', { name: '保存' }))
  expect(await screen.findByText('请输入存储目标名称')).toBeVisible()
  expect(props.onSubmit).not.toHaveBeenCalled()
  expect(screen.getAllByRole('button', { name: '取消' })).toHaveLength(1)
})

it('identifies a saved connection test and keeps fractional quota values', async () => {
  const initial = {
    id: 3,
    name: 'Archive',
    type: 'local_disk',
    config: { basePath: '/example' },
    enabled: true,
    starred: true,
    description: '',
    lastTestStatus: 'unknown',
    updatedAt: '2026-12-15T00:00:00.123456789Z',
    quotaBytes: 2 ** 29,
  } satisfies StorageTargetDetail
  const props = open(initial)
  fireEvent.click(await screen.findByRole('button', { name: '测试已保存配置' }))
  expect(await screen.findByText('已完成测试')).toBeVisible()
  expect(props.onTest).toHaveBeenCalledWith(
    expect.objectContaining({ quotaBytes: 2 ** 29 }),
    expect.objectContaining({ targetId: 3, saved: true }),
  )
  fireEvent.change(screen.getByLabelText('基础目录'), { target: { value: '/new' } })
  expect(screen.queryByText('已完成测试')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '测试当前修改' }))
  expect(await screen.findByText('已完成测试')).toBeVisible()
  expect(props.onTest).toHaveBeenLastCalledWith(
    expect.objectContaining({ config: { basePath: '/new' }, expectedUpdatedAt: initial.updatedAt }),
    expect.objectContaining({ targetId: 3, saved: false }),
  )
  fireEvent.click(screen.getByRole('button', { name: '保存' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ expectedUpdatedAt: initial.updatedAt, config: { basePath: '/new' } }),
    3,
  )
})

it('aborts a stale test and ignores a late response after changing the path', async () => {
  const props = open()
  let complete!: (value: { success: boolean; message: string }) => void
  props.onTest.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        complete = resolve
      }),
  )
  fireEvent.change(await screen.findByLabelText('名称'), { target: { value: 'local' } })
  const path = screen.getByLabelText('基础目录')
  fireEvent.change(path, { target: { value: '/first' } })
  fireEvent.click(screen.getByRole('button', { name: '测试连接' }))
  const options = props.onTest.mock.calls[0][1]
  expect(options.signal.aborted).toBe(false)
  fireEvent.change(path, { target: { value: '/second' } })
  expect(options.signal.aborted).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: '测试连接' }))
  await screen.findByText('已完成测试')
  await act(async () => complete({ success: true, message: '旧结果' }))
  expect(screen.queryByText('旧结果')).toBeNull()
  expect(screen.getByText('已完成测试')).toBeVisible()
})
