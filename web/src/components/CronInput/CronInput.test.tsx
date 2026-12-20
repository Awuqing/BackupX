import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { CronInput } from './CronInput'
import { setApplicationLanguage } from '../../i18n'

afterEach(async () => {
  cleanup()
  await setApplicationLanguage('zh-CN')
})

it('describes supported weekly schedules but leaves uneven steps to the server preview', async () => {
  await setApplicationLanguage('en-US')
  const { rerender } = render(<CronInput value="37 9 * * 1,5" />)
  expect(screen.getByText('Runs on Mon, Fri at 09:37')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Daily 02:00' })).toBeEnabled()
  expect(screen.getByRole('textbox', { name: 'Backup Cron' })).toHaveValue('37 9 * * 1,5')
  rerender(<CronInput value="*/7 * * * *" />)
  expect(screen.queryByText(/^Runs/)).toBeNull()
})

it('does not display a daily schedule when the task is manual', () => {
  const change = vi.fn()
  const { rerender } = render(<CronInput value="" onChange={change} />)
  expect(screen.getByRole('textbox', { name: '备份 Cron' })).toHaveValue('')
  expect(screen.getByRole('button', { name: '仅手动执行' })).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByRole('button', { name: '每天 02:00' }))
  expect(change).toHaveBeenCalledWith('0 2 * * *')
  rerender(<CronInput value="0 2 * * *" onChange={change} />)
  fireEvent.click(screen.getByRole('button', { name: '仅手动执行' }))
  expect(change).toHaveBeenLastCalledWith('')
})

it('avoids misleading daily descriptions and omits manual mode for verification', () => {
  render(<CronInput value="0 2 * 12 *" allowManual={false} />)
  expect(screen.queryByText('每天 02:00 执行')).toBeNull()
  expect(screen.queryByText('仅手动执行')).toBeNull()
  expect(screen.getByLabelText('验证 Cron')).toHaveValue('0 2 * 12 *')
})

it('edits the existing schedule at minute precision and only emits on apply', () => {
  const change = vi.fn()
  render(<CronInput value="37 9 * * 1,5" onChange={change} />)
  fireEvent.click(screen.getByRole('button', { name: '自定义' }))
  expect(screen.getByRole('button', { name: '每周' })).toHaveAttribute('aria-pressed', 'true')
  fireEvent.click(screen.getByRole('button', { name: '周一' }))
  fireEvent.click(screen.getByRole('button', { name: '周五' }))
  expect(screen.getByRole('status')).toHaveTextContent('37 9 * * 5')
  expect(change).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '应用计划' }))
  expect(change).toHaveBeenCalledExactlyOnceWith('37 9 * * 5')
})

it('preserves an advanced expression when the draft is cancelled', () => {
  const change = vi.fn()
  render(<CronInput value="0 8 * * 1-5" onChange={change} />)
  fireEvent.click(screen.getByRole('button', { name: '自定义' }))
  expect(screen.getByRole('button', { name: '替换原计划' })).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: '间隔' }))
  fireEvent.click(screen.getByRole('button', { name: '取消' }))
  expect(screen.getByRole('textbox', { name: '备份 Cron' })).toHaveValue('0 8 * * 1-5')
  expect(change).not.toHaveBeenCalled()
})
