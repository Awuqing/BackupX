import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { BackupRecordStatus } from '../../types/backup-records'
import { resolveErrorMessage } from '../../utils/error'

interface RecordDetail {
  id: number
  status: BackupRecordStatus
}

// 只在可见且任务运行时补查。等待上一次请求完成后再计时，慢请求不会相互取消。
export function useRecordDetail<T extends RecordDetail>(
  id: number | undefined,
  load: (id: number, signal: AbortSignal) => Promise<T>,
  onSettled?: () => void,
  delay = 5000,
) {
  const { t } = useTranslation()
  const [record, setRecord] = useState<T>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const refresh = useCallback(() => setAttempt((v) => v + 1), [])
  const running = useRef<number>()
  const current = record?.id === id ? record : undefined
  const isRunning = current?.status === 'running'

  useEffect(() => {
    if (!id) {
      setRecord(undefined)
      setError('')
      running.current = undefined
      return
    }
    if (running.current !== id) running.current = undefined
    const controller = new AbortController()
    const { signal } = controller
    setLoading(true)
    setError('')
    void load(id, signal)
      .then((detail) => {
        if (signal.aborted) return
        setRecord(detail)
        const completed = running.current === id && detail.status !== 'running'
        running.current = detail.status === 'running' ? id : undefined
        if (completed) onSettled?.()
      })
      .catch((reason) => {
        if (!signal.aborted) setError(resolveErrorMessage(reason, t('operations.loadFailed')))
      })
      .finally(() => {
        if (!signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [id, load, attempt, t, onSettled])

  useEffect(() => {
    if (!isRunning || loading) return
    const refreshVisible = () => {
      if (!document.hidden) refresh()
    }
    const timer = window.setTimeout(refreshVisible, delay)
    document.addEventListener('visibilitychange', refreshVisible)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', refreshVisible)
    }
  }, [isRunning, loading, refresh, delay, attempt])

  return { record: current, loading, error, refresh }
}
