import { Alert, Button, Message } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { AdminDataSection } from '../../components/admin/AdminDataSection'
import { IconPlus, IconRefresh } from '../../components/icons'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import {
  listApiKeys,
  revokeApiKey,
  toggleApiKey,
  type ApiKeySummary,
} from '../../services/api-keys'
import { RecordPagination } from '../backup-records/RecordControls'
import { AccessConfirmation } from './AccessConfirmation'
import { AccessFilters } from './AccessFilters'
import { ApiKeyDialog } from './ApiKeyDialog'
import { ApiKeyTable, type KeyAction } from './ApiKeyTable'
import { keyViews, useKeyClock } from './key-lifecycle'
import { useAccessFilters } from './useAccessFilters'

const events = new Set<string>()
const load = (_: null, signal: AbortSignal) => listApiKeys(signal)

export function ApiKeysPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { loading, result, error, refresh } = useLiveQuery(null, load, events, t('access.loadKeys'))
  const items = result ?? []
  const now = useKeyClock(result)
  const views = keyViews(now)
  const { filter, select, isSelected, pageItems, pagination } = useAccessFilters(items, {
    idField: 'keyId',
    values: (item) => [item.name, item.prefix, item.createdBy],
    views,
  })
  const count = (view: keyof typeof views) => items.filter(views[view]).length
  const [creating, setCreating] = useState(false)
  const [pending, setPending] = useState<{ type: KeyAction; item: ApiKeySummary }>()
  async function perform() {
    if (!pending) return
    const { type, item } = pending
    if (type === 'revoke') await revokeApiKey(item.id)
    else await toggleApiKey(item.id, type === 'disable')
    Message.success(t('access.' + type + 'Done'))
    refresh()
  }
  return (
    <AdminDataSection
      title={t('access.keys')}
      actions={
        <div className="bx-actions">
          <Button icon={<IconRefresh />} loading={loading} onClick={refresh}>
            {t('common.refresh')}
          </Button>
          <Button onClick={() => navigate('/audit?category=api_key')}>
            {t('access.keyAudit')}
          </Button>
          <Button icon={<IconPlus />} type="primary" onClick={() => setCreating(true)}>
            {t('access.issue')}
          </Button>
        </div>
      }
      metrics={[
        {
          label: t('access.totalKeys'),
          value: result ? items.length : '—',
          detail: result ? t('access.unusedCount', { count: count('unused') }) : '—',
          select: () => select(),
          active: !filter.active,
        },
        {
          label: t('access.active'),
          value: result ? count('active') : '—',
          detail: result ? t('access.unlimitedCount', { count: count('unlimited') }) : '—',
          select: () => select('active'),
          active: isSelected('active'),
        },
        {
          label: t('access.expiring'),
          value: result ? count('expiring') : '—',
          detail: t('access.expiringOnly'),
          select: () => select('expiring'),
          active: isSelected('expiring'),
        },
        {
          label: t('access.expired'),
          value: result ? count('expired') : '—',
          detail: result ? t('access.disabledCount', { count: count('disabled') }) : '—',
          select: () => select('expired'),
          active: isSelected('expired'),
        },
      ]}
      toolbar={<AccessFilters label={t('access.searchKeys')} filter={filter} />}
    >
      {error ? (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={refresh}>{t('common.retry')}</Button>}
        />
      ) : (
        <>
          <ApiKeyTable
            items={pageItems}
            now={now}
            loading={loading && !result}
            action={(type, item) => setPending({ type, item })}
          />
          <RecordPagination {...pagination} />
        </>
      )}
      {creating && <ApiKeyDialog close={() => setCreating(false)} created={refresh} />}
      {pending && (
        <AccessConfirmation
          action={t('access.' + pending.type)}
          subject={pending.item.name + ' · ' + pending.item.prefix + '…'}
          danger={pending.type !== 'enable'}
          detail={t('access.' + pending.type + 'Hint')}
          perform={perform}
          close={() => setPending(undefined)}
        />
      )}
    </AdminDataSection>
  )
}
