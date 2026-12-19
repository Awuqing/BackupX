import '../../i18n'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { UserEditor } from './UserEditor'

afterEach(cleanup)

it('checks trimmed names and UTF-8 bytes without trimming or silently truncating a password', async () => {
  const submit = vi.fn()
  render(
    <UserEditor self={false} protectedAdmin={false} user={null} submit={submit} close={() => {}} />,
  )
  const fill = (name: string, value: string) =>
    fireEvent.change(screen.getByLabelText(name), { target: { value } })
  const save = () => fireEvent.click(screen.getByRole('button', { name: '保存' }))
  fill('用户名', '  短名  ')
  fill('显示名称', '  备份值班  ')
  fill('初始密码', '字'.repeat(25))
  save()
  expect(screen.getByRole('alert')).toHaveTextContent('3 至 64')
  fill('用户名', '  team-demo  ')
  save()
  expect(screen.getByRole('alert')).toHaveTextContent('72 字节')
  expect(submit).not.toHaveBeenCalled()
  fill('初始密码', '  口令 abc  ')
  save()
  await waitFor(() =>
    expect(submit).toHaveBeenCalledWith(
      expect.objectContaining({
        username: 'team-demo',
        displayName: '备份值班',
        password: '  口令 abc  ',
      }),
    ),
  )
})
