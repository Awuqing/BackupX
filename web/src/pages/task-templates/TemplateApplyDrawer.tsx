import { Alert, Button, Drawer, Tag } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import '../../components/common/edit-drawer.css'
import { IconPlus } from '../../components/icons'
import {
  applyTaskTemplate,
  type TaskTemplateDetail,
  type TaskTemplateApplyResult,
} from '../../services/task-templates'
import type { NodeSummary } from '../../types/nodes'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { resolveErrorMessage } from '../../utils/error'
import {
  needsRowPassword,
  rowIssue,
  taskVariables,
  templateLimit,
  updateTaskRow,
  type TaskRow,
} from './template-rows'
import { TemplatePaste } from './TemplatePaste'
import { TemplatePreview } from './TemplatePreview'
import { TemplateRowFields } from './TemplateRowFields'
import './templates.css'

interface Props {
  detail: TaskTemplateDetail
  nodes: NodeSummary[]
  targets: StorageTargetSummary[]
  close: () => void
}

export function TemplateApplyDrawer({ detail, nodes, targets, close }: Props) {
  const { t } = useTranslation()
  const [rows, setRows] = useState<TaskRow[]>([{ name: '' }])
  const [active, setActive] = useState(0)
  const [paste, setPaste] = useState(false)
  const [working, setWorking] = useState(false)
  const [error, setError] = useState('')
  const [results, setResults] = useState<TaskTemplateApplyResult[]>()
  const [created, setCreated] = useState<TaskTemplateApplyResult[]>([])
  const failures = results?.filter((item) => !item.success) ?? []
  const selected = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (active || results || paste) selected.current?.scrollIntoView?.({ block: 'nearest' })
  }, [active, results, paste])

  function edit(next: TaskRow[], index: number) {
    setRows(next)
    setActive(index)
    setError('')
    setPaste(false)
  }
  function retryFailed() {
    if (!results) return
    edit(
      rows.filter((_, index) => !results[index].success),
      0,
    )
    setResults(undefined)
  }
  async function apply() {
    if (working || results || paste) return
    const issue = rowIssue(rows, detail)
    if (issue) {
      setActive(issue.row - 1)
      setError(
        t('template.' + issue.key, { row: issue.row, reason: issue.reason && t(issue.reason) }),
      )
      return
    }
    setWorking(true)
    setError('')
    try {
      const variables = rows.map((row) => taskVariables(row, detail.payload))
      const items = await applyTaskTemplate(detail.id, variables, detail.updatedAt)
      if (
        items.length !== rows.length ||
        items.some((item, index) => item.name !== variables[index].name)
      ) {
        setError(t('template.uncertain'))
        return
      }
      setResults(items)
      setCreated((current) => [...current, ...items.filter((item) => item.success)])
    } catch (reason) {
      setError(resolveErrorMessage(reason, t('template.uncertain')))
    } finally {
      setRows((current) => current.map((row) => ({ ...row, dbPassword: undefined })))
      setWorking(false)
    }
  }
  return (
    <Drawer
      visible
      width="min(680px, 100vw)"
      title={t(results ? 'template.result' : 'template.applyTitle')}
      className="bx-edit-drawer"
      maskClosable={false}
      onCancel={() => {
        if (paste) {
          setPaste(false)
          return
        }
        if (!working) close()
      }}
      closable={!working}
      escToExit={!working}
      footer={
        paste ? null : (
          <>
            {error && (
              <div className="bx-form-error" role="alert">
                {error}
              </div>
            )}
            <div className="bx-edit-actions">
              <Button disabled={working} onClick={close}>
                {t(results ? 'template.done' : 'common.cancel')}
              </Button>
              {results ? (
                failures.length > 0 && (
                  <Button type="primary" onClick={retryFailed}>
                    {t('template.retry', { count: failures.length })}
                  </Button>
                )
              ) : (
                <Button type="primary" loading={working} onClick={apply}>
                  {t('template.submit', { count: rows.length })}
                </Button>
              )}
            </div>
          </>
        )
      }
    >
      <div className="bx-template-body">
        {results ? (
          <div ref={selected} className="bx-template-results">
            <Alert
              type={failures.length ? 'warning' : 'success'}
              content={t('template.summary', { success: created.length, failed: failures.length })}
            />
            {[...failures, ...created].map((item, index) => (
              <div className="bx-template-result" key={index}>
                <Tag color={item.success ? 'green' : 'red'}>
                  {t(item.success ? 'template.created' : 'template.failed')}
                </Tag>
                <div className="bx-stack">
                  {item.taskId ? (
                    <Link className="bx-link" to={'/backup/tasks?taskId=' + item.taskId}>
                      {item.name} · #{item.taskId}
                    </Link>
                  ) : (
                    <span>{item.name}</span>
                  )}
                  {item.error && <span className="bx-muted">{item.error}</span>}
                </div>
              </div>
            ))}
          </div>
        ) : (
          <>
            <TemplatePreview detail={detail} targets={targets} />
            {created.length > 0 && (
              <Alert type="info" content={t('template.retryNote', { count: created.length })} />
            )}
            <div className="bx-template-toolbar">
              <span>{t('template.rows', { count: rows.length })}</span>
              {!paste && (
                <div className="bx-actions">
                  <Button
                    size="small"
                    disabled={working || rows.length >= templateLimit}
                    onClick={() => {
                      setPaste(true)
                      setError('')
                    }}
                  >
                    {t('template.paste')}
                  </Button>
                  <Button
                    size="small"
                    icon={<IconPlus />}
                    disabled={working || rows.length >= templateLimit}
                    onClick={() => edit([...rows, { name: '' }], rows.length)}
                  >
                    {t('template.add')}
                  </Button>
                </div>
              )}
            </div>
            {paste && (
              <div ref={selected}>
                <TemplatePaste
                  payload={detail.payload}
                  rows={rows}
                  add={edit}
                  cancel={() => setPaste(false)}
                />
              </div>
            )}
            {!paste && (
              <fieldset className="bx-template-rows" disabled={working}>
                {rows.map((row, index) => (
                  <div
                    className="bx-template-row"
                    key={index}
                    ref={active === index ? selected : undefined}
                  >
                    <div className="bx-template-row-top">
                      <button
                        type="button"
                        aria-expanded={index === active}
                        onClick={() => setActive(index)}
                      >
                        <span>{index + 1}</span>
                        <span>{row.name || t('template.untitled')}</span>
                      </button>
                      {active === index ? (
                        <div className="bx-actions">
                          <Button
                            type="text"
                            size="mini"
                            disabled={rows.length >= templateLimit}
                            onClick={() =>
                              edit(
                                [...rows, { ...row, name: '', dbPassword: undefined }],
                                rows.length,
                              )
                            }
                          >
                            {t('template.duplicateRow')}
                          </Button>
                          {rows.length > 1 && (
                            <Button
                              type="text"
                              size="mini"
                              status="danger"
                              onClick={() =>
                                edit(
                                  rows.filter((_, i) => i !== index),
                                  Math.min(index, rows.length - 2),
                                )
                              }
                            >
                              {t('template.removeRow')}
                            </Button>
                          )}
                        </div>
                      ) : (
                        <button className="bx-link" type="button" onClick={() => setActive(index)}>
                          {t('common.edit')}
                        </button>
                      )}
                    </div>
                    {active === index && (
                      <TemplateRowFields
                        payload={detail.payload}
                        nodes={nodes}
                        row={row}
                        needsPassword={needsRowPassword(row, detail)}
                        change={(patch) =>
                          edit(
                            rows.map((value, i) =>
                              i === index ? updateTaskRow(value, patch, detail.payload) : value,
                            ),
                            index,
                          )
                        }
                      />
                    )}
                  </div>
                ))}
              </fieldset>
            )}
          </>
        )}
      </div>
    </Drawer>
  )
}
