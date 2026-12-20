import { useState } from 'react'
import { Button, Message } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { IconCopy } from '../../../components/icons'
import { secondsLeft } from '../command-lifetime'

interface Props {
  label: string
  command: string
  expiresAt?: string
  warning?: string
  status?: React.ReactNode
}

export function InstallCommandBlock({ label, command, expiresAt, warning, status }: Props) {
  const { t } = useTranslation()
  const [visible, setVisible] = useState(false)
  function canUse() {
    if (expiresAt === undefined || secondsLeft(expiresAt) > 0) return true
    setVisible(false)
    Message.warning(t('deploy.expired'))
    return false
  }
  async function copy() {
    if (!canUse()) return
    try {
      await navigator.clipboard.writeText(command)
      Message.success(t('access.copied'))
    } catch {
      Message.info(t('deploy.manualCopy'))
    }
  }
  return (
    <div className="bx-install-block" role="group" aria-label={label}>
      <div className="bx-install-row">
        <span>{label}</span>
        <div className="bx-install-buttons">
          {status}
          <Button
            size="small"
            type="text"
            aria-expanded={visible}
            onClick={() => {
              if (visible || canUse()) setVisible(!visible)
            }}
          >
            {t(visible ? 'deploy.hide' : 'deploy.reveal')}
          </Button>
          <Button size="small" icon={<IconCopy />} onClick={copy}>
            {t('deploy.copy')}
          </Button>
        </div>
      </div>
      {warning && <div className="bx-install-warning">{warning}</div>}
      {visible && (
        <textarea
          className="bx-install-text"
          aria-label={label}
          rows={5}
          readOnly
          spellCheck={false}
          value={command}
          onFocus={(event) => event.currentTarget.select()}
        />
      )}
    </div>
  )
}
