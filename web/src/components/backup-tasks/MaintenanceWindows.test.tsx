import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { setApplicationLanguage } from '../../i18n'
import { MaintenanceWindows } from './MaintenanceWindows'

afterEach(async () => {
  cleanup()
  await setApplicationLanguage('zh-CN')
})

const button = (name: string) => screen.getByRole('button', { name })
const click = (name: string) => fireEvent.click(button(name))
const set = (name: string, value: string) =>
  fireEvent.change(screen.getByLabelText(name), { target: { value } })

it('applies multiple windows together only after all times and days are valid', () => {
  const change = vi.fn()
  render(<MaintenanceWindows value="" onChange={change} />)
  click('选择时段')
  click('周末')
  expect(screen.getByText('周六、周日')).toBeVisible()
  expect(screen.getByText(/周日凌晨不开放/)).toBeVisible()
  click('添加时段')
  expect(button('应用时段')).toBeDisabled()
  click('周一至周五')
  set('开始时间', '12:00')
  set('结束时间', '12:00')
  expect(screen.getByRole('alert')).toHaveTextContent('起止时间不能相同')
  click('时段 1')
  expect(screen.getByRole('alert')).toHaveTextContent('请先修正时段 2')
  click('时段 2')
  set('结束时间', '12:45')
  expect(change).not.toHaveBeenCalled()
  click('应用时段')
  expect(change).toHaveBeenCalledWith(
    'days=sat|sun,time=22:00-06:00;days=mon|tue|wed|thu|fri,time=12:00-12:45',
  )
})

it('keeps all original input on cancel and requires explicit replacement for unknown syntax', () => {
  const change = vi.fn()
  const raw = 'time=09:00-10:00;legacy'
  render(<MaintenanceWindows value={raw} onChange={change} />)
  click('编辑时段')
  expect(screen.getByText(raw)).toBeInTheDocument()
  click('周末')
  click('取消')
  expect(change).not.toHaveBeenCalled()
  expect(screen.getByLabelText('允许执行的时段')).toHaveValue(raw)
  click('编辑时段')
  click('替换原文')
  expect(change).toHaveBeenCalledWith('time=22:00-06:00')
})

it('never converts empty days into all days and can remove a single range', async () => {
  await setApplicationLanguage('en-US')
  const change = vi.fn()
  render(<MaintenanceWindows value="days=0,time=2:30-3:30;time=12:00-15:00" onChange={change} />)
  click('Edit times')
  expect(screen.getByLabelText('Start time')).toHaveValue('02:30')
  click('Sun')
  expect(button('Apply')).toBeDisabled()
  click('Remove')
  click('Apply')
  expect(change).toHaveBeenCalledWith('time=12:00-15:00')
})

it('checks the normalized expression length before applying legacy shorthand', () => {
  const change = vi.fn()
  const value = Array(18).fill('days=1|2|3,time=0:0-1:0').join(';')
  expect(value.length).toBeLessThan(500)
  render(<MaintenanceWindows value={value} onChange={change} />)
  click('编辑时段')
  expect(screen.getByRole('alert')).toHaveTextContent('超过 500 个字符')
  expect(button('应用时段')).toBeDisabled()
})
