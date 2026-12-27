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

// 先分页再分组。即使数千条计划同秒触发，每页也只渲染当前 20 项。
function groupStarts(page: CalendarRow[]) {
  const groups = new Map<number, CalendarRow[]>()
  for (const row of page) {
    const group = groups.get(row.instant)
    if (group) group.push(row)
    else groups.set(row.instant, [row])
  }
  return [...groups.values()]
}

function TriggerTime({
  group,
  generatedAt,
  selected,
  open,
}: {
  group: CalendarRow[]
  generatedAt: string
  selected: boolean
  open: () => void
}) {
  const { t } = useTranslation()
  const { date, at } = group[0]
  const busy = group.find((row) => row.simultaneous > 1)
  return (
    <div className="bx-calendar-moment">
      <time dateTime={at} title={at}>
        {!selected && date.slice(5).replace('-', '/') + ' · '}
        {at.slice(11, at.slice(17, 19) === '00' ? 16 : 19)}
        {utcOffset(at) !== utcOffset(generatedAt) && ' ' + utcOffset(at)}
      </time>
      {busy && (
        <button type="button" className="bx-link bx-calendar-busy" onClick={open}>
          {t('calendar.starts', { total: busy.simultaneous })}
        </button>
      )}
      {busy && busy.sameNode === busy.simultaneous && (
        <span className="bx-muted">{t('calendar.onNode', { total: busy.sameNode })}</span>
      )}
    </div>
  )
}

function Skipped({ row }: { row: CalendarRow }) {
  const { t } = useTranslation()
  return row.outsideWindow ? (
    <span className="bx-calendar-skipped" title={row.task.maintenanceWindows}>
      {t('calendar.skip')}
    </span>
  ) : null
}

function RuleEntry({
  row,
  summary,
  onPreview,
}: {
  row: CalendarRow
  summary?: boolean
  onPreview?: Props['onPreview']
}) {
  const { t } = useTranslation()
  const { task, kind } = row
  return (
    <div className="bx-calendar-entry">
      <TaskLink row={row} />
      <div className="bx-stack">
        <span title={rule(task, kind)}>
          <span className="bx-calendar-kind" data-kind={kind}>
            {t('calendar.' + kind)}
          </span>
          {' · '}
          {targetLabel(task, kind, t)}
        </span>
        {!summary && <Skipped row={row} />}
      </div>
      <div className="bx-actions">
        <Link
          className="bx-link"
          to={(kind === 'backup' ? '/backup' : '/verify') + '/records?taskId=' + task.id}
        >
          {t('calendar.history')}
        </Link>
        {onPreview && (
          <button type="button" className="bx-link" onClick={() => onPreview(row)}>
            {t('calendar.preview')}
          </button>
        )}
      </div>
    </div>
  )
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
  // 只有整份筛选结果属于同一条规则时才能合并操作，不能仅凭当前页判断。
  const commonRule =
    rows.length > 1 &&
    rows.every((row) => row.taskId === rows[0].taskId && row.kind === rows[0].kind)
      ? rows[0]
      : undefined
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
          {commonRule ? (
            <div className="bx-calendar-summary">
              <RuleEntry row={commonRule} summary onPreview={onPreview} />
            </div>
          ) : (
            <div className="bx-calendar-columns" aria-hidden="true">
              <span>{t('calendar.trigger')}</span>
              <div className="bx-calendar-entry">
                <span>{t('calendar.task')}</span>
                <span>{t('calendar.where')}</span>
                <span>{t('common.actions')}</span>
              </div>
            </div>
          )}
          <ul className={commonRule ? 'bx-calendar-occurrences' : undefined}>
            {groupStarts(rows.slice(first, first + pageSize)).map((group) => (
              <li key={group[0].instant} className={commonRule ? undefined : 'bx-calendar-row'}>
                <TriggerTime
                  group={group}
                  generatedAt={generatedAt}
                  selected={!!selection}
                  open={() => setInstant(group[0].instant)}
                />
                {commonRule ? (
                  <Skipped row={group[0]} />
                ) : (
                  <div>
                    {group.map((row) => (
                      <RuleEntry key={row.kind + row.taskId} row={row} onPreview={onPreview} />
                    ))}
                  </div>
                )}
              </li>
            ))}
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
