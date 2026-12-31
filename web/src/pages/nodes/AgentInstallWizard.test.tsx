import { Message } from '@arco-design/web-react'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, vi, expect, it } from 'vitest'
import '../../i18n'
import { AgentInstallWizard } from './AgentInstallWizard'
import { batchCreateNodes, createInstallToken } from '../../services/nodes'

vi.mock('../../services/nodes', () => ({ batchCreateNodes: vi.fn(), createInstallToken: vi.fn() }))

const props = { visible: true, masterVersion: 'v2.6.0', onClose: vi.fn(), onSuccess: vi.fn() }
const link = {
  installToken: 'synthetic-token',
  expiresAt: '2099-01-01T00:00:00Z',
  composeUrl: '',
  url: 'https://master.invalid/api/install/synthetic-token',
  scriptBase64: 'synthetic-script',
}

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('retries in place using existing IDs and preserves the active batch filter', async () => {
  const nodes = [
    { name: 'west', id: 21 },
    { name: 'north', id: 22 },
    { name: 'east', id: 23 },
  ]
  vi.mocked(batchCreateNodes).mockResolvedValueOnce(nodes)
  vi.mocked(createInstallToken)
    .mockResolvedValueOnce(link)
    .mockRejectedValueOnce(new Error('busy'))
    .mockRejectedValueOnce(new Error('later'))
    .mockResolvedValueOnce(link)
  render(<AgentInstallWizard {...props} />)
  fireEvent.click(screen.getByText('批量创建'))
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'west\nnorth\neast' } })
  fireEvent.click(screen.getByText('下一步'))
  fireEvent.click(screen.getByText('生成安装命令'))
  fireEvent.click(await screen.findByText('仅看异常（2）'))
  fireEvent.click(within(screen.getByRole('group', { name: '#22 · north' })).getByText('重试'))
  await waitFor(() => expect(screen.queryByText('#22 · north')).toBeNull())
  expect(screen.getByText('#23 · east')).toBeInTheDocument()
  expect(screen.queryByText('#21 · west')).toBeNull()
  expect(createInstallToken).toHaveBeenLastCalledWith(
    22,
    expect.objectContaining({ includeEmbedded: false }),
  )
  expect(batchCreateNodes).toHaveBeenCalledOnce()
  expect(props.onSuccess).toHaveBeenCalledOnce()
  expect(document.body.innerHTML).not.toContain('synthetic-token')
})

it('restores the full single-node view when retrying a failed explicit fallback', async () => {
  vi.mocked(createInstallToken)
    .mockRejectedValueOnce(new Error('later'))
    .mockResolvedValueOnce(link)
  render(<AgentInstallWizard {...props} fixedNode={{ id: 11, name: 'dev' }} />)
  fireEvent.click(screen.getByText('同时生成嵌入式备用命令'))
  fireEvent.click(screen.getByRole('button', { name: '生成安装命令' }))
  fireEvent.click(await screen.findByText('重试'))
  expect(await screen.findByText('嵌入式备用命令')).toBeInTheDocument()
  expect(createInstallToken).toHaveBeenLastCalledWith(
    11,
    expect.objectContaining({ includeEmbedded: true }),
  )
  expect(batchCreateNodes).not.toHaveBeenCalled()
  expect(document.body.innerHTML).not.toContain('synthetic-script')
})

it('validates names before creating nodes and counts Unicode characters', () => {
  render(<AgentInstallWizard {...props} />)
  fireEvent.click(screen.getByText('批量创建'))
  const input = screen.getByLabelText('节点名称（每行一个）')
  const next = screen.getByRole('button', { name: '下一步' })
  fireEvent.change(input, { target: { value: ' west \n\nwest' } })
  expect(within(screen.getByRole('dialog')).getByRole('alert')).toHaveTextContent(
    '批次内重复节点名',
  )
  expect(next).toBeDisabled()
  fireEvent.change(input, { target: { value: 'east\n' + '中'.repeat(129) } })
  expect(within(screen.getByRole('dialog')).getByRole('alert')).toHaveTextContent('第 2 个节点')
  fireEvent.change(input, { target: { value: 'east\n' + '中'.repeat(128) } })
  expect(next).toBeEnabled()
  expect(batchCreateNodes).not.toHaveBeenCalled()
})

it('does not create nodes until a source build has a valid release tag', async () => {
  render(<AgentInstallWizard {...props} masterVersion="v2.6.0-714-gcb12e90" />)
  fireEvent.change(screen.getByRole('textbox'), { target: { value: 'deploy-test' } })
  fireEvent.click(screen.getByText('下一步'))
  const field = screen.getByRole('textbox')
  expect(field).toHaveValue('')
  fireEvent.change(field, { target: { value: 'v2.6.0/invalid' } })
  fireEvent.click(screen.getByText('生成安装命令'))
  expect(batchCreateNodes).not.toHaveBeenCalled()
})

it('keeps Docker preview and issuance independent of hidden binary options', async () => {
  vi.mocked(createInstallToken).mockResolvedValueOnce(link)
  render(<AgentInstallWizard {...props} fixedNode={{ id: 11, name: 'dev' }} />)
  expect(screen.getByText('二进制下载源')).toBeInTheDocument()
  fireEvent.click(screen.getByText('Docker'))
  expect(screen.queryByText('二进制下载源')).toBeNull()
  expect(screen.queryByText('架构')).toBeNull()
  const input = screen.getByLabelText('镜像标签')
  fireEvent.change(input, { target: { value: '' } })
  expect(input).toHaveValue('')
  fireEvent.change(input, { target: { value: ' v2.6.0-rc.2 ' } })
  fireEvent.click(screen.getByRole('button', { name: '生成安装命令' }))
  await waitFor(() =>
    expect(createInstallToken).toHaveBeenCalledWith(
      11,
      expect.objectContaining({
        mode: 'docker',
        arch: 'auto',
        downloadSrc: 'github',
        agentVersion: 'v2.6.0-rc.2',
        includeEmbedded: false,
      }),
    ),
  )
})

it('shows an error message when regenerating an expired single-node install command fails', async () => {
  const errorSpy = vi.spyOn(Message, 'error').mockImplementation(() => () => {})
  vi.mocked(createInstallToken)
    .mockResolvedValueOnce({ ...link, expiresAt: '2000-01-01T00:00:00Z' })
    .mockRejectedValueOnce(new Error('token service unavailable'))
  render(<AgentInstallWizard {...props} fixedNode={{ id: 11, name: 'dev' }} />)
  fireEvent.click(screen.getByRole('button', { name: '生成安装命令' }))
  fireEvent.click(await screen.findByRole('button', { name: '重新生成链接' }))
  await waitFor(() => expect(createInstallToken).toHaveBeenCalledTimes(2))
  await waitFor(() => expect(errorSpy).toHaveBeenCalledWith('token service unavailable'))
  expect(await screen.findByRole('button', { name: '重新生成链接' })).toBeInTheDocument()
  errorSpy.mockRestore()
})
