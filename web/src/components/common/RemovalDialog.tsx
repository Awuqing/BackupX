import { Alert, Button, Checkbox, Modal } from '@arco-design/web-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import './removal-dialog.css'

interface RemovalReview {
  id: number
  name: string
  canDelete: boolean
}

interface Props<T extends RemovalReview> {
  id: number
  scope: 'storageRemoval' | 'nodeRemoval'
  load: (id: number, signal: AbortSignal) => Promise<T | undefined>
  checks: (preview: T) => Array<{ count: number; label: string; to?: string }>
  acknowledge?: (preview: T) => string | undefined
  children?: (preview: T) => ReactNode
  onRemove: (preview: T) => Promise<boolean>
  onClose: () => void
  onDeleted: () => void
}

export function RemovalDialog<T extends RemovalReview>({
  id,
  scope,
  load,
  checks,
  children,
  acknowledge,
  onRemove,
  onClose,
  onDeleted,
}: Props<T>) {
  const { t } = useTranslation()
  const [preview, setPreview] = useState<T>()
  const [request, setRequest] = useState(0)
  const [error, setError] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [saving, setSaving] = useState(false)
  const submitting = useRef(false)

  useEffect(() => {
    const controller = new AbortController()
    void load(id, controller.signal)
      .then((data) => {
        if (controller.signal.aborted) return
        if (data?.id !== id || !data.name || typeof data.canDelete !== 'boolean') {
          setError('failed')
          return
        }
        setPreview(data)
      })
      .catch(() => {
        if (!controller.signal.aborted) setError('failed')
      })
    return () => controller.abort()
  }, [id, load, request])

  function refresh() {
    setError('')
    setPreview(undefined)
    setConfirmed(false)
    setRequest((current) => current + 1)
  }
  const ready = preview?.id === id && preview.canDelete && !error
  const acknowledgement = ready && acknowledge?.(preview)
  const allowed = ready && (!acknowledgement || confirmed)
  async function remove() {
    if (!preview || !allowed || submitting.current) return
    submitting.current = true
    setSaving(true)
    try {
      if (await onRemove(preview)) onDeleted()
      else setError('changed')
    } catch {
      setError('changed')
    } finally {
      setSaving(false)
      submitting.current = false
    }
  }
  const loading = !preview && !error
  return (
    <Modal
      title={t(scope + '.title')}
      visible
      style={{ width: 'min(510px, calc(100vw - 24px))' }}
      maskClosable={false}
      escToExit={!saving}
      closable={!saving}
      onCancel={onClose}
      footer={
        <div className="bx-remove-buttons">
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
              {t(scope + '.confirm')}
            </Button>
          ) : (
            <Button type="primary" loading={loading} onClick={refresh}>
              {t('taskRemoval.refresh')}
            </Button>
          )}
        </div>
      }
    >
      <div className="bx-removal" aria-busy={loading}>
        {loading && <span role="status">{t(scope + '.checking')}</span>}
        {error && <Alert type="error" content={t(scope + '.' + error)} />}
        {preview && !error && (
          <>
            <div className="bx-remove-title">
              <span>{preview.name}</span>
              <span>#{id}</span>
            </div>
            <Alert
              type={ready ? 'warning' : 'info'}
              content={t(scope + (ready ? '.notice' : '.blocked'))}
            />
            {ready ? (
              <span className="bx-muted">{t(scope + '.unused')}</span>
            ) : (
              <dl>
                {checks(preview).map((item) => (
                  <div key={item.label}>
                    <dt>
                      {item.to && item.count > 0 ? (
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
              </dl>
            )}
            {children?.(preview)}
            {acknowledgement && (
              <Checkbox checked={confirmed} onChange={setConfirmed}>
                {acknowledgement}
              </Checkbox>
            )}
          </>
        )}
      </div>
    </Modal>
  )
}
