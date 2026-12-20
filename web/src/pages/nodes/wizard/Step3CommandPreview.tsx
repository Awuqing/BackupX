import { useState } from 'react'
import { formatRemaining, secondsLeft, useInstallClock } from '../command-lifetime'
import { useTranslation } from 'react-i18next'
import { Button, Collapse, Spin, Message, Tag } from '@arco-design/web-react'
import { IconRefresh } from '../../../components/icons'
import { fetchScriptPreview } from '../../../services/nodes'
import type { InstallTokenResult } from '../../../types/nodes'
import {
  buildAgentDownloadCommand,
  buildAgentInstallCommand,
  buildEmbeddedAgentInstallCommand,
} from '../installCommands'
import { InstallCommandBlock } from './InstallCommandBlock'

interface Props {
  nodeId: number
  nodeName: string
  token: InstallTokenResult
  previewParams: {
    mode: string
    arch: string
    agentVersion: string
    downloadSrc: string
    agentMasterUrl?: string
    proxyUrl?: string
    caCertFile?: string
  }
  onRegenerate: () => void
}

export function Step3CommandPreview({
  nodeId,
  nodeName,
  token,
  previewParams,
  onRegenerate,
}: Props) {
  const { t } = useTranslation()
  const remaining = secondsLeft(token.expiresAt, useInstallClock(token.expiresAt))
  const [preview, setPreview] = useState<string>('')
  const [loadingPreview, setLoadingPreview] = useState(false)

  const expired = remaining === 0
  const fetchOptions = { proxyUrl: previewParams.proxyUrl, caCertFile: previewParams.caCertFile }
  const command = buildAgentInstallCommand(token.url, token.fallbackUrl, fetchOptions)
  const fallbackCommand = buildAgentDownloadCommand(token.url, token.fallbackUrl, fetchOptions)
  const embeddedCommand = token.scriptBase64
    ? buildEmbeddedAgentInstallCommand(token.scriptBase64)
    : null

  const loadPreview = async () => {
    if (loadingPreview) return
    setLoadingPreview(true)
    try {
      const text = await fetchScriptPreview(nodeId, previewParams)
      setPreview(text)
    } catch {
      Message.error(t('deploy.previewFailed'))
    } finally {
      setLoadingPreview(false)
    }
  }

  return (
    <div className="bx-install-result">
      <div className="bx-install-row">
        <span>
          #{nodeId} · {nodeName}
        </span>
        <Tag color={expired ? 'gray' : 'green'}>
          {expired
            ? t('deploy.expired')
            : t('deploy.validFor', { time: formatRemaining(remaining) })}
        </Tag>
      </div>
      <div className="bx-install-note">{t('deploy.oneTimeHint')}</div>
      {expired ? (
        <Button type="primary" icon={<IconRefresh />} onClick={onRegenerate}>
          {t('deploy.regenerate')}
        </Button>
      ) : (
        <>
          <InstallCommandBlock
            label={t('deploy.primary')}
            command={command}
            expiresAt={token.expiresAt}
          />
          <InstallCommandBlock
            label={t('deploy.download')}
            command={fallbackCommand}
            expiresAt={token.expiresAt}
          />
        </>
      )}
      {embeddedCommand && (
        <InstallCommandBlock
          label={t('deploy.fallback')}
          warning={t('deploy.embeddedHint')}
          command={embeddedCommand}
        />
      )}
      <Collapse
        bordered={false}
        onChange={(_key, keys) => {
          if (keys.includes('preview') && !preview) void loadPreview()
        }}
      >
        <Collapse.Item name="preview" header={t('deploy.preview')}>
          {loadingPreview ? (
            <Spin />
          ) : preview ? (
            <pre className="bx-install-preview">{preview}</pre>
          ) : (
            <Button onClick={loadPreview}>{t('common.retry')}</Button>
          )}
        </Collapse.Item>
      </Collapse>
    </div>
  )
}
