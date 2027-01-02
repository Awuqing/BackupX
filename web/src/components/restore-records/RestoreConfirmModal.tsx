import { Alert, Checkbox, Input, Modal, Radio, Tag } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { BackupRecordDetail } from '../../types/backup-records'
import type { RestoreOptions, RestoreSource } from '../../types/restore-records'
import type { BackupTaskDetail } from '../../types/backup-tasks'
import { formatUtcTime } from '../../utils/format'
import { getBackupTaskTypeLabel } from '../backup-tasks/field-config'
import { BackupSourceFields } from '../backup-records/BackupSourceFields'
import { absolutePathParts } from '../common/directory-path'
import { reviewRestoreSource } from './source-review'
import { RestoreSourcePicker } from './RestoreSourcePicker'
import './restore-confirm.css'

interface RestoreConfirmModalProps {
  visible: boolean
  loading: boolean
  backupRecord: BackupRecordDetail | null
  task: BackupTaskDetail | null
  selectedPaths?: string[]
  preferNewDirectory?: boolean
  onCancel: () => void
  onConfirm: (options: Omit<RestoreOptions, 'selectedPaths' | 'expectedTaskUpdatedAt'>) => void
}

// 与服务端保持一致，接受带时区的 RFC3339，并按秒恢复。拒绝 Date.parse 自动进位的日期。
function parseRestoreTime(value: string) {
  const parts =
    /^(\d{4})-(\d\d)-(\d\d)T([01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.exec(
      value,
    )
  if (!parts) return NaN
  const day = new Date(value.slice(0, 10) + 'T00:00:00Z')
  if (!Number.isFinite(day.getTime()) || day.toISOString().slice(0, 10) !== value.slice(0, 10))
    return NaN
  return Math.floor(Date.parse(value) / 1000) * 1000
}

function restoreDestination(task: BackupTaskDetail, nodeOS?: string): string {
  if (task.type === 'file') {
    // 归档和 CDC 均以第一个源路径的父目录作为解压根目录。
    const source = absolutePathParts(
      (task.sourcePaths?.[0] || task.sourcePath || '').trim(),
      nodeOS,
    )
    return source ? source.root + source.parts.slice(0, -1).join(source.separator) : ''
  }
  if (task.type === 'sqlite') return task.dbPath || ''
  return [task.dbHost && task.dbHost + (task.dbPort ? ':' + task.dbPort : ''), task.dbName]
    .filter(Boolean)
    .join(' / ')
}

function alternateDestination(
  path: string,
  newDirectory: boolean,
  nodeOS?: string,
  originalDb?: string,
) {
  const parsed = absolutePathParts(path.trim(), nodeOS)
  if (!parsed) return ''
  const { root, parts, separator, value } = parsed
  if (newDirectory && !parts.length) return ''
  const clean = root + parts.join(separator)
  if (originalDb === undefined) {
    // 保留用户显式输入的末尾分隔符，根目录本身已有分隔符。
    return parts.length && value.endsWith(separator) ? clean + separator : clean
  }
  // SQLite 要求新文件名与清理后的路径完全一致，且不能指向原数据库或日志文件。
  if (!parts.length || value !== clean) return ''
  const original = absolutePathParts(originalDb.trim(), nodeOS)?.value ?? originalDb
  const compare = (name: string) => (separator === '\\' ? name.toLowerCase() : name)
  const conflict = ['', '-wal', '-shm', '-journal'].some(
    (suffix) => compare(value) === compare(original + suffix),
  )
  return conflict ? '' : value
}

function hanaBlockedReason(task: BackupTaskDetail) {
  if (task.dbName.trim().toUpperCase() === 'SYSTEMDB') return 'restoreDialog.hanaSystem'
  if ((task.extraConfig?.backupChannels ?? 1) !== 1) return 'taskForm.hanaChannelsHint'
  if (task.extraConfig?.viaSystemDB !== true) return 'restoreDialog.hanaLogin'
  if (!task.updatedAt) return 'restoreDialog.unavailable'
  return null
}

export function RestoreConfirmModal({
  visible,
  loading,
  backupRecord: record,
  task,
  selectedPaths,
  preferNewDirectory = false,
  onCancel,
  onConfirm,
}: RestoreConfirmModalProps) {
  const { t } = useTranslation()
  const [alternate, setAlternate] = useState<boolean>()
  const [onlyNew, setOnlyNew] = useState(preferNewDirectory)
  const [targetPath, setTargetPath] = useState('')
  const [restoreTime, setRestoreTime] = useState('')
  // undefined 使用原存储，null 等待选择。摘要与提交共用同一份已选副本。
  const [sourceTarget, setSourceTarget] = useState<RestoreSource | null>()
  function selectSource(source: RestoreSource | null | undefined) {
    setHanaReview(undefined)
    setSourceTarget(source)
  }
  const ready = !!record && !!task && record.taskId === task.id && record.status === 'success'
  const nodeId = record?.nodeId ?? task?.nodeId ?? 0
  const local = nodeId === 0 || record?.nodeLocal
  const nodeName = record?.nodeName || (task?.nodeId === nodeId ? task.nodeName : undefined)
  const sqlite = task?.type === 'sqlite'
  const allowAlt = local && (task?.type === 'file' || sqlite)
  const review = ready ? reviewRestoreSource(record, task) : 'match'
  const moved = review === 'moved' && !!allowAlt
  const sourceBlocked = !moved && review !== 'match' && review !== 'legacy'
  const useAlt = allowAlt && (moved || (alternate ?? (sqlite || preferNewDirectory)))
  const newDirectory = !!useAlt && !sqlite && onlyNew
  const newDatabase = useAlt && sqlite
  const target = useAlt
    ? alternateDestination(
        targetPath,
        newDirectory,
        record?.nodeOS,
        newDatabase ? (task.dbPath ?? '') : undefined,
      )
    : task && restoreDestination(task, record?.nodeOS)
  const invalidPath = useAlt && !target
  const separator = absolutePathParts(target ?? '', record?.nodeOS)?.separator ?? '/'
  const checkpoint =
    task?.type === 'mysql' && record?.backupKind === 'binlog' ? record.mysqlCheckpoint : undefined
  const requested = checkpoint && restoreTime.trim() ? parseRestoreTime(restoreTime.trim()) : null
  const invalidTime =
    !!checkpoint &&
    requested !== null &&
    !(
      requested >= Date.parse(checkpoint.baselineAt) &&
      requested < Date.parse(checkpoint.capturedAt)
    )
  const invalidSelection =
    !!selectedPaths && (!local || task?.type !== 'file' || !selectedPaths.length)
  const [hanaReview, setHanaReview] = useState<string>()
  const hana = task?.type === 'saphana'
  const hanaBlocked = hana && hanaBlockedReason(task)
  const reviewKey =
    hana && !hanaBlocked
      ? [record?.id, task.updatedAt, sourceTarget?.targetId].join('/')
      : undefined
  const hanaConfirmed = !!reviewKey && hanaReview === reviewKey
  const allowCopies =
    !sourceBlocked && !hanaBlocked && !!local && record?.backupKind !== 'repository'
  const invalidSource = sourceTarget === null || (sourceTarget !== undefined && !allowCopies)
  const disabled =
    !ready ||
    sourceBlocked ||
    (hana && !hanaConfirmed) ||
    loading ||
    invalidPath ||
    invalidTime ||
    invalidSelection ||
    invalidSource ||
    !target
  const targetReview = task && (
    <div className="bx-restore-target">
      <span className="bx-muted">
        {task.type === 'file' ? t('restoreDialog.root') : t('restoreDialog.database')}
      </span>
      {invalidPath || !target ? (
        <span className="bx-restore-invalid">
          {useAlt
            ? t(sqlite ? 'restoreDialog.newPath' : 'restoreDialog.absolute')
            : t('restoreDialog.missing')}
        </span>
      ) : (
        <code>{target}</code>
      )}
      {!allowAlt && task.dbUser && (
        <span className="bx-muted">
          {t('backup.dbUser')} · {task.dbUser}
        </span>
      )}
      {task.type === 'file' && <span className="bx-muted">{t('restoreDialog.rootHint')}</span>}
      {target && !invalidPath && selectedPaths?.[0] && (
        <span>
          {t('restoreDialog.example', {
            path:
              (target.endsWith(separator) ? target : target + separator) +
              selectedPaths[0].replace(/\//g, separator),
          })}
        </span>
      )}
    </div>
  )
  return (
    <Modal
      visible={visible}
      className="bx-restore-modal"
      style={{ width: 'min(556px, calc(100vw - 24px))' }}
      title={record ? t('restoreDialog.title', { id: record.id }) : t('records.restore')}
      okText={t('restoreDialog.start')}
      cancelText={t('common.cancel')}
      okButtonProps={{ status: newDirectory || newDatabase ? undefined : 'danger', disabled }}
      confirmLoading={loading}
      cancelButtonProps={{ disabled: loading }}
      maskClosable={false}
      escToExit={!loading}
      closable={!loading}
      onCancel={onCancel}
      onOk={() => {
        if (!disabled) {
          setHanaReview(undefined)
          onConfirm({
            confirmHanaClearLog: hanaConfirmed ? true : undefined,
            targetPath: useAlt && target ? target : undefined,
            newDirectoryOnly: newDirectory ? true : undefined,
            restoreTime: requested === null ? undefined : new Date(requested).toISOString(),
            sourceTargetId: sourceTarget?.targetId,
          })
        }
      }}
      unmountOnExit
      afterClose={() => {
        setAlternate(undefined)
        setOnlyNew(preferNewDirectory)
        setTargetPath('')
        setRestoreTime('')
        setSourceTarget(undefined)
        setHanaReview(undefined)
      }}
    >
      {ready ? (
        <div className="bx-restore-review">
          <div className="bx-restore-body">
            {!allowAlt && targetReview}
            {sourceBlocked && !record.sourceInvalid && (
              <dl className="bx-restore-summary">
                <BackupSourceFields record={record} />
              </dl>
            )}
            <div className="bx-restore-source">
              <div className="bx-actions">
                <Tag color="arcoblue" size="small">
                  {getBackupTaskTypeLabel(task.type, t)}
                </Tag>
                <span>{task.name}</span>
              </div>
              <div>{record.fileName || record.storagePath}</div>
              {record.startedAt && (
                <div className="bx-muted">{formatUtcTime(record.startedAt)} UTC</div>
              )}
            </div>
            <dl className="bx-restore-summary">
              {!sourceBlocked && <BackupSourceFields record={record} displayedType={task.type} />}
              <dt>{t('restoreSource.label')}</dt>
              <dd className="bx-restore-origin" aria-live="polite">
                <span>
                  {sourceTarget === undefined
                    ? record.baseRecordId
                      ? t('restoreSource.default')
                      : record.storageTargetName || t('restoreSource.original')
                    : sourceTarget
                      ? t('restoreSource.fromCopy', {
                          name: sourceTarget.name,
                          id: sourceTarget.targetId,
                        })
                      : t('restoreSource.pending')}
                </span>
                {allowCopies && sourceTarget === undefined && (
                  <button
                    className="bx-link"
                    type="button"
                    disabled={loading}
                    onClick={() => selectSource(null)}
                  >
                    {t('restoreSource.choose')}
                  </button>
                )}
              </dd>
              <dt>{t('backup.node')}</dt>
              <dd>
                {local
                  ? t('backup.local')
                  : t('restoreDialog.remote', { id: nodeId, name: nodeName || '' })}
              </dd>
              {record.baseRecordId ? (
                <>
                  <dt>{t('records.base')}</dt>
                  <dd>#{record.baseRecordId}</dd>
                </>
              ) : null}
              <dt>{t('restoreDialog.scope')}</dt>
              <dd>
                {selectedPaths
                  ? t('restoreDialog.selection', { count: selectedPaths.length })
                  : t('restoreDialog.all')}
              </dd>
            </dl>
            {allowCopies && sourceTarget !== undefined && (
              <RestoreSourcePicker
                recordId={record.id}
                value={sourceTarget}
                onChange={selectSource}
                disabled={loading}
              />
            )}
            {selectedPaths && (
              <ul className="bx-restore-selection">
                {selectedPaths.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            )}
            {allowAlt && (
              <div className="bx-stack">
                {moved && <span className="bx-muted">{t('archiveSource.alternate')}</span>}
                <Radio.Group
                  className="bx-restore-options"
                  aria-label={t('restoreDialog.location')}
                  value={useAlt ? 'custom' : 'default'}
                  disabled={loading}
                  onChange={(value) => setAlternate(value === 'custom')}
                >
                  <Radio value="default" disabled={moved}>
                    {t(sqlite ? 'restoreDialog.originalDb' : 'restoreDialog.default')}
                  </Radio>
                  <Radio value="custom">
                    {t(sqlite ? 'restoreDialog.newDb' : 'restoreDialog.alternate')}
                  </Radio>
                </Radio.Group>
                {useAlt && (
                  <Input
                    value={targetPath}
                    disabled={loading}
                    placeholder={sqlite ? '/srv/restore/copy.db' : '/srv/restore'}
                    aria-label={t(sqlite ? 'restoreDialog.fileName' : 'restoreDialog.directory')}
                    error={!!invalidPath && !!targetPath}
                    allowClear
                    onChange={setTargetPath}
                  />
                )}
                {useAlt && !sqlite && (
                  <Checkbox checked={onlyNew} disabled={loading} onChange={setOnlyNew}>
                    {t('restoreDialog.newDirectory')}
                  </Checkbox>
                )}
              </div>
            )}
            {allowAlt && targetReview}
            {checkpoint && (
              <div className="bx-stack">
                <span>{t('restoreDialog.time')}</span>
                <Input
                  value={restoreTime}
                  placeholder="2026-11-14T12:30:00+08:00"
                  onChange={setRestoreTime}
                  error={invalidTime}
                  allowClear
                  aria-label={t('restoreDialog.timeLabel')}
                />
                <div className={invalidTime ? 'bx-restore-invalid' : 'bx-muted'}>
                  {t('restoreDialog.range', {
                    start: formatUtcTime(checkpoint.baselineAt),
                    end: formatUtcTime(checkpoint.capturedAt),
                  })}
                </div>
              </div>
            )}
          </div>
          <div className="bx-restore-notice">
            {sourceBlocked ? (
              <Alert type="error" content={t('archiveSource.' + review)} />
            ) : hana ? (
              <div className="bx-restore-hana">
                <Alert type="warning" content={t(hanaBlocked || 'restoreDialog.hanaWarning')} />
                {!hanaBlocked && (
                  <Checkbox
                    checked={hanaConfirmed}
                    disabled={loading}
                    onChange={(checked) => setHanaReview(checked ? reviewKey : undefined)}
                  >
                    {t('restoreDialog.hanaConfirm', { tenant: task.dbName })}
                  </Checkbox>
                )}
              </div>
            ) : newDirectory ? (
              <Alert type="info" content={t('restoreDialog.newDirectoryHint')} />
            ) : (
              <Alert
                type={newDatabase ? 'info' : 'warning'}
                content={t(
                  newDatabase
                    ? 'restoreDialog.safeCopy'
                    : sqlite
                      ? 'restoreDialog.originalWarning'
                      : checkpoint
                        ? 'restoreDialog.pitrWarning'
                        : record.backupKind === 'differential'
                          ? selectedPaths
                            ? 'restoreDialog.partialDiffWarning'
                            : 'restoreDialog.diffWarning'
                          : 'restoreDialog.warning',
                )}
              />
            )}
          </div>
        </div>
      ) : (
        <Alert
          type="info"
          content={record && task ? t('restoreDialog.unavailable') : t('common.loading')}
        />
      )}
    </Modal>
  )
}
