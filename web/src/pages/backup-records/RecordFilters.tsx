import { Button, Input, Select } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconSearch } from '../../components/icons'
import { listBackupTasks } from '../../services/backup-tasks'
import { listStorageTargets } from '../../services/storage-targets'
import type { BackupRecordPageQuery } from '../../types/backup-records'
import { backupKinds } from './record-filters'
import './record-filters.css'

interface Props {
  query: BackupRecordPageQuery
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
  const [optionsFailed, setOptionsFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [keyword, setKeyword] = useState(query.q || '')
  const [expanded, setExpanded] = useState(false)
  const activeFilters = [
    query.taskId,
    query.storageTargetId,
    query.backupKind,
    query.locked,
    query.dateFrom,
    query.dateTo,
  ].filter((value) => value != null).length
  const from = query.dateFrom?.slice(0, 10) || ''
  const to = query.dateTo?.slice(0, 10) || ''

  useEffect(() => setKeyword(query.q || ''), [query.q])

  useEffect(() => {
    let active = true
    void Promise.allSettled([listBackupTasks(), listStorageTargets()]).then(
      ([taskList, targetList]) => {
        if (!active) return
        if (taskList.status === 'fulfilled') setTasks(taskList.value.map(toOption))
        if (targetList.status === 'fulfilled') setTargets(targetList.value.map(toOption))
        setOptionsFailed(taskList.status === 'rejected' || targetList.status === 'rejected')
      },
    )
    return () => {
      active = false
    }
  }, [attempt])

  function recentDays(days: number) {
    const now = new Date()
    const end = now.toISOString().slice(0, 10)
    now.setUTCDate(now.getUTCDate() - days + 1)
    onChange({ from: now.toISOString().slice(0, 10), to: end })
  }

  return (
    <div className="bx-record-options" data-expanded={expanded || optionsFailed}>
      <div className="bx-tools bx-record-filters">
        <form
          className="bx-search-field"
          onSubmit={(event) => {
            event.preventDefault()
            onChange({ q: keyword.trim() })
          }}
        >
          <Input
            value={keyword}
            placeholder={t('records.keyword')}
            aria-label={t('records.keyword')}
            maxLength={128}
            allowClear
            onChange={(value) => {
              setKeyword(value)
              if (!value && query.q) onChange({ q: undefined })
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
          style={{ width: 188 }}
          options={tasks}
          value={query.taskId}
          onChange={(taskId) => onChange({ taskId })}
        />
        <Select
          allowClear
          showSearch
          aria-label={t('records.allTargets')}
          placeholder={t('records.allTargets')}
          style={{ width: 168 }}
          options={targets}
          value={query.storageTargetId}
          onChange={(storageTargetId) => onChange({ storageTargetId })}
        />
        <Select
          allowClear
          aria-label={t('records.kind')}
          placeholder={t('records.kind')}
          style={{ width: 146 }}
          options={backupKinds.map((value) => ({ value, label: t('records.' + value) }))}
          value={query.backupKind}
          onChange={(backupKind) => onChange({ backupKind })}
        />
        <Select
          allowClear
          aria-label={t('records.retention')}
          placeholder={t('records.retention')}
          style={{ width: 140 }}
          options={[
            { value: 'true', label: t('records.locked') },
            { value: 'false', label: t('records.unlocked') },
          ]}
          value={query.locked?.toString()}
          onChange={(locked) => onChange({ locked })}
        />
      </div>
      <div className="bx-tools bx-record-dates">
        <input
          type="date"
          aria-label={t('records.from')}
          value={from}
          max={to || undefined}
          onChange={(event) => onChange({ from: event.target.value })}
        />
        <input
          type="date"
          aria-label={t('records.to')}
          value={to}
          min={from || undefined}
          onChange={(event) => onChange({ to: event.target.value })}
        />
        <Button onClick={() => recentDays(1)}>{t('records.today')}</Button>
        <Button onClick={() => recentDays(7)}>{t('records.week')}</Button>
        <Button
          type="text"
          onClick={() => {
            setKeyword('')
            onReset()
          }}
        >
          {t('common.reset')}
        </Button>
        {optionsFailed && (
          <span role="alert">
            {t('records.filterFailed')}{' '}
            <button type="button" className="bx-link" onClick={() => setAttempt(attempt + 1)}>
              {t('common.retry')}
            </button>
          </span>
        )}
      </div>
    </div>
  )
}
