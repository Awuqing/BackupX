import { Message } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { getBackupRecord } from '../../services/backup-records'
import { getBackupTask } from '../../services/backup-tasks'
import { startRestoreFromBackup } from '../../services/restore-records'
import type { BackupRecordDetail } from '../../types/backup-records'
import type { BackupTaskDetail } from '../../types/backup-tasks'
import type { RestoreOptions } from '../../types/restore-records'
import { resolveErrorMessage } from '../../utils/error'

interface RestoreReview {
  backupRecord: BackupRecordDetail
  task: BackupTaskDetail
  selectedPaths?: string[]
}

interface RestoreContext {
  recordId?: number
  taskId?: number
  enabled: boolean
  onStarted?: () => void
}

// 记录详情和文件恢复共用一次确认。准备时固定任务版本、记录和路径，切换记录后舍弃旧请求。
export function useRestoreFlow({ recordId, taskId, enabled, onStarted }: RestoreContext) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [review, setReview] = useState<RestoreReview>()
  const [preparing, setPreparing] = useState(false)
  const [loading, setLoading] = useState(false)
  const request = useRef<AbortController>()
  const submitting = useRef(false)
  useEffect(() => {
    setReview(undefined)
    setPreparing(false)
    setLoading(false)
    return () => request.current?.abort()
  }, [recordId, taskId, enabled])

  async function open(paths?: string[], available?: BackupRecordDetail) {
    if (!enabled || !recordId || !taskId || submitting.current || (paths && !paths.length)) return
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    setPreparing(true)
    setReview(undefined)
    try {
      const [task, backupRecord] = await Promise.all([
        getBackupTask(taskId, controller.signal),
        available ?? getBackupRecord(recordId, controller.signal),
      ])
      if (controller.signal.aborted) return
      if (
        task.id !== taskId ||
        backupRecord.taskId !== taskId ||
        backupRecord.id !== recordId ||
        backupRecord.status !== 'success' ||
        (paths && (task.type !== 'file' || (backupRecord.nodeId && !backupRecord.nodeLocal)))
      ) {
        Message.error(t('restoreDialog.unavailable'))
        return
      }
      setReview({ task, backupRecord, selectedPaths: paths?.slice() })
    } catch (error) {
      if (!controller.signal.aborted)
        Message.error(resolveErrorMessage(error, t('records.loadTaskError')))
    } finally {
      if (!controller.signal.aborted) setPreparing(false)
    }
  }

  function cancel() {
    if (submitting.current) return
    request.current?.abort()
    setReview(undefined)
    setPreparing(false)
  }

  async function confirm(options: RestoreOptions) {
    const controller = request.current
    if (
      !enabled ||
      !review ||
      !controller ||
      controller.signal.aborted ||
      submitting.current ||
      review.backupRecord.id !== recordId ||
      review.task.id !== taskId
    )
      return
    submitting.current = true
    setLoading(true)
    try {
      const restore = await startRestoreFromBackup(recordId, {
        ...options,
        expectedTaskUpdatedAt: review.task.updatedAt,
        selectedPaths: review.selectedPaths,
      })
      if (controller.signal.aborted) return
      Message.success(t('records.restoreStarted'))
      setReview(undefined)
      onStarted?.()
      navigate(`/restore/records?restoreId=${restore.id}`)
    } catch (error) {
      if (!controller.signal.aborted)
        Message.error(resolveErrorMessage(error, t('records.restoreError')))
    } finally {
      submitting.current = false
      if (!controller.signal.aborted) setLoading(false)
    }
  }

  const dialog =
    enabled && review && review.backupRecord.id === recordId && review.task.id === taskId
      ? { ...review, visible: true, loading, onConfirm: confirm, onCancel: cancel }
      : undefined
  return { open, dialog, preparing, loading }
}
