import { cleanup, fireEvent, render, screen, within, waitFor } from '@testing-library/react'
import { Message } from '@arco-design/web-react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../../i18n'
import { fetchScriptPreview } from '../../../services/nodes'
import { Step3CommandPreview } from './Step3CommandPreview'

vi.mock('../../../services/nodes', () => ({ fetchScriptPreview: vi.fn() }))
const token = {
  installToken: 'synthetic-link',
  url: 'https://master.invalid/api/install/synthetic-link',
  expiresAt: '2099-01-01T00:00:00Z',
  composeUrl: '',
}
const props = {
  nodeId: 9,
  nodeName: 'prod-a',
  token,
  previewParams: { mode: 'systemd', arch: 'auto', agentVersion: 'v2.6.0', downloadSrc: 'github' },
  onRegenerate: vi.fn(),
}
afterEach(() => {
  cleanup()
  Reflect.deleteProperty(navigator, 'clipboard')
  vi.restoreAllMocks()
  vi.clearAllMocks()
})

it('copies on demand without putting the one-time link or embedded token in the DOM', async () => {
  const writeText = vi
    .fn()
    .mockResolvedValueOnce(undefined)
    .mockRejectedValueOnce(new Error('blocked'))
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  const copied = vi.spyOn(Message, 'success')
  const manual = vi.spyOn(Message, 'info')
  render(<Step3CommandPreview {...props} token={{ ...token, scriptBase64: 'example-secret' }} />)
  const primary = within(screen.getByRole('group', { name: '直接安装' }))
  expect(document.body.innerHTML).not.toContain('synthetic-link')
  expect(document.body.innerHTML).not.toContain('example-secret')
  fireEvent.click(primary.getByText('复制'))
  await waitFor(() => expect(copied).toHaveBeenCalledOnce())
  expect(writeText).toHaveBeenCalledWith(expect.stringContaining(token.url))
  fireEvent.click(primary.getByText('复制'))
  await waitFor(() => expect(manual).toHaveBeenCalledOnce())
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
  fireEvent.click(primary.getByText('显示'))
  expect((primary.getByRole('textbox') as HTMLTextAreaElement).value).toContain(token.url)
  expect(document.body.innerHTML).not.toContain('example-secret')
  fireEvent.click(primary.getByText('隐藏'))
  expect(document.body.innerHTML).not.toContain('synthetic-link')
})

it('offers regeneration for a malformed expiration and previews only on request', async () => {
  vi.mocked(fetchScriptPreview).mockResolvedValueOnce('# <AGENT_TOKEN>')
  render(<Step3CommandPreview {...props} token={{ ...token, expiresAt: 'not-a-date' }} />)
  expect(screen.queryByText('复制')).not.toBeInTheDocument()
  expect(fetchScriptPreview).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText(/预览安装脚本/))
  expect(await screen.findByText('# <AGENT_TOKEN>')).toBeInTheDocument()
  expect(fetchScriptPreview).toHaveBeenCalledWith(9, props.previewParams)
  fireEvent.click(screen.getByText('重新生成链接'))
  expect(props.onRegenerate).toHaveBeenCalledOnce()
})
