import { useTranslation } from 'react-i18next'
import { Checkbox, Form, Radio, Select, Input, Typography } from '@arco-design/web-react'
import type { InstallMode, InstallArch, InstallSource } from '../../../types/nodes'
import { AgentConnectionOptions, type AgentConnectionValue } from './AgentConnectionOptions'

const { Text } = Typography

export interface DeployOptions extends AgentConnectionValue {
  mode: InstallMode
  arch: InstallArch
  agentVersion: string
  downloadSrc: InstallSource
  ttlSeconds: number
}

interface Props {
  // null = 拉取中；空串 = 拉取失败（改为手动输入）
  masterVersion: string | null
  value: DeployOptions
  onChange: (v: DeployOptions) => void
  includeEmbedded: boolean
  onEmbeddedChange?: (value: boolean) => void
}

export function Step2DeployOptions({
  masterVersion,
  value,
  onChange,
  includeEmbedded,
  onEmbeddedChange,
}: Props) {
  const { t } = useTranslation()
  const update = (patch: Partial<DeployOptions>) => onChange({ ...value, ...patch })
  const versionKnown = isReleaseVersion(masterVersion)
  const versionLoading = masterVersion === null

  const docker = value.mode === 'docker'
  const tagLabel = t(docker ? 'deploy.image' : 'deploy.version')
  const tag = value.agentVersion.trim()
  const error = tag && !isAgentTag(tag, value.mode)
  return (
    <Form layout="vertical" size="default">
      <Form.Item
        label={t('deploy.mode')}
        extra={docker ? <Text type="warning">{t('deploy.dockerHint')}</Text> : undefined}
      >
        <Radio.Group
          type="button"
          value={value.mode}
          onChange={(v) => update({ mode: v as InstallMode })}
          options={[
            { label: 'systemd', value: 'systemd' },
            { label: 'Docker', value: 'docker' },
            { label: t('deploy.foreground'), value: 'foreground' },
          ]}
        />
      </Form.Item>
      <div className="bx-install-options">
        <Form.Item
          label={tagLabel}
          extra={
            error ? (
              <Text type="error">
                {t(docker ? 'deploy.invalidDocker' : 'deploy.invalidVersion')}
              </Text>
            ) : (
              !versionLoading && (
                <Text type={versionKnown ? 'secondary' : 'warning'}>
                  {versionKnown
                    ? t('deploy.follow', { version: masterVersion })
                    : masterVersion
                      ? t('deploy.sourceVersion', { version: masterVersion })
                      : t('deploy.noVersion')}
                </Text>
              )
            )
          }
        >
          <Input
            aria-label={tagLabel}
            aria-invalid={!!error}
            placeholder={versionLoading ? t('common.loading') : 'v2.6.0'}
            value={value.agentVersion}
            onChange={(v) => update({ agentVersion: v })}
            disabled={versionLoading}
          />
        </Form.Item>
        <Form.Item label={t('deploy.ttl')}>
          <Select
            value={value.ttlSeconds}
            onChange={(v) => update({ ttlSeconds: v as number })}
            options={[
              { label: t('deploy.minutes', { count: 5 }), value: 300 },
              { label: t('deploy.minutes', { count: 15 }), value: 900 },
              { label: t('deploy.hour'), value: 3600 },
              { label: t('deploy.day'), value: 86400 },
            ]}
          />
        </Form.Item>
        {!docker && (
          <>
            <Form.Item label={t('deploy.arch')}>
              <Select
                value={value.arch}
                onChange={(v) => update({ arch: v as InstallArch })}
                options={[
                  { label: t('deploy.auto'), value: 'auto' },
                  { label: 'amd64 (x86_64)', value: 'amd64' },
                  { label: 'arm64 (aarch64)', value: 'arm64' },
                ]}
              />
            </Form.Item>
            <Form.Item
              label={t('deploy.source')}
              extra={
                value.downloadSrc === 'ghproxy' && (
                  <Text type="warning">{t('deploy.mirrorHint')}</Text>
                )
              }
            >
              <Select
                value={value.downloadSrc}
                onChange={(v) => update({ downloadSrc: v as InstallSource })}
                options={[
                  { label: t('deploy.github'), value: 'github' },
                  { label: t('deploy.mirror'), value: 'ghproxy' },
                ]}
              />
            </Form.Item>
          </>
        )}
      </div>
      <AgentConnectionOptions value={value} onChange={(connection) => update(connection)} />
      {onEmbeddedChange && (
        <Form.Item
          extra={
            <Text type={includeEmbedded ? 'warning' : 'secondary'}>{t('deploy.embeddedHint')}</Text>
          }
        >
          <Checkbox checked={includeEmbedded} onChange={onEmbeddedChange}>
            {t('deploy.includeEmbedded')}
          </Checkbox>
        </Form.Item>
      )}
    </Form>
  )
}

export function isReleaseVersion(version: string | null) {
  return (
    !!version &&
    isAgentTag(version) &&
    /^v?\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$/.test(version)
  )
}

export function isAgentTag(tag: string, mode?: InstallMode) {
  // Makefile 的 git describe 默认产物不能直接用作下载地址。
  if (/(?:-dirty|-\d+-g[0-9a-f]+)$/i.test(tag)) return false
  return /^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,63}$/.test(tag) && (mode !== 'docker' || !tag.includes('+'))
}
