import { Alert, Button } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconCloudDownload } from '../../components/icons'
import { checkUpdate, type UpdateCheckResult } from '../../services/system'
import { resolveErrorMessage } from '../../utils/error'
import { formatUtcTime } from '../../utils/format'

// 只展示仓库发行页和发行附件地址，更新说明按纯文本呈现。
function releaseLink(raw?: string) {
  if (!raw) return
  try {
    const url = new URL(raw)
    if (
      url.origin === 'https://github.com' &&
      !url.username &&
      !url.password &&
      url.pathname.toLowerCase().startsWith('/awuqing/backupx/releases/')
    )
      return url.href
  } catch {
    return
  }
}

function ReleaseResult({ result }: { result: UpdateCheckResult }) {
  const { t } = useTranslation()
  const release = releaseLink(result.releaseUrl)
  const download = result.hasUpdate && releaseLink(result.downloadUrl)
  const key =
    result.comparable === false ? 'uncomparable' : result.hasUpdate ? 'available' : 'current'
  return (
    <div className="bx-stack">
      <span role="status">
        {t('settings.' + key, { current: result.currentVersion, latest: result.latestVersion })}
      </span>
      <div className="bx-actions">
        {result.publishedAt && (
          <time className="bx-muted" dateTime={result.publishedAt}>
            {formatUtcTime(result.publishedAt)} UTC
          </time>
        )}
        {release && (
          <a className="bx-link" href={release} target="_blank" rel="noopener noreferrer">
            {t('settings.release')}
          </a>
        )}
        {download && (
          <a className="bx-link" href={download} target="_blank" rel="noopener noreferrer">
            {t('settings.binary')}
          </a>
        )}
      </div>
      {result.releaseNotes && (
        <details>
          <summary className="bx-link">{t('settings.notes')}</summary>
          <div className="bx-release-notes">{result.releaseNotes}</div>
        </details>
      )}
    </div>
  )
}

export function ReleaseCheck() {
  const { t } = useTranslation()
  const controller = useRef<AbortController>()
  const [result, setResult] = useState<UpdateCheckResult>()
  const [error, setError] = useState('')
  const [checking, setChecking] = useState(false)
  useEffect(() => () => controller.current?.abort(), [])

  async function check() {
    controller.current?.abort()
    const request = new AbortController()
    controller.current = request
    setChecking(true)
    setError('')
    setResult(undefined)
    try {
      const data = await checkUpdate(request.signal)
      if (request.signal.aborted) return
      if (data.error) setError(data.error)
      else setResult(data)
    } catch (reason) {
      if (!request.signal.aborted) setError(resolveErrorMessage(reason, t('settings.checkFailed')))
    } finally {
      if (!request.signal.aborted) setChecking(false)
    }
  }
  return (
    <section className="bx-panel">
      <div className="bx-panel-heading">
        <h2>{t('settings.updates')}</h2>
        <Button icon={<IconCloudDownload />} loading={checking} onClick={check}>
          {t('settings.check')}
        </Button>
      </div>
      <div className="bx-settings-body">
        {error ? (
          <Alert type="error" content={error} />
        ) : result ? (
          <ReleaseResult result={result} />
        ) : (
          <span className="bx-muted">
            {t(checking ? 'settings.checking' : 'settings.updateHint')}
          </span>
        )}
      </div>
    </section>
  )
}
