import { Alert, Button, Empty, Spin } from '@arco-design/web-react'
import { useLayoutEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import type { FileHistoryQuery, FilePoint } from '../../types/file-recovery'
import { CatalogPagination } from './CatalogPagination'
import { CatalogTable } from './CatalogTable'
import { RecoverySelection } from './RecoverySelection'
import type { useFileCatalog, Destination } from './useFileCatalog'

interface Props {
  catalog: ReturnType<typeof useFileCatalog>
  point?: FilePoint
  writable: boolean
  preparing: boolean
  busy: boolean
  onRestore: (paths: string[]) => void
  onJump: (to: Destination) => void
  onHistory: (query: FileHistoryQuery) => void
}

export function CatalogResults({
  catalog,
  point,
  writable,
  preparing,
  busy,
  onRestore,
  onJump,
  onHistory,
}: Props) {
  const { t } = useTranslation()
  const { page, query, loading, error, refresh, summary, selected, change, directory } = catalog
  const { taskId, recordId } = query
  const selectable = writable && !!page?.nodeLocal
  const results = useRef<HTMLDivElement>(null)
  const moveToResults = useRef(false)
  useLayoutEffect(() => {
    if (!moveToResults.current || (!page && !error)) return
    moveToResults.current = false
    const target = results.current
    if (!target) return
    target.focus({ preventScroll: true })
    // scrollIntoView 还会滚动外层布局，手机上可能把顶栏推离屏幕。
    const viewport = target.closest('main')
    viewport?.scrollBy?.({
      top: target.getBoundingClientRect().top - viewport.getBoundingClientRect().top,
    })
  }, [page, error])

  function renderEntries() {
    if (error)
      return (
        <div className="bx-recovery-empty">
          <Alert
            type="error"
            content={point?.hasManifest === false ? t('recovery.noManifest') : error}
          />
          <div className="bx-actions">
            <Button onClick={refresh}>{t('common.retry')}</Button>
            {query.directory && (
              <Button onClick={() => directory('')}>{t('recovery.returnRoot')}</Button>
            )}
            {!!point?.baseRecordId && (
              <Button onClick={() => onJump({ taskId, recordId: point.baseRecordId })}>
                {t('recovery.base', { id: point.baseRecordId })}
              </Button>
            )}
          </div>
        </div>
      )
    if (!page)
      return (
        <div className="bx-recovery-empty">
          <Spin tip={t('common.loading')} />
        </div>
      )
    if (!page.entries.length)
      return (
        <div className="bx-recovery-empty">
          <Empty
            description={t(
              query.keyword || query.kind
                ? 'contents.empty'
                : query.compareId
                  ? 'recovery.noChanges'
                  : 'recovery.emptyDirectory',
            )}
          />
          {(query.keyword || query.kind) && (
            <Button onClick={() => change({ keyword: '', kind: '' })}>{t('common.reset')}</Button>
          )}
          {query.keyword && (
            <Button onClick={() => onHistory({ taskId, keyword: query.keyword })}>
              {t('recovery.across')}
            </Button>
          )}
        </div>
      )
    return (
      <>
        <CatalogTable
          rows={page.entries}
          compareId={page.compare?.id}
          directory={query.directory}
          selected={selected}
          partial={summary.partial}
          selectable={selectable}
          disabled={busy || loading}
          onSelect={catalog.select}
          onDirectory={directory}
          onHistory={(path) => onHistory({ taskId, anchorId: recordId, path })}
          onPrevious={(path) => onJump({ taskId, recordId: page.compare?.id, path })}
        />
        <CatalogPagination
          page={page}
          onChange={(page, pageSize) => {
            moveToResults.current = true
            change({ page, pageSize })
          }}
        />
      </>
    )
  }
  return (
    <div ref={results} tabIndex={-1} role="region" aria-label={t('recovery.entries')}>
      {writable && selected.size > 0 && (
        <RecoverySelection
          selected={selected}
          files={summary.files}
          size={summary.size}
          disabled={!selectable || busy || loading}
          preparing={preparing}
          onRemove={(row) => catalog.select([row], false)}
          onClear={catalog.clear}
          onStart={() => onRestore([...selected.keys()])}
        />
      )}
      {renderEntries()}
    </div>
  )
}
