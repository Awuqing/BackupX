import { Alert, Button, Empty, Spin } from '@arco-design/web-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { PageHeading } from '../../components/common/PageHeading'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { listBackupTasks } from '../../services/backup-tasks'
import { listFilePoints } from '../../services/file-recovery'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { positiveId } from '../backup-records/record-filters'
import { RecoveryBrowser } from './RecoveryBrowser'
import type { Destination } from './useFileCatalog'
import { useRecoveryPages } from './useRecoveryPages'
import './recovery.css'

const noEvents = new Set<string>()
const loadTasks = async (_: null, signal: AbortSignal) =>
  (await listBackupTasks(signal))
    .filter((task) => task.type === 'file')
    .sort((a, b) => (b.lastRunAt ?? '').localeCompare(a.lastRunAt ?? ''))

export default function FileRecoveryPage() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const {
    result: tasks,
    error,
    refresh,
  } = useLiveQuery(null, loadTasks, noEvents, t('records.loadTaskError'))
  const taskId = positiveId(params.get('taskId'))
  const requested = positiveId(params.get('recordId'))
  const active = taskId ? tasks?.find((task) => task.id === taskId) : tasks?.[0]
  const invalid =
    (params.has('taskId') && !taskId) ||
    (params.has('recordId') && (!taskId || !requested)) ||
    (taskId && tasks && !active)
  if (tasks && active && !invalid) {
    return (
      <TaskRecovery
        key={active.id}
        task={active}
        tasks={tasks}
        requested={requested}
        onRefreshTasks={refresh}
      />
    )
  }
  return (
    <div className="bx-page">
      <PageHeading title={t('menu.fileRecovery')}>
        <Button onClick={refresh}>{t('common.refresh')}</Button>
      </PageHeading>
      {error ? (
        <Alert type="error" content={error} />
      ) : invalid ? (
        <Alert
          type="warning"
          content={t('recovery.invalid')}
          action={
            <Link className="bx-link" to="/restore/files" replace>
              {t('recovery.reset')}
            </Link>
          }
        />
      ) : !tasks ? (
        <Spin tip={t('common.loading')} />
      ) : (
        <Empty
          description={
            <div className="bx-recovery-empty">
              {t('recovery.noTasks')}
              <Link className="bx-link" to="/backup/tasks">
                {t('menu.backupTasks')}
              </Link>
            </div>
          }
        />
      )}
    </div>
  )
}

interface TaskProps {
  task: BackupTaskSummary
  tasks: BackupTaskSummary[]
  requested?: number
  onRefreshTasks: () => void
}

function TaskRecovery({ task, tasks, requested, onRefreshTasks }: TaskProps) {
  const [, setParams] = useSearchParams()
  const load = useCallback(
    (before: number | undefined, signal: AbortSignal) => listFilePoints(task.id, before, signal),
    [task.id],
  )
  const points = useRecoveryPages(load)
  const [landing, setLanding] = useState<Destination>()
  const recordId = requested ?? points.items[0]?.id
  // 首次进入后固定版本。列表刷新、新备份或保留策略清理都不能偷偷更换恢复来源。
  useEffect(() => {
    if (!requested && recordId)
      setParams({ taskId: String(task.id), recordId: String(recordId) }, { replace: true })
  }, [requested, recordId, task.id, setParams])
  function navigate(to: Destination) {
    setLanding(to)
    const next = new URLSearchParams({ taskId: String(to.taskId) })
    if (to.recordId) next.set('recordId', String(to.recordId))
    setParams(next)
  }
  return (
    <RecoveryBrowser
      key={recordId ?? 0}
      taskId={task.id}
      tasks={tasks}
      recordId={recordId ?? 0}
      points={points}
      onNavigate={navigate}
      landing={landing?.recordId === recordId ? landing : undefined}
      onRefreshTasks={onRefreshTasks}
    />
  )
}
