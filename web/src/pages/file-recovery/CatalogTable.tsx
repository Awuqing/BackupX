import { Checkbox } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { EntryIcon } from './EntryIcon'
import type { CatalogEntry, CatalogRow } from '../../types/file-recovery'
import { formatBytes, formatUtcTime } from '../../utils/format'
import { parentPath, selectedParent, type Selection } from './selection'
import './catalog-table.css'

function entryType(entry: CatalogEntry) {
  return entry.isDir ? 'contents.folder' : entry.linkTarget ? 'recovery.link' : 'recovery.file'
}

// 时间戳精确到纳秒。秒级显示或常规字节格式无法区分前后值时，再展开原始精度。
function stamp(value?: string, other?: string) {
  const text = formatUtcTime(value)
  if (value && other && value !== other && text === formatUtcTime(other)) {
    return text + (value.match(/\.\d+(?=Z$)/)?.[0] ?? '.000')
  }
  return text
}

function bytes(value: number, other?: number) {
  const text = formatBytes(value)
  return other !== undefined && other !== value && text === formatBytes(other)
    ? value.toLocaleString() + ' B'
    : text
}

interface Props {
  rows: CatalogRow[]
  directory: string
  compareId?: number
  selected: Selection
  partial: Set<string>
  selectable: boolean
  disabled: boolean
  onSelect: (rows: CatalogRow[], checked: boolean) => void
  onDirectory: (path: string) => void
  onHistory: (path: string) => void
  onPrevious: (path: string) => void
}

export function CatalogTable({
  rows,
  directory,
  compareId,
  selected,
  partial,
  selectable,
  disabled,
  onSelect,
  onDirectory,
  onHistory,
  onPrevious,
}: Props) {
  const { t } = useTranslation()
  const available = rows.filter(
    (row) => row.change !== 'removed' && !selectedParent(selected, row.path),
  )
  const checked = available.filter((row) => selected.has(row.path)).length
  return (
    <div className="bx-catalog-container">
      <table className="bx-catalog-table">
        <thead>
          <tr>
            {selectable && (
              <th className="bx-catalog-check" scope="col">
                <Checkbox
                  checked={checked > 0 && checked === available.length}
                  indeterminate={checked > 0 && checked < available.length}
                  disabled={disabled || !available.length}
                  onChange={(value) => onSelect(available, value)}
                >
                  <span className="bx-recovery-sr">{t('contents.page')}</span>
                </Checkbox>
              </th>
            )}
            <th scope="col">{t('recovery.entryName')}</th>
            <th scope="col" className="bx-catalog-size">
              {t('recovery.size')}
            </th>
            <th scope="col" className="bx-catalog-date">
              {t('recovery.modifiedAt')} · UTC
            </th>
            <th scope="col" className="bx-catalog-action">
              {t('common.actions')}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => {
            const { path, isDir, previous, change } = row
            const absent = change === 'removed'
            const folder = parentPath(path)
            const name = path.slice(path.lastIndexOf('/') + 1)
            const parent = selectedParent(selected, path)
            const covered = !!parent || selected.has(path)
            return (
              <tr key={path} data-checked={selectable && covered && !absent}>
                {selectable && (
                  <td className="bx-catalog-check">
                    {!absent && (
                      <Checkbox
                        checked={covered}
                        indeterminate={!covered && partial.has(path)}
                        title={parent ? t('recovery.parentSelected', { path: parent }) : undefined}
                        disabled={disabled || !!parent}
                        onChange={(value) => onSelect([row], value)}
                      >
                        <span className="bx-recovery-sr">{t('recovery.selectPath', { path })}</span>
                      </Checkbox>
                    )}
                  </td>
                )}
                <td className="bx-catalog-name">
                  <div className="bx-catalog-title">
                    <EntryIcon entry={row} />
                    <div>
                      {isDir && !absent ? (
                        <button className="bx-link" type="button" onClick={() => onDirectory(path)}>
                          <bdi>{name}</bdi>
                        </button>
                      ) : (
                        <bdi>{name}</bdi>
                      )}
                      {change && (
                        <span className="bx-catalog-change" data-change={change}>
                          {t('recovery.' + change, { id: compareId })}
                        </span>
                      )}
                      {folder && folder !== directory && (
                        <span className="bx-catalog-parent">
                          <bdi>{folder}/</bdi>
                        </span>
                      )}
                      {row.linkTarget && (
                        <span className="bx-catalog-parent">
                          {t('recovery.link')} → <bdi>{row.linkTarget}</bdi>
                        </span>
                      )}
                      {previous?.linkTarget && row.linkTarget !== previous.linkTarget && (
                        <span className="bx-catalog-parent">
                          <span className="bx-recovery-sr">{t('recovery.previous')}</span>
                          <s>
                            <bdi>{previous.linkTarget}</bdi>
                          </s>
                        </span>
                      )}
                      {previous &&
                        (previous.mode !== row.mode || entryType(previous) !== entryType(row)) && (
                          <span className="bx-catalog-parent">
                            {entryType(previous) !== entryType(row)
                              ? t(entryType(previous)) + ' → ' + t(entryType(row))
                              : t('recovery.permissions') +
                                ' ' +
                                previous.mode.toString(8) +
                                ' → ' +
                                row.mode.toString(8)}
                          </span>
                        )}
                    </div>
                  </div>
                </td>
                <td className="bx-catalog-size">
                  <span>{bytes(row.size, previous?.size)}</span>
                  {isDir && (
                    <span className="bx-muted">
                      {t('recovery.fileCount', { count: row.files })}
                    </span>
                  )}
                  {previous && previous.size !== row.size && (
                    <span className="bx-muted">
                      <span className="bx-recovery-sr">{t('recovery.previous')}</span>
                      <s>{bytes(previous.size, row.size)}</s>
                    </span>
                  )}
                </td>
                <td className="bx-catalog-date">
                  <span>
                    {row.modifiedAt ? (
                      <time dateTime={row.modifiedAt}>
                        {stamp(row.modifiedAt, previous?.modifiedAt)}
                      </time>
                    ) : (
                      '—'
                    )}
                  </span>
                  {previous?.modifiedAt && previous.modifiedAt !== row.modifiedAt && (
                    <span className="bx-muted">
                      <span className="bx-recovery-sr">{t('recovery.previous')}</span>
                      <s>{stamp(previous.modifiedAt, row.modifiedAt)}</s>
                    </span>
                  )}
                </td>
                <td className="bx-catalog-action">
                  {absent ? (
                    <button type="button" className="bx-link" onClick={() => onPrevious(path)}>
                      {t('recovery.fromCompare', { id: compareId })}
                    </button>
                  ) : (
                    <button
                      type="button"
                      className="bx-link"
                      aria-label={t('recovery.pathHistory', { path })}
                      onClick={() => onHistory(path)}
                    >
                      {t('recovery.history')}
                    </button>
                  )}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
