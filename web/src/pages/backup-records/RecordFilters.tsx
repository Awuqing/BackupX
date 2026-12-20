import { Button, Input, Message, Select } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconSearch } from '../../components/icons'
import { listBackupTasks } from '../../services/backup-tasks'
import { listNodes } from '../../services/nodes'
import type { OperationQuery } from '../../services/operation-records'
import { listStorageTargets } from '../../services/storage-targets'
import type { BackupRecordPageQuery } from '../../types/backup-records'
import { backupKinds } from './record-filters'
import { RecordDates } from './RecordControls'

interface Props {
  query: BackupRecordPageQuery | OperationQuery
  onChange: (updates: Record<string, string | number | undefined>) => void
  onReset: () => void
}

type Option = { label: string; value: number }
function toOption(item: { id: number; name: string }) {
  return { label: item.name, value: item.id }
}

export function RecordFilters({ query, onChange, onReset }: Props) {
  const { t } = useTranslation()
  const [tasks, setTasks] = useState<Option[]>([])
  const [targets, setTargets] = useState<Option[]>([])
  const [nodes, setNodes] = useState<Option[]>([])
  const [optionsFailed, setOptionsFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const operation = 'kind' in query ? query : undefined
  const backup = 'kind' in query ? undefined : query
  const kind = operation?.kind
  const field = operation ? 'backupRecordId' : 'q'
  const searchLabel = t(operation ? 'records.sourceId' : 'records.keyword')
  const term = String(operation?.backupRecordId ?? backup?.q ?? '')
  const [keyword, setKeyword] = useState(term)
  const [expanded, setExpanded] = useState(false)
  const nodeOptions = [{ value: 0, label: t('backup.local') + ' (#0)' }, ...nodes]
  const scopes = [
    { key: 'nodeId', id: query.nodeId, label: t('backup.node') },
    { key: 'storageTargetId', id: backup?.storageTargetId, label: t('records.primaryStorage') },
    {
      key: 'additionalTargetId',
      id: backup?.additionalTargetId,
      label: t('records.additionalStorage'),
    },
    { key: 'destTargetId', id: operation?.destTargetId, label: t('records.replicaStorage') },
  ].filter((item) => item.id != null)
  const activeFilters = [
    query.taskId,
    query.dateFrom,
    query.dateTo,
    backup?.storageTargetId,
    backup?.additionalTargetId,
    backup?.backupKind,
    backup?.locked,
    query.nodeId,
    operation?.destTargetId,
  ].filter((value) => value != null).length
  useEffect(() => setKeyword(term), [term])

  useEffect(() => {
    const controller = new AbortController()
    const signal = controller.signal
    void Promise.allSettled([
      listBackupTasks(signal),
      !kind || kind === 'replication' ? listStorageTargets(signal) : [],
      !kind || kind === 'restore' ? listNodes(signal) : [],
    ]).then(([taskList, targetList, nodeList]) => {
      if (signal.aborted) return
      if (taskList.status === 'fulfilled') setTasks(taskList.value.map(toOption))
      if (targetList.status === 'fulfilled') setTargets(targetList.value.map(toOption))
      if (nodeList.status === 'fulfilled') setNodes(nodeList.value.map(toOption))
      setOptionsFailed([taskList, targetList, nodeList].some((list) => list.status === 'rejected'))
    })
    return () => controller.abort()
  }, [attempt, kind])

  function submit() {
    const value = keyword.trim()
    if (!operation || !value) {
      onChange({ [field]: value })
      return
    }
    const id = value.replace(/^#/, '')
    if (!/^[1-9][0-9]*$/.test(id) || Number(id) > 4294967295) {
      Message.error(t('records.invalidSource'))
      return
    }
    onChange({ backupRecordId: Number(id) })
  }

  return (
    <div className="bx-record-options" data-expanded={expanded || optionsFailed}>
      <div className="bx-tools bx-record-filters" data-backup={!!backup}>
        <div className="bx-record-identity">
          <form
            className="bx-search-field"
            onSubmit={(event) => {
              event.preventDefault()
              submit()
            }}
          >
            <Input
              value={keyword}
              placeholder={operation ? searchLabel : t('records.keywordHint')}
              aria-label={searchLabel}
              title={searchLabel}
              inputMode={operation ? 'numeric' : undefined}
              maxLength={operation ? 11 : 128}
              allowClear
              onChange={(value) => {
                setKeyword(value)
                if (!value && term) onChange({ [field]: undefined })
              }}
            />
            <Button htmlType="submit" aria-label={t('common.search')} icon={<IconSearch />} />
            <Button
              className="bx-filter-toggle"
              aria-expanded={expanded || optionsFailed}
              onClick={() => setExpanded(!expanded)}
            >
              {t('records.filters')}
              {activeFilters > 0 && ' (' + activeFilters + ')'}
            </Button>
          </form>
          <Select
            allowClear
            showSearch
            aria-label={t('records.allTasks')}
            placeholder={t('records.allTasks')}
            style={{ width: backup ? '100%' : 'min(188px, 100%)' }}
            options={tasks}
            value={query.taskId}
            onChange={(taskId) => onChange({ taskId })}
          />
          {(!kind || kind === 'restore') && (
            <Select
              allowClear
              showSearch
              aria-label={t('records.allNodes')}
              placeholder={t('records.nodeHint')}
              style={{ width: backup ? '100%' : 'min(190px, 100%)' }}
              options={nodeOptions}
              value={query.nodeId}
              onChange={(nodeId) => onChange({ nodeId })}
            />
          )}
          {operation?.kind === 'replication' && (
            <Select
              allowClear
              showSearch
              aria-label={t('records.destinations')}
              placeholder={t('records.destinations')}
              style={{ width: 'min(190px, 100%)' }}
              options={targets}
              value={operation.destTargetId}
              onChange={(destTargetId) => onChange({ destTargetId })}
            />
          )}
        </div>
        {backup && (
          <>
            <div className="bx-record-pair bx-record-targets">
              <Select
                allowClear
                showSearch
                aria-label={t('records.primaryStorage')}
                placeholder={t('records.primaryHint')}
                style={{ width: '100%' }}
                options={targets.filter((target) => target.value !== backup.additionalTargetId)}
                value={backup.storageTargetId}
                onChange={(storageTargetId) => onChange({ storageTargetId })}
              />
              <Select
                allowClear
                showSearch
                aria-label={t('records.additionalStorage')}
                placeholder={t('records.additionalHint')}
                style={{ width: '100%' }}
                options={targets.filter((target) => target.value !== backup.storageTargetId)}
                value={backup.additionalTargetId}
                onChange={(additionalTargetId) => onChange({ additionalTargetId })}
              />
            </div>
            <div className="bx-record-pair bx-record-attributes">
              <Select
                allowClear
                aria-label={t('records.kind')}
                placeholder={t('records.kind')}
                style={{ width: '100%' }}
                options={backupKinds.map((value) => ({ value, label: t('records.' + value) }))}
                value={backup.backupKind}
                onChange={(backupKind) => onChange({ backupKind })}
              />
              <Select
                allowClear
                aria-label={t('records.retention')}
                placeholder={t('records.lockHint')}
                style={{ width: '100%' }}
                options={[
                  { value: 'true', label: t('records.locked') },
                  { value: 'false', label: t('records.unlocked') },
                ]}
                value={backup.locked?.toString()}
                onChange={(locked) => onChange({ locked })}
              />
            </div>
          </>
        )}
        <div className="bx-record-dates">
          <RecordDates query={query} onChange={onChange} />
          <Button
            className="bx-record-reset"
            type="text"
            onClick={() => {
              setKeyword('')
              onReset()
            }}
          >
            {t('common.reset')}
          </Button>
        </div>
        {optionsFailed && (
          <span role="alert" className="bx-record-filter-error">
            {t('records.filterFailed')}{' '}
            <button type="button" className="bx-link" onClick={() => setAttempt(attempt + 1)}>
              {t('common.retry')}
            </button>
          </span>
        )}
      </div>
      {scopes.length > 0 && (
        <div className="bx-record-scope">
          {scopes.map(({ key, id, label }) => {
            const options = key === 'nodeId' ? nodeOptions : targets
            const value = options.find((item) => item.value === id)?.label ?? '#' + id
            const description = label + ' · ' + value
            return (
              <button
                key={key}
                type="button"
                title={description}
                aria-label={t('records.removeScope', { description })}
                onClick={() => onChange({ [key]: undefined })}
              >
                <span>{description}</span>
                <span aria-hidden>×</span>
              </button>
            )
          })}
        </div>
      )}
    </div>
  )
}
