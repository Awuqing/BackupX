import { Pagination, Select } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { FilePage } from '../../types/file-recovery'
import { recordPageSizes } from '../backup-records/record-filters'

interface Props {
  page: FilePage
  onChange: (page: number, pageSize: number) => void
}

export function CatalogPagination({ page, onChange }: Props) {
  const { t, i18n } = useTranslation()
  const { total, pageSize, page: current } = page
  if (total <= recordPageSizes[0]) return null
  const first = (current - 1) * pageSize + 1
  const format = (n: number) => n.toLocaleString(i18n.language)
  const range = {
    first: format(first),
    last: format(Math.min(current * pageSize, total)),
    total: format(total),
  }
  return (
    <nav className="bx-catalog-pages" aria-label={t('recovery.pages')}>
      <span className="bx-muted" aria-live="polite">
        <span className="bx-catalog-range">{t('recovery.range', range)}</span>
        <span className="bx-catalog-compact" aria-hidden="true">
          {range.first}–{range.last} / {range.total}
        </span>
      </span>
      <div className="bx-catalog-page-size">
        <Select
          value={pageSize}
          aria-label={t('records.perPage', { count: pageSize })}
          options={recordPageSizes.map((value) => ({
            value,
            label: t('records.perPage', { count: value }),
          }))}
          onChange={(size) => onChange(1, size)}
        />
      </div>
      {total > pageSize && (
        <Pagination
          simple
          size="small"
          current={current}
          total={total}
          pageSize={pageSize}
          onChange={(number) => onChange(number, pageSize)}
        />
      )}
    </nav>
  )
}
