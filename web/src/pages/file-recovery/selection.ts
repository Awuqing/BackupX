import type { CatalogEntry, CatalogRow } from '../../types/file-recovery'

export type Selection = ReadonlyMap<string, CatalogEntry>

export function parentPath(path: string) {
  return path.slice(0, Math.max(0, path.lastIndexOf('/')))
}

export function selectedParent(selected: Selection, path: string) {
  for (let name = parentPath(path); name; name = parentPath(name)) {
    if (selected.get(name)?.isDir) return name
  }
}

// 以完整相对路径、目录边界判断覆盖关系。跨页勾选父目录时收起后代，避免重复统计。
export function toggleSelection(
  selected: Selection,
  entries: CatalogRow[],
  checked: boolean,
): Selection {
  const next = new Map(selected)
  for (const entry of entries) {
    if (entry.change === 'removed') continue
    if (checked) next.set(entry.path, entry)
    else next.delete(entry.path)
  }
  if (checked) for (const path of next.keys()) if (selectedParent(next, path)) next.delete(path)
  return next
}

export function selectionSummary(selected: Selection) {
  const partial = new Set<string>()
  let size = 0
  let files = 0
  for (const item of selected.values()) {
    size += item.size
    files += item.files
    for (let path = parentPath(item.path); path; path = parentPath(path)) partial.add(path)
  }
  return { files, size, partial }
}
