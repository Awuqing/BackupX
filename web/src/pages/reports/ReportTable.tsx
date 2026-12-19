import { Empty, Table, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { getBackupTaskTypeLabel } from '../../components/backup-tasks/field-config'
import { IconLock } from '../../components/icons'
import type { ComplianceTaskRow } from '../../types/reports'
import { displayRate, formatBytes, formatUtcTime } from '../../utils/format'
import { evidence } from './report-filters'

const riskColors = { ok: 'green', at_risk: 'red', not_applicable: 'gray' }
const checkColors = {
  success: 'green',
  running: 'arcoblue',
  failed: 'red',
  missing: 'orange',
  no_backup: 'gray',
}

function LastCheck({ row }: { row: ComplianceTaskRow }) {
  const { t } = useTranslation()
  const state = evidence(row)
  return (
    <div className="bx-stack">
      <span className="bx-mobile-label">{t('reports.check')}</span>
      <span className="bx-actions">
        <Tag color={checkColors[state]}>{t('reports.' + state)}</Tag>
        {row.verificationId && row.lastSuccessId ? (
          <Link
            className="bx-link"
            to={
              '/verify/records?verifyId=' +
              row.verificationId +
              '&backupRecordId=' +
              row.lastSuccessId
            }
          >
            {row.verificationMode ? t('operations.' + row.verificationMode) + ' ' : ''}#
            {row.verificationId}
          </Link>
        ) : null}
      </span>
      {row.verificationAt && (
        <time className="bx-muted" dateTime={row.verificationAt}>
          {formatUtcTime(row.verificationAt)}
        </time>
      )}
    </div>
  )
}

function Policy({ row }: { row: ComplianceTaskRow }) {
  const { t } = useTranslation()
  const hours = row.slaHoursRpo
  const detail =
    row.riskReason === 'never_succeeded'
      ? t('reports.never')
      : hours
        ? t(row.riskReason === 'rpo_exceeded' ? 'reports.late' : 'reports.rpo', { hours })
        : t('reports.noRpo')
  return (
    <div className="bx-stack">
      <span className="bx-mobile-label">{t('reports.risk')}</span>
      <Tag color={riskColors[row.risk]}>{t('reports.' + row.risk)}</Tag>
      <span className="bx-muted">{detail}</span>
    </div>
  )
}

export function ReportTable({
  rows,
  loading,
  filtered,
}: {
  rows: ComplianceTaskRow[]
  loading: boolean
  filtered: boolean
}) {
  const { t } = useTranslation()

  const columns = [
    {
      title: t('backup.taskName'),
      dataIndex: 'taskName',
      className: 'bx-row-main',
      width: '24%',
      render: (_: unknown, row: ComplianceTaskRow) => (
        <div className="bx-stack">
          <Link className="bx-link" to={'/backup/tasks?taskId=' + row.taskId}>
            {row.taskName}
          </Link>
          <span className="bx-muted">
            {row.type === 'file' ? t('backup.typeFile') : getBackupTaskTypeLabel(row.type)} ·{' '}
            {row.nodePoolTag
              ? t('backup.poolName', { pool: row.nodePoolTag })
              : row.nodeName || (row.nodeId ? '#' + row.nodeId : t('backup.local'))}
          </span>
          <span className="bx-muted">
            #{row.taskId} ·{' '}
            {row.encrypted ? (
              <>
                <IconLock /> {t('reports.cipher')}
              </>
            ) : (
              t('reports.plain')
            )}
          </span>
        </div>
      ),
    },
    {
      title: t('reports.risk'),
      dataIndex: 'risk',
      width: '16%',
      render: (_: unknown, row: ComplianceTaskRow) => <Policy row={row} />,
    },
    {
      title: t('reports.period'),
      dataIndex: 'totalRuns',
      width: '19%',
      render: (_: unknown, row: ComplianceTaskRow) => {
        const running = row.totalRuns - row.successes - row.failures
        return (
          <div className="bx-stack">
            <span className="bx-mobile-label">{t('reports.period')}</span>
            <Link
              to={'/backup/records?taskId=' + row.taskId}
              className="bx-link"
              title={t('menu.backupRecords')}
            >
              {row.successes + row.failures
                ? displayRate(row.successRate)
                : t('menu.backupRecords')}
            </Link>
            <span className="bx-muted">
              {t('reports.outcomes', { ok: row.successes, failed: row.failures })}
            </span>
            {running > 0 && <span className="bx-muted">{t('reports.active', { n: running })}</span>}
          </div>
        )
      },
    },
    {
      title: t('reports.lastSuccess'),
      dataIndex: 'lastSuccessAt',
      render: (_: unknown, row: ComplianceTaskRow) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('reports.lastSuccess')}</span>
          {row.lastSuccessAt ? (
            <>
              <span className="bx-actions">
                {row.lastSuccessId ? (
                  <Link className="bx-link" to={'/backup/records?recordId=' + row.lastSuccessId}>
                    #{row.lastSuccessId}
                  </Link>
                ) : null}
                {formatBytes(row.protectedBytes)}
              </span>
              <time className="bx-muted" dateTime={row.lastSuccessAt}>
                {formatUtcTime(row.lastSuccessAt)}
              </time>
            </>
          ) : (
            <span className="bx-muted">—</span>
          )}
          {row.lastRecordId && row.lastRecordId !== row.lastSuccessId ? (
            <Link className="bx-link" to={'/backup/records?recordId=' + row.lastRecordId}>
              {t('reports.lastRun', { id: row.lastRecordId })}
            </Link>
          ) : null}
        </div>
      ),
    },
    {
      title: t('reports.check'),
      dataIndex: 'verificationId',
      width: '22%',
      render: (_: unknown, row: ComplianceTaskRow) => <LastCheck row={row} />,
    },
  ]
  return (
    <Table
      className="bx-data-table"
      border={false}
      rowKey="taskId"
      pagination={false}
      loading={loading}
      data={rows}
      columns={columns}
      noDataElement={
        <Empty
          description={t(
            loading ? 'common.loading' : filtered ? 'reports.noMatch' : 'reports.empty',
          )}
        />
      }
    />
  )
}
