import { useTranslation } from 'react-i18next'
import { Metric } from '../../components/common/Metric'
import { IconCheckCircle, IconDashboard, IconSafe, IconStorage } from '../../components/icons'
import type { ComplianceReport } from '../../types/reports'
import { displayRate, formatBytes } from '../../utils/format'
import { evidence } from './report-filters'

export function ReportMetrics({ report }: { report?: ComplianceReport }) {
  const { t } = useTranslation()
  const summary = report?.summary
  let completed = 0
  let running = 0
  let backedUp = 0
  const checks = { failed: 0, missing: 0, running: 0, success: 0 }
  for (const row of report?.tasks ?? []) {
    completed += row.successes + row.failures
    running += row.totalRuns - row.successes - row.failures
    const result = evidence(row)
    if (result !== 'no_backup') {
      checks[result]++
      backedUp++
    }
  }

  return (
    <div className="bx-panel bx-metrics">
      <Metric
        icon={<IconSafe />}
        label={t('reports.compliant')}
        value={summary ? summary.compliantTasks + ' / ' + summary.enabledTasks : '—'}
        detail={
          summary
            ? t('reports.enabled', { enabled: summary.enabledTasks, risk: summary.atRiskTasks })
            : '—'
        }
      />
      <Metric
        icon={<IconDashboard />}
        label={t('reports.rate')}
        value={displayRate(completed ? summary?.overallSuccessRate : null)}
        detail={summary ? t('reports.completed', { count: completed, running }) : '—'}
      />
      <Metric
        icon={<IconCheckCircle />}
        label={t('reports.verified')}
        value={summary ? checks.success + ' / ' + backedUp : '—'}
        detail={summary ? t('reports.checks', checks) : '—'}
      />
      <Metric
        icon={<IconStorage />}
        label={t('reports.bytes')}
        value={summary ? formatBytes(summary.totalProtectedBytes) : '—'}
        detail={
          summary
            ? t('reports.encrypted', { n: summary.encryptedTasks, total: summary.totalTasks })
            : '—'
        }
      />
    </div>
  )
}
