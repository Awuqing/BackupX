import { Alert, Button, Message, Modal, Progress, Tag, Typography } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import {
  deleteBackupRecord,
  getBackupRecord,
  streamBackupRecordLogs,
} from '../../services/backup-records'
import { getBackupTask } from '../../services/backup-tasks'
import type { RestoreOptions } from '../../types/restore-records'
import { startRestoreFromBackup } from '../../services/restore-records'
import { VerificationModePicker } from '../verification-records/VerificationModePicker'
import { supportsVerification } from '../../utils/verification'
import type { VerificationMode } from '../../types/verification-records'
import { startVerifyByRecord } from '../../services/verification-records'
import { useAuthStore } from '../../stores/auth'
import { canWrite } from '../../utils/permissions'
import type { BackupTaskDetail } from '../../types/backup-tasks'
import { resolveErrorMessage } from '../../utils/error'
import { formatBytes } from '../../utils/format'
import { RestoreConfirmModal } from '../restore-records/RestoreConfirmModal'
import { BackupSourceFields } from './BackupSourceFields'
import { partialWrite, RecordStatus } from './RecordStatus'
import { RecordDrawer, RecordTimingFields } from './RecordDrawer'
import { RecordLogViewer } from './RecordLogViewer'
import { useArchiveDownload } from './useArchiveDownload'
import { useRecordDetail } from './useRecordDetail'
import './backup-detail.css'
import { ReplicationConfirmModal } from './ReplicationConfirmModal'
import { BackupRecordContentsModal } from './BackupRecordContentsModal'

interface BackupRecordLogDrawerProps {
  visible: boolean
  recordId?: number
  onCancel: () => void
  onChanged?: () => Promise<void> | void
}

export function BackupRecordLogDrawer({
  visible,
  recordId,
  onCancel,
  onChanged,
}: BackupRecordLogDrawerProps) {
  const navigate = useNavigate()
  const { t } = useTranslation()
  const currentUser = useAuthStore((state) => state.user)
  const writable = canWrite(currentUser)
  const detail = useRecordDetail(visible ? recordId : undefined, getBackupRecord, onChanged, 15000)
  const { record, refresh } = detail
  const [acting, setActing] = useState(false)
  const [deleteVisible, setDeleteVisible] = useState(false)
  const deleting = useRef(false)
  const [actionError, setActionError] = useState('')
  const [selection, setSelection] = useState<string[]>()
  const restoreRequest = useRef<AbortController | null>(null)
  const submittingRestore = useRef(false)
  useEffect(
    () => () => {
      restoreRequest.current?.abort()
    },
    [recordId, visible],
  )
  const [restoreTask, setRestoreTask] = useState<BackupTaskDetail | null>(null)
  const [restoreLoading, setRestoreLoading] = useState(false)
  const [restorePreparing, setRestorePreparing] = useState(false)
  const [verifyMode, setVerifyMode] = useState<VerificationMode>()
  const [verifyLoading, setVerifyLoading] = useState(false)
  const [contentsVisible, setContentsVisible] = useState(false)
  const [copyVisible, setCopyVisible] = useState(false)

  const success = record?.status === 'success'
  const partial = record && partialWrite(record)
  const uploadsHeading = useRef<HTMLHeadingElement>(null)
  const removalObjects = record?.storageUploadResults?.length
    ? record.storageUploadResults.filter((item) => item.status === 'success')
    : record?.storagePath
      ? [record]
      : []
  const remote = !!record?.nodeId && !record.nodeLocal
  const remoteDisk =
    remote &&
    record?.storageTargetType === 'local_disk' &&
    record.storageTransferMode !== 'master_relay'
  const canVerify =
    !record?.sourceInvalid &&
    supportsVerification(
      record?.taskType,
      !!record?.mysqlCheckpoint || record?.backupKind === 'binlog',
    )
  const canBrowse =
    success &&
    (record.hasManifest ||
      (record.backupKind === 'differential' && !!record.baseRecordId) ||
      (record.hasManifest === undefined && (!record.taskType || record.taskType === 'file')))
  const transfer = (mode?: string) =>
    mode === 'master_relay'
      ? t('records.masterRelay')
      : mode === 'direct'
        ? t('records.agentDirect')
        : ''
  const download = useArchiveDownload(visible ? record : undefined)
  const { progress } = download
  const percent = progress?.total
    ? Math.min(100, Math.floor((100 * progress.loaded) / progress.total))
    : undefined
  const disabled =
    acting || !!progress || restorePreparing || restoreLoading || verifyLoading || !!detail.error

  // handleOpenRestore 准备恢复所需的任务上下文并打开确认弹窗。
  // 只有在用户明确二次确认后，才会真正触发异步恢复流程。
  async function handleOpenRestore(paths?: string[]) {
    if (!record || !writable || !success || disabled || (paths && (!paths.length || remote))) {
      return
    }
    restoreRequest.current?.abort()
    const controller = new AbortController()
    restoreRequest.current = controller
    setRestorePreparing(true)
    try {
      const task = await getBackupTask(record.taskId, controller.signal)
      if (controller.signal.aborted) return
      setSelection(paths)
      setRestoreTask(task)
    } catch (prepareError) {
      if (controller.signal.aborted) return
      Message.error(resolveErrorMessage(prepareError, t('records.loadTaskError')))
    } finally {
      if (!controller.signal.aborted) setRestorePreparing(false)
    }
  }

  async function handleVerify() {
    if (!recordId || !verifyMode || disabled || !writable || !success || !canVerify || remoteDisk)
      return
    setVerifyLoading(true)
    try {
      const verify = await startVerifyByRecord(recordId, verifyMode)
      Message.success(t('records.verifyStarted'))
      navigate(`/verify/records?verifyId=${verify.id}`)
    } catch (e) {
      Message.error(resolveErrorMessage(e, t('records.verifyError')))
    } finally {
      setVerifyLoading(false)
    }
  }

  async function handleConfirmRestore(options: RestoreOptions) {
    const controller = restoreRequest.current
    if (
      !recordId ||
      !writable ||
      !success ||
      !restoreTask ||
      !controller ||
      controller.signal.aborted ||
      submittingRestore.current ||
      (selection && remote)
    )
      return
    submittingRestore.current = true
    setRestoreLoading(true)
    try {
      const restore = await startRestoreFromBackup(recordId, {
        ...options,
        expectedTaskUpdatedAt: restoreTask.updatedAt,
        selectedPaths: selection,
      })
      if (controller.signal.aborted) return
      Message.success(t('records.restoreStarted'))
      setContentsVisible(false)
      setRestoreTask(null)
      navigate(`/restore/records?restoreId=${restore.id}`)
    } catch (restoreError) {
      if (!controller.signal.aborted)
        Message.error(resolveErrorMessage(restoreError, t('records.restoreError')))
    } finally {
      submittingRestore.current = false
      if (!controller.signal.aborted) setRestoreLoading(false)
    }
  }

  async function handleDelete() {
    if (
      !writable ||
      !deleteVisible ||
      !recordId ||
      !record ||
      record.locked ||
      record.status === 'running' ||
      disabled ||
      deleting.current
    )
      return
    deleting.current = true
    setActionError('')
    setActing(true)
    try {
      await deleteBackupRecord(recordId)
      setDeleteVisible(false)
      await onChanged?.()
      onCancel()
    } catch (deleteError) {
      setDeleteVisible(false)
      setActionError(resolveErrorMessage(deleteError, t('records.deleteError')))
    } finally {
      deleting.current = false
      setActing(false)
    }
  }

  return (
    <RecordDrawer
      visible={visible}
      onCancel={onCancel}
      detail={detail}
      title={t('records.detailTitle', { id: recordId })}
      badges={
        <>
          {success && record?.backupKind && !record.source?.hanaKind && (
            <Tag size="small">{t('records.' + record.backupKind)}</Tag>
          )}
          {record?.locked && (
            <Tag size="small" color="orange">
              {t('records.locked')}
            </Tag>
          )}
        </>
      }
    >
      {record && (
        <>
          {actionError && <Alert type="error" content={actionError} />}
          <div className="bx-backup-source">
            <h2>
              <Link className="bx-link" to={'/backup/tasks?taskId=' + record.taskId}>
                {record.taskName || t('operations.task', { id: record.taskId })}
              </Link>
            </h2>
            <div className="bx-actions">
              {record.fileName && <span>{record.fileName}</span>}
              {record.fileSize > 0 && (
                <span className="bx-muted">{formatBytes(record.fileSize)}</span>
              )}
            </div>
          </div>
          {partial && (
            <Alert
              type="warning"
              content={t('records.writeWarning', partial)}
              action={
                <Button
                  size="small"
                  onClick={() => {
                    uploadsHeading.current?.focus()
                    uploadsHeading.current?.scrollIntoView?.({ block: 'start' })
                  }}
                >
                  {t('records.showUploads')}
                </Button>
              }
            />
          )}
          {remoteDisk && success && <Alert type="info" content={t('records.remoteOnly')} />}
          {writable && !canVerify && success && !remoteDisk && (
            <Alert type="info" content={t('records.verifyUnsupported')} />
          )}
          {progress && (
            <div className="bx-archive-download">
              <div className="bx-archive-download-line">
                <span role="status">
                  {t('records.downloading')} · {formatBytes(progress.loaded)}
                  {progress.total
                    ? ' / ' + formatBytes(progress.total) + ' (' + percent + '%)'
                    : ''}
                </span>
                <Button size="small" onClick={download.cancel}>
                  {t('records.cancelDownload')}
                </Button>
              </div>
              {percent !== undefined && (
                <Progress percent={percent} size="small" showText={false} />
              )}
              <span className="bx-muted">{t('records.downloadCloseHint')}</span>
            </div>
          )}
          {download.error && (
            <Alert
              type="error"
              content={
                download.error === 'picker' ? (
                  <div className="bx-download-fallback">
                    <span>{t('records.downloadPicker')}</span>
                    <Button
                      size="small"
                      disabled={disabled}
                      onClick={() => void download.start(true)}
                    >
                      {t('records.downloadCompatibility')}
                    </Button>
                  </div>
                ) : (
                  t(
                    download.error === 'length'
                      ? 'records.downloadMismatch'
                      : 'records.downloadError',
                  )
                )
              }
            />
          )}
          <div
            className="bx-actions bx-backup-actions"
            hidden={!!progress}
            role="group"
            aria-label={t('common.actions')}
          >
            {writable && success && (
              <Button
                type="primary"
                loading={restorePreparing && !contentsVisible}
                disabled={disabled}
                onClick={() => void handleOpenRestore()}
              >
                {t('records.restore')}
              </Button>
            )}
            {success && !remoteDisk && (
              <Button
                disabled={disabled}
                onClick={() => {
                  setActionError('')
                  void download.start()
                }}
              >
                {t('records.download')}
              </Button>
            )}
            {canBrowse && (
              <Button disabled={disabled} onClick={() => setContentsVisible(true)}>
                {t('records.contents')}
              </Button>
            )}
            {writable && success && !remoteDisk && canVerify && (
              <Button
                loading={verifyLoading}
                disabled={disabled}
                onClick={() => setVerifyMode('quick')}
              >
                {t('records.verify')}
              </Button>
            )}
            {writable &&
              success &&
              !remoteDisk &&
              record.backupKind !== 'repository' &&
              record.storagePath && (
                <Button disabled={disabled} onClick={() => setCopyVisible(true)}>
                  {t('copies.action')}
                </Button>
              )}
            {writable && (
              <Button
                disabled={disabled || record.locked || record.status === 'running'}
                status="danger"
                onClick={() => setDeleteVisible(true)}
              >
                {t('records.delete')}
              </Button>
            )}
          </div>
          <dl>
            <BackupSourceFields record={record} />
            <dt>{t('backup.storageTarget')}</dt>
            <dd>
              <Link
                className="bx-link"
                to={'/storage-targets?storageTargetId=' + record.storageTargetId}
              >
                {record.storageTargetName || '#' + record.storageTargetId}
              </Link>
            </dd>
            <dt>{t('backup.node')}</dt>
            <dd>
              {record.nodeId ? (
                <Link className="bx-link" to={'/nodes?nodeId=' + record.nodeId}>
                  {record.nodeName || '#' + record.nodeId}
                </Link>
              ) : record.nodeId === 0 ? (
                t('backup.local')
              ) : (
                '—'
              )}
            </dd>
            {!!record.baseRecordId && (
              <>
                <dt>{t('records.base')}</dt>
                <dd>
                  <Link className="bx-link" to={'/backup/records?recordId=' + record.baseRecordId}>
                    {t('menu.backupRecords')} #{record.baseRecordId}
                  </Link>
                </dd>
              </>
            )}
            {record.storageTransferMode && (
              <>
                <dt>{t('records.transfer')}</dt>
                <dd>{transfer(record.storageTransferMode)}</dd>
              </>
            )}
            <RecordTimingFields record={record} />
            {record.storagePath && (
              <>
                <dt>{t('operations.storagePath')}</dt>
                <dd>
                  <Typography.Text copyable>{record.storagePath}</Typography.Text>
                </dd>
              </>
            )}
            {record.checksum && (
              <>
                <dt>SHA-256</dt>
                <dd>
                  <Typography.Text copyable={{ text: record.checksum }}>
                    <code>{record.checksum}</code>
                  </Typography.Text>
                </dd>
              </>
            )}
          </dl>
          <div className="bx-backup-history">
            <span className="bx-muted">{t('operations.related')}</span>
            <nav aria-label={t('operations.related')} className="bx-actions">
              <Link className="bx-link" to={'/restore/records?backupRecordId=' + record.id}>
                {t('menu.restoreRecords')}
              </Link>
              <Link className="bx-link" to={'/verify/records?backupRecordId=' + record.id}>
                {t('menu.verification')}
              </Link>
              <Link className="bx-link" to={'/replication/records?backupRecordId=' + record.id}>
                {t('menu.replication')}
              </Link>
            </nav>
          </div>
          {record.storageUploadResults &&
            (record.storageUploadResults.length > 1 ||
              record.storageUploadResults.some((r) => r.status === 'failed')) && (
              <>
                <h3 tabIndex={-1} ref={uploadsHeading}>
                  {t('records.uploads')}
                </h3>
                <div className="bx-stack">
                  {record.storageUploadResults.map((r) => (
                    <div className="bx-actions" key={r.storageTargetId}>
                      <RecordStatus status={r.status} />
                      <Link
                        className="bx-link"
                        to={'/storage-targets?storageTargetId=' + r.storageTargetId}
                      >
                        {r.storageTargetName || '#' + r.storageTargetId}
                      </Link>
                      <span className="bx-muted">{r.error || transfer(r.transferMode)}</span>
                    </div>
                  ))}
                </div>
              </>
            )}
          <RecordLogViewer
            key={record.id}
            record={record}
            subscribe={streamBackupRecordLogs}
            refresh={refresh}
          />
        </>
      )}
      {writable && success && canVerify && !remoteDisk && verifyMode && (
        <Modal
          visible={visible}
          title={t('checks.title', { id: record.id })}
          style={{ width: 'min(470px, calc(100vw - 24px))' }}
          okText={t('checks.start')}
          cancelText={t('common.cancel')}
          okButtonProps={{ disabled }}
          confirmLoading={verifyLoading}
          cancelButtonProps={{ disabled: verifyLoading }}
          escToExit={!verifyLoading}
          maskClosable={!verifyLoading}
          closable={!verifyLoading}
          onCancel={() => setVerifyMode(undefined)}
          onOk={() => void handleVerify()}
        >
          <div className="bx-stack bx-verify-source">
            <span>
              {record.taskName} · {formatBytes(record.fileSize)}
            </span>
            <code>{record.fileName || record.storagePath}</code>
            <VerificationModePicker
              taskType={record.taskType}
              repository={record.backupKind === 'repository'}
              value={verifyMode}
              onChange={setVerifyMode}
              disabled={verifyLoading}
            />
            {verifyMode === 'deep' && <Alert type="info" content={t('checks.temporary')} />}
          </div>
        </Modal>
      )}
      {writable && record && deleteVisible && (
        <Modal
          visible={visible}
          title={t('records.deleteTitle', { id: record.id })}
          style={{ width: 'min(480px, calc(100vw - 24px))' }}
          maskClosable={false}
          closable={!acting}
          escToExit={!acting}
          confirmLoading={acting}
          okButtonProps={{
            status: 'danger',
            disabled: disabled || record.locked || record.status === 'running',
          }}
          okText={t('records.remove')}
          cancelButtonProps={{ disabled: acting }}
          cancelText={t('common.cancel')}
          onCancel={() => setDeleteVisible(false)}
          onOk={() => void handleDelete()}
        >
          <div className="bx-stack bx-remove-source">
            <span>{record.taskName}</span>
            {removalObjects.map((object) => (
              <div className="bx-stack" key={object.storageTargetId}>
                <span className="bx-muted">
                  {object.storageTargetName || '#' + object.storageTargetId}
                </span>
                <code>{object.storagePath || record.storagePath}</code>
              </div>
            ))}
            <Alert
              type="warning"
              content={t(
                record.backupKind === 'repository'
                  ? 'records.deleteRepository'
                  : !removalObjects.length
                    ? 'records.deleteMetadata'
                    : remoteDisk
                      ? 'records.deleteRemote'
                      : 'records.deleteConfirm',
              )}
            />
          </div>
        </Modal>
      )}
      {writable && copyVisible && record && (
        <ReplicationConfirmModal
          key={record.id}
          record={record}
          onCancel={() => setCopyVisible(false)}
        />
      )}
      {writable && restoreTask && (
        <RestoreConfirmModal
          key={recordId}
          visible={visible}
          selectedPaths={selection}
          loading={restoreLoading}
          backupRecord={record ?? null}
          task={restoreTask}
          onCancel={() => {
            if (restoreLoading) return
            setSelection(undefined)
            setRestoreTask(null)
          }}
          onConfirm={handleConfirmRestore}
        />
      )}
      <BackupRecordContentsModal
        visible={contentsVisible && visible}
        preparing={restorePreparing}
        confirming={!!restoreTask}
        recordId={recordId}
        onClose={() => setContentsVisible(false)}
        onRestoreSelected={
          writable && success && !remote ? (paths) => void handleOpenRestore(paths) : undefined
        }
      />
    </RecordDrawer>
  )
}
