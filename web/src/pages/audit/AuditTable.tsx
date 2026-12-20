import { Empty, Table, Tag, Typography } from '@arco-design/web-react'
import type { ColumnProps } from '@arco-design/web-react/es/Table'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { AuditLog } from '../../types/audit'
import { useAuthStore } from '../../stores/auth'
import { isAdmin } from '../../utils/permissions'
import { formatUtcTime } from '../../utils/format'
import { auditTarget, type AuditFilters } from './audit-filters'
import { useAuditLabels } from './useAuditLabels'
import './audit.css'

interface Props {
  items: AuditLog[]
  loading: boolean
  narrow: (values: AuditFilters) => void
}

function AuditDetail({ detail }: { detail: string }) {
  const { t } = useTranslation()
  if (!detail) return <>—</>
  if (detail.length <= 90 && !detail.includes('\n')) return <span>{detail}</span>
  return (
    <details>
      <summary className="bx-link">{t('audit.detail')}</summary>
      <Typography.Text style={{ whiteSpace: 'pre-wrap' }} copyable>
        {detail}
      </Typography.Text>
    </details>
  )
}

export function AuditTable({ items, loading, narrow }: Props) {
  const admin = isAdmin(useAuthStore((s) => s.user))
  const { t } = useTranslation()
  const labels = useAuditLabels()
  const columns: ColumnProps<AuditLog>[] = [
    {
      title: t('audit.when'),
      dataIndex: 'createdAt',
      width: 182,
      render: (_, row) => (
        <div className="bx-stack">
          <time dateTime={row.createdAt}>{formatUtcTime(row.createdAt)}</time>
          <span className="bx-muted">#{row.id} · UTC</span>
        </div>
      ),
    },
    {
      title: t('audit.event'),
      dataIndex: 'action',
      width: '18%',
      render: (_, row) => (
        <div className="bx-stack">
          <button
            className="bx-link"
            type="button"
            onClick={() => narrow({ category: row.category, action: row.action })}
          >
            {labels.action.label(row.action)}
          </button>
          <Tag
            color={
              row.action === 'login_failed' || row.action === 'login_rejected' ? 'red' : 'gray'
            }
            size="small"
          >
            {labels.category.label(row.category)}
          </Tag>
        </div>
      ),
    },
    {
      title: t('audit.who'),
      dataIndex: 'username',
      width: '17%',
      render: (_, row) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('audit.who')}</span>
          {row.username ? (
            <button
              className="bx-link"
              type="button"
              onClick={() => narrow({ username: row.username })}
            >
              {row.username}
            </button>
          ) : (
            '—'
          )}
          {row.clientIp && (
            <button
              className="bx-link bx-muted"
              type="button"
              onClick={() => narrow({ clientIp: row.clientIp })}
            >
              {row.clientIp}
            </button>
          )}
        </div>
      ),
    },
    {
      title: t('audit.target'),
      dataIndex: 'targetName',
      width: '21%',
      render: (_, row) => {
        const to = auditTarget(row, admin)
        const name = row.targetName || labels.category.label(row.targetType) || '—'
        return (
          <div className="bx-stack">
            <span className="bx-mobile-label">{t('audit.target')}</span>
            {to ? (
              <Link className="bx-link" to={to}>
                {name}
              </Link>
            ) : (
              <span>{name}</span>
            )}
            {row.targetType && row.targetId && (
              <button
                className="bx-link bx-muted"
                type="button"
                onClick={() => narrow({ targetType: row.targetType, targetId: row.targetId })}
              >
                {labels.category.label(row.targetType)} #{row.targetId}
              </button>
            )}
          </div>
        )
      },
    },
    {
      title: t('audit.description'),
      dataIndex: 'detail',
      className: 'bx-row-actions',
      render: (_, row) => (
        <div className="bx-stack">
          <AuditDetail detail={row.detail} />
        </div>
      ),
    },
  ]
  return (
    <Table
      className="bx-data-table bx-audit-events"
      rowKey="id"
      data={items}
      columns={columns}
      loading={loading}
      noDataElement={<Empty description={t('audit.none')} />}
      border={false}
      pagination={false}
    />
  )
}
