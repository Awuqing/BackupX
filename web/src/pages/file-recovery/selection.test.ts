import { expect, it } from 'vitest'
import type { CatalogRow } from '../../types/file-recovery'
import { parentPath, selectedParent, selectionSummary, toggleSelection } from './selection'

const doc: CatalogRow = { path: 'site/文档/a.txt', size: 12, files: 1, isDir: false, mode: 420 }
const dir: CatalogRow = { path: 'site/文档', size: 25, files: 2, isDir: true, mode: 493 }
const sibling = { ...doc, path: 'site/文档副本' }
it('counts an ancestor once even if children were selected on earlier pages', () => {
  let selected = toggleSelection(new Map(), [doc, sibling], true)
  expect(selectionSummary(selected).partial).toEqual(new Set(['site', 'site/文档']))
  selected = toggleSelection(selected, [dir], true)
  expect([...selected.keys()]).toEqual([sibling.path, dir.path])
  expect(selectedParent(selected, doc.path)).toBe(dir.path)
  expect(selectedParent(selected, sibling.path)).toBeUndefined()
  expect(selectionSummary(selected)).toEqual({ size: 37, files: 3, partial: new Set(['site']) })
  selected = toggleSelection(selected, [doc], true)
  expect([...selected.keys()]).toEqual([sibling.path, dir.path])
  selected = toggleSelection(selected, [dir], false)
  expect([...selected.keys()]).toEqual([sibling.path])
})
it('ignores deleted entries, preserves spaces and keeps unrelated pages selected', () => {
  const name = { ...doc, path: 'site/ a ' }
  const selected = toggleSelection(new Map(), [name, { ...doc, change: 'removed' }], true)
  expect([...selected.keys()]).toEqual(['site/ a '])
  expect(parentPath(name.path)).toBe('site')
  expect(parentPath('root')).toBe('')
  expect(toggleSelection(selected, [doc], false)).toEqual(selected)
})
