import { secondsLeft } from './command-lifetime'
import { shellQuote } from './installCommands'

export interface BatchCommandRow {
  nodeId: number
  nodeName: string
  status: 'ready' | 'failed'
  command: string
  expiresAt: string
  errorMessage?: string
}

export function getExportableBatchRows(rows: BatchCommandRow[], now = Date.now()) {
  return rows.filter(
    (row) =>
      row.status === 'ready' &&
      Number.isSafeInteger(row.nodeId) &&
      row.nodeId > 0 &&
      row.command.trim() &&
      secondsLeft(row.expiresAt, now) > 0,
  )
}

// 命令集只在管理端按 ID 输出一个脚本，不在当前主机执行安装，也不向目标机分发其他节点的链接。
export function buildBatchExport(rows: BatchCommandRow[]) {
  const active = getExportableBatchRows(rows)
  if (!active.length) return ''
  return [
    '#!/bin/sh',
    '# BackupX · Keep this file private on the management host.',
    '# Example: (umask 077 && sh "$0" ' +
      active[0].nodeId +
      ' > agent-' +
      active[0].nodeId +
      '.sh)',
    ...active.map(
      (row) => '# ' + row.nodeId + '  ' + row.nodeName.replace(/[^\p{L}\p{N} ._@-]/gu, ' '),
    ),
    'usage() { echo "Usage: sh $0 NODE_ID > agent.sh" >&2; exit 2; }',
    '[ "$#" -eq 1 ] || usage',
    'case "$1" in',
    ...active.map(
      (row) => `  ${row.nodeId}) printf '%s\\n' '#!/bin/sh' ${shellQuote(row.command)} ;;`,
    ),
    '  *) usage ;;',
    'esac',
    '',
  ].join('\n')
}
