import { Alert, Button, Checkbox, Input, Modal, Radio, Spin, Tag } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { startReplication } from '../../services/replication-records'
import { listStorageTargets } from '../../services/storage-targets'
import type { BackupRecordDetail } from '../../types/backup-records'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { resolveErrorMessage } from '../../utils/error'
import { formatBytes } from '../../utils/format'
import './replication-confirm.css'

interface Props {
  record: BackupRecordDetail
  onCancel: () => void
}

export function ReplicationConfirmModal({ record, onCancel }: Props) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [targets, setTargets] = useState<StorageTargetSummary[]>()
  const [dest, setDest] = useState<number>()
  const [search, setSearch] = useState('')
  const [acknowledged, setAcknowledged] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const submitted = useRef(false)
  const active = useRef(false)

  useEffect(() => {
    const controller = new AbortController()
    active.current = true
    setError('')
    void listStorageTargets(controller.signal)
      .then((items) => {
        if (controller.signal.aborted) return
        const written = new Set([record.storageTargetId])
        for (const result of record.storageUploadResults ?? []) {
          if (result.status === 'success') written.add(result.storageTargetId)
        }
        setTargets(items.filter((item) => item.enabled && !written.has(item.id)))
      })
      .catch((reason) => {
        if (!controller.signal.aborted) setError(resolveErrorMessage(reason, t('copies.loadError')))
      })
    return () => {
      active.current = false
      controller.abort()
    }
  }, [record, attempt, t])

  const query = search.trim().toLowerCase()
  const matching = targets?.filter((item) =>
    (item.name + ' ' + item.type + ' #' + item.id).toLowerCase().includes(query),
  )
  const selected = matching?.find((item) => item.id === dest)
  const canConfirm =
    !!selected &&
    acknowledged &&
    record.status === 'success' &&
    !!record.storagePath &&
    record.backupKind !== 'repository'

  async function submit() {
    if (!canConfirm || !selected || submitted.current) return
    submitted.current = true
    setSaving(true)
    setError('')
    try {
      const job = await startReplication(record.id, selected.id)
      if (active.current)
        navigate('/replication/records?backupRecordId=' + record.id + '&replicationId=' + job.id)
    } catch (reason) {
      if (!active.current) return
      setError(resolveErrorMessage(reason, t('copies.submitError')))
      submitted.current = false
      setSaving(false)
    }
  }
  return (
    <Modal
      className="bx-copy-modal"
      visible
      style={{ width: 'min(530px, calc(100vw - 24px))' }}
      title={t('copies.title', { id: record.id })}
      okText={t('copies.start')}
      cancelText={t('common.cancel')}
      onOk={() => void submit()}
      onCancel={onCancel}
      maskClosable={false}
      closable={!saving}
      escToExit={!saving}
      confirmLoading={saving}
      cancelButtonProps={{ disabled: saving }}
      okButtonProps={{ disabled: !canConfirm || saving }}
    >
      <div className="bx-copy-source bx-stack">
        <strong>
          {record.storageTargetName || '#' + record.storageTargetId} ·{' '}
          {formatBytes(record.fileSize)}
        </strong>
        <code>{record.storagePath}</code>
      </div>
      {(record.backupKind === 'differential' || record.backupKind === 'binlog') && (
        <Alert type="warning" content={t('copies.chain')} />
      )}
      {error && (
        <Alert
          type="error"
          content={error}
          action={
            !targets ? (
              <Button onClick={() => setAttempt((v) => v + 1)}>{t('common.retry')}</Button>
            ) : undefined
          }
        />
      )}
      {!targets && !error && <Spin tip={t('common.loading')} />}
      {targets &&
        (targets.length > 0 ? (
          <>
            <strong>{t('operations.destTarget')}</strong>
            {targets.length > 5 && (
              <Input
                allowClear
                disabled={saving}
                value={search}
                aria-label={t('copies.search')}
                placeholder={t('copies.search')}
                onChange={(value) => {
                  setSearch(value)
                  setDest(undefined)
                  setAcknowledged(false)
                }}
              />
            )}
            <Radio.Group
              disabled={saving}
              className="bx-copy-targets"
              aria-label={t('operations.destTarget')}
              value={dest}
              onChange={(value: number) => {
                setDest(value)
                setAcknowledged(false)
                setError('')
              }}
            >
              {matching?.map((item) => (
                <Radio key={item.id} value={item.id}>
                  {item.name}{' '}
                  <span className="bx-muted">
                    {item.type} · #{item.id}
                  </span>
                  {item.lastTestStatus === 'failed' && (
                    <Tag color="orange" size="small">
                      {t('copies.testFailed')}
                    </Tag>
                  )}
                </Radio>
              ))}
            </Radio.Group>
            {matching?.length === 0 && <span className="bx-muted">{t('copies.noMatch')}</span>}
            <Checkbox
              disabled={!selected || saving}
              checked={acknowledged}
              onChange={setAcknowledged}
            >
              {t('copies.overwrite', { target: selected?.name || t('operations.destTarget') })}
            </Checkbox>
          </>
        ) : (
          <div className="bx-stack">
            <span>{t('copies.empty')}</span>
            <Link className="bx-link" to="/storage-targets">
              {t('menu.storageTargets')}
            </Link>
          </div>
        ))}
    </Modal>
  )
}
