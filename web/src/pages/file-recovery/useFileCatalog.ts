import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { browseFiles } from '../../services/file-recovery'
import type { CatalogRow, FileQuery } from '../../types/file-recovery'
import { parentPath, selectionSummary, toggleSelection, type Selection } from './selection'

const noEvents = new Set<string>()
const loadCatalog = (query: FileQuery, signal: AbortSignal) =>
  query.recordId ? browseFiles(query, signal) : Promise.resolve(undefined)

export interface Destination {
  taskId: number
  recordId?: number
  keyword?: string
  path?: string
}

function locationQuery(destination?: Destination) {
  const path = destination?.path
  if (path)
    return {
      directory: parentPath(path),
      keyword: path.slice(path.lastIndexOf('/') + 1),
      exactName: true,
    }
  return { directory: '', keyword: destination?.keyword ?? '', exactName: false }
}

// 状态按恢复点隔离。路径和搜索词只保留在当前页面的内存中。
export function useFileCatalog(taskId: number, recordId: number, landing?: Destination) {
  const { t } = useTranslation()
  const [request, setQuery] = useState<FileQuery>({
    taskId,
    recordId,
    ...locationQuery(landing),
    openSingleRoot: !landing?.keyword && !landing?.path,
    kind: '',
    order: 'path',
    change: '',
    page: 1,
    pageSize: 20,
  })
  const [selected, setSelected] = useState<Selection>(() => new Map())
  const {
    result: page,
    loading,
    error,
    refresh,
  } = useLiveQuery(request, loadCatalog, noEvents, t('contents.loadFailed'))
  const query =
    request.openSingleRoot && page ? { ...request, directory: page.directory.path } : request
  const summary = useMemo(() => selectionSummary(selected), [selected])
  function change(filter: Partial<FileQuery>) {
    setQuery((prev) => ({
      ...prev,
      directory: page?.directory.path ?? prev.directory,
      openSingleRoot: false,
      exactName: filter.keyword === undefined && prev.exactName,
      page: 1,
      ...filter,
    }))
  }
  function directory(name: string) {
    change({ directory: name, keyword: '', kind: '' })
  }
  function locate(to: Destination) {
    change({
      ...locationQuery(to),
      kind: '',
      compareId: undefined,
      change: '',
      order: 'path',
    })
  }
  function select(rows: CatalogRow[], checked: boolean) {
    setSelected((prev) => toggleSelection(prev, rows, checked))
  }
  function clear() {
    setSelected(new Map())
  }
  return {
    query,
    page,
    loading,
    error,
    refresh,
    change,
    directory,
    locate,
    selected,
    summary,
    select,
    clear,
  }
}
