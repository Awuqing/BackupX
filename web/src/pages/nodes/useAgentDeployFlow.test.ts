import { describe, expect, it } from 'vitest'
import type { InstallTokenInput, InstallTokenResult } from '../../types/nodes'
import { createAgentDeployFlow } from './useAgentDeployFlow'

function deployOptions(): InstallTokenInput {
  return {
    mode: 'systemd',
    arch: 'auto',
    agentVersion: 'v2.3.1',
    downloadSrc: 'github',
    ttlSeconds: 900,
  }
}

function tokenResult(overrides: Partial<InstallTokenResult> = {}): InstallTokenResult {
  return {
    installToken: 'install-token',
    expiresAt: '2099-01-01T00:00:00Z',
    url: 'https://master.example.com/api/install/install-token',
    fallbackUrl: 'https://master.example.com/install/install-token',
    scriptBase64: 'IyEvYmluL3NoCg==',
    composeUrl: '',
    fallbackComposeUrl: '',
    ...overrides,
  }
}

describe('createAgentDeployFlow', () => {
  it('creates one node then issues one install token', async () => {
    const calls: string[] = []
    const flow = createAgentDeployFlow({
      batchCreateNodes: async (names) => {
        calls.push(`batch:${names.join(',')}`)
        return [{ id: 7, name: names[0] }]
      },
      createInstallToken: async (nodeId) => {
        calls.push(`token:${nodeId}`)
        return tokenResult()
      },
    })

    const result = await flow.submitNewNodes(['prod-a'], deployOptions())

    expect(calls).toEqual(['batch:prod-a', 'token:7'])
    expect(result.status).toBe('ready')
    expect(result.rows).toHaveLength(1)
    expect(result.rows[0]).toMatchObject({
      nodeId: 7,
      nodeName: 'prod-a',
      status: 'ready',
    })
    expect(result.rows[0].command).toContain('/api/install/install-token')
    expect(result.rows[0].installToken?.scriptBase64).toBeUndefined()
  })

  it('only requests a long-lived fallback for an explicit single-node deployment', async () => {
    const requests: boolean[] = []
    const flow = createAgentDeployFlow({
      batchCreateNodes: async (names) => names.map((name, i) => ({ name, id: i + 1 })),
      createInstallToken: async (_id, input) => {
        requests.push(input.includeEmbedded === true)
        return tokenResult()
      },
    })
    const options = { ...deployOptions(), includeEmbedded: true }
    const node = { id: 7, name: 'worker' }
    const first = await flow.submitExistingNode(node, options)
    expect(first.rows[0].installToken?.scriptBase64).toBe('IyEvYmluL3NoCg==')
    const batch = await flow.submitNewNodes(['a', 'b'], options)
    expect(batch.rows.every((row) => row.installToken?.scriptBase64 === undefined)).toBe(true)
    await flow.regenerateNode(node, deployOptions())
    expect(requests).toEqual([true, false, false, false])
  })

  it('returns partialFailed when one batch token request fails', async () => {
    const flow = createAgentDeployFlow({
      batchCreateNodes: async (names) => names.map((name, index) => ({ id: index + 1, name })),
      createInstallToken: async (nodeId) => {
        if (nodeId === 2) {
          throw new Error('token service unavailable')
        }
        return tokenResult({
          installToken: `tok-${nodeId}`,
          url: `https://master.example.com/api/install/tok-${nodeId}`,
        })
      },
    })

    const result = await flow.submitNewNodes(['prod-a', 'prod-b', 'prod-c'], deployOptions())

    expect(result.status).toBe('partialFailed')
    expect(result.rows.map((row) => row.status)).toEqual(['ready', 'failed', 'ready'])
    expect(result.rows[1]).toMatchObject({
      nodeId: 2,
      nodeName: 'prod-b',
      status: 'failed',
      errorMessage: 'token service unavailable',
    })
  })

  it('uses restricted-network options in batch install commands', async () => {
    const flow = createAgentDeployFlow({
      batchCreateNodes: async () => [{ id: 1, name: 'restricted' }],
      createInstallToken: async () =>
        tokenResult({
          url: 'https://master.internal/api/install/install-token',
          fallbackUrl: 'https://master.internal/install/install-token',
        }),
    })
    const result = await flow.submitNewNodes(['restricted'], {
      ...deployOptions(),
      proxyUrl: 'socks5h://127.0.0.1:1080',
      caCertFile: '/etc/backupx-agent/ca.pem',
    })

    expect(result.rows[0].command).toContain("--proxy 'socks5h://127.0.0.1:1080'")
    expect(result.rows[0].command).toContain("--cacert '/etc/backupx-agent/ca.pem'")
  })

  it('rejects duplicate names before creating nodes', async () => {
    const flow = createAgentDeployFlow({
      batchCreateNodes: async () => {
        throw new Error('should not call batchCreateNodes')
      },
      createInstallToken: async () => tokenResult(),
    })

    await expect(flow.submitNewNodes(['prod-a', ' prod-a '], deployOptions())).rejects.toThrow(
      '批次内重复节点名',
    )
  })
})
