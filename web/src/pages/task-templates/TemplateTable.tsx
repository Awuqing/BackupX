import { Button, Empty, Table, Tag } from '@arco-design/web-react'
import type { ColumnProps } from '@arco-design/web-react/es/Table'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { backupTaskTypeOptions } from '../../components/backup-tasks/field-config'
import type { TaskTemplateSummary } from '../../services/task-templates'
import { formatUtcTime } from '../../utils/format'

type Props = {
  items: TaskTemplateSummary[]
  loading: boolean
  busy?: { mode: 'edit' | 'apply'; id?: number }
  write: boolean
  open: (mode: 'edit' | 'apply', id: number) => void
  remove: (item: TaskTemplateSummary) => void
}

export function TemplateTable({ items, loading, busy, write, open, remove }: Props) {
  const { t } = useTranslation()
  const columns: ColumnProps<TaskTemplateSummary>[] = [
    {
      title: t('template.name'),
      dataIndex: 'name',
      className: 'bx-row-main',
      render: (_, item) => {
        const type = item.taskType === 'pgsql' ? 'postgresql' : item.taskType
        return (
          <div className="bx-stack">
            <div className="bx-actions">
              <span>{item.name}</span>
              <Tag size="small">
                {type === 'file'
                  ? t('backup.typeFile')
                  : (backupTaskTypeOptions.find((o) => o.value === type)?.label ?? type)}
              </Tag>
              <span className="bx-muted">#{item.id}</span>
            </div>
            {item.description && <span className="bx-muted">{item.description}</span>}
          </div>
        )
      },
    },
    {
      title: t('template.author'),
      dataIndex: 'createdBy',
      width: '17%',
      render: (_, item) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('template.author')}</span>
          <span>{item.createdBy || '—'}</span>
          <Link className="bx-link" to={'/audit?targetType=task_template&targetId=' + item.id}>
            {t('template.history')}
          </Link>
        </div>
      ),
    },
    {
      title: t('common.updatedAt') + ' (UTC)',
      dataIndex: 'updatedAt',
      width: 178,
      render: (_, item) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('common.updatedAt')} (UTC)</span>
          <time dateTime={item.updatedAt}>{formatUtcTime(item.updatedAt)}</time>
        </div>
      ),
    },
  ]
  if (write)
    columns.push({
      title: t('common.actions'),
      dataIndex: 'id',
      className: 'bx-row-actions',
      width: 226,
      render: (_, item) => (
        <div className="bx-actions">
          <Button
            size="small"
            type="outline"
            disabled={!!busy}
            loading={busy?.id === item.id && busy.mode === 'apply'}
            onClick={() => open('apply', item.id)}
          >
            {t('template.apply')}
          </Button>
          <Button
            size="small"
            type="text"
            disabled={!!busy}
            loading={busy?.id === item.id && busy.mode === 'edit'}
            onClick={() => open('edit', item.id)}
          >
            {t('common.edit')}
          </Button>
          <Button
            size="small"
            type="text"
            disabled={!!busy}
            status="danger"
            onClick={() => remove(item)}
          >
            {t('common.delete')}
          </Button>
        </div>
      ),
    })
  return (
    <Table
      className="bx-data-table"
      rowKey="id"
      border={false}
      columns={columns}
      loading={loading}
      data={items}
      pagination={false}
      noDataElement={<Empty description={t('template.empty')} />}
    />
  )
}
