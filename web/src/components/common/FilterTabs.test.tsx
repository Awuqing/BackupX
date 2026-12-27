import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import '../../i18n'
import { FilterTabs } from './FilterTabs'

afterEach(cleanup)

const props = {
  label: '任务状态',
  value: '',
  options: [
    { label: '全部', value: '', count: 5 },
    { label: '失败', value: 'failed', count: 5 },
    { label: '执行中', value: 'running', count: 0 },
    { label: '启用', value: 'enabled', count: 5, collapseIfAll: true },
    { label: '暂停', value: 'paused', count: 0 },
    { label: '等待统计', value: 'pending' },
  ],
}

it('keeps meaningful and unknown counts and lets users reveal and pin an empty filter', () => {
  const change = vi.fn()
  const { rerender } = render(<FilterTabs {...props} compactCounts wrap onChange={change} />)
  expect(screen.getByRole('button', { name: /失败/ })).toBeVisible()
  expect(screen.getByText('等待统计')).toBeVisible()
  expect(screen.queryByText('启用')).toBeNull()
  expect(screen.queryByText('执行中')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '更多状态' }))
  const less = screen.getByRole('button', { name: '收起状态' })
  expect(less).toHaveAttribute('aria-expanded', 'true')
  fireEvent.click(screen.getByText('执行中'))
  expect(change).toHaveBeenCalledWith('running')
  rerender(<FilterTabs {...props} compactCounts wrap value="running" onChange={change} />)
  fireEvent.click(less)
  expect(screen.getByText('执行中')).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByText('全部')).toBeVisible()
  expect(screen.queryByText('暂停')).toBeNull()
})

it('leaves ordinary tab groups intact', () => {
  render(<FilterTabs {...props} onChange={vi.fn()} />)
  expect(screen.getAllByRole('button')).toHaveLength(props.options.length)
  expect(screen.getByText('暂停')).toBeVisible()
})
