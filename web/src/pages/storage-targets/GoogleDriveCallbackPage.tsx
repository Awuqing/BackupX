import { Button, Spin } from '@arco-design/web-react'
import { IconCheckCircle, IconExclamationCircle, IconStorage } from '@arco-design/web-react/icon'
import axios from 'axios'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router-dom'
import { announceDriveTarget } from '../../components/storage-targets/drive-events'
import { completeGoogleDriveAuth } from '../../services/storage-targets'
import { useAuthStore } from '../../stores/auth'
import type { GoogleDriveCallbackResult } from '../../types/storage-targets'
import './drive-callback.css'

type Outcome =
  | {
      state: 'pending' | 'cancelled' | 'missing' | 'failed' | 'signIn' | 'conflict' | 'wrongAccount'
    }
  | { state: 'complete'; target: { id: number; name: string } }

function failure(error: unknown): Outcome {
  if (axios.isAxiosError(error)) {
    if (error.response?.status === 401) return { state: 'signIn' }
    if (error.response?.status === 403) return { state: 'wrongAccount' }
    if (error.response?.status === 409) return { state: 'conflict' }
  }
  return { state: 'failed' }
}

export function GoogleDriveCallbackPage() {
  const { t } = useTranslation()
  const { key, pathname, search, hash } = useLocation()
  const navigate = useNavigate()
  const authenticated = useAuthStore((s) => s.status === 'authenticated')
  const request = useRef<{ key: string; result: Promise<GoogleDriveCallbackResult> }>()
  const [outcome, setOutcome] = useState<Outcome>({ state: 'pending' })

  useEffect(() => {
    if (search || hash) void navigate(pathname, { replace: true })
    if (!authenticated) {
      setOutcome({ state: 'signIn' })
      return
    }
    // 每次回调只发一次。清除地址栏参数和 StrictMode 再次执行时沿用本页请求。
    if (search && request.current?.key !== key) {
      request.current = undefined
      const params = new URLSearchParams(search)
      const state = params.get('state')?.trim()
      const code = params.get('code')?.trim()
      if (params.has('error')) {
        setOutcome({ state: 'cancelled' })
        return
      }
      if (
        !state ||
        !code ||
        params.getAll('state').length !== 1 ||
        params.getAll('code').length !== 1
      ) {
        setOutcome({ state: 'missing' })
        return
      }
      setOutcome({ state: 'pending' })
      request.current = {
        key,
        result: completeGoogleDriveAuth(state, code).then((target) => {
          announceDriveTarget(target.flowId, target.id)
          return target
        }),
      }
    }
    if (!request.current) {
      setOutcome((old) => (old.state === 'pending' ? { state: 'missing' } : old))
      return
    }
    let active = true
    void request.current.result.then(
      ({ id, name }) => {
        if (active) setOutcome({ state: 'complete', target: { id, name } })
      },
      (error: unknown) => {
        if (active) setOutcome(failure(error))
      },
    )
    return () => {
      active = false
    }
  }, [authenticated, key, pathname, search, hash, navigate])

  const target = outcome.state === 'complete' ? outcome.target : undefined
  const pending = outcome.state === 'pending'
  const action =
    outcome.state === 'signIn'
      ? '/login'
      : target
        ? `/storage-targets?storageTargetId=${target.id}`
        : '/storage-targets'

  return (
    <main className="bx-drive-callback">
      <section aria-labelledby="drive-title">
        <div className="bx-drive-product">
          <IconStorage aria-hidden /> BackupX <span>/</span> Google Drive
        </div>
        <div role="status" aria-live="polite">
          <h1 id="drive-title">
            {pending ? (
              <Spin size={18} />
            ) : target ? (
              <IconCheckCircle className="bx-drive-done" aria-hidden />
            ) : (
              <IconExclamationCircle className="bx-drive-attention" aria-hidden />
            )}
            {t(pending ? 'drive.pending' : target ? 'drive.success' : 'drive.incomplete')}
          </h1>
          {!pending && <p>{t(`drive.${outcome.state}`, { name: target?.name })}</p>}
        </div>
        {!pending && (
          <Button type="primary" onClick={() => navigate(action, { replace: true })}>
            {t(outcome.state === 'signIn' ? 'drive.login' : target ? 'drive.view' : 'drive.back')}
          </Button>
        )}
      </section>
    </main>
  )
}
