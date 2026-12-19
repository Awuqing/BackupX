import { Button, Input, Select } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconDown, IconDownload, IconSearch } from '../../components/icons'
import { auditExportLimit, auditRange, type AuditFilters } from './audit-filters'
import { useAuditLabels } from './useAuditLabels'
import './audit-filters.css'

interface Props {
  filters: AuditFilters
  apply: (values: AuditFilters) => void
  total: number
  exporting: boolean
  download: () => void
}

const moreFields = ['username', 'clientIp', 'targetType', 'targetId'] as const

export function AuditFiltersForm({ filters, apply, total, exporting, download }: Props) {
  const { t } = useTranslation()
  const labels = useAuditLabels()
  const [draft, setDraft] = useState(filters)
  const [open, setOpen] = useState(
    !!(filters.from || filters.to || moreFields.some((key) => filters[key])),
  )
  const dirty = (Object.keys(draft) as (keyof AuditFilters)[]).some(
    (key) => (draft[key]?.trim() || '') !== (filters[key] || ''),
  )
  function update(values: AuditFilters) {
    setDraft((current) => ({ ...current, ...values }))
  }
  function reset() {
    setDraft({})
    setOpen(false)
    apply({})
  }

  return (
    <form
      className="bx-audit-filter"
      onSubmit={(event) => {
        event.preventDefault()
        apply(draft)
      }}
    >
      <div className="bx-audit-basic">
        <Input
          prefix={<IconSearch />}
          allowClear
          value={draft.keyword || ''}
          maxLength={128}
          aria-label={t('audit.keyword')}
          placeholder={t('audit.keyword')}
          onChange={(keyword) => update({ keyword })}
        />
        {(['category', 'action'] as const).map((key) => (
          <Select
            key={key}
            allowClear
            showSearch
            aria-label={t('audit.' + key)}
            placeholder={t('audit.' + key)}
            value={draft[key] || undefined}
            options={labels[key].options}
            onChange={(value) => update({ [key]: value })}
          />
        ))}
        <Button
          htmlType="button"
          aria-expanded={open}
          aria-controls="audit-extra"
          onClick={() => setOpen((value) => !value)}
        >
          {t(open ? 'audit.less' : 'audit.more')}{' '}
          <IconDown style={{ transform: open ? 'rotate(180deg)' : undefined }} />
        </Button>
      </div>
      <div id="audit-extra" hidden={!open}>
        <div className="bx-audit-fields">
          {moreFields.map((key) => (
            <label key={key}>
              <span>{t('audit.' + key)}</span>
              <Input
                allowClear
                aria-label={t('audit.' + key)}
                value={draft[key] || ''}
                maxLength={128}
                onChange={(value) => update({ [key]: value })}
              />
            </label>
          ))}
          {(['from', 'to'] as const).map((key) => (
            <label key={key}>
              <span>{t('audit.' + key)}</span>
              <input
                type="datetime-local"
                aria-label={t('audit.' + key)}
                step="1"
                value={draft[key] || ''}
                onChange={(event) => update({ [key]: event.target.value })}
              />
            </label>
          ))}
          <div className="bx-actions">
            <Button htmlType="button" onClick={() => update(auditRange(1))}>
              {t('audit.today')}
            </Button>
            <Button htmlType="button" onClick={() => update(auditRange(7))}>
              {t('audit.week')}
            </Button>
          </div>
        </div>
      </div>
      <div className="bx-actions">
        <Button type="primary" htmlType="submit">
          {t('audit.apply')}
        </Button>
        <Button htmlType="button" aria-label={t('common.reset')} onClick={reset}>
          <span className="bx-audit-wide">{t('common.reset')}</span>
          <span className="bx-audit-short">{t('audit.resetShort')}</span>
        </Button>
        <span className="bx-muted" role="status">
          {dirty
            ? t('audit.pending')
            : total > auditExportLimit
              ? t('audit.limit')
              : t('audit.total', { count: total })}
        </span>
        <Button
          htmlType="button"
          icon={<IconDownload />}
          aria-label={t('audit.export')}
          loading={exporting}
          disabled={!total || dirty || exporting}
          onClick={download}
        >
          <span className="bx-audit-wide">{t('audit.export')}</span>
          <span className="bx-audit-short bx-audit-after-icon">CSV</span>
        </Button>
      </div>
    </form>
  )
}
