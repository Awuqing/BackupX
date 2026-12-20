import { Input, Select, Typography } from '@arco-design/web-react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { useMemo } from 'react'
import type { NodeSummary } from '../../types/nodes'

interface SourceServerSelectorProps {
  nodeId: number
  nodePoolTag: string
  localNodeId?: number
  fixedOnly?: boolean
  nodes?: NodeSummary[]
  onNodeChange: (nodeId: number) => void
  onNodePoolTagChange: (tag: string) => void
}

export function buildSourceServerOptions(nodes: NodeSummary[] | undefined, t: TFunction) {
  return [
    { label: t('backup.local'), value: 0, disabled: false },
    ...(nodes ?? [])
      .filter((node) => !node.isLocal)
      .map((node) => ({
        label: `${node.name}${node.status === 'online' ? '' : t('template.offline')}`,
        value: node.id,
        disabled: node.status !== 'online',
      })),
  ]
}

export function SourceServerSelector({
  nodeId,
  nodePoolTag,
  localNodeId,
  fixedOnly,
  nodes,
  onNodeChange,
  onNodePoolTagChange,
}: SourceServerSelectorProps) {
  const { t } = useTranslation()
  const options = useMemo(() => buildSourceServerOptions(nodes, t), [nodes, t])
  const selectedNode = nodes?.find((node) => node.id === nodeId)
  const isRemote = nodeId > 0 && nodeId !== localNodeId

  const showPool = (!fixedOnly || nodePoolTag) && !isRemote
  const hint = nodePoolTag.trim()
    ? t('taskForm.poolHint')
    : isRemote
      ? t('taskForm.remoteHint', { name: selectedNode?.name ?? t('taskForm.remoteName') })
      : fixedOnly
        ? t('taskForm.fixedHint')
        : t('taskForm.localHint')
  return (
    <div>
      <div className="bx-task-pair">
        <div>
          <Typography.Text>{t('taskForm.server')}</Typography.Text>
          <Select
            aria-label={t('taskForm.server')}
            value={nodeId === localNodeId ? 0 : nodeId}
            options={options}
            onChange={(value) => onNodeChange(Number(value ?? 0))}
          />
        </div>
        {showPool && (
          <div>
            <Typography.Text>{t('taskForm.poolOptional')}</Typography.Text>
            <Input
              aria-label={t('taskForm.pool')}
              maxLength={64}
              placeholder={t('taskForm.poolExample')}
              value={nodePoolTag}
              onChange={onNodePoolTagChange}
            />
          </div>
        )}
      </div>
      <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 6 }}>
        {hint}
      </Typography.Paragraph>
    </div>
  )
}
