import { Alert, Button, Checkbox, Modal } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { rotateNodeToken } from '../../services/nodes'
import type { NodeSummary } from '../../types/nodes'
import { resolveErrorMessage } from '../../utils/error'
import { InstallCommandBlock } from './wizard/InstallCommandBlock'

export function RotateNodeTokenDialog({ node, close }: { node: NodeSummary; close: () => void }) {
  const { t } = useTranslation()
  const [immediate, setImmediate] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<Awaited<ReturnType<typeof rotateNodeToken>>>()

  async function rotate() {
    if (busy || result) return
    setError('')
    setBusy(true)
    try {
      setResult(await rotateNodeToken(node.id, immediate))
    } catch (cause) {
      setError(resolveErrorMessage(cause, t('nodes.rotateFail')))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      visible
      title={result ? t('nodes.rotated') : t('nodes.rotateConfirm', { name: node.name })}
      className="bx-node-wizard"
      style={{ width: 'min(480px, calc(100vw - 24px))' }}
      maskClosable={false}
      closable={!result && !busy}
      escToExit={!result && !busy}
      onCancel={close}
      footer={
        <div className="bx-node-wizard-actions">
          {result ? (
            <Button type="primary" onClick={close}>
              {t('nodes.savedToken')}
            </Button>
          ) : (
            <>
              <Button onClick={close} disabled={busy}>
                {t('common.cancel')}
              </Button>
              <Button
                type="primary"
                status={immediate ? 'danger' : 'default'}
                onClick={rotate}
                loading={busy}
              >
                {t(immediate ? 'nodes.rotateImmediately' : 'nodes.rotate')}
              </Button>
            </>
          )}
        </div>
      }
    >
      <div className="bx-install-result">
        {result ? (
          <>
            <span>
              #{node.id} · {node.name}
            </span>
            {result.previousRevoked ? (
              <span>{t('nodes.revoked')}</span>
            ) : immediate ? (
              <Alert type="warning" content={t('nodes.noConfirmation')} />
            ) : (
              <span>{t('nodes.rotateHint')}</span>
            )}
            <InstallCommandBlock
              label={t('nodes.newToken')}
              command={result.newToken}
              warning={t('nodes.saveToken')}
            />
          </>
        ) : (
          <>
            <span>{t('nodes.linksExpire')}</span>
            <Checkbox checked={immediate} disabled={busy} onChange={setImmediate}>
              {t('nodes.immediate')}
            </Checkbox>
            {immediate ? (
              <Alert type="warning" content={t('nodes.immediateHint')} />
            ) : (
              <span className="bx-install-note">{t('nodes.rotateHint')}</span>
            )}
            {error && (
              <div role="alert" className="bx-install-warning">
                {error}
              </div>
            )}
          </>
        )}
      </div>
    </Modal>
  )
}
