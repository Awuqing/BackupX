import { Input, Select, Typography } from '@arco-design/web-react'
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

export function buildSourceServerOptions(nodes: NodeSummary[] = []) {
  return [
    { label: 'Master 本机', value: 0, disabled: false },
    ...nodes
      .filter((node) => !node.isLocal)
      .map((node) => ({
        label: `${node.name}${node.status === 'online' ? '' : '（离线）'}`,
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
  const options = useMemo(() => buildSourceServerOptions(nodes), [nodes])
  const selectedNode = nodes?.find((node) => node.id === nodeId)
  const isRemote = nodeId > 0 && nodeId !== localNodeId

  const showPool = (!fixedOnly || nodePoolTag) && !isRemote
  const hint = nodePoolTag.trim()
    ? '运行时从匹配标签的在线 Agent 中选择负载最低的节点。'
    : isRemote
      ? `由 ${selectedNode?.name ?? '远程服务器'} 上的 Agent 就地备份并上传。`
      : fixedOnly
        ? '当前备份方式需要固定源服务器。'
        : '默认在本机运行。填写池标签后，任务会在匹配标签的在线 Agent 上运行。'
  return (
    <div>
      <div className="bx-task-pair">
        <div>
          <Typography.Text>源服务器</Typography.Text>
          <Select
            aria-label="源服务器"
            value={nodeId === localNodeId ? 0 : nodeId}
            options={options}
            onChange={(value) => onNodeChange(Number(value ?? 0))}
          />
        </div>
        {showPool && (
          <div>
            <Typography.Text>服务器池标签（可选）</Typography.Text>
            <Input
              aria-label="服务器池标签"
              maxLength={64}
              placeholder="按标签从在线源服务器中选择"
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
