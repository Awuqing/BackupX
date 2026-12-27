import { Drawer, Empty, Pagination } from '@arco-design/web-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { getBackupTaskTypeLabel } from '../../components/backup-tasks/field-config'
import { utcOffset, type CalendarRow } from './calendar'
import { targetLabel, rule } from './calendar-labels'
import { timeRange, type TimeSelection, type CalendarChange } from './calendar-query'
import './calendar-agenda.css'

const pageSize = 20

interface Props {
  rows: CalendarRow[]
  allRows: CalendarRow[]
  generatedAt: string
  selection?: TimeSelection
  page: number
  empty: string
  change: CalendarChange
  onPreview?: (row: CalendarRow) => void
}

function TaskLink({ row }: { row: CalendarRow }) {
  const { t } = useTranslation()
  const { task, kind } = row
  return (
    <div className="bx-stack">
      <Link className="bx-link" title={'#' + task.id} to={'/backup/tasks?taskId=' + task.id}>
        {task.name || '#' + task.id}
      </Link>
      <span className="bx-muted">
        {kind === 'backup'
          ? getBackupTaskTypeLabel(task.type, t)
          : t(task.verifyMode === 'deep' ? 'operations.deep' : 'operations.quick')}
      </span>
    </div>
  )
}

function TriggerStatus({ row, open }: { row: CalendarRow; open: () => void }) {
  const { t } = useTranslation()
  if (row.outsideWindow)
    return (
      <div className="bx-stack">
        <span className="bx-calendar-skipped">{t('calendar.skip')}</span>
        <span className="bx-muted">{row.task.maintenanceWindows}</span>
      </div>
    )
  if (row.simultaneous > 1)
    return (
      <div className="bx-stack">
        <button type="button" className="bx-link bx-calendar-busy" onClick={open}>
          {t('calendar.starts', { total: row.simultaneous })}
        </button>
        {row.sameNode > 1 && (
          <span className="bx-muted">{t('calendar.onNode', { total: row.sameNode })}</span>
        )}
      </div>
    )
  return null
}

function Peers({ rows, onClose }: { rows: CalendarRow[]; onClose: () => void }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const first = (page - 1) * pageSize
  const start = rows[0].at
  return (
    <Drawer
      visible
      width="min(520px,100vw)"
      title={t('calendar.starts', { total: rows.length })}
      onCancel={onClose}
      footer={null}
    >
      <div className="bx-calendar-peers">
        <time dateTime={start}>
          {start.slice(0, 19).replace('T', ' ')} · {utcOffset(start)}
        </time>
        <p className="bx-muted">{t('calendar.peers')}</p>
        {rows.slice(first, first + pageSize).map((row) => (
          <div className="bx-calendar-peer" key={row.taskId + row.kind}>
            <TaskLink row={row} />
            <span className="bx-stack">
              {t('calendar.' + row.kind)}
              <span className="bx-muted">{targetLabel(row.task, row.kind, t)}</span>
            </span>
          </div>
        ))}
        {rows.length > pageSize && (
          <Pagination
            simple
            current={page}
            pageSize={pageSize}
            total={rows.length}
            onChange={setPage}
          />
        )}
      </div>
    </Drawer>
  )
}

export function CalendarAgenda({
  rows,
  allRows,
  generatedAt,
  selection,
  page,
  empty,
  change,
  onPreview,
}: Props) {
  const { t } = useTranslation()
  const [instant, setInstant] = useState<number>()
  const panel = useRef<HTMLElement>(null)
  const peers =
    instant === undefined
      ? []
      : allRows.filter((row) => !row.outsideWindow && row.instant === instant)
  const current = Math.min(page, Math.max(1, Math.ceil(rows.length / pageSize)))
  const first = (current - 1) * pageSize
  function turn(value: number) {
    change({ page: value })
    panel.current?.scrollIntoView?.({ block: 'start' })
  }
  return (
    <section ref={panel} className="bx-panel bx-calendar-agenda">
      <div className="bx-panel-heading">
        <div className="bx-actions">
          <h2>{selection ? timeRange(selection) : t('calendar.agenda')}</h2>
          <span aria-live="polite" className="bx-muted">
            {t('calendar.count', { total: rows.length })}
          </span>
          {selection && (
            <button type="button" className="bx-link" onClick={() => change({ date: undefined })}>
              {t('calendar.clearTime')}
            </button>
          )}
        </div>
        {rows.length > pageSize && (
          <Pagination
            simple
            size="small"
            current={current}
            total={rows.length}
            pageSize={pageSize}
            onChange={turn}
          />
        )}
      </div>
      {!rows.length ? (
        <div className="bx-calendar-empty">
          <Empty description={empty} />
        </div>
      ) : (
        <>
          <div className="bx-calendar-row bx-calendar-columns" aria-hidden="true">
            <span>{t('calendar.trigger')}</span>
            <span>{t('calendar.task')}</span>
            <span>{t('calendar.where')}</span>
            <span>{t('common.actions')}</span>
          </div>
          <ul>
            {rows.slice(first, first + pageSize).map((row) => {
              const { task, kind, at } = row
              return (
                <li key={at + kind + task.id} className="bx-calendar-row">
                  <div className="bx-stack">
                    <time dateTime={at} title={at}>
                      {!selection && row.date.slice(5).replace('-', '/') + ' · '}
                      {at.slice(11, at.slice(17, 19) === '00' ? 16 : 19)}
                      {utcOffset(at) !== utcOffset(generatedAt) && ' ' + utcOffset(at)}
                    </time>
                    <TriggerStatus row={row} open={() => setInstant(row.instant)} />
                  </div>
                  <TaskLink row={row} />
                  <div className="bx-stack">
                    <span>
                      <span className="bx-calendar-kind" data-kind={kind} title={rule(task, kind)}>
                        {t('calendar.' + kind)}
                      </span>{' '}
                      · {targetLabel(task, kind, t)}
                    </span>
                  </div>
                  <div className="bx-actions">
                    <Link
                      className="bx-link"
                      to={
                        (kind === 'backup' ? '/backup' : '/verify') + '/records?taskId=' + task.id
                      }
                    >
                      {t('calendar.history')}
                    </Link>
                    {onPreview && (
                      <button type="button" className="bx-link" onClick={() => onPreview(row)}>
                        {t('calendar.preview')}
                      </button>
                    )}
                  </div>
                </li>
              )
            })}
          </ul>
          {rows.length > pageSize && (
            <div className="bx-calendar-pager">
              <Pagination
                simple
                current={current}
                total={rows.length}
                pageSize={pageSize}
                onChange={turn}
              />
            </div>
          )}
        </>
      )}
      {peers.length > 1 && <Peers rows={peers} onClose={() => setInstant(undefined)} />}
    </section>
  )
}
