import { Alert, Button, InputNumber } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  previewRetention,
  type RetentionPolicy,
  type RetentionPreview,
} from '../../services/backup-tasks'
import { resolveErrorMessage } from '../../utils/error'
import { PolicySection } from './PolicySection'
import { retentionLabel } from './retention-label'
import { formatBytes } from '../../utils/format'

const limits = ['retentionDays', 'maxBackups'] as const
const tiers = ['keepDaily', 'keepWeekly', 'keepMonthly', 'keepYearly'] as const

interface Props {
  taskId?: number
  value: RetentionPolicy
  onChange: (patch: Partial<RetentionPolicy>) => void
}

export function RetentionFields({ taskId, value, onChange }: Props) {
  const { t } = useTranslation()
  const tiered = tiers.some((key) => value[key] > 0)
  const unlimited = !tiered && limits.every((key) => !value[key])
  const field = (key: keyof RetentionPolicy, disabled = false) => (
    <div className="bx-stack" key={key}>
      <span>{t('backupPolicy.' + key)}</span>
      <InputNumber
        style={{ width: '100%' }}
        aria-label={t('backupPolicy.' + key)}
        value={value[key]}
        disabled={disabled}
        min={0}
        precision={0}
        onChange={(n) => onChange({ [key]: Number(n ?? 0) })}
      />
    </div>
  )
  // 不把任务草稿中的数据库凭据和路径发送给试算接口。
  const { retentionDays, maxBackups, keepDaily, keepWeekly, keepMonthly, keepYearly } = value
  const policy = { retentionDays, maxBackups, keepDaily, keepWeekly, keepMonthly, keepYearly }
  return (
    <div className="bx-task-policy">
      <div className="bx-policy-heading">
        <span>{t('backup.retention')}</span>
        <span className="bx-policy-summary">{retentionLabel(value, t)}</span>
      </div>
      <div className="bx-policy-inputs">{limits.map((key) => field(key, tiered))}</div>
      {!tiered && <span className="bx-muted">{t('backupPolicy.simpleHint')}</span>}
      <PolicySection
        title={t('backupPolicy.tierTitle')}
        summary={t(tiered ? 'common.enabled' : 'common.disabled')}
        initiallyOpen={tiered}
      >
        <span className="bx-muted">
          {t(tiered ? 'backupPolicy.tierOn' : 'backupPolicy.tierHelp')}
        </span>
        <div className="bx-policy-inputs bx-policy-tiers">{tiers.map((key) => field(key))}</div>
      </PolicySection>
      {unlimited && <Alert type="warning" content={t('backupPolicy.unlimited')} />}
      {!!taskId && (
        <Projection
          key={[taskId, ...Object.values(policy)].join('-')}
          id={taskId}
          policy={policy}
        />
      )}
    </div>
  )
}

function Projection({ id, policy }: { id: number; policy: RetentionPolicy }) {
  const { t } = useTranslation()
  const active = useRef<AbortController>()
  const [data, setData] = useState<RetentionPreview>()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => () => active.current?.abort(), [])
  async function simulate() {
    if (active.current) return
    const controller = new AbortController()
    active.current = controller
    setLoading(true)
    setError('')
    setData(undefined)
    try {
      const result = await previewRetention(id, policy, controller.signal)
      if (!controller.signal.aborted) setData(result)
    } catch (cause) {
      if (!controller.signal.aborted) setError(resolveErrorMessage(cause, t('backupPolicy.failed')))
    } finally {
      active.current = undefined
      if (!controller.signal.aborted) setLoading(false)
    }
  }

  return (
    <div className="bx-stack bx-policy-review">
      <Button size="small" type="outline" loading={loading} onClick={() => void simulate()}>
        {t('backupPolicy.simulate')}
      </Button>
      {error && <span role="alert">{error}</span>}
      {data && (
        <div className="bx-stack" role="status">
          <span>
            {data.total
              ? t('backupPolicy.count', {
                  total: data.total,
                  candidates: data.candidates,
                  size: formatBytes(data.candidateSize),
                })
              : t('backupPolicy.empty')}
          </span>
          {!!(data.locked || data.protectedBases) && (
            <span>
              {t('backupPolicy.protected', { locked: data.locked, bases: data.protectedBases })}
            </span>
          )}
          {!!data.protectedShared && (
            <a
              className="bx-link"
              target="_blank"
              rel="noopener noreferrer"
              href={'/backup/records?taskId=' + id + '&conflicts=1'}
            >
              {t('backupPolicy.shared', { count: data.protectedShared })}
            </a>
          )}
          {data.oldestIds.length > 0 && (
            <div className="bx-actions">
              <span>{t('backupPolicy.oldest')}</span>
              {data.oldestIds.map((recordId) => (
                <a
                  key={recordId}
                  className="bx-link"
                  target="_blank"
                  rel="noopener noreferrer"
                  href={'/backup/records?taskId=' + id + '&recordId=' + recordId}
                >
                  #{recordId}
                </a>
              ))}
            </div>
          )}
        </div>
      )}
      <span className="bx-muted">{t('backupPolicy.note')}</span>
    </div>
  )
}
