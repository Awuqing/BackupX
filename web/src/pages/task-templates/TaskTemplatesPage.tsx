import { Alert, Button, Input, Message, Modal, Select } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { backupTaskTypeOptions } from '../../components/backup-tasks/field-config'
import { PageHeading } from '../../components/common/PageHeading'
import { IconPlus, IconRefresh, IconSearch } from '../../components/icons'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { listBackupTasks } from '../../services/backup-tasks'
import { listNodes } from '../../services/nodes'
import { listStorageTargets } from '../../services/storage-targets'
import {
  deleteTaskTemplate,
  getTaskTemplate,
  listTaskTemplates,
  type TaskTemplateDetail,
  type TaskTemplateSummary,
} from '../../services/task-templates'
import { useAuthStore } from '../../stores/auth'
import type { NodeSummary } from '../../types/nodes'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { resolveErrorMessage } from '../../utils/error'
import { canWrite } from '../../utils/permissions'
import { RecordPagination } from '../backup-records/RecordControls'
import { changeRecordFilter, positiveId, recordPageSizes } from '../backup-records/record-filters'
import { TemplateApplyDrawer } from './TemplateApplyDrawer'
import { TemplateEditor } from './TemplateEditor'
import { TemplateTable } from './TemplateTable'

type Mode = 'edit' | 'apply'
type Overlay = { nodes: NodeSummary[]; targets: StorageTargetSummary[] } & (
  | { mode: 'apply'; detail: TaskTemplateDetail }
  | { mode: 'edit'; detail: TaskTemplateDetail | null; tasks: { id: number; name: string }[] }
)
const events = new Set<string>()
const load = (_: null, signal: AbortSignal) => listTaskTemplates(signal)

export function TaskTemplatesPage() {
  const { t } = useTranslation()
  const write = canWrite(useAuthStore((state) => state.user))
  const [params, setParams] = useSearchParams()
  const { result, refresh, error, loading } = useLiveQuery(
    null,
    load,
    events,
    t('template.loadFailed'),
  )
  const [overlay, setOverlay] = useState<Overlay>()
  const [busy, setBusy] = useState<{ mode: Mode; id?: number }>()
  const [noTarget, setNoTarget] = useState(false)
  const [deleting, setDeleting] = useState<TaskTemplateSummary>()
  const [working, setWorking] = useState(false)
  const request = useRef<AbortController>()
  useEffect(() => () => request.current?.abort(), [])

  const keyword = params.get('q') ?? ''
  const id = positiveId(params.get('templateId'))
  const type = backupTaskTypeOptions.find((item) => item.value === params.get('type'))?.value
  const needle = keyword.trim().toLowerCase()
  const items = (result ?? []).filter(
    (item) =>
      (!id || id === item.id) &&
      (!type || type === (item.taskType === 'pgsql' ? 'postgresql' : item.taskType)) &&
      [item.name, item.description, item.createdBy, item.taskType, '#' + item.id].some((value) =>
        value.toLowerCase().includes(needle),
      ),
  )
  const size = Number(params.get('pageSize'))
  const pageSize = recordPageSizes.includes(size) ? size : 20
  const page = Math.min(
    positiveId(params.get('page')) ?? 1,
    Math.max(1, Math.ceil(items.length / pageSize)),
  )
  function change(values: Record<string, string | number | undefined>) {
    setParams(changeRecordFilter(params, values), { replace: true })
  }
  async function open(mode: Mode, id?: number) {
    if (!write || busy) return
    request.current?.abort()
    const controller = new AbortController()
    const { signal } = controller
    request.current = controller
    setBusy({ mode, id })
    setNoTarget(false)
    try {
      const [detail, nodes, targets, tasks] = await Promise.all([
        id ? getTaskTemplate(id, signal) : null,
        listNodes(signal),
        listStorageTargets(signal),
        mode === 'edit' ? listBackupTasks(signal) : [],
      ])
      if (signal.aborted) return
      if (!id && !targets.some((target) => target.enabled)) {
        setNoTarget(true)
      } else if (mode === 'apply' && detail) {
        setOverlay({ mode, detail, nodes, targets })
      } else {
        setOverlay({ mode: 'edit', detail, nodes, targets, tasks })
      }
    } catch (reason) {
      if (!signal.aborted) Message.error(resolveErrorMessage(reason, t('template.loadFailed')))
    } finally {
      if (!signal.aborted) setBusy(undefined)
    }
  }
  async function remove() {
    if (!deleting || working || !write) return
    setWorking(true)
    try {
      await deleteTaskTemplate(deleting.id)
      setDeleting(undefined)
      refresh()
      Message.success(t('template.removed'))
    } catch (reason) {
      Message.error(resolveErrorMessage(reason, t('template.removeFailed')))
    } finally {
      setWorking(false)
    }
  }
  function close() {
    setOverlay(undefined)
  }
  return (
    <div className="bx-page">
      <PageHeading title={t('menu.templates')} description={t('template.intro')}>
        <Button icon={<IconRefresh />} loading={loading} onClick={refresh}>
          {t('common.refresh')}
        </Button>
        {write && (
          <Button
            type="primary"
            disabled={!!busy}
            loading={busy?.mode === 'edit' && !busy.id}
            icon={<IconPlus />}
            onClick={() => open('edit')}
          >
            {t('template.create')}
          </Button>
        )}
      </PageHeading>
      {noTarget && write && (
        <Alert
          type="info"
          content={t('template.needStorage')}
          action={
            <Link className="bx-link" to="/storage-targets">
              {t('menu.storageTargets')}
            </Link>
          }
        />
      )}
      <section className="bx-panel">
        <div className="bx-tools">
          <div className="bx-search-field" style={{ width: 'min(310px, 100%)' }}>
            <Input
              allowClear
              aria-label={t('template.search')}
              placeholder={t('template.search')}
              prefix={<IconSearch />}
              value={keyword}
              onChange={(q) => change({ q })}
            />
          </div>
          <Select
            aria-label={t('backup.taskType')}
            placeholder={t('template.types')}
            style={{ width: 180 }}
            allowClear
            value={type}
            options={backupTaskTypeOptions.map((option) =>
              option.value === 'file' ? { ...option, label: t('backup.typeFile') } : option,
            )}
            onChange={(type) => change({ type })}
          />
          {id && <span className="bx-muted">#{id}</span>}
          {(id || type || keyword) && (
            <Button onClick={() => setParams({}, { replace: true })}>{t('common.reset')}</Button>
          )}
        </div>
        {error ? (
          <Alert
            type="error"
            content={error}
            action={<Button onClick={refresh}>{t('common.retry')}</Button>}
          />
        ) : (
          <TemplateTable
            items={items.slice((page - 1) * pageSize, page * pageSize)}
            loading={loading && !result}
            busy={busy}
            write={write}
            open={open}
            remove={setDeleting}
          />
        )}
        <RecordPagination result={{ page, pageSize, total: items.length }} change={change} />
      </section>
      {write && overlay?.mode === 'edit' && (
        <TemplateEditor
          {...overlay}
          close={close}
          saved={() => {
            close()
            refresh()
          }}
        />
      )}
      {write && overlay?.mode === 'apply' && <TemplateApplyDrawer {...overlay} close={close} />}
      {write && deleting && (
        <Modal
          visible
          title={t('template.remove')}
          style={{ width: 'min(430px, calc(100vw - 24px))', overflowWrap: 'anywhere' }}
          confirmLoading={working}
          escToExit={!working}
          maskClosable={false}
          closable={!working}
          onCancel={() => setDeleting(undefined)}
          onOk={remove}
          okButtonProps={{ status: 'danger' }}
          cancelButtonProps={{ disabled: working }}
          okText={t('common.delete')}
          cancelText={t('common.cancel')}
        >
          {t('template.removeConfirm', { name: deleting.name })}
        </Modal>
      )}
    </div>
  )
}
