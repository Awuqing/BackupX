import { Alert, Button, Checkbox, Modal } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { deleteStorageTarget, previewStorageRemoval } from '../../services/storage-targets'
import type { StorageRemovalPreview } from '../../types/storage-targets'
import './storage-removal.css'

interface Props {
  id: number
  onClose: () => void
  onDeleted: () => void
}

export function StorageRemovalDialog({ id, onClose, onDeleted }: Props) {
  const { t } = useTranslation()
  const [preview, setPreview] = useState<StorageRemovalPreview>()
  const [request, setRequest] = useState(0)
  const [error, setError] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [saving, setSaving] = useState(false)
  const submitting = useRef(false)

  useEffect(() => {
    const controller = new AbortController()
    void previewStorageRemoval(id, controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        if (data?.id !== id || !data.updatedAt) {
          setError('failed')
          return
        }
        setPreview(data)
      })
      .catch(() => {
        if (!controller.signal.aborted) setError('failed')
      })
    return () => controller.abort()
  }, [id, request])

  function refresh() {
    setError('')
    setPreview(undefined)
    setConfirmed(false)
    setRequest((current) => current + 1)
  }
  const ready = preview?.id === id && preview.canDelete && !error
  const allowed = ready && (!preview.detachedCount || confirmed)
  async function remove() {
    if (!preview || !allowed || submitting.current) return
    submitting.current = true
    setSaving(true)
    try {
      const result = await deleteStorageTarget(id, preview.updatedAt)
      if (result.deleted) onDeleted()
      else setError('changed')
    } catch {
      setError('changed')
    } finally {
      setSaving(false)
      submitting.current = false
    }
  }
  const checks = preview
    ? [
        {
          count: preview.taskCount,
          label: t('storageRemoval.tasks'),
          to: '/backup/tasks?storageTargetId=' + id,
        },
        {
          count: preview.primaryCount,
          label: t('storageRemoval.primary'),
          to: '/backup/records?storageTargetId=' + id,
        },
        {
          count: preview.additionalCount,
          label: t('storageRemoval.additional'),
          to: '/backup/records?additionalTargetId=' + id,
        },
        {
          count: preview.replicaCount,
          label: t('storageRemoval.copies'),
          to: '/replication/records?destTargetId=' + id + '&status=success',
        },
      ]
    : []
  const loading = !preview && !error
  return (
    <Modal
      title={t('storageRemoval.title')}
      visible
      style={{ width: 'min(510px, calc(100vw - 24px))' }}
      maskClosable={false}
      escToExit={!saving}
      closable={!saving}
      onCancel={onClose}
      footer={
        <div className="bx-storage-remove-buttons">
          <Button onClick={onClose} disabled={saving}>
            {t('common.cancel')}
          </Button>
          {ready ? (
            <Button
              type="primary"
              status="danger"
              disabled={!allowed}
              loading={saving}
              onClick={remove}
            >
              {t('storageRemoval.confirm')}
            </Button>
          ) : (
            <Button type="primary" loading={loading} onClick={refresh}>
              {t('taskRemoval.refresh')}
            </Button>
          )}
        </div>
      }
    >
      <div className="bx-storage-removal" aria-busy={loading}>
        {loading && <span role="status">{t('storageRemoval.checking')}</span>}
        {error && <Alert type="error" content={t('storageRemoval.' + error)} />}
        {preview && !error && (
          <>
            <div className="bx-storage-remove-title">
              <span>{preview.name}</span>
              <span>#{id}</span>
            </div>
            <Alert
              type={ready ? 'warning' : 'info'}
              content={t(ready ? 'storageRemoval.notice' : 'storageRemoval.blocked')}
            />
            {ready ? (
              <span className="bx-muted">{t('storageRemoval.unused')}</span>
            ) : (
              <dl>
                {checks.map((item) => (
                  <div key={item.to}>
                    <dt>
                      {item.count > 0 ? (
                        <Link className="bx-link" to={item.to}>
                          {item.label}
                        </Link>
                      ) : (
                        item.label
                      )}
                    </dt>
                    <dd>{item.count}</dd>
                  </div>
                ))}
                <div>
                  <dt>{t('storageRemoval.running')}</dt>
                  <dd>{preview.runningCount}</dd>
                </div>
              </dl>
            )}
            {preview.runningCount > 0 && (
              <div className="bx-storage-remove-running">
                <Link className="bx-link" to="/backup/records?status=running">
                  {t('storageRemoval.backup')}
                </Link>
                <Link className="bx-link" to="/replication/records?status=running">
                  {t('storageRemoval.replication')}
                </Link>
                <Link className="bx-link" to="/restore/records?status=running">
                  {t('storageRemoval.restore')}
                </Link>
              </div>
            )}
            {preview.detachedCount > 0 && (
              <div>
                <Link
                  className="bx-link"
                  to={'/replication/records?destTargetId=' + id + '&status=success'}
                >
                  {t('storageRemoval.history', { count: preview.detachedCount })}
                </Link>
                {ready && (
                  <Checkbox checked={confirmed} onChange={setConfirmed}>
                    {t('storageRemoval.reviewed')}
                  </Checkbox>
                )}
              </div>
            )}
          </>
        )}
      </div>
    </Modal>
  )
}
