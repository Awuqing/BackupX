import { Alert, Button, Checkbox, Input, Modal, Pagination, Spin } from '@arco-design/web-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getBackupRecordContents } from '../../services/backup-records'
import type { BackupRecordContents } from '../../types/backup-records'
import { resolveErrorMessage } from '../../utils/error'
import { formatBytes } from '../../utils/format'
import { IconFile, IconFolder, IconSearch } from '../icons'
import './record-contents.css'

interface BackupRecordContentsModalProps {
  visible: boolean
  recordId?: number
  preparing?: boolean
  confirming?: boolean
  onClose: () => void
  onRestoreSelected?: (paths: string[]) => void
  onExplore?: (recordId: number) => void
}

const pageSize = 30

// 进入确认步骤时保留搜索和选择，取消后回到原列表。关闭清单或切换记录时重置。
export function BackupRecordContentsModal(props: BackupRecordContentsModalProps) {
  return props.visible && props.recordId ? (
    <ContentsBrowser {...props} key={props.recordId} recordId={props.recordId} />
  ) : null
}
function ContentsBrowser({
  recordId,
  onClose,
  onRestoreSelected,
  onExplore,
  preparing,
  confirming,
}: BackupRecordContentsModalProps & { recordId: number }) {
  const { t } = useTranslation()
  const [contents, setContents] = useState<BackupRecordContents>()
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [keyword, setKeyword] = useState('')
  const [selected, setSelected] = useState(() => new Set<string>())
  const [onlySelected, setOnlySelected] = useState(false)
  const [page, setPage] = useState(1)

  useEffect(() => {
    const controller = new AbortController()
    void getBackupRecordContents(recordId, controller.signal)
      .then((data) => {
        if (!controller.signal.aborted && data.recordId === recordId) setContents(data)
        else if (!controller.signal.aborted) setError(t('contents.loadFailed'))
      })
      .catch((reason) => {
        if (!controller.signal.aborted)
          setError(resolveErrorMessage(reason, t('contents.loadFailed')))
      })
    return () => controller.abort()
  }, [recordId, attempt, t])
  const canSelect = !!onRestoreSelected && !contents?.basedOnFull
  const filtered = useMemo(() => {
    const kw = keyword.trim().toLowerCase()
    return (contents?.entries ?? []).filter(
      (entry) =>
        (!canSelect || !onlySelected || selected.has(entry.path)) &&
        (!kw || entry.path.toLowerCase().includes(kw)),
    )
  }, [contents, keyword, selected, onlySelected, canSelect])
  const current = Math.min(page, Math.max(1, Math.ceil(filtered.length / pageSize)))
  const rows = filtered.slice((current - 1) * pageSize, current * pageSize)
  const count = rows.filter((item) => selected.has(item.path)).length

  function toggle(paths: string[], checked: boolean) {
    const next = new Set(selected)
    for (const path of paths) {
      if (checked) next.add(path)
      else next.delete(path)
    }
    setSelected(next)
    if (!next.size) setOnlySelected(false)
  }

  return (
    <Modal
      className="bx-contents-modal"
      visible={!confirming}
      style={{ width: 'min(764px, calc(100vw - 24px))' }}
      title={t('contents.title', { id: recordId })}
      footer={null}
      onCancel={onClose}
      closable={!preparing}
      maskClosable={!preparing}
      escToExit={!preparing}
    >
      {error ? (
        <Alert
          type="warning"
          content={error}
          action={
            <Button
              onClick={() => {
                setError('')
                setAttempt((v) => v + 1)
              }}
            >
              {t('common.retry')}
            </Button>
          }
        />
      ) : !contents ? (
        <Spin tip={t('common.loading')} />
      ) : (
        <div className="bx-contents">
          {!!contents.basedOnFull && (
            <Alert
              type="warning"
              content={t('contents.approximate', { id: contents.basedOnFull })}
            />
          )}
          {contents.truncated && (
            <Alert
              type="info"
              content={t('contents.truncated', {
                listed: contents.entries.length,
                total: contents.total,
              })}
            />
          )}
          {onExplore && !selected.size && (
            <Button
              disabled={preparing}
              onClick={() => onExplore(contents.basedOnFull || recordId)}
            >
              {contents.basedOnFull
                ? t('recovery.base', { id: contents.basedOnFull })
                : t('recovery.openWorkspace')}
            </Button>
          )}
          <div className="bx-contents-tools">
            <Input
              prefix={<IconSearch />}
              aria-label={t('contents.search')}
              placeholder={t('contents.search')}
              allowClear
              value={keyword}
              onChange={(value) => {
                setKeyword(value)
                setPage(1)
              }}
            />
            {canSelect && (
              <Checkbox
                disabled={selected.size === 0}
                checked={onlySelected}
                onChange={(checked) => {
                  setOnlySelected(checked)
                  setPage(1)
                }}
              >
                {t('contents.onlySelected')}
              </Checkbox>
            )}
          </div>
          <div className="bx-contents-count">
            <span aria-live="polite">
              {t('contents.matches', { count: filtered.length, total: contents.entries.length })}
            </span>
            {canSelect && !!rows.length && (
              <Checkbox
                checked={count === rows.length}
                indeterminate={count > 0 && count < rows.length}
                disabled={preparing}
                onChange={(checked) =>
                  toggle(
                    rows.map((r) => r.path),
                    checked,
                  )
                }
              >
                {t('contents.page')}
              </Checkbox>
            )}
          </div>
          <ul
            key={current + '-' + keyword}
            className="bx-contents-list"
            aria-label={t('records.contents')}
          >
            {rows.map((entry) => {
              const label = (
                <span className="bx-content-path">
                  {entry.isDir ? <IconFolder /> : <IconFile />}
                  <span>{entry.path}</span>
                </span>
              )
              return (
                <li key={entry.path}>
                  {canSelect ? (
                    <Checkbox
                      checked={selected.has(entry.path)}
                      disabled={preparing}
                      onChange={(checked) => toggle([entry.path], checked)}
                    >
                      {label}
                    </Checkbox>
                  ) : (
                    label
                  )}
                  <span className="bx-muted">
                    {entry.isDir ? t('contents.folder') : formatBytes(entry.size)}
                  </span>
                </li>
              )
            })}
            {!rows.length && <li>{t('contents.empty')}</li>}
          </ul>
          {filtered.length > pageSize && (
            <Pagination
              simple
              size="small"
              current={current}
              total={filtered.length}
              pageSize={pageSize}
              onChange={setPage}
            />
          )}
          {canSelect && onRestoreSelected && (
            <div className="bx-contents-footer">
              <Button
                size="small"
                disabled={!selected.size || preparing}
                onClick={() => {
                  setSelected(new Set())
                  setOnlySelected(false)
                  setPage(1)
                }}
              >
                {t('contents.clear')}
              </Button>
              <Button
                type="primary"
                loading={preparing}
                disabled={!selected.size || preparing}
                onClick={() => onRestoreSelected(Array.from(selected))}
              >
                {t('contents.restore', { count: selected.size })}
              </Button>
            </div>
          )}
        </div>
      )}
    </Modal>
  )
}
