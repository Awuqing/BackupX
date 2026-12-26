import { Button, Drawer } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconDelete } from '../../components/icons'
import { EntryIcon } from './EntryIcon'
import type { CatalogEntry } from '../../types/file-recovery'
import { formatBytes } from '../../utils/format'
import type { Selection } from './selection'
import './selection.css'

interface Props {
  selected: Selection
  files: number
  size: number
  preparing: boolean
  disabled: boolean
  onRemove: (entry: CatalogEntry) => void
  onClear: () => void
  onStart: () => void
}

export function RecoverySelection({
  selected,
  files,
  size,
  preparing,
  disabled,
  onRemove,
  onClear,
  onStart,
}: Props) {
  const { t } = useTranslation()
  const [review, setReview] = useState(false)
  const details = t('recovery.folderSize', { count: files, size: formatBytes(size) })
  return (
    <div className="bx-recovery-selection">
      <div className="bx-selection-summary" aria-live="polite">
        <button className="bx-link" onClick={() => setReview(true)} title={t('recovery.review')}>
          {t('recovery.selected', { count: selected.size })}
        </button>
        <span className="bx-muted">{details}</span>
      </div>
      <div className="bx-actions">
        <Button
          size="small"
          type="text"
          disabled={preparing}
          onClick={onClear}
          aria-label={t('contents.clear')}
        >
          <span className="bx-recovery-wide">{t('contents.clear')}</span>
          <span className="bx-selection-short">{t('recovery.clear')}</span>
        </Button>
        <Button
          type="primary"
          loading={preparing}
          disabled={disabled}
          onClick={onStart}
          aria-label={t('recovery.start')}
        >
          <span className="bx-recovery-wide">{t('recovery.start')}</span>
          <span className="bx-selection-short">{t('records.restore')}</span>
        </Button>
      </div>
      {review && (
        <Drawer
          visible
          width="min(490px,100vw)"
          title={t('recovery.review')}
          onCancel={() => setReview(false)}
          footer={<Button onClick={() => setReview(false)}>{t('common.confirm')}</Button>}
        >
          <div className="bx-stack">
            <span>
              {t('recovery.selected', { count: selected.size })} · {details}
            </span>
            <span className="bx-muted">{t('recovery.covered')}</span>
            {Array.from(selected.values()).some((entry) => entry.linkTarget) && (
              <span>{t('recovery.linkHint')}</span>
            )}
          </div>
          <ul className="bx-selected-files">
            {Array.from(selected.values(), (entry) => (
              <li key={entry.path}>
                <EntryIcon entry={entry} />
                <div>
                  <bdi>{entry.path}</bdi>
                  {entry.linkTarget && (
                    <div className="bx-muted">
                      {t('recovery.link')} → <bdi>{entry.linkTarget}</bdi>
                    </div>
                  )}
                  <div className="bx-muted">
                    {entry.isDir
                      ? t('recovery.folderSize', {
                          count: entry.files,
                          size: formatBytes(entry.size),
                        })
                      : formatBytes(entry.size)}
                  </div>
                </div>
                <Button
                  icon={<IconDelete />}
                  type="text"
                  disabled={preparing}
                  aria-label={t('recovery.remove', { path: entry.path })}
                  onClick={() => onRemove(entry)}
                />
              </li>
            ))}
          </ul>
        </Drawer>
      )}
    </div>
  )
}
