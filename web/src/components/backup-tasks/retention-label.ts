import type { TFunction } from 'i18next'
import type { BackupTaskSummary } from '../../types/backup-tasks'

export function retentionLabel(task: BackupTaskSummary, t: TFunction) {
  const tiers = [task.keepDaily, task.keepWeekly, task.keepMonthly, task.keepYearly]
  const names = ['backup.gfsDay', 'backup.gfsWeek', 'backup.gfsMonth', 'backup.gfsYear']
  if (tiers.some(Boolean)) {
    return tiers
      .map((count, i) => (count ? t(names[i], { count }) : ''))
      .filter(Boolean)
      .join(' / ')
  }
  return (
    [
      task.retentionDays > 0 && t('backup.dayCount', { count: task.retentionDays }),
      task.maxBackups > 0 && t('backup.copyCount', { count: task.maxBackups }),
    ]
      .filter(Boolean)
      .join(' / ') || t('backup.noRetention')
  )
}
