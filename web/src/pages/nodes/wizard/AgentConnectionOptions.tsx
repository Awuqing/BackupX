import { useTranslation } from 'react-i18next'
import i18n from '../../../i18n'
import { Form, Input, Radio, Typography } from '@arco-design/web-react'

const { Text } = Typography

export type ConnectionMode = 'direct' | 'restricted'

export interface AgentConnectionValue {
  connectionMode: ConnectionMode
  agentMasterUrl: string
  proxyUrl: string
  caCertFile: string
}

interface Props {
  value: AgentConnectionValue
  onChange: (value: AgentConnectionValue) => void
}

export function AgentConnectionOptions({ value, onChange }: Props) {
  const { t } = useTranslation()
  const update = (patch: Partial<AgentConnectionValue>) => onChange({ ...value, ...patch })

  return (
    <>
      <Form.Item
        label={t('deploy.network')}
        extra={<Text type="secondary">{t('deploy.networkHelp')}</Text>}
      >
        <Radio.Group
          type="button"
          value={value.connectionMode}
          onChange={(mode) => update({ connectionMode: mode as ConnectionMode })}
          options={[
            { label: t('deploy.direct'), value: 'direct' },
            { label: t('deploy.restricted'), value: 'restricted' },
          ]}
        />
      </Form.Item>

      {value.connectionMode === 'restricted' && (
        <>
          <Form.Item
            label={t('deploy.url')}
            extra={<Text type="secondary">{t('deploy.urlHelp')}</Text>}
          >
            <Input
              aria-label={t('deploy.url')}
              value={value.agentMasterUrl}
              placeholder="http://127.0.0.1:18340"
              onChange={(agentMasterUrl) => update({ agentMasterUrl })}
            />
          </Form.Item>
          <Form.Item
            label={t('deploy.proxy')}
            extra={<Text type="secondary">{t('deploy.proxyHelp')}</Text>}
          >
            <Input
              aria-label={t('deploy.proxy')}
              value={value.proxyUrl}
              placeholder="socks5h://127.0.0.1:1080"
              onChange={(proxyUrl) => update({ proxyUrl })}
            />
          </Form.Item>
          <Form.Item
            label={t('deploy.ca')}
            extra={<Text type="secondary">{t('deploy.caHelp')}</Text>}
          >
            <Input
              aria-label={t('deploy.ca')}
              value={value.caCertFile}
              placeholder="/etc/pki/internal-ca.pem"
              onChange={(caCertFile) => update({ caCertFile })}
            />
          </Form.Item>
        </>
      )}
    </>
  )
}

export function validateAgentConnection(value: AgentConnectionValue) {
  if (value.connectionMode === 'direct') return ''
  const agentMasterUrl = value.agentMasterUrl.trim()
  const proxyUrl = value.proxyUrl.trim()
  const caCertFile = value.caCertFile.trim()

  if (!agentMasterUrl && !proxyUrl && !caCertFile) return i18n.t('deploy.missingNetwork')
  if (agentMasterUrl && !validAddress(agentMasterUrl, false)) return i18n.t('deploy.invalidUrl')
  if (proxyUrl && !validAddress(proxyUrl, true)) return i18n.t('deploy.invalidProxy')
  if (
    caCertFile &&
    (caCertFile.length > 512 ||
      !/^\/(?:[A-Za-z0-9._+-]+\/)*[A-Za-z0-9._+-]+$/.test(caCertFile) ||
      caCertFile.split('/').some((part) => part === '..' || part === '.'))
  )
    return i18n.t('deploy.invalidCa')
  return ''
}

function validAddress(raw: string, proxy: boolean) {
  if (
    new TextEncoder().encode(raw).length > 2048 ||
    !/^[a-z0-9]+:\/\/[^/]/i.test(raw) ||
    /[\s\p{Cc}?"'#`$\\]/u.test(raw)
  )
    return false
  try {
    const parsed = new URL(raw)
    const protocols = proxy ? ['http:', 'https:', 'socks5:', 'socks5h:'] : ['http:', 'https:']
    const authority = raw.slice(raw.indexOf('://') + 3).split('/')[0]
    return (
      protocols.includes(parsed.protocol) &&
      !!parsed.hostname &&
      !authority.includes('@') &&
      (!proxy || /^\w+:\/\/[^/]+\/?$/i.test(raw))
    )
  } catch {
    return false
  }
}
