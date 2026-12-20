import { Alert, Button, Modal, Tag } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { FilterTabs } from '../../components/common/FilterTabs'
import type { TaskBatch } from './task-batch'
import './task-transfers.css'

interface Props {
  result: TaskBatch
  close: () => void
}

export function TaskBatchDialog({ result: { rows, action, error }, close }: Props) {
  const { t } = useTranslation()
  const run = action === 'run'
  const accepted = rows.filter((row) => row.state === 'accepted').length
  const rejected = rows.filter((row) => row.state === 'rejected').length
  const unknown = rows.length - accepted - rejected
  const [filter, setFilter] = useState('all')
  const labels = {
    accepted: t(run ? 'batchTasks.accepted' : 'batchTasks.updated'),
    rejected: t('batchTasks.rejected'),
    unknown: t('batchTasks.unknown'),
  }
  const visible = filter === 'all' ? rows : rows.filter((row) => row.state === filter)
  return (
    <Modal
      visible
      title={t('batchTasks.' + action + 'Result')}
      onCancel={close}
      style={{ width: 'min(600px, calc(100vw - 24px))' }}
      footer={
        <Button type="primary" onClick={close}>
          {t('batchTasks.close')}
        </Button>
      }
    >
      <div className="bx-task-review">
        {!!unknown && (
          <Alert
            type="warning"
            content={
              <>
                {error && <div>{error}</div>}
                {t(run ? 'batchTasks.checkRun' : 'batchTasks.checkToggle')}
              </>
            }
          />
        )}
        {run && !!accepted && <span className="bx-muted">{t('batchTasks.runHint')}</span>}
        {!!rejected && <span className="bx-muted">{t('batchTasks.retryHint')}</span>}
        <FilterTabs
          wrap
          label={t('batchTasks.status')}
          value={filter}
          onChange={setFilter}
          options={[
            { value: 'all', label: t('batchTasks.all'), count: rows.length },
            { value: 'accepted', label: labels.accepted, count: accepted },
            { value: 'rejected', label: labels.rejected, count: rejected },
            { value: 'unknown', label: labels.unknown, count: unknown },
          ].filter((item) => item.count > 0)}
        />
        <ul key={filter} className="bx-task-review-list">
          {visible.map((row) => (
            <li key={row.id} className="bx-stack">
              <div className="bx-actions">
                <span>
                  {row.name} · #{row.id}
                </span>
                <Tag
                  size="small"
                  color={
                    row.state === 'accepted' ? 'green' : row.state === 'rejected' ? 'red' : 'orange'
                  }
                >
                  {labels[row.state]}
                </Tag>
              </div>
              {row.state === 'rejected' && (
                <span className="bx-task-error">{row.error || t('batchTasks.failed')}</span>
              )}
              <div className="bx-actions">
                <Link className="bx-link" to={'/backup/tasks?taskId=' + row.id} onClick={close}>
                  {t('batchTasks.task')}
                </Link>
                {run && (
                  <Link
                    className="bx-link"
                    onClick={close}
                    to={
                      '/backup/records?taskId=' +
                      row.id +
                      (row.recordId ? '&recordId=' + row.recordId : '')
                    }
                  >
                    {row.recordId
                      ? t('batchTasks.record', { id: row.recordId })
                      : t('batchTasks.check')}
                  </Link>
                )}
              </div>
            </li>
          ))}
        </ul>
      </div>
    </Modal>
  )
}
