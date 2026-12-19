import { Alert, Button, Progress, Tag, Typography } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { PageHeading } from '../../components/common/PageHeading'
import { IconDesktop, IconRefresh, IconStorage } from '../../components/icons'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { fetchSystemInfo, type SystemInfo } from '../../services/system'
import { displayRate, formatBytes, formatDuration, formatUtcTime } from '../../utils/format'
import { AuditRetention } from '../audit/AuditRetention'
import { ReleaseCheck } from './ReleaseCheck'
import './settings.css'

const events = new Set<string>()
function load(_query: null, signal: AbortSignal) {
  return fetchSystemInfo(signal)
}

function SystemDetails({ info }: { info: SystemInfo }) {
  const { t, i18n } = useTranslation()
  return (
    <section className="bx-panel">
      <div className="bx-panel-heading">
        <h2>
          <IconDesktop /> {t('settings.master')}
        </h2>
        <Tag color={info.mode === 'release' ? 'green' : 'orange'}>
          {info.mode === 'release' ? t('settings.production') : info.mode || '—'}
        </Tag>
      </div>
      <div className="bx-settings-body">
        <dl className="bx-system-values">
          <dt>{t('settings.version')}</dt>
          <dd>
            <Typography.Text copyable={!!info.version}>{info.version || '—'}</Typography.Text>
          </dd>
          <dt>{t('settings.uptime')}</dt>
          <dd>{formatDuration(info.uptimeSeconds, i18n.language)}</dd>
          <dt>{t('settings.started')}</dt>
          <dd>
            <time dateTime={info.startedAt}>{formatUtcTime(info.startedAt)} UTC</time>
          </dd>
          <dt>{t('settings.path')}</dt>
          <dd>
            <Typography.Text copyable={!!info.databasePath}>
              {info.databasePath || '—'}
            </Typography.Text>
          </dd>
        </dl>
        <Link className="bx-link" to="/nodes?view=outdated">
          {t('settings.agents')}
        </Link>
      </div>
    </section>
  )
}

function SystemDisk({ info }: { info: SystemInfo }) {
  const { t } = useTranslation()
  const { diskTotal, diskUsed, diskFree } = info
  const known = diskTotal > 0 && diskUsed >= 0 && diskFree >= 0
  const used = known ? diskUsed / diskTotal : 0
  const warning = known && (used >= 0.85 || diskFree === 0)
  return (
    <section className="bx-panel">
      <div className="bx-panel-heading">
        <h2>
          <IconStorage /> {t('settings.disk')}
        </h2>
        {warning && <Tag color="red">{t('settings.lowDisk')}</Tag>}
      </div>
      <div className="bx-settings-body">
        {known ? (
          <>
            <div className="bx-disk-usage">
              <span>{t('settings.diskUsage')}</span>
              <span>{displayRate(used)}</span>
            </div>
            <Progress
              percent={Math.min(100, used * 100)}
              color={warning ? '#cc443b' : '#306be5'}
              showText={false}
              size="small"
            />
            <dl className="bx-disk-values">
              {(
                [
                  ['total', diskTotal],
                  ['used', diskUsed],
                  ['free', diskFree],
                ] as const
              ).map(([label, value]) => (
                <div key={label}>
                  <dt>{t('settings.' + label)}</dt>
                  <dd>{formatBytes(value)}</dd>
                </div>
              ))}
            </dl>
          </>
        ) : (
          <Alert type="warning" content={t('settings.unknownDisk')} />
        )}
        <span className="bx-muted">{t('settings.scope')}</span>
        <Link className="bx-link" to="/storage-targets?view=attention">
          {t('settings.targets')}
        </Link>
      </div>
    </section>
  )
}

export function SettingsPage() {
  const { t } = useTranslation()
  const { result, loading, error, refresh } = useLiveQuery(null, load, events, t('settings.failed'))
  return (
    <div className="bx-page">
      <PageHeading title={t('menu.settings')} description={t('settings.intro')}>
        <Button icon={<IconRefresh />} loading={loading} onClick={refresh}>
          {t('common.refresh')}
        </Button>
        <AuditRetention />
      </PageHeading>
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={refresh}>{t('common.retry')}</Button>}
        />
      )}
      {loading && !result && (
        <span className="bx-muted" role="status">
          {t('common.loading')}
        </span>
      )}
      {result && (
        <div className="bx-settings-grid">
          <SystemDetails info={result} />
          <SystemDisk info={result} />
        </div>
      )}
      <ReleaseCheck />
    </div>
  )
}
