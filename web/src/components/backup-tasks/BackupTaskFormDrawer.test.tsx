import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { StorageTargetDetail } from '../../types/storage-targets'
import { BackupTaskFormDrawer } from './BackupTaskFormDrawer'

vi.mock('../storage-targets/StorageTargetFormDrawer', () => ({
  StorageTargetFormDrawer: ({
    visible,
    onSubmit,
  }: {
    visible: boolean
    onSubmit: () => Promise<void>
  }) => (visible ? <button onClick={onSubmit}>完成快速创建</button> : null),
}))
afterEach(cleanup)
function target(id: number): StorageTargetDetail {
  return {
    id,
    name: 'archive ' + id,
    enabled: true,
    description: '',
    type: 'local_disk',
    config: {},
    starred: false,
    lastTestStatus: 'unknown',
    updatedAt: '',
  }
}
function setup() {
  return {
    visible: true,
    initialValue: null,
    loading: false,
    storageTargets: [target(1)],
    onSubmit: vi.fn(async () => {}),
    onCancel: vi.fn(),
  }
}
async function fill() {
  fireEvent.change(await screen.findByPlaceholderText(/生产站点每日备份/), {
    target: { value: 'Site A' },
  })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(await screen.findByPlaceholderText(/源路径 1/), {
    target: { value: '/example/site' },
  })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
}
it('preserves the current step and draft when a second storage target is created', async () => {
  const props = {
    ...setup(),
    onCreateStorageTarget: vi.fn(async () => target(2)),
    onStorageTargetCreated: vi.fn(async () => {}),
  }
  const { rerender } = render(<BackupTaskFormDrawer {...props} />)
  await fill()
  fireEvent.click(screen.getByRole('button', { name: /快速新建/ }))
  fireEvent.click(screen.getByRole('button', { name: '完成快速创建' }))
  await waitFor(() => expect(props.onStorageTargetCreated).toHaveBeenCalledOnce())
  rerender(<BackupTaskFormDrawer {...props} storageTargets={[target(1), target(2)]} />)
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({
      name: 'Site A',
      sourcePaths: ['/example/site'],
      storageTargetIds: [1, 2],
    }),
    undefined,
  )
})

it('defaults to an enabled favorite and refuses an all-disabled target list', async () => {
  const props = setup()
  const disabled = { ...target(1), enabled: false, starred: true }
  const favorite = { ...target(3), starred: true }
  const first = render(
    <BackupTaskFormDrawer {...props} storageTargets={[disabled, target(2), favorite]} />,
  )
  await fill()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ storageTargetId: 3, storageTargetIds: [3] }),
    undefined,
  )
  first.unmount()
  render(<BackupTaskFormDrawer {...props} storageTargets={[disabled]} />)
  await fill()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(screen.getByText('请选择至少一个存储目标')).toBeInTheDocument()
  expect(props.onSubmit).toHaveBeenCalledOnce()
})
