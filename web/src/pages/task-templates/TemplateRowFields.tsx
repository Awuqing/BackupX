import { Input, Select } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { isDatabaseBackupTask } from '../../components/backup-tasks/field-config'
import type { BackupTaskPayload } from '../../types/backup-tasks'
import type { NodeSummary } from '../../types/nodes'
import { defaultSource, wholeInstance, type TaskRow } from './template-rows'

type Props = {
  payload: BackupTaskPayload
  nodes: NodeSummary[]
  row: TaskRow
  needsPassword: boolean
  change: (patch: Partial<TaskRow>) => void
}

export function TemplateRowFields({ payload, nodes, row, change, needsPassword }: Props) {
  const { t } = useTranslation()
  const kind = payload.type
  const file = kind === 'file'
  const localOnly = file && ['differential', 'repository'].includes(payload.backupMode)
  const source = t(
    file ? 'template.paths' : kind === 'sqlite' ? 'template.sqlite' : 'template.host',
  )
  const inherited =
    payload.nodePoolTag ||
    (payload.nodeId
      ? (nodes.find((n) => n.id === payload.nodeId)?.name ?? '#' + payload.nodeId)
      : t('backup.local'))
  const database = isDatabaseBackupTask(kind) && !wholeInstance(payload)
  return (
    <div className="bx-template-fields">
      <div>
        <div>{t('backup.taskName')} *</div>
        <Input
          aria-label={t('backup.taskName')}
          maxLength={100}
          value={row.name}
          onChange={(name) => change({ name })}
          placeholder={t('template.taskHint')}
        />
      </div>
      <div>
        <div>{t('backup.node')}</div>
        <Select
          aria-label={t('backup.node')}
          value={row.nodeId ?? -1}
          onChange={(value) => change({ nodeId: value === -1 ? undefined : Number(value) })}
          options={[
            { label: t('template.inherit', { value: inherited }), value: -1 },
            { label: t('backup.local'), value: 0 },
            ...nodes
              .filter((node) => !node.isLocal && !localOnly)
              .map((node) => ({
                label: node.name + (node.status === 'online' ? '' : t('template.offline')),
                value: node.id,
                disabled: node.status !== 'online',
              })),
          ]}
        />
      </div>
      <div className={database ? undefined : 'bx-template-wide'}>
        <div>{source}</div>
        {file ? (
          <Input.TextArea
            aria-label={source}
            autoSize={{ minRows: 2, maxRows: 5 }}
            value={row.source ?? ''}
            onChange={(source) => change({ source })}
            placeholder={defaultSource(payload)}
          />
        ) : (
          <Input
            aria-label={source}
            maxLength={kind === 'sqlite' ? 500 : 255}
            value={row.source ?? ''}
            onChange={(source) => change({ source })}
            placeholder={defaultSource(payload)}
          />
        )}
      </div>
      {database && (
        <div>
          <div>{t('template.database')}</div>
          <Input
            aria-label={t('template.database')}
            maxLength={255}
            value={row.database ?? ''}
            placeholder={payload.dbName}
            onChange={(database) => change({ database })}
          />
        </div>
      )}
      {needsPassword && (
        <div className="bx-template-wide">
          <div>{t('backup.dbPassword')} *</div>
          <Input.Password
            aria-label={t('backup.dbPassword')}
            autoComplete="new-password"
            maxLength={255}
            value={row.dbPassword ?? ''}
            onChange={(dbPassword) => change({ dbPassword })}
          />
          <div className="bx-muted">{t('template.rowPassword')}</div>
        </div>
      )}
      <div className="bx-template-wide">
        <div>{t('backup.tags')}</div>
        <Input
          aria-label={t('backup.tags')}
          maxLength={500}
          value={row.tags ?? ''}
          onChange={(tags) => change({ tags })}
          placeholder={payload.tags || t('template.tagsHint')}
        />
      </div>
    </div>
  )
}
