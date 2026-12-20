import { Alert, Button } from '@arco-design/web-react'
import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cancelGoogleDriveAuth, getStorageTarget } from '../../services/storage-targets'
import type { GoogleDriveAuthStartResult, StorageTargetDetail } from '../../types/storage-targets'
import { listenForDriveTarget } from './drive-events'
import './drive-authorization.css'

interface DriveAuthorizationProps {
  link: GoogleDriveAuthStartResult
  name: string
  targetId?: number
  onBack: () => void
  onSaved: (target: StorageTargetDetail) => Promise<void>
  onRefresh: () => Promise<void>
}

export function DriveAuthorization({
  link,
  name,
  targetId,
  onBack,
  onSaved,
  onRefresh,
}: DriveAuthorizationProps) {
  const { t, i18n } = useTranslation()
  const [error, setError] = useState('')
  const [sync, setSync] = useState(true)
  const [expired, setExpired] = useState(false)
  const [busy, setBusy] = useState(false)
  const mounted = useRef(false)
  const accepting = useRef(false)
  const onSavedRef = useRef(onSaved)
  useEffect(() => {
    onSavedRef.current = onSaved
  }, [onSaved])
  useEffect(() => {
    mounted.current = true
    const ms = Date.parse(link.expiresAt) - Date.now()
    const timer = window.setTimeout(() => setExpired(true), Math.max(ms, 0))
    const stop = listenForDriveTarget(link.flowId, (id) => {
      if (accepting.current || (targetId != null && targetId !== id)) return
      accepting.current = true
      setBusy(true)
      void getStorageTarget(id)
        .then(async (target) => {
          if (!mounted.current) return
          if (target.id !== id || target.type !== 'google_drive' || target.name !== name.trim()) {
            setError('verify')
            return
          }
          await onSavedRef.current(target)
        })
        .catch(() => {
          if (mounted.current) setError('verify')
        })
        .finally(() => {
          accepting.current = false
          if (mounted.current) setBusy(false)
        })
    })
    setSync(Boolean(stop))
    return () => {
      mounted.current = false
      window.clearTimeout(timer)
      stop?.()
    }
  }, [link, name, targetId])

  async function revoke() {
    if (busy) return
    if (expired) {
      onBack()
      return
    }
    setBusy(true)
    setError('')
    try {
      const { cancelled } = await cancelGoogleDriveAuth(
        new URL(link.authUrl).searchParams.get('state')!,
      )
      if (!mounted.current) return
      if (cancelled) onBack()
      else setError('revokeError')
    } catch (reason) {
      if (!mounted.current) return
      if (
        axios.isAxiosError(reason) &&
        reason.response?.data?.code === 'STORAGE_GOOGLE_OAUTH_STATE_INVALID'
      ) {
        setExpired(true)
        setError('used')
      } else setError('revokeError')
    } finally {
      if (mounted.current && !accepting.current) setBusy(false)
    }
  }

  async function reload() {
    setBusy(true)
    try {
      await onRefresh()
    } catch {
      if (mounted.current) setError('reloadError')
    } finally {
      if (mounted.current) setBusy(false)
    }
  }

  return (
    <section className="bx-drive-link" aria-label={t('drive.step')}>
      <div>
        <h3>{t('drive.step')}</h3>
        <p>{t('drive.confirm', { name: name.trim() })}</p>
      </div>
      {!expired && (
        <Button
          type="primary"
          href={link.authUrl}
          target="_blank"
          anchorProps={{ rel: 'noopener noreferrer' }}
        >
          {t('drive.open')}
        </Button>
      )}
      <div role="status">
        <p>
          {expired
            ? t('drive.expired')
            : t('drive.validUntil', {
                time: new Date(link.expiresAt).toLocaleTimeString(i18n.language, {
                  hour: '2-digit',
                  minute: '2-digit',
                  second: '2-digit',
                }),
              })}
        </p>
        <p>{t(sync ? 'drive.sync' : 'drive.manual')}</p>
      </div>
      {error && <Alert type="warning" content={t(`drive.${error}`)} />}
      <div className="bx-drive-controls">
        <Button disabled={busy} onClick={revoke}>
          {t(expired ? 'drive.edit' : 'drive.revoke')}
        </Button>
        <Button disabled={busy} onClick={reload}>
          {t('drive.refresh')}
        </Button>
      </div>
    </section>
  )
}
