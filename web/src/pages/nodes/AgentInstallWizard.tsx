import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { resolveErrorMessage } from '../../utils/error'
import { reviewNodeNames } from './node-names'
import { Modal, Steps, Button, Message, Spin } from '@arco-design/web-react'
import { Step1NodeName, type Mode } from './wizard/Step1NodeName'
import {
  Step2DeployOptions,
  isAgentTag,
  isReleaseVersion,
  type DeployOptions,
} from './wizard/Step2DeployOptions'
import { Step3CommandPreview } from './wizard/Step3CommandPreview'
import { BatchCommandTable } from './BatchCommandTable'
import type { BatchCommandRow } from './batch-export'
import type { InstallTokenInput, InstallTokenResult } from '../../types/nodes'
import { useAgentDeployFlow, type AgentDeployRow } from './useAgentDeployFlow'
import { validateAgentConnection } from './wizard/AgentConnectionOptions'

const Step = Steps.Step

interface Props {
  visible: boolean
  onClose: () => void
  onSuccess: () => void
  // null = 正在拉取；空字符串 = 拉取失败（Step2 将展示手动输入框而非 Select）
  masterVersion: string | null
  // 当从节点列表直接点"生成安装命令"时传入，跳过 Step1
  fixedNode?: { id: number; name: string }
}

export function AgentInstallWizard({
  visible,
  onClose,
  onSuccess,
  masterVersion,
  fixedNode,
}: Props) {
  const { t } = useTranslation()
  const [step, setStep] = useState(fixedNode ? 1 : 0)
  const [mode, setMode] = useState<Mode>('single')
  const [singleName, setSingleName] = useState('')
  const [batchText, setBatchText] = useState('')
  const deployFlow = useAgentDeployFlow()
  const [includeEmbedded, setIncludeEmbedded] = useState(false)

  const [deploy, setDeploy] = useState<DeployOptions>({
    mode: 'systemd',
    arch: 'auto',
    agentVersion: isReleaseVersion(masterVersion) ? masterVersion || '' : '',
    downloadSrc: 'github',
    ttlSeconds: 900,
    connectionMode: 'direct',
    agentMasterUrl: '',
    proxyUrl: '',
    caCertFile: '',
  })

  // 当父组件异步拿到 masterVersion 后，同步到 deploy.agentVersion（仅初始为空时）
  useEffect(() => {
    if (masterVersion && isReleaseVersion(masterVersion)) {
      setDeploy((prev) => (prev.agentVersion ? prev : { ...prev, agentVersion: masterVersion }))
    }
  }, [masterVersion])

  // unmount 保护：用户关 Modal / 切页时，已发出的请求完成后不再更新 state
  const mountedRef = useRef(true)
  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const [singleToken, setSingleToken] = useState<InstallTokenResult | null>(null)
  const [singleNodeInfo, setSingleNodeInfo] = useState<{ id: number; name: string } | null>(null)
  const [batchRows, setBatchRows] = useState<BatchCommandRow[]>([])
  const [submitting, setSubmitting] = useState(false)
  const [retrying, setRetrying] = useState<number>()
  const busy = submitting || retrying !== undefined
  const start = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const body = start.current?.closest('.arco-modal-content')
    if (body) body.scrollTop = 0
  }, [step])

  function handleClose() {
    if (!busy) onClose()
  }

  const review = reviewNodeNames(mode === 'single' ? [singleName] : batchText.split(/\r\n?|\n/))

  const handleGenerate = async () => {
    if (submitting) return
    if (!isAgentTag(deploy.agentVersion.trim(), deploy.mode)) {
      Message.warning(
        t(deploy.mode === 'docker' ? 'deploy.invalidDocker' : 'deploy.invalidVersion'),
      )
      return
    }
    const connectionError = validateAgentConnection(deploy)
    if (connectionError) {
      Message.warning(connectionError)
      return
    }
    const installInput = {
      ...toInstallTokenInput(deploy),
      includeEmbedded: mode === 'single' && includeEmbedded,
    }
    setSubmitting(true)
    try {
      if (fixedNode) {
        const result = await deployFlow.submitExistingNode(fixedNode, installInput)
        applySingleOrTableResult(result.rows, fixedNode)
      } else if (mode === 'single') {
        const result = await deployFlow.submitNewNodes([singleName.trim()], installInput)
        applySingleOrTableResult(result.rows)
      } else {
        const result = await deployFlow.submitNewNodes(review.names, installInput)
        if (!mountedRef.current) return
        setBatchRows(toBatchRows(result.rows))
      }
      if (!mountedRef.current) return
      setStep(2)
      onSuccess()
    } catch (e) {
      if (mountedRef.current) Message.error(resolveErrorMessage(e, t('deploy.linkFailed')))
    } finally {
      if (mountedRef.current) setSubmitting(false)
    }
  }

  const regenerateSingle = async () => {
    if (!singleNodeInfo || busy) return
    setSubmitting(true)
    try {
      const row = await deployFlow.regenerateNode(singleNodeInfo, {
        ...toInstallTokenInput(deploy),
        includeEmbedded,
      })
      if (!mountedRef.current) return
      if (row.status === 'ready' && row.installToken) {
        setSingleToken(row.installToken)
      } else {
        Message.error(row.errorMessage || t('deploy.linkFailed'))
      }
    } catch (e) {
      if (mountedRef.current) Message.error(resolveErrorMessage(e, t('deploy.linkFailed')))
    } finally {
      if (mountedRef.current) setSubmitting(false)
    }
  }

  const retryBatchNode = async (row: BatchCommandRow) => {
    if (busy) return
    setRetrying(row.nodeId)
    try {
      const next = await deployFlow.regenerateNode(
        { id: row.nodeId, name: row.nodeName },
        { ...toInstallTokenInput(deploy), includeEmbedded: mode === 'single' && includeEmbedded },
      )
      if (!mountedRef.current) return
      if (mode === 'single') {
        applySingleOrTableResult([next])
        return
      }
      setBatchRows((rows) =>
        rows.map((item) => (item.nodeId === row.nodeId ? toBatchRows([next])[0] : item)),
      )
    } catch (e) {
      if (mountedRef.current) Message.error(resolveErrorMessage(e, t('deploy.linkFailed')))
    } finally {
      if (mountedRef.current) setRetrying(undefined)
    }
  }

  const previewParams = {
    mode: deploy.mode,
    arch: deploy.mode === 'docker' ? 'auto' : deploy.arch,
    agentVersion: deploy.agentVersion.trim(),
    downloadSrc: deploy.mode === 'docker' ? 'github' : deploy.downloadSrc,
    agentMasterUrl: deploy.connectionMode === 'restricted' ? deploy.agentMasterUrl.trim() : '',
    proxyUrl: deploy.connectionMode === 'restricted' ? deploy.proxyUrl.trim() : '',
    caCertFile: deploy.connectionMode === 'restricted' ? deploy.caCertFile.trim() : '',
  }

  // fixedNode 路径下步骤只有 2 步（部署参数 + 安装命令），step 值从 1 开始，
  // Arco Steps.current 从 1 开始。
  const stepsCurrent = fixedNode ? step : step + 1
  const steps = [
    ...(!fixedNode ? [t('deploy.stepNames')] : []),
    t('deploy.stepOptions'),
    t('deploy.stepResult'),
  ]

  return (
    <Modal
      title={fixedNode ? t('deploy.installAt', { name: fixedNode.name }) : t('nodes.add')}
      visible={visible}
      onCancel={handleClose}
      footer={
        <div className="bx-node-wizard-actions">
          {step < 2 ? (
            <>
              <Button disabled={submitting} onClick={handleClose}>
                {t('common.cancel')}
              </Button>
              {step === 1 && !fixedNode && (
                <Button disabled={submitting} onClick={() => setStep(0)}>
                  {t('deploy.back')}
                </Button>
              )}
              {step === 0 ? (
                <Button type="primary" disabled={!!review.error} onClick={() => setStep(1)}>
                  {t('deploy.next')}
                </Button>
              ) : (
                <Button type="primary" onClick={handleGenerate} loading={submitting}>
                  {t('deploy.generate')}
                </Button>
              )}
            </>
          ) : (
            <Button type="primary" onClick={handleClose} disabled={busy}>
              {t('deploy.done')}
            </Button>
          )}
        </div>
      }
      className="bx-node-wizard"
      style={{ width: 'min(760px, calc(100vw - 24px))' }}
      maskClosable={false}
      closable={!busy}
      unmountOnExit
    >
      <div ref={start}>
        <div className="bx-install-steps">
          <Steps current={stepsCurrent} size="small">
            {steps.map((title) => (
              <Step key={title} title={title} />
            ))}
          </Steps>
        </div>
        <div className="bx-install-stage" aria-live="polite">
          <span aria-current="step">
            {stepsCurrent} / {steps.length} · {steps[stepsCurrent - 1]}
          </span>
          <progress aria-label={steps[stepsCurrent - 1]} value={stepsCurrent} max={steps.length} />
        </div>
        {step === 1 && !fixedNode && (
          <div className="bx-install-selection">
            {mode === 'single'
              ? review.names[0]
              : t('deploy.batchCount', { count: review.names.length })}
          </div>
        )}
      </div>

      {submitting && (
        <div style={{ textAlign: 'center', padding: 32 }}>
          <Spin />
        </div>
      )}

      {!submitting && step === 0 && (
        <>
          <Step1NodeName
            mode={mode}
            onModeChange={setMode}
            singleName={singleName}
            onSingleNameChange={setSingleName}
            batchText={batchText}
            count={review.names.length}
            error={review.error}
            onBatchTextChange={setBatchText}
          />
        </>
      )}

      {!submitting && step === 1 && (
        <>
          <Step2DeployOptions
            masterVersion={masterVersion}
            value={deploy}
            onChange={setDeploy}
            includeEmbedded={includeEmbedded}
            onEmbeddedChange={mode === 'single' ? setIncludeEmbedded : undefined}
          />
        </>
      )}

      {!submitting && step === 2 && (
        <>
          {singleToken && singleNodeInfo && (
            <Step3CommandPreview
              nodeId={singleNodeInfo.id}
              nodeName={singleNodeInfo.name}
              token={singleToken}
              previewParams={previewParams}
              onRegenerate={regenerateSingle}
            />
          )}
          {batchRows.length > 0 && (
            <BatchCommandTable rows={batchRows} onRetryNode={retryBatchNode} retrying={retrying} />
          )}
        </>
      )}
    </Modal>
  )

  function applySingleOrTableResult(
    rows: AgentDeployRow[],
    fallbackNode?: { id: number; name: string },
  ) {
    const row = rows[0]
    if (!row || !mountedRef.current) return
    if (row.status === 'ready' && row.installToken) {
      setSingleNodeInfo({
        id: row.nodeId || fallbackNode?.id || 0,
        name: row.nodeName || fallbackNode?.name || '',
      })
      setSingleToken(row.installToken)
      setBatchRows([])
      return
    }
    setSingleNodeInfo(null)
    setSingleToken(null)
    setBatchRows(toBatchRows(rows))
  }
}

function toInstallTokenInput(deploy: DeployOptions): InstallTokenInput {
  return {
    mode: deploy.mode,
    arch: deploy.mode === 'docker' ? 'auto' : deploy.arch,
    agentVersion: deploy.agentVersion.trim(),
    downloadSrc: deploy.mode === 'docker' ? 'github' : deploy.downloadSrc,
    ttlSeconds: deploy.ttlSeconds,
    agentMasterUrl:
      deploy.connectionMode === 'restricted' ? deploy.agentMasterUrl.trim() : undefined,
    proxyUrl: deploy.connectionMode === 'restricted' ? deploy.proxyUrl.trim() : undefined,
    caCertFile: deploy.connectionMode === 'restricted' ? deploy.caCertFile.trim() : undefined,
  }
}

function toBatchRows(rows: AgentDeployRow[]): BatchCommandRow[] {
  return rows.map((row) => ({
    nodeId: row.nodeId,
    nodeName: row.nodeName,
    status: row.status,
    command: row.command,
    expiresAt: row.expiresAt,
    errorMessage: row.errorMessage,
  }))
}
