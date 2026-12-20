import { Alert, Button, Checkbox, Message, Modal, Tag } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import {
  batchDeleteTasks,
  deleteBackupTask,
  previewTaskRemoval,
  type TaskRemovalPreview,
} from '../../services/backup-tasks'
import { resolveErrorMessage } from '../../utils/error'
import { formatBytes } from '../../utils/format'
import './task-transfers.css'

interface Props {
  ids: number[]
  onClose: () => void
  onChanged: (removed: number[]) => void
}

export function TaskRemovalDialog({ ids, onClose, onChanged }: Props) {
  const { t } = useTranslation()
  const [request, setRequest] = useState(ids)
  const [items, setItems] = useState<TaskRemovalPreview[]>([])
  const [loading, setLoading] = useState(true)
  const [confirmed, setConfirmed] = useState(false)
  const [error, setError] = useState('')
  const [failures, setFailures] = useState(new Map<number, string>())
  const [saving, setSaving] = useState(false)
  const submitting = useRef(false)
  useEffect(() => {
    const controller = new AbortController()
    setItems([])
    setConfirmed(false)
    setError('')
    setFailures(new Map())
    setLoading(true)
    void previewTaskRemoval(request, controller.signal)
      .then((data) => {
        if (!controller.signal.aborted) setItems(data)
      })
      .catch((cause) => {
        if (!controller.signal.aborted)
          setError(resolveErrorMessage(cause, t('taskRemoval.previewFailed')))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [request, t])

  const recordCount = items.reduce((sum, item) => sum + item.recordCount, 0)
  const totalSize = items.reduce((sum, item) => sum + item.totalSize, 0)
  const blocked = items.some(
    (item) => item.lockedCount || item.runningCount || item.sharedCount || item.blockedBy?.length,
  )
  const ready = !!items.length && !blocked && !loading && !error && !failures.size
  const allowed = ready && (!recordCount || confirmed)

  async function remove() {
    if (!allowed || submitting.current) return
    submitting.current = true
    setSaving(true)
    try {
      const ordered = items.map((item) => item.id)
      const failed = new Map<number, string>()
      if (items.length === 1) {
        await deleteBackupTask(items[0].id, items[0].revision)
      } else {
        const revisions = Object.fromEntries(items.map((item) => [item.id, item.revision]))
        const results = await batchDeleteTasks(ordered, revisions)
        const byId = new Map(results.map((result) => [result.id, result]))
        for (const id of ordered) {
          const result = byId.get(id)
          if (!result?.success) failed.set(id, result?.error || t('taskRemoval.failed'))
        }
      }
      const removed = ordered.filter((id) => !failed.has(id))
      onChanged(removed)
      if (failed.size) {
        setItems(items.filter((item) => failed.has(item.id)))
        setFailures(failed)
        return
      }
      Message.success(t('taskRemoval.done', { count: removed.length }))
      onClose()
    } catch (cause) {
      setError(resolveErrorMessage(cause, t('taskRemoval.failed')))
      onChanged([])
    } finally {
      submitting.current = false
      setSaving(false)
    }
  }

  return (
    <Modal
      title={t('taskRemoval.title')}
      visible
      style={{ width: 'min(590px, calc(100vw - 24px))' }}
      maskClosable={false}
      closable={!saving}
      escToExit={!saving}
      onCancel={onClose}
      footer={
        <div className="bx-actions bx-task-actions">
          <Button disabled={saving} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          {ready || loading ? (
            <Button
              type="primary"
              status="danger"
              disabled={!allowed}
              loading={saving}
              onClick={() => void remove()}
            >
              {t('taskRemoval.confirm')}
            </Button>
          ) : (
            <Button
              type="primary"
              onClick={() => setRequest(failures.size ? [...failures.keys()] : [...request])}
            >
              {t('taskRemoval.refresh')}
            </Button>
          )}
        </div>
      }
    >
      <div className="bx-task-review" aria-busy={loading}>
        {loading && <span role="status">{t('taskRemoval.loading')}</span>}
        {error && <Alert type="error" content={error} />}
        {failures.size > 0 && (
          <Alert type="error" content={t('taskRemoval.remaining', { count: failures.size })} />
        )}
        {items.length > 0 && (
          <>
            <div className="bx-stack">
              <span>
                {t('taskRemoval.summary', {
                  tasks: items.length,
                  records: recordCount,
                  size: formatBytes(totalSize),
                })}
              </span>
              {recordCount > 0 && <span className="bx-muted">{t('taskRemoval.size')}</span>}
            </div>
            <ul className="bx-task-review-list">
              {items.map((item) => (
                <li className="bx-stack" key={item.id}>
                  <div className="bx-actions">
                    <span>
                      {item.name} · #{item.id}
                    </span>
                    {!!item.lockedCount && (
                      <Tag color="orange">
                        {t('taskRemoval.locked', { count: item.lockedCount })}
                      </Tag>
                    )}
                    {!!item.runningCount && (
                      <Tag color="arcoblue">
                        {t('taskRemoval.running', { count: item.runningCount })}
                      </Tag>
                    )}
                  </div>
                  <div className="bx-actions bx-muted">
                    <span>
                      {t('taskRemoval.detail', {
                        records: item.recordCount,
                        size: formatBytes(item.totalSize),
                      })}
                    </span>
                    {item.recordCount > 0 && !saving && (
                      <Link className="bx-link" to={'/backup/records?taskId=' + item.id}>
                        {t('backup.viewRecords')}
                      </Link>
                    )}
                  </div>
                  {!!item.sharedCount && (
                    <Link
                      className="bx-link"
                      to={'/backup/records?taskId=' + item.id + '&conflicts=1'}
                    >
                      {t('taskRemoval.shared', { count: item.sharedCount })}
                    </Link>
                  )}
                  {!!item.blockedBy?.length && (
                    <span className="bx-task-error">
                      {t('taskRemoval.blockedBy', { names: item.blockedBy.join(', ') })}
                    </span>
                  )}
                  {failures.has(item.id) && (
                    <span className="bx-task-error">{failures.get(item.id)}</span>
                  )}
                </li>
              ))}
            </ul>
          </>
        )}
        {blocked && <Alert type="warning" content={t('taskRemoval.blocked')} />}
        {ready && (
          <Alert
            type="warning"
            content={t(recordCount ? 'taskRemoval.consequence' : 'taskRemoval.noHistory')}
          />
        )}
        {ready && recordCount > 0 && (
          <Checkbox checked={confirmed} disabled={saving} onChange={setConfirmed}>
            {t('taskRemoval.ack')}
          </Checkbox>
        )}
      </div>
    </Modal>
  )
}
