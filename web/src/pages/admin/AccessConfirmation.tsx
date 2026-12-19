import { Modal } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { resolveErrorMessage } from '../../utils/error'

type Props = {
  action: string
  subject: string
  detail: string
  danger?: boolean
  perform: () => Promise<void>
  close: () => void
}
export function AccessConfirmation({ action, subject, detail, danger, perform, close }: Props) {
  const { t } = useTranslation()
  const [working, setWorking] = useState(false)
  const [error, setError] = useState('')
  async function confirm() {
    if (working) return
    setWorking(true)
    setError('')
    try {
      await perform()
      close()
    } catch (reason) {
      setError(resolveErrorMessage(reason, t('common.failed')))
    } finally {
      setWorking(false)
    }
  }
  return (
    <Modal
      visible
      title={action}
      style={{ width: 'min(440px, calc(100vw - 24px))', overflowWrap: 'anywhere' }}
      maskClosable={false}
      escToExit={!working}
      closable={!working}
      confirmLoading={working}
      cancelButtonProps={{ disabled: working }}
      okButtonProps={{ status: danger ? 'danger' : undefined }}
      okText={action}
      cancelText={t('common.cancel')}
      onOk={confirm}
      onCancel={close}
    >
      <div className="bx-stack">
        <span>{subject}</span>
        <span className="bx-muted">{detail}</span>
        {error && (
          <div role="alert" className="bx-form-error">
            {error}
          </div>
        )}
      </div>
    </Modal>
  )
}
