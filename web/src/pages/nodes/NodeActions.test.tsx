import { cleanup, render, screen, fireEvent, waitFor } from '@testing-library/react'
import { afterEach, it, vi, expect } from 'vitest'
import { RotateNodeTokenDialog } from './RotateNodeTokenDialog'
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
  const confirm = vi.fn()
  render(
    <NodeActions
      node={node}
      onRotate={confirm}
      onEdit={vi.fn()}
      onInstall={vi.fn()}
      onDeleted={vi.fn()}
    />,
  )
  fireEvent.click(screen.getByRole('button', { name: 'East 更多操作' }))
  fireEvent.click(await screen.findByText('轮换令牌'))
  expect(confirm).toHaveBeenCalledOnce()
  expect(rotateNodeToken).not.toHaveBeenCalled()
  expect(deleteNode).not.toHaveBeenCalled()
})
it('only exposes editing on the local master', async () => {
  render(
    <NodeActions
      node={{ ...node, isLocal: true }}
      onEdit={vi.fn()}
      onInstall={vi.fn()}
      onRotate={vi.fn()}
      onDeleted={vi.fn()}
    />,
  )
  fireEvent.click(screen.getByRole('button', { name: 'East 更多操作' }))
  expect(await screen.findByText('编辑')).toBeInTheDocument()
  expect(screen.queryByText('轮换令牌')).toBeNull()
  expect(screen.queryByText('删除')).toBeNull()
})

it('rotates with a grace period by default and keeps the new token private', async () => {
  vi.mocked(rotateNodeToken).mockResolvedValueOnce({
    newToken: 'synthetic-new',
    previousRevoked: false,
  })
  const close = vi.fn()
  render(<RotateNodeTokenDialog node={node} close={close} />)
  expect(screen.getByText(/24 小时/)).toBeInTheDocument()
  expect(rotateNodeToken).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '轮换令牌' }))
  expect(await screen.findByText('新令牌')).toBeInTheDocument()
  expect(rotateNodeToken).toHaveBeenCalledWith(7, false)
  expect(document.body.innerHTML).not.toContain('synthetic-new')
  fireEvent.click(screen.getByText('显示'))
  expect(screen.getByRole('textbox')).toHaveValue('synthetic-new')
  fireEvent.click(screen.getByText('已保存，关闭'))
  expect(close).toHaveBeenCalledOnce()
})

it.each([true, undefined])(
  'does not assume immediate revocation without confirmation (%s)',
  async (previousRevoked) => {
    vi.mocked(rotateNodeToken).mockResolvedValueOnce({ newToken: 'synthetic-new', previousRevoked })
    render(<RotateNodeTokenDialog node={node} close={vi.fn()} />)
    fireEvent.click(screen.getByRole('checkbox'))
    expect(rotateNodeToken).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: '立即轮换并撤销' }))
    expect(await screen.findByText('新令牌')).toBeInTheDocument()
    expect(rotateNodeToken).toHaveBeenCalledWith(7, true)
    expect(screen.getByText(previousRevoked ? /旧令牌已失效/ : /服务端未确认/)).toBeInTheDocument()
  },
)
