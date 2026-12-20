import { Button, Input } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { isDatabaseBackupTask } from '../../components/backup-tasks/field-config'
import type { BackupTaskPayload } from '../../types/backup-tasks'
import {
  parseTaskRows,
  rowIssue,
  templateLimit,
  wholeInstance,
  type TaskRow,
} from './template-rows'

type Props = {
  payload: BackupTaskPayload
  rows: TaskRow[]
  cancel: () => void
  add: (rows: TaskRow[], first: number) => void
}
export function TemplatePaste({ payload, rows, cancel, add }: Props) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const database = isDatabaseBackupTask(payload.type) && !wholeInstance(payload)
  const parsed = parseTaskRows(text, database)
  const current =
    rows.length === 1 && Object.values(rows[0]).every((v) => v === undefined || v === '')
      ? []
      : rows
  const combined = [...current, ...(parsed.rows ?? [])]
  const issue = rowIssue(combined)
  const error = parsed.issue
    ? t('template.' + parsed.issue)
    : combined.length > templateLimit
      ? t('template.pasteSize')
      : issue
        ? t('template.' + issue.key, { row: issue.row })
        : ''
  const second = t(
    payload.type === 'file'
      ? 'backup.sourcePath'
      : payload.type === 'sqlite'
        ? 'template.sqlite'
        : 'template.host',
  )
  return (
    <div className="bx-template-paste">
      <div>{t('template.pasteHint')}</div>
      <div className="bx-muted">
        {[t('backup.taskName'), second, ...(database ? [t('template.database')] : [])].join(
          '  ·  ',
        )}
      </div>
      <Input.TextArea
        aria-label={t('template.paste')}
        value={text}
        onChange={setText}
        autoSize={{ minRows: 5, maxRows: 10 }}
      />
      {text && error && (
        <div role="alert" className="bx-form-error">
          {error}
        </div>
      )}
      <div className="bx-edit-actions">
        <Button onClick={cancel}>{t('common.cancel')}</Button>
        <Button type="primary" disabled={!!error} onClick={() => add(combined, current.length)}>
          {t('template.append', { count: parsed.rows?.length ?? 0 })}
        </Button>
      </div>
    </div>
  )
}
