import { Alert, Button, Modal, Spin } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { getBackupTask } from '../../services/backup-tasks'
import type { BackupTaskDetail, BackupTaskPayload } from '../../types/backup-tasks'
import './task-edit-conflict.css'

const noEvents = new Set<string>()

interface Props {
  taskId: number
  draft: BackupTaskPayload
  keep: () => void
  reload: (latest: BackupTaskDetail) => void
}

export function TaskEditConflict({ taskId, draft, keep, reload }: Props) {
  const { t } = useTranslation()
  const { result, loading, refresh } = useLiveQuery(
    taskId,
    getBackupTask,
    noEvents,
    t('taskForm.unavailableRevision'),
  )
  const latest =
    result?.id === taskId && result.updatedAt && result.updatedAt !== draft.expectedUpdatedAt
      ? result
      : undefined
  // 只展示名称、启停与计划，避免把连接配置或待保存的凭据带进对比。
  const enabled = (value: boolean) => t(value ? 'common.enabled' : 'taskList.paused')
  const check = (task: BackupTaskPayload | BackupTaskDetail) =>
    task.verifyEnabled ? task.verifyCronExpr : t('taskList.noCheck')
  const changes = latest
    ? [
        [t('common.name'), draft.name, latest.name],
        [t('common.status'), enabled(draft.enabled), enabled(latest.enabled)],
        [
          t('calendar.backup'),
          draft.cronExpr || t('backup.manual'),
          latest.cronExpr || t('backup.manual'),
        ],
        [t('calendar.verify'), check(draft), check(latest)],
        [t('backup.window'), draft.maintenanceWindows || '—', latest.maintenanceWindows || '—'],
      ].filter(([, local, saved]) => local !== saved)
    : []

  return (
    <Modal
      visible
      title={t('taskForm.reviewConflict')}
      onCancel={keep}
      style={{ width: 'min(540px, calc(100vw - 24px))' }}
      footer={
        <div className="bx-edit-actions">
          <Button onClick={keep}>{t('taskForm.keepDraft')}</Button>
          {latest && !loading && (
            <Button type="primary" onClick={() => reload(latest)}>
              {t('taskForm.discardDraft')}
            </Button>
          )}
        </div>
      }
    >
      {loading ? (
        <Spin tip={t('common.loading')} />
      ) : !latest ? (
        <Alert
          type="error"
          content={t('taskForm.unavailableRevision')}
          action={<Button onClick={refresh}>{t('common.retry')}</Button>}
        />
      ) : (
        <div className="bx-task-conflict">
          <div>{t('taskForm.editConflict')}</div>
          {changes.length ? (
            <table>
              <thead>
                <tr>
                  <td />
                  <th scope="col">{t('taskForm.draft')}</th>
                  <th scope="col">{t('taskForm.latest')}</th>
                </tr>
              </thead>
              <tbody>
                {changes.map(([label, local, saved]) => (
                  <tr key={label}>
                    <th scope="row">{label}</th>
                    <td>{local}</td>
                    <td>{saved}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          ) : (
            <div>{t('taskForm.noPlanDiff')}</div>
          )}
          <div className="bx-muted">{t('taskForm.discardHint')}</div>
        </div>
      )}
    </Modal>
  )
}
