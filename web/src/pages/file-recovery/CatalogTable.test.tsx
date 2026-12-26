import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { entry } from '../../test/recovery'
import { CatalogTable } from './CatalogTable'

afterEach(cleanup)
function table(selectable = true) {
  const rows = [
    entry('site', { isDir: true }),
    entry('site/a'),
    entry('gone', { change: 'removed' }),
    entry('b', { change: 'modified', previous: entry('b', { size: 6, mode: 384 }) }),
  ]
  const props = {
    rows,
    directory: '',
    selected: new Map([['site', rows[0]]]),
    partial: new Set<string>(),
    selectable,
    disabled: false,
    onSelect: vi.fn(),
    onDirectory: vi.fn(),
    onPrevious: vi.fn(),
    onHistory: vi.fn(),
  }
  render(<CatalogTable {...props} />)
  return props
}
it('prevents selecting removed files, explains inherited selections and opens history', () => {
  const props = table()
  expect(screen.getByRole('checkbox', { name: '选择 site/a' })).toBeDisabled()
  expect(screen.queryByRole('checkbox', { name: '选择 gone' })).toBeNull()
  expect(screen.getByText('权限 600 → 644')).toBeVisible()
  expect(screen.getByText('6 B')).toBeVisible()
  fireEvent.click(screen.getByRole('checkbox', { name: '全选本页' }))
  expect(props.onSelect).toHaveBeenCalledWith([props.rows[0], props.rows[3]], true)
  fireEvent.click(screen.getByText('查看对照版'))
  expect(props.onPrevious).toHaveBeenCalledWith('gone')
  fireEvent.click(screen.getByRole('button', { name: 'site' }))
  expect(props.onDirectory).toHaveBeenCalledWith('site')
  fireEvent.click(screen.getByRole('button', { name: '查看 site/a 的历史' }))
  expect(props.onHistory).toHaveBeenCalledWith('site/a')
})
it('hides all mutation controls for viewers', () => {
  table(false)
  expect(screen.queryByRole('checkbox')).toBeNull()
})
