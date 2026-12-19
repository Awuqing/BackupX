import { Alert, Button, Message } from '@arco-design/web-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

export function RecoveryCodes({ codes, done }: { codes: string[]; done: () => void }) {
  const { t } = useTranslation()
  const area = useRef<HTMLTextAreaElement>(null)
  const [manual, setManual] = useState(false)
  const value = codes.join('\n')
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setManual(false)
      Message.success(t('access.copied'))
    } catch {
      area.current?.focus()
      area.current?.select()
      setManual(true)
    }
  }
  return (
    <section className="bx-security-section">
      <Alert type="warning" content={t('securityCenter.saveHint')} />
      <label className="bx-security-field">
        <span>{t('securityCenter.recovery')}</span>
        <textarea
          className="bx-security-codes"
          ref={area}
          aria-label={t('securityCenter.recovery')}
          value={value}
          rows={codes.length}
          readOnly
          spellCheck={false}
        />
      </label>
      {manual && <span role="status">{t('securityCenter.manualCopy')}</span>}
      <div className="bx-security-actions">
        <Button onClick={copy}>{t('securityCenter.copy')}</Button>
        <Button type="primary" onClick={done}>
          {t('securityCenter.acknowledge')}
        </Button>
      </div>
    </section>
  )
}
