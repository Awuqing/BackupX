import { Message } from '@arco-design/web-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BackupTaskFormDrawer } from '../../components/backup-tasks/BackupTaskFormDrawer'
import {
  createTaskTemplate,
  updateTaskTemplate,
  type TaskTemplateDetail,
} from '../../services/task-templates'
import type { BackupTaskPayload } from '../../types/backup-tasks'
import type { NodeSummary } from '../../types/nodes'
import type { StorageTargetSummary } from '../../types/storage-targets'

type Props = {
  detail: TaskTemplateDetail | null
  targets: StorageTargetSummary[]
  tasks: { id: number; name: string }[]
  nodes: NodeSummary[]
  close: () => void
  saved: () => void
}

export function TemplateEditor({ detail, targets, nodes, tasks, close, saved }: Props) {
  const { t } = useTranslation()
  const [description, setDescription] = useState(detail?.description ?? '')
  const [saving, setSaving] = useState(false)
  const initialValue = useMemo(
    () =>
      detail
        ? {
            ...detail.payload,
            name: detail.name,
            type: detail.taskType === 'pgsql' ? ('postgresql' as const) : detail.payload.type,
            compression: detail.payload.compression || 'gzip',
            backupMode: detail.payload.backupMode || 'full',
            verifyMode: detail.payload.verifyMode || 'quick',
            maskedFields: detail.maskedFields,
            dbPassword: '',
          }
        : null,
    [detail],
  )
  async function save(value: BackupTaskPayload) {
    if (saving) return
    const name = value.name.trim()
    // 批量应用逐行命名。兼容旧客户端保留示例任务名，避免 128 字的模板名超出任务名限制。
    const example = detail?.payload.name.trim() || Array.from(name).slice(0, 100).join('')
    const input = { name, description: description.trim(), payload: { ...value, name: example } }
    setSaving(true)
    try {
      if (detail)
        await updateTaskTemplate(detail.id, { ...input, expectedUpdatedAt: detail.updatedAt })
      else await createTaskTemplate(input)
      Message.success(t('template.saved'))
      saved()
    } finally {
      setSaving(false)
    }
  }
  return (
    <BackupTaskFormDrawer
      visible
      loading={saving}
      initialValue={initialValue}
      template={{ description, onDescriptionChange: setDescription }}
      storageTargets={targets}
      allTasks={tasks}
      nodes={nodes}
      localNodeId={nodes.find((n) => n.isLocal)?.id}
      onCancel={close}
      onSubmit={save}
    />
  )
}
