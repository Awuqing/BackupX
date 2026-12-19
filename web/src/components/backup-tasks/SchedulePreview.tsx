import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Tag } from '@arco-design/web-react'
import { previewSchedule, type ScheduledTrigger } from '../../services/backup-tasks'
import { resolveErrorMessage } from '../../utils/error'
import './schedule-preview.css'

interface Props {
  expr: string
  windows?: string
}

// 使用响应中的 UTC 偏移显示服务器时钟。维护窗口根据服务器时间判断。
function serverTime(value: string) {
  const offset = value.endsWith('Z') ? '' : value.slice(-6)
  return value.slice(0, 19).replace('T', ' ') + ' UTC' + offset
}

export function SchedulePreview({ expr, windows = '' }: Props) {
  const { t } = useTranslation()
  const [items, setItems] = useState<ScheduledTrigger[]>()
  const [error, setError] = useState<string>()
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    setItems(undefined)
    setError(undefined)
    if (!expr.trim() && !windows.trim()) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      void previewSchedule(expr.trim(), windows.trim(), controller.signal)
        .then((result) => {
          if (!controller.signal.aborted) setItems(result)
        })
        .catch((reason) => {
          if (!controller.signal.aborted) setError(resolveErrorMessage(reason, ''))
        })
    }, 400)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [expr, windows, attempt])
  if (!expr.trim() && !windows.trim()) return null
  const skipped = items?.filter((item) => item.outsideWindow).length
  return (
    <div className="bx-schedule-preview" aria-live="polite">
      {error !== undefined ? (
        <div className="bx-form-error">
          {error || t('cron.failed')}{' '}
          <button
            type="button"
            className="bx-link"
            onClick={() => setAttempt((value) => value + 1)}
          >
            {t('cron.retry')}
          </button>
        </div>
      ) : !items ? (
        <span>{t('cron.pending')}</span>
      ) : !items.length ? (
        <span>{t('cron.manualWindow')}</span>
      ) : (
        <details>
          <summary>
            {t('cron.expected', { time: serverTime(items[0].at) })}
            {skipped ? (
              <Tag color="orange" size="small">
                {t('cron.outside', { count: items.length, skipped })}
              </Tag>
            ) : (
              <span>{t('cron.visit', { count: items.length })}</span>
            )}
          </summary>
          <ol>
            {items.map((item) => (
              <li key={item.at}>
                <time dateTime={item.at}>{serverTime(item.at)}</time>
                {item.outsideWindow ? (
                  <Tag size="small" color="orange">
                    {t('cron.skip')}
                  </Tag>
                ) : null}
              </li>
            ))}
          </ol>
          <span>{t('cron.note')}</span>
        </details>
      )}
    </div>
  )
}
