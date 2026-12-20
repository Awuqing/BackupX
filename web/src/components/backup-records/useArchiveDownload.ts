import { Message } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  DownloadError,
  saveBackupArchive,
  type DownloadProgress,
} from '../../services/backup-download'
import type { BackupRecordSummary } from '../../types/backup-records'

export function useArchiveDownload(record?: BackupRecordSummary) {
  const { t } = useTranslation()
  const active = useRef<AbortController>()
  const [progress, setProgress] = useState<DownloadProgress>()
  const [error, setError] = useState<DownloadError['kind'] | 'failed'>()
  const id = record?.id

  useEffect(() => {
    setProgress(undefined)
    setError(undefined)
    return () => {
      active.current?.abort()
      active.current = undefined
    }
  }, [id])

  async function start(compatibility = false) {
    if (!record || active.current) return
    const request = new AbortController()
    active.current = request
    setError(undefined)
    setProgress({ loaded: 0 })
    try {
      const result = await saveBackupArchive(
        record,
        request.signal,
        (next) => {
          if (active.current === request) setProgress(next)
        },
        compatibility,
      )
      if (active.current === request && result !== 'cancelled') {
        Message.success(
          t(result === 'saved' ? 'records.downloadSaved' : 'records.downloadHandedOff'),
        )
      }
    } catch (reason) {
      if (active.current === request) {
        setError(reason instanceof DownloadError ? reason.kind : 'failed')
      }
    } finally {
      if (active.current === request) {
        active.current = undefined
        setProgress(undefined)
      }
    }
  }

  function cancel() {
    active.current?.abort()
    active.current = undefined
    setProgress(undefined)
  }

  return { progress, start, cancel, error }
}
