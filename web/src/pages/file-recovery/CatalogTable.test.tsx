import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { entry } from '../../test/recovery'
import { CatalogTable } from './CatalogTable'

afterEach(cleanup)
function table(selectable = true, precise = false, link = false) {
  const rows = [
    entry('site', { isDir: true }),
    entry(
      'site/a',
      link
        ? { linkTarget: 'v2', previous: entry('site/a', { linkTarget: 'v1' }), change: 'modified' }
        : {},
    ),
    entry('gone', { change: 'removed' }),
    precise
      ? entry('b', {
          change: 'modified',
          size: 10720,
          modifiedAt: '2026-10-12T06:07:00.123456789Z',
          previous: entry('b', { size: 10719, modifiedAt: '2026-10-12T06:07:00.123456780Z' }),
        })
      : entry('b', { change: 'modified', previous: entry('b', { size: 6, mode: 384 }) }),
  ]
  const props = {
    rows,
    directory: '',
    compareId: 72,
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
  expect(screen.getByText('仅见于 #72')).toBeVisible()
  fireEvent.click(screen.getByText('查看 #72'))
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

it('reveals bytes and fractional seconds when formatted values would look identical', () => {
  table(true, true)
  expect(screen.getByText((10719).toLocaleString() + ' B')).toBeVisible()
  expect(screen.getByText((10720).toLocaleString() + ' B')).toBeVisible()
  expect(screen.getByText('2026-10-12 06:07:00.123456789')).toBeVisible()
  expect(screen.getByText('2026-10-12 06:07:00.123456780')).toBeVisible()
})

it('shows both link destinations without treating a link as a folder', () => {
  table(true, false, true)
  expect(screen.getByText('v2')).toBeVisible()
  expect(screen.getByText('v1').closest('s')).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'a' })).toBeNull()
})
