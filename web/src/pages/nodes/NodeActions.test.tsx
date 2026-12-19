import { cleanup, render, screen, fireEvent, waitFor } from '@testing-library/react'
import { afterEach, it, vi, expect } from 'vitest'
import { Modal } from '@arco-design/web-react'
import '../../i18n'
import type { NodeSummary } from '../../types/nodes'
import { updateNode, rotateNodeToken, deleteNode } from '../../services/nodes'
import { EditNodeModal, NodeActions } from './NodeActions'

vi.mock('../../services/nodes', () => ({
  updateNode: vi.fn(),
  rotateNodeToken: vi.fn(),
  deleteNode: vi.fn(),
}))
const node = {
  id: 7,
  name: 'East',
  labels: 'edge',
  maxConcurrent: 2,
  bandwidthLimit: '10M',
} as NodeSummary
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

it('validates node edits and keeps unsaved fields on failure', async () => {
  vi.mocked(updateNode).mockRejectedValueOnce(new Error('名称已存在'))
  const onSaved = vi.fn()
  render(<EditNodeModal node={node} onCancel={vi.fn()} onSaved={onSaved} />)
  const input = await screen.findByLabelText('节点名称')
  fireEvent.change(input, { target: { value: '  ' } })
  fireEvent.click(screen.getByRole('button', { name: '保存' }))
  expect(screen.getByRole('alert')).toHaveTextContent('请输入节点名称')
  expect(updateNode).not.toHaveBeenCalled()
  fireEvent.change(input, { target: { value: ' East 02 ' } })
  fireEvent.click(screen.getByRole('button', { name: '保存' }))
  await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('名称已存在'))
  expect(onSaved).not.toHaveBeenCalled()
  expect(updateNode).toHaveBeenCalledWith(7, {
    name: 'East 02',
    labels: 'edge',
    maxConcurrent: 2,
    bandwidthLimit: '10M',
  })
  expect(input).toHaveValue(' East 02 ')
})
it('asks for confirmation before rotating a token', async () => {
  const confirm = vi
    .spyOn(Modal, 'confirm')
    .mockImplementation(() => ({}) as ReturnType<typeof Modal.confirm>)
  render(<NodeActions node={node} onEdit={vi.fn()} onInstall={vi.fn()} onDeleted={vi.fn()} />)
  fireEvent.click(screen.getByRole('button', { name: 'East 更多操作' }))
  fireEvent.click(await screen.findByText('轮换令牌'))
  expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ title: '轮换 East 的令牌' }))
  expect(rotateNodeToken).not.toHaveBeenCalled()
  expect(deleteNode).not.toHaveBeenCalled()
})
it('only exposes editing on the local master', async () => {
  render(
    <NodeActions
      node={{ ...node, isLocal: true }}
      onEdit={vi.fn()}
      onInstall={vi.fn()}
      onDeleted={vi.fn()}
    />,
  )
  fireEvent.click(screen.getByRole('button', { name: 'East 更多操作' }))
  expect(await screen.findByText('编辑')).toBeInTheDocument()
  expect(screen.queryByText('轮换令牌')).toBeNull()
  expect(screen.queryByText('删除')).toBeNull()
})
