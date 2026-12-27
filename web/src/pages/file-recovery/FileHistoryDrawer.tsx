import { Alert, Button, Drawer, Input, Spin } from '@arco-design/web-react'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconSearch } from '../../components/icons'
import { EntryIcon } from './EntryIcon'
import { listFileHistory } from '../../services/file-recovery'
import type { FileHistoryQuery, FileVersion } from '../../types/file-recovery'
import { formatBytes, formatUtcTime } from '../../utils/format'
import { useRecoveryPages } from './useRecoveryPages'
import './history.css'

type OpenVersion = (recordId: number, target: { path: string } | { keyword: string }) => void

interface Props {
  query: FileHistoryQuery
  onOpen: OpenVersion
  onClose: () => void
}

export function FileHistoryDrawer({ query, onOpen, onClose }: Props) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState('keyword' in query ? query.keyword : '')
  const [search, setSearch] = useState(query)
  const exact = 'path' in query
  return (
    <Drawer
      visible
      title={t(exact ? 'recovery.versions' : 'recovery.across')}
      footer={null}
      width="min(510px, 100vw)"
      onCancel={onClose}
      unmountOnExit
    >
      <div className="bx-history-body">
        {exact ? (
          <>
            <div className="bx-history-path">{query.path}</div>
            <span className="bx-muted">{t('recovery.historyHint')}</span>
          </>
        ) : (
          <>
            <form
              className="bx-history-search"
              onSubmit={(event) => {
                event.preventDefault()
                if (draft.trim()) setSearch({ taskId: query.taskId, keyword: draft })
              }}
            >
              <Input
                aria-label={t('recovery.keyword')}
                placeholder={t('recovery.keyword')}
                value={draft}
                allowClear
                onChange={setDraft}
                autoFocus
              />
              <Button
                type="primary"
                htmlType="submit"
                icon={<IconSearch />}
                disabled={!draft.trim()}
              >
                {t('common.search')}
              </Button>
            </form>
            <span className="bx-muted">{t('recovery.findHint')}</span>
          </>
        )}
        {('path' in search || !!search.keyword.trim()) && (
          <VersionList query={search} onOpen={onOpen} />
        )}
      </div>
    </Drawer>
  )
}

function VersionList({ query, onOpen }: { query: FileHistoryQuery; onOpen: OpenVersion }) {
  const { t } = useTranslation()
  const load = useCallback(
    (beforeId: number | undefined, signal: AbortSignal) => listFileHistory(query, beforeId, signal),
    [query],
  )
  const { items, loading, hasMore, loadMore, error } = useRecoveryPages(load)
  const matches = items.filter((item) => item.status === 'present').length
  return (
    <>
      {items.length > 0 && (
        <>
          <div role="status" className="bx-history-report">
            {'keyword' in query && <span className="bx-history-path">“{query.keyword}”</span>}
            {t('recovery.searched', { count: items.length, found: matches })}
          </div>
          <ol className="bx-history-results">
            {items.map((item) => (
              <Version key={item.point.id} item={item} onOpen={onOpen} query={query} />
            ))}
          </ol>
        </>
      )}
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={loadMore}>{t('common.retry')}</Button>}
        />
      )}
      {loading && <Spin tip={t('common.loading')} />}
      {!error && !loading && !items.length && <span>{t('recovery.noPoints')}</span>}
      {!error && !loading && hasMore && <Button onClick={loadMore}>{t('recovery.older')}</Button>}
    </>
  )
}

function Version({
  item,
  query,
  onOpen,
}: {
  item: FileVersion
  query: FileHistoryQuery
  onOpen: OpenVersion
}) {
  const { t } = useTranslation()
  const { point, status, matches } = item
  return (
    <li>
      <div className="bx-history-stamp">
        <time dateTime={point.startedAt}>{formatUtcTime(point.startedAt)} UTC</time>
        <span className="bx-muted">
          #{point.id} · {t('records.' + point.backupKind)}
        </span>
      </div>
      {status !== 'present' && (
        <span className="bx-muted">
          {t('recovery.' + (status === 'unavailable' ? 'unknown' : status))}
        </span>
      )}
      {((status === 'present' && 'keyword' in query) || status === 'differentSource') && (
        <span className="bx-muted bx-history-source">
          <span>{point.nodeId ? t('recovery.node', { id: point.nodeId }) : t('backup.local')}</span>
          {item.sourcePaths?.map((path) => (
            <bdi key={path}>{path}</bdi>
          ))}
        </span>
      )}
      {matches?.map((match) => (
        <button
          type="button"
          className="bx-history-match"
          key={match.path}
          aria-label={t('recovery.openMatch', { id: point.id, path: match.path })}
          onClick={() => onOpen(point.id, { path: match.path })}
        >
          <EntryIcon entry={match} />
          <span>
            <span className="bx-history-path">{match.path}</span>
            {match.linkTarget && (
              <span className="bx-history-path">
                {t('recovery.link')} → <bdi>{match.linkTarget}</bdi>
              </span>
            )}
            <span className="bx-muted">
              {match.isDir
                ? t('recovery.folderSize', { count: match.files, size: formatBytes(match.size) })
                : formatBytes(match.size)}
              {match.modifiedAt && ' · ' + formatUtcTime(match.modifiedAt) + ' UTC'}
            </span>
          </span>
        </button>
      ))}
      {'keyword' in query && item.total > (matches?.length ?? 0) && (
        <button className="bx-link" onClick={() => onOpen(point.id, { keyword: query.keyword })}>
          {t('recovery.allMatches', { count: item.total })}
        </button>
      )}
    </li>
  )
}
