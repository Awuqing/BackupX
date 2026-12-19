import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { UserRole } from '../../services/users'
import { changeRecordFilter, positiveId, recordPageSizes } from '../backup-records/record-filters'

type Entry = { id: number; role: UserRole }
type Options<T extends Entry> = {
  idField: 'userId' | 'keyId'
  values: (entry: T) => string[]
  views: Record<string, (entry: T) => boolean>
}
export function useAccessFilters<T extends Entry>(
  items: T[],
  { idField, values, views }: Options<T>,
) {
  const [params, setParams] = useSearchParams()
  // 联系方式、密钥搜索词只保留在本页内存，不写入地址栏或浏览器历史。
  const [search, setSearch] = useState('')
  const keyword = search.trim().toLowerCase()
  const id = positiveId(params.get(idField))
  const role = ['admin', 'operator', 'viewer'].find((value) => value === params.get('role'))
  const options = Object.keys(views)
  const view = options.find((value) => value === params.get('view'))
  const filtered = items.filter(
    (item) =>
      (!id || id === item.id) &&
      (!role || role === item.role) &&
      (!view || views[view](item)) &&
      (!keyword ||
        [...values(item), '#' + item.id].some((value) => value?.toLowerCase().includes(keyword))),
  )
  const size = Number(params.get('pageSize'))
  const pageSize = recordPageSizes.includes(size) ? size : 10
  const page = Math.min(
    positiveId(params.get('page')) ?? 1,
    Math.max(1, Math.ceil(filtered.length / pageSize)),
  )
  function change(values: Record<string, string | number | undefined>) {
    setParams(changeRecordFilter(params, values), { replace: true })
  }
  function select(next?: string, nextRole?: UserRole) {
    setSearch('')
    change({ view: next, role: nextRole, [idField]: undefined })
  }
  const active = Boolean(search || role || view || id)
  return {
    filter: {
      search,
      id,
      role,
      view,
      options,
      active,
      change,
      onSearch: (value: string) => {
        setSearch(value)
        if (params.has('page')) change({ page: 1 })
      },
      reset: () => select(),
    },
    select,
    isSelected: (choice: string, group?: UserRole) =>
      !search && !id && view === choice && role === group,
    pageItems: filtered.slice((page - 1) * pageSize, page * pageSize),
    pagination: { result: { page, pageSize, total: filtered.length }, change },
  }
}
