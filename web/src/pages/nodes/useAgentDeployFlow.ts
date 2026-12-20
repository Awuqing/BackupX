import { useMemo } from 'react'
import i18n from '../../i18n'
import { resolveErrorMessage } from '../../utils/error'
import { reviewNodeNames } from './node-names'
import type { BatchCreateResult, InstallTokenInput, InstallTokenResult } from '../../types/nodes'
import { batchCreateNodes, createInstallToken } from '../../services/nodes'
import { buildAgentInstallCommand } from './installCommands'

export type DeployRowStatus = 'ready' | 'failed'
export type DeployResultStatus = 'ready' | 'partialFailed'

export interface AgentDeployNode {
  id: number
  name: string
}

export interface AgentDeployRow {
  nodeId: number
  nodeName: string
  status: DeployRowStatus
  command: string
  expiresAt: string
  installToken?: InstallTokenResult
  errorMessage?: string
}

export interface AgentDeployResult {
  status: DeployResultStatus
  rows: AgentDeployRow[]
}

interface AgentDeployFlowDeps {
  batchCreateNodes: (names: string[]) => Promise<BatchCreateResult[]>
  createInstallToken: (nodeId: number, input: InstallTokenInput) => Promise<InstallTokenResult>
}

const TOKEN_CONCURRENCY = 4

export function createAgentDeployFlow(deps: AgentDeployFlowDeps) {
  const issueTokenForNode = async (
    node: AgentDeployNode,
    input: InstallTokenInput,
  ): Promise<AgentDeployRow> => {
    try {
      const request = { ...input, includeEmbedded: input.includeEmbedded === true }
      const token = await deps.createInstallToken(node.id, request)
      // 旧版 Master 可能忽略 includeEmbedded，未请求时不保留长期凭据。
      return readyRow(
        node,
        request.includeEmbedded ? token : { ...token, scriptBase64: undefined },
        request,
      )
    } catch (error) {
      return {
        nodeId: node.id,
        nodeName: node.name,
        status: 'failed',
        command: '',
        expiresAt: '',
        errorMessage: resolveErrorMessage(error, i18n.t('deploy.linkFailed')),
      }
    }
  }

  return {
    async submitNewNodes(names: string[], input: InstallTokenInput): Promise<AgentDeployResult> {
      const { names: cleanedNames, error } = reviewNodeNames(names)
      if (error) throw new Error(error)
      const nodes = await deps.batchCreateNodes(cleanedNames)
      const rows = await mapWithConcurrency(nodes, TOKEN_CONCURRENCY, (node) =>
        issueTokenForNode(node, nodes.length > 1 ? { ...input, includeEmbedded: false } : input),
      )
      return resultFromRows(rows)
    },

    async submitExistingNode(
      node: AgentDeployNode,
      input: InstallTokenInput,
    ): Promise<AgentDeployResult> {
      const row = await issueTokenForNode(node, input)
      return resultFromRows([row])
    },

    async regenerateNode(node: AgentDeployNode, input: InstallTokenInput): Promise<AgentDeployRow> {
      return issueTokenForNode(node, input)
    },
  }
}

export function useAgentDeployFlow() {
  return useMemo(() => createAgentDeployFlow({ batchCreateNodes, createInstallToken }), [])
}

function readyRow(
  node: AgentDeployNode,
  token: InstallTokenResult,
  input: InstallTokenInput,
): AgentDeployRow {
  return {
    nodeId: node.id,
    nodeName: node.name,
    status: 'ready',
    command: buildAgentInstallCommand(token.url, token.fallbackUrl, {
      proxyUrl: input.proxyUrl,
      caCertFile: input.caCertFile,
    }),
    expiresAt: token.expiresAt,
    installToken: token,
  }
}

function resultFromRows(rows: AgentDeployRow[]): AgentDeployResult {
  return {
    status: rows.some((row) => row.status === 'failed') ? 'partialFailed' : 'ready',
    rows,
  }
}

async function mapWithConcurrency<T, R>(
  items: T[],
  concurrency: number,
  mapper: (item: T, index: number) => Promise<R>,
): Promise<R[]> {
  const results = new Array<R>(items.length)
  let nextIndex = 0
  const workerCount = Math.min(concurrency, items.length)
  const workers = Array.from({ length: workerCount }, async () => {
    for (;;) {
      const index = nextIndex
      nextIndex += 1
      if (index >= items.length) {
        return
      }
      results[index] = await mapper(items[index], index)
    }
  })
  await Promise.all(workers)
  return results
}
