import { Radio } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { VerificationMode } from '../../types/verification-records'

export function supportsVerification(type?: string, pitr = false) {
  return type !== 'sqlserver' && type !== 'mongodb' && !pitr
}

export function supportsDeepMode(type?: string) {
  return type === 'file' || type === 'sqlite'
}

interface Props {
  taskType?: string
  repository?: boolean
  value: VerificationMode
  onChange: (mode: VerificationMode) => void
  disabled?: boolean
}

export function VerificationModePicker({ taskType, repository, value, onChange, disabled }: Props) {
  const { t } = useTranslation()
  const deep = supportsDeepMode(taskType)
  const hint =
    value === 'deep' && deep
      ? taskType === 'sqlite'
        ? 'checks.sqlite'
        : 'checks.files'
      : repository
        ? 'checks.repository'
        : 'checks.quick'
  return (
    <div className="bx-stack">
      <Radio.Group
        aria-label={t('checks.mode')}
        className="bx-actions"
        disabled={disabled}
        value={deep ? value : 'quick'}
        onChange={onChange}
      >
        <Radio value="quick">{t('operations.quick')}</Radio>
        {deep && <Radio value="deep">{t('operations.deep')}</Radio>}
      </Radio.Group>
      <div className="bx-muted" aria-live="polite">
        {t(hint)}
      </div>
    </div>
  )
}
