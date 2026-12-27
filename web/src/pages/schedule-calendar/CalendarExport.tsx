import { Button, Modal, Message } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconDownload } from '../../components/icons'
import { saveBlob } from '../../services/download'
import type { ScheduleCalendar } from '../../types/schedule-calendar'
import { timeRange } from './calendar-query'
import type { calendarScope } from './calendar-scope'
import { calendarFile } from './icalendar'
import './calendar-export.css'

interface Snapshot {
  data: ScheduleCalendar
  scope: ReturnType<typeof calendarScope>
}

export function CalendarExport({
  data,
  scope,
}: {
  data?: ScheduleCalendar
  scope?: Snapshot['scope']
}) {
  const { t } = useTranslation()
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const rows = snapshot?.scope.visible.filter((row) => !row.outsideWindow) ?? []
  const dates = snapshot?.data.dates ?? []
  const selection = snapshot?.scope.selection
  const disabled = !data || data.truncated || !scope?.visible.some((row) => !row.outsideWindow)
  const close = () => setSnapshot(undefined)
  function download() {
    if (!snapshot || !rows.length) return
    try {
      const text = calendarFile(rows, snapshot.data.generatedAt, {
        backup: t('calendar.backup'),
        verify: t('calendar.verify'),
      })
      const name = selection?.date ?? dates[0] + '_' + dates[dates.length - 1]
      saveBlob(
        new Blob([text], { type: 'text/calendar;charset=utf-8' }),
        'backupx-' + name + '.ics',
      )
      close()
    } catch {
      Message.error(t('calendar.exportFailed'))
    }
  }
  return (
    <>
      <Button
        icon={<IconDownload />}
        title={t('calendar.export')}
        aria-label={t('calendar.export')}
        type="primary"
        disabled={disabled}
        onClick={() => data && scope && setSnapshot({ data, scope })}
      >
        <span className="bx-calendar-action-text">{t('calendar.export')}</span>
      </Button>
      {snapshot && (
        <Modal
          visible
          title={t('calendar.export')}
          style={{ width: 'min(440px, calc(100vw - 24px))' }}
          onOk={download}
          onCancel={close}
          okText={t('calendar.download')}
          cancelText={t('common.cancel')}
        >
          <div className="bx-calendar-export">
            <div>
              {selection ? timeRange(selection) : dates[0] + ' – ' + dates[dates.length - 1]} ·{' '}
              {snapshot.data.timeZone}
            </div>
            <div>{t('calendar.exportScope', { total: rows.length })}</div>
            {snapshot.data.issues.length > 0 && <div>{t('calendar.exportPartial')}</div>}
            <div className="bx-muted">{t('calendar.snapshot')}</div>
          </div>
        </Modal>
      )}
    </>
  )
}
