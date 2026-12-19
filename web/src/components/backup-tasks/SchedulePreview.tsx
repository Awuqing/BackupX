import { useEffect, useState } from 'react'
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
  const [items, setItems] = useState<ScheduledTrigger[]>()
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    setItems(undefined)
    setError('')
    if (!expr.trim() && !windows.trim()) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      void previewSchedule(expr.trim(), windows.trim(), controller.signal)
        .then((result) => {
          if (!controller.signal.aborted) setItems(result)
        })
        .catch((reason) => {
          if (!controller.signal.aborted) setError(resolveErrorMessage(reason, '无法预览计划'))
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
      {error ? (
        <div className="bx-form-error">
          {error}{' '}
          <button
            type="button"
            className="bx-link"
            onClick={() => setAttempt((value) => value + 1)}
          >
            重试预览
          </button>
        </div>
      ) : !items ? (
        <span>正在预览计划…</span>
      ) : !items.length ? (
        <span>仅手动执行，维护窗口格式有效。</span>
      ) : (
        <details>
          <summary>
            预计触发 {serverTime(items[0].at)}
            {skipped ? (
              <Tag color="orange" size="small">
                未来 {items.length} 次中 {skipped} 次在窗口外
              </Tag>
            ) : (
              <span>查看 {items.length} 次</span>
            )}
          </summary>
          <ol>
            {items.map((item) => (
              <li key={item.at}>
                <time dateTime={item.at}>{serverTime(item.at)}</time>
                {item.outsideWindow ? (
                  <Tag size="small" color="orange">
                    窗口外，跳过
                  </Tag>
                ) : null}
              </li>
            ))}
          </ol>
          <span>按服务器当前时间估算。间隔任务以实际注册时刻为起点，触发后仍需满足运行条件。</span>
        </details>
      )}
    </div>
  )
}
