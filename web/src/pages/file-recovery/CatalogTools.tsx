import { Button, Input, Select } from '@arco-design/web-react'
import { Fragment, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FilterTabs } from '../../components/common/FilterTabs'
import { IconFolder, IconRight, IconSearch, IconSwap } from '../../components/icons'
import type { FilePage, FilePoint, FileQuery } from '../../types/file-recovery'
import { formatBytes, formatUtcTime } from '../../utils/format'
import './catalog-tools.css'

interface Props {
  query: FileQuery
  points: FilePoint[]
  page?: FilePage
  onChange: (filter: Partial<FileQuery>) => void
  onDirectory: (name: string) => void
}

function FolderSearch({
  keyword,
  onSearch,
}: {
  keyword: string
  onSearch: (term: string) => void
}) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState(keyword)
  return (
    <form
      className="bx-folder-search"
      onSubmit={(event) => {
        event.preventDefault()
        onSearch(draft)
      }}
    >
      <Input
        allowClear
        value={draft}
        onChange={(value) => {
          setDraft(value)
          if (!value && keyword) onSearch('')
        }}
        placeholder={t('recovery.search')}
        aria-label={t('recovery.search')}
      />
      <Button htmlType="submit" icon={<IconSearch />} aria-label={t('common.search')} />
    </form>
  )
}

export function CatalogTools({ query, points, page, onChange, onDirectory }: Props) {
  const { t } = useTranslation()
  const parts = query.directory ? query.directory.split('/') : []
  const counts = page?.changes
  const options = points.filter((point) => point.id !== query.recordId && point.hasManifest)
  const changes = ['changed', 'added', 'modified', 'removed', 'unchanged'] as const
  const current = page?.point ?? points.find((p) => p.id === query.recordId)
  return (
    <div className="bx-catalog-tools">
      <div className="bx-catalog-scope">
        <nav className="bx-folder-path" aria-label={t('recovery.crumbs')}>
          <IconFolder />
          <button
            type="button"
            className="bx-link"
            onClick={() => onDirectory('')}
            aria-current={!parts.length ? 'page' : undefined}
          >
            {t('recovery.root')}
          </button>
          {parts.map((part, i) => {
            const path = parts.slice(0, i + 1).join('/')
            return (
              <Fragment key={path}>
                <IconRight />
                <button
                  type="button"
                  className="bx-link"
                  aria-current={i === parts.length - 1 ? 'page' : undefined}
                  onClick={() => onDirectory(path)}
                >
                  <bdi>{part}</bdi>
                </button>
              </Fragment>
            )
          })}
        </nav>
        {query.exactName ? (
          <button type="button" className="bx-link" onClick={() => onDirectory(query.directory)}>
            {t('recovery.showFolder')}
          </button>
        ) : (
          page && (
            <span className="bx-muted" title={t('recovery.browseHint')}>
              {t('recovery.folderSize', {
                count: page.directory.files,
                size: formatBytes(page.directory.size),
              })}
            </span>
          )
        )}
      </div>
      <div className="bx-catalog-filters">
        <FolderSearch
          key={JSON.stringify([query.directory, query.keyword, query.exactName])}
          keyword={query.keyword}
          onSearch={(keyword) => onChange({ keyword })}
        />
        <Select
          aria-label={t('recovery.kind')}
          value={query.kind || 'all'}
          options={[
            { value: 'all', label: t('recovery.allKinds') },
            { value: 'file', label: t('recovery.file') },
            { value: 'directory', label: t('contents.folder') },
            { value: 'link', label: t('recovery.link') },
          ]}
          onChange={(kind) => onChange({ kind: kind === 'all' ? '' : kind })}
        />
        <Select
          aria-label={t('recovery.sort')}
          value={query.order}
          options={[
            { value: 'path', label: t('recovery.byPath') },
            { value: 'size', label: t('recovery.bySize') },
            { value: 'modified', label: t('recovery.byTime') },
          ]}
          onChange={(order) => onChange({ order })}
        />
        {query.compareId || options.length ? (
          <div className="bx-compare-select">
            <Select
              prefix={<IconSwap />}
              aria-label={t('recovery.compare')}
              placeholder={t('recovery.compare')}
              value={query.compareId}
              showSearch
              allowClear
              disabled={
                !query.compareId &&
                (!options.length ||
                  current?.hasManifest === false ||
                  (page && !page.sourcePaths?.length))
              }
              options={options.map((point) => ({
                value: point.id,
                label: '#' + point.id + ' · ' + formatUtcTime(point.startedAt),
              }))}
              onChange={(compareId) =>
                onChange({ compareId: compareId || undefined, change: compareId ? 'changed' : '' })
              }
            />
          </div>
        ) : null}
      </div>
      {query.compareId && (
        <>
          <div className="bx-catalog-scope">
            <details className="bx-metadata-compare">
              <summary>
                {t('recovery.metaCompare', { from: query.compareId, to: query.recordId })}
              </summary>
              <span className="bx-muted">
                {t('recovery.comparisonHint', { from: query.compareId, to: query.recordId })}
              </span>
            </details>
            <button
              className="bx-link"
              onClick={() => onChange({ compareId: undefined, change: '' })}
            >
              {t('recovery.backToFiles')}
            </button>
          </div>
          <FilterTabs
            wrap
            value={query.change}
            label={t('recovery.changeKind')}
            options={changes.map((value) => ({
              value,
              label: t('recovery.' + value, { id: query.compareId }),
              count:
                counts &&
                (value === 'changed'
                  ? counts.added + counts.modified + counts.removed
                  : counts[value]),
            }))}
            onChange={(value) => onChange({ change: value as FileQuery['change'] })}
          />
        </>
      )}
    </div>
  )
}
