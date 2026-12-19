import {
  Alert,
  Button,
  Dropdown,
  Empty,
  Input,
  Menu,
  Message,
  Modal,
  Select,
  Table,
  Tag,
  Typography,
} from '@arco-design/web-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { FilterTabs } from '../../components/common/FilterTabs'
import { PageHeading } from '../../components/common/PageHeading'
import {
  IconMore,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconStar,
  IconStarFill,
} from '../../components/icons'
import { getStorageTargetTypeLabel } from '../../components/storage-targets/field-config'
import { StorageTargetFormDrawer } from '../../components/storage-targets/StorageTargetFormDrawer'
import {
  createStorageTarget,
  deleteStorageTarget,
  getStorageTarget,
  startGoogleDriveAuth,
  testSavedStorageTarget,
  testStorageTarget,
  toggleStorageTargetStar,
  updateStorageTarget,
} from '../../services/storage-targets'
import { useAuthStore } from '../../stores/auth'
import type {
  StorageConnectionTestResult,
  StorageTargetDetail,
  StorageTargetPayload,
  StorageTargetSummary,
} from '../../types/storage-targets'
import { resolveErrorMessage } from '../../utils/error'
import { formatDateTime } from '../../utils/format'
import { canWrite } from '../../utils/permissions'
import { StorageCapacity } from './StorageCapacity'
import { matchesTarget, scopeTargets, targetViews } from './storage-filters'
import { useTargetInventory } from './useTargetInventory'
import './storage-targets.css'

export function StorageTargetsPage() {
  const { t } = useTranslation()
  const writable = useAuthStore((state) => canWrite(state.user))
  const { targets, loading, error, usage, refresh, retry, updateFavorite } = useTargetInventory()
  const [params, setParams] = useSearchParams()
  const [submitting, setSubmitting] = useState(false)
  const [testing, setTesting] = useState(false)
  const [busy, setBusy] = useState<number | null>(null)
  const [drawerVisible, setDrawerVisible] = useState(false)
  const [editingTarget, setEditingTarget] = useState<StorageTargetDetail | null>(null)
  const scope = scopeTargets(targets, params)
  const view = targetViews.find((value) => value === params.get('view')) ?? 'all'
  const filtered = scope.filter((item) => matchesTarget(item, usage[item.id], view))
  const pending = scope.filter((target) => target.enabled && usage[target.id] === undefined).length
  const typeLabel = (type: string) =>
    type === 'local_disk' ? t('storage.typeLocalDisk') : getStorageTargetTypeLabel(type)

  function filter(key: string, value?: string) {
    const next = new URLSearchParams(params)
    if (value && !(key === 'view' && value === 'all')) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }
  async function actOnTarget(id: number, action: () => Promise<void>) {
    setBusy(id)
    try {
      await action()
    } catch (reason) {
      Message.error(resolveErrorMessage(reason))
    } finally {
      setBusy(null)
    }
  }
  function openEdit(id: number) {
    void actOnTarget(id, async () => {
      const detail = await getStorageTarget(id)
      setEditingTarget(detail)
      setDrawerVisible(true)
    })
  }
  function closeDrawer() {
    setDrawerVisible(false)
    setEditingTarget(null)
  }
  async function handleSubmit(value: StorageTargetPayload, targetId?: number) {
    setSubmitting(true)
    try {
      if (targetId) await updateStorageTarget(targetId, value)
      else await createStorageTarget(value)
      Message.success(t(targetId ? 'storage.updated' : 'storage.created'))
      closeDrawer()
      await refresh()
    } catch (reason) {
      Message.error(resolveErrorMessage(reason))
    } finally {
      setSubmitting(false)
    }
  }
  function confirmDelete(target: StorageTargetSummary) {
    Modal.confirm({
      title: t('storage.confirm', { name: target.name }),
      okText: t('common.delete'),
      cancelText: t('common.cancel'),
      okButtonProps: { status: 'danger' },
      onOk: () =>
        actOnTarget(target.id, async () => {
          await deleteStorageTarget(target.id)
          Message.success(t('storage.deleted'))
          if (params.has('storageTargetId')) filter('storageTargetId')
          await refresh()
        }),
    })
  }
  async function handleDraftTest(
    value: StorageTargetPayload,
    targetId?: number,
  ): Promise<StorageConnectionTestResult> {
    setTesting(true)
    try {
      return targetId ? await testSavedStorageTarget(targetId) : await testStorageTarget(value)
    } catch (reason) {
      return { success: false, message: resolveErrorMessage(reason) }
    } finally {
      setTesting(false)
      if (targetId) void refresh()
    }
  }
  function handleSavedTest(id: number) {
    void actOnTarget(id, async () => {
      try {
        const result = await testSavedStorageTarget(id)
        if (result.success) Message.success(result.message)
        else Message.error(result.message)
      } finally {
        // 失败也会更新后端测试状态。
        await refresh()
      }
    })
  }
  async function handleGoogleDriveAuth(value: StorageTargetPayload, targetId?: number) {
    try {
      const result = await startGoogleDriveAuth(value, targetId)
      window.open(result.authUrl, '_blank', 'noopener,noreferrer')
    } catch (reason) {
      Message.error(resolveErrorMessage(reason))
    }
  }

  const columns = [
    {
      title: t('storage.target'),
      dataIndex: 'name',
      className: 'bx-row-main',
      render: (_: unknown, item: StorageTargetSummary) => (
        <div className="bx-stack">
          <div className="bx-target-title">
            {writable ? (
              <button
                type="button"
                aria-label={
                  t(item.starred ? 'storage.removeStar' : 'storage.addStar') + ' ' + item.name
                }
                aria-pressed={item.starred}
                disabled={busy !== null}
                onClick={() =>
                  void actOnTarget(item.id, async () =>
                    updateFavorite(await toggleStorageTargetStar(item.id)),
                  )
                }
              >
                {item.starred ? <IconStarFill /> : <IconStar />}
              </button>
            ) : (
              item.starred && <IconStarFill />
            )}
            <span>{item.name}</span>
          </div>
          <div className="bx-actions">
            <Tag size="small" color="arcoblue">
              {typeLabel(item.type)}
            </Tag>
            {!item.enabled && <Tag size="small">{t('storage.disabled')}</Tag>}
          </div>
          {item.description && <span className="bx-muted">{item.description}</span>}
          <span className="bx-muted">
            {t('storage.updatedTime', { time: formatDateTime(item.updatedAt) })}
          </span>
        </div>
      ),
    },
    {
      title: t('storage.connection'),
      dataIndex: 'lastTestStatus',
      render: (_: unknown, item: StorageTargetSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('storage.connection')}</span>
          <Tag
            color={
              item.lastTestStatus === 'success'
                ? 'green'
                : item.lastTestStatus === 'failed'
                  ? 'red'
                  : 'gray'
            }
            size="small"
          >
            {t(
              item.lastTestStatus === 'success'
                ? 'storage.passed'
                : item.lastTestStatus === 'failed'
                  ? 'storage.failedTest'
                  : 'storage.unknown',
            )}
          </Tag>
          {item.lastTestedAt && (
            <time className="bx-muted" dateTime={item.lastTestedAt}>
              {formatDateTime(item.lastTestedAt)}
            </time>
          )}
          {item.lastTestMessage && <span className="bx-muted">{item.lastTestMessage}</span>}
        </div>
      ),
    },
    {
      title: t('storage.usage'),
      dataIndex: 'quotaBytes',
      className: 'bx-usage-cell',
      width: '30%',
      render: (_: unknown, item: StorageTargetSummary) => (
        <>
          <span className="bx-mobile-label">{t('storage.usage')}</span>
          <StorageCapacity
            enabled={item.enabled}
            usage={usage[item.id]}
            quota={item.quotaBytes}
            retry={() => retry(item.id)}
          />
        </>
      ),
    },
    {
      title: t('common.actions'),
      dataIndex: 'actions',
      className: 'bx-row-actions',
      width: writable ? 200 : 153,
      render: (_: unknown, item: StorageTargetSummary) => (
        <div className="bx-stack">
          <div className="bx-actions">
            <Link className="bx-link" to={'/backup/tasks?storageTargetId=' + item.id}>
              {t('storage.tasks')}
            </Link>
            <Link className="bx-link" to={'/backup/records?storageTargetId=' + item.id}>
              {t('storage.primary')}
              {usage[item.id] && ' (' + usage[item.id]?.recordCount + ')'}
            </Link>
            <Link className="bx-link" to={'/replication/records?destTargetId=' + item.id}>
              {t('storage.incomingCopies')}
            </Link>
          </div>
          {writable && (
            <div className="bx-actions">
              <Button
                type="text"
                size="small"
                disabled={busy !== null}
                onClick={() => handleSavedTest(item.id)}
              >
                {t('storage.testConnection')}
              </Button>
              <Button
                type="text"
                size="small"
                disabled={busy !== null}
                onClick={() => openEdit(item.id)}
              >
                {t('common.edit')}
              </Button>
              <Dropdown
                trigger="click"
                position="br"
                droplist={
                  <Menu onClickMenuItem={() => confirmDelete(item)}>
                    <Menu.Item key="delete">
                      <Typography.Text type="error">{t('common.delete')}</Typography.Text>
                    </Menu.Item>
                  </Menu>
                }
              >
                <Button
                  size="small"
                  aria-label={t('storage.more', { name: item.name })}
                  icon={<IconMore />}
                  loading={busy === item.id}
                  disabled={busy !== null}
                />
              </Dropdown>
            </div>
          )}
        </div>
      ),
    },
  ]

  return (
    <div className="bx-page bx-targets">
      <PageHeading title={t('menu.storageTargets')} description={t('storage.intro')}>
        <Button icon={<IconRefresh />} loading={loading} onClick={() => void refresh()}>
          {t('common.refresh')}
        </Button>
        {writable && (
          <Button
            type="primary"
            icon={<IconPlus />}
            disabled={busy !== null}
            onClick={() => {
              setEditingTarget(null)
              setDrawerVisible(true)
            }}
          >
            {t('storage.newTarget')}
          </Button>
        )}
      </PageHeading>
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={() => void refresh()}>{t('common.retry')}</Button>}
        />
      )}
      <section className="bx-panel">
        <FilterTabs
          label={t('common.status')}
          value={view}
          onChange={(value) => filter('view', value)}
          options={targetViews.map((value) => ({
            value,
            label: t('storage.' + value),
            count:
              loading || error
                ? undefined
                : scope.filter((target) => matchesTarget(target, usage[target.id], value)).length,
          }))}
        />
        <div className="bx-tools">
          <div className="bx-search-field">
            <Input
              allowClear
              aria-label={t('storage.filter')}
              placeholder={t('storage.filter')}
              prefix={<IconSearch />}
              value={params.get('q') ?? ''}
              onChange={(value) => filter('q', value)}
            />
          </div>
          <Select
            allowClear
            style={{ width: 166 }}
            aria-label={t('storage.types')}
            placeholder={t('storage.types')}
            options={Array.from(new Set(targets.map((target) => target.type)), (value) => ({
              value,
              label: typeLabel(value),
            }))}
            value={params.get('type') || undefined}
            onChange={(value) => filter('type', value)}
          />
          {params.has('storageTargetId') && (
            <Tag closable onClose={() => filter('storageTargetId')}>
              {t('menu.storageTargets')} #{params.get('storageTargetId')}
            </Tag>
          )}
          {params.toString() && (
            <Button type="text" onClick={() => setParams({}, { replace: true })}>
              {t('common.reset')}
            </Button>
          )}
          {pending > 0 && (
            <span role="status" className="bx-muted">
              {t('storage.querying', { count: pending })}
            </span>
          )}
        </div>
        {view === 'attention' && <div className="bx-target-hint bx-muted">{t('storage.hint')}</div>}
        {!error && (
          <Table<StorageTargetSummary>
            className="bx-data-table"
            rowKey="id"
            border={false}
            loading={loading}
            columns={columns}
            data={filtered}
            pagination={filtered.length > 10 ? { pageSize: 10 } : false}
            noDataElement={
              <Empty
                description={
                  view === 'attention' && pending
                    ? t('storage.usageLoading')
                    : t(params.toString() ? 'storage.noMatch' : 'storage.empty')
                }
              />
            }
          />
        )}
      </section>
      {writable && (
        <StorageTargetFormDrawer
          visible={drawerVisible}
          loading={submitting}
          testing={testing}
          initialValue={editingTarget}
          onCancel={closeDrawer}
          onSubmit={handleSubmit}
          onTest={handleDraftTest}
          onGoogleDriveAuth={handleGoogleDriveAuth}
        />
      )}
    </div>
  )
}
