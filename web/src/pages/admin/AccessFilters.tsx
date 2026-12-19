import { Button, Input, Select } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { IconSearch } from '../../components/icons'
import type { useAccessFilters } from './useAccessFilters'

type Props = {
  label: string
  filter: ReturnType<typeof useAccessFilters>['filter']
}
export function AccessFilters({ label, filter }: Props) {
  const { t } = useTranslation()
  return (
    <div className="bx-tools">
      <div className="bx-search-field" style={{ width: 'min(310px, 100%)' }}>
        <Input
          aria-label={label}
          placeholder={label}
          autoComplete="off"
          prefix={<IconSearch />}
          allowClear
          value={filter.search}
          onChange={filter.onSearch}
        />
      </div>
      <Select
        aria-label={t('access.role')}
        value={filter.role}
        placeholder={t('access.allRoles')}
        allowClear
        style={{ width: 144 }}
        options={['admin', 'operator', 'viewer'].map((value) => ({
          value,
          label: t(value === 'admin' ? 'menu.administrator' : 'menu.' + value),
        }))}
        onChange={(role) => filter.change({ role })}
      />
      <Select
        aria-label={t('common.status')}
        value={filter.view}
        placeholder={t('access.allStatus')}
        allowClear
        style={{ width: 175 }}
        options={filter.options.map((value) => ({ value, label: t('access.' + value) }))}
        onChange={(view) => filter.change({ view })}
      />
      {filter.id && <span className="bx-muted">#{filter.id}</span>}
      {filter.active && <Button onClick={filter.reset}>{t('common.reset')}</Button>}
    </div>
  )
}
