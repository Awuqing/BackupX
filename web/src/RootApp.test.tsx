import { Empty } from '@arco-design/web-react'
import { act, cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { RootApp } from './RootApp'
import { setApplicationLanguage } from './i18n'

vi.mock('./router', () => ({ RouterView: () => <Empty /> }))

afterEach(async () => {
  cleanup()
  await setApplicationLanguage('zh-CN')
})

it('updates built-in Arco messages when the app language changes', async () => {
  render(<RootApp />)
  expect(await screen.findByText('暂无数据')).toBeVisible()
  await act(() => setApplicationLanguage('en-US'))
  expect(screen.getByText('No data')).toBeVisible()
  expect(screen.queryByText('暂无数据')).toBeNull()
})
