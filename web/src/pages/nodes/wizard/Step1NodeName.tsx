import { useTranslation } from 'react-i18next'
import { Radio, Input } from '@arco-design/web-react'

const TextArea = Input.TextArea

export type Mode = 'single' | 'batch'

interface Props {
  mode: Mode
  onModeChange: (m: Mode) => void
  singleName: string
  onSingleNameChange: (v: string) => void
  count: number
  error: string
  batchText: string
  onBatchTextChange: (v: string) => void
}

export function Step1NodeName({
  mode,
  onModeChange,
  count,
  error,
  singleName,
  onSingleNameChange,
  batchText,
  onBatchTextChange,
}: Props) {
  const { t } = useTranslation()
  const showError = !!(mode === 'single' ? singleName : batchText) && !!error
  return (
    <div className="bx-install-result">
      <Radio.Group
        type="button"
        value={mode}
        onChange={(v) => onModeChange(v as Mode)}
        options={[
          { label: t('deploy.single'), value: 'single' },
          { label: t('deploy.batch'), value: 'batch' },
        ]}
      />
      <div className="bx-install-row">
        <label htmlFor="deploy-names">
          {t(mode === 'single' ? 'nodes.label' : 'deploy.names')}
        </label>
        {mode === 'batch' && <span className="bx-install-note">{count} / 50</span>}
      </div>
      {mode === 'single' ? (
        <Input
          id="deploy-names"
          aria-invalid={showError}
          placeholder="prod-db-01"
          value={singleName}
          onChange={onSingleNameChange}
        />
      ) : (
        <TextArea
          id="deploy-names"
          rows={7}
          aria-invalid={showError}
          placeholder={'prod-db-01\nprod-db-02\nprod-web-01'}
          value={batchText}
          onChange={onBatchTextChange}
        />
      )}
      {showError ? (
        <div role="alert" className="bx-install-warning">
          {error}
        </div>
      ) : (
        <div className="bx-install-note">
          {t(mode === 'single' ? 'deploy.singleHelp' : 'deploy.batchHelp')}
        </div>
      )}
    </div>
  )
}
