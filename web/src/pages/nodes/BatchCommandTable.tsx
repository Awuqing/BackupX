import { useState } from 'react'
import { Button, Checkbox, Message, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { IconDownload, IconRefresh } from '../../components/icons'
import { formatRemaining, secondsLeft, useInstallClock } from './command-lifetime'
import { buildBatchExport, getExportableBatchRows, type BatchCommandRow } from './batch-export'
import { InstallCommandBlock } from './wizard/InstallCommandBlock'

interface Props {
  rows: BatchCommandRow[]
  onRetryNode?: (row: BatchCommandRow) => void
  retrying?: number
}

export function BatchCommandTable({ rows, onRetryNode, retrying }: Props) {
  const { t } = useTranslation()
  const now = useInstallClock(rows)
  const [issuesOnly, setIssuesOnly] = useState(false)
  const ready = new Set(getExportableBatchRows(rows, now))
  const needsAttention = rows.length - ready.size
  const first = rows.find((row) => ready.has(row))
  const filter = issuesOnly && needsAttention > 0
  const filename = 'backupx-agents-' + new Date(now).toISOString().slice(0, 10) + '.sh'
  function exportAll() {
    const content = buildBatchExport(rows)
    if (!content) return Message.warning(t('deploy.expired'))
    const url = URL.createObjectURL(new Blob([content], { type: 'text/x-shellscript' }))
    const link = document.createElement('a')
    try {
      link.href = url
      link.download = filename
      document.body.appendChild(link)
      link.click()
    } finally {
      link.remove()
      URL.revokeObjectURL(url)
    }
  }

  return (
    <div className="bx-install-result">
      <div className="bx-install-row">
        <span role="status">
          {t('deploy.readyCount', { ready: ready.size, total: rows.length })}
        </span>
        {needsAttention > 0 && needsAttention < rows.length && (
          <Checkbox checked={filter} onChange={setIssuesOnly}>
            {t('deploy.issuesOnly', { count: needsAttention })}
          </Checkbox>
        )}
        {first && (
          <Button icon={<IconDownload />} onClick={exportAll}>
            {t('deploy.export', { count: ready.size })}
          </Button>
        )}
      </div>
      {first && (
        <details className="bx-install-note bx-install-guide">
          <summary>{t('deploy.instructions')}</summary>
          <div>{t('deploy.exportHint', { filename, id: first.nodeId })}</div>
        </details>
      )}
      {rows.map((row) => {
        const label = '#' + row.nodeId + ' · ' + row.nodeName
        if (ready.has(row))
          return filter ? null : (
            <InstallCommandBlock
              key={row.nodeId}
              label={label}
              command={row.command}
              expiresAt={row.expiresAt}
              status={<Tag color="green">{formatRemaining(secondsLeft(row.expiresAt, now))}</Tag>}
            />
          )
        const failed = row.status === 'failed'
        return (
          <div key={row.nodeId} className="bx-install-block" role="group" aria-label={label}>
            <div className="bx-install-row">
              <span>{label}</span>
              <div className="bx-install-buttons">
                <Tag color={failed ? 'red' : 'orange'}>
                  {t(failed ? 'deploy.failed' : 'deploy.expired')}
                </Tag>
                {onRetryNode && (
                  <Button
                    size="small"
                    icon={<IconRefresh />}
                    loading={retrying === row.nodeId}
                    disabled={retrying !== undefined}
                    onClick={() => onRetryNode(row)}
                  >
                    {t(failed ? 'common.retry' : 'deploy.regenerate')}
                  </Button>
                )}
              </div>
            </div>
            {failed && row.errorMessage && (
              <div role="alert" className="bx-install-warning">
                {row.errorMessage}
              </div>
            )}
          </div>
        )
      })}
    </div>
  )
}
