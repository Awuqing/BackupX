import { Alert, Button, Drawer, Input, Message } from '@arco-design/web-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ScheduleEditor } from '../../components/CronInput/ScheduleEditor'
import { describeCron } from '../../components/CronInput/schedule-labels'
import { parseSimpleSchedule } from '../../components/CronInput/simple-schedule'
import { updateCalendarRule } from '../../services/schedule-calendar'
import { resolveErrorMessage } from '../../utils/error'
import { utcOffset } from './calendar'
import { targetLabel } from './calendar-labels'
import { shiftRule } from './rule-comparison'
import { RuleDiff } from './RuleDiff'
import { useRuleTrial, type RuleTrial } from './useRuleTrial'
import './rule-trial.css'

interface Props {
  trial: RuleTrial
  onCancel: () => void
  onRefresh: () => void
}

export default function RuleTrialDrawer({ trial, onCancel, onRefresh }: Props) {
  const { t } = useTranslation()
  const { row, source } = trial
  const { task, kind } = row
  const { value, expr, original, edit, pending, outcome, recheck } = useRuleTrial(trial)
  const [custom, setCustom] = useState(false)
  const [review, setReview] = useState(false)
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState('')
  const submitted = useRef(false)
  const comparison = outcome && 'comparison' in outcome ? outcome.comparison : undefined
  const parsed = parseSimpleSchedule(expr)
  const ready = comparison && !comparison.issues.some((issue) => issue.code !== 'limit')
  const offset = utcOffset(source.generatedAt)
  const label = t(kind === 'backup' ? 'cron.backup' : 'cron.verify')

  async function save() {
    if (!ready || !review || submitted.current) return
    submitted.current = true
    setSaving(true)
    try {
      const result = await updateCalendarRule({
        taskId: task.id,
        kind,
        updatedAt: task.updatedAt,
        cronExpr: expr,
      })
      if (result.taskId !== task.id || result.kind !== kind || result.cronExpr !== expr) {
        setFailure(t('calendar.checkSaved'))
        return
      }
      Message.success(t('calendar.saved'))
      onRefresh()
    } catch (reason) {
      // 请求结果不确定时要求先刷新，不自动重试写操作。
      setFailure(resolveErrorMessage(reason, t('calendar.checkSaved')))
    } finally {
      setSaving(false)
    }
  }
  return (
    <Drawer
      visible
      width="min(560px,100vw)"
      title={t(review ? 'calendar.review' : 'calendar.preview')}
      maskClosable={!saving}
      onCancel={() => {
        if (!submitted.current) onCancel()
        else if (!saving) onRefresh()
      }}
      footer={
        <div className="bx-rule-actions">
          {failure || (outcome && 'stale' in outcome) ? (
            <Button type="primary" onClick={onRefresh}>
              {t('common.refresh')}
            </Button>
          ) : review ? (
            <>
              <Button disabled={saving} onClick={() => setReview(false)}>
                {t('calendar.back')}
              </Button>
              <Button
                key="save"
                type="primary"
                loading={saving}
                onClick={(event) => {
                  // 双击“带入任务编辑”不能让第二次点击落到同一位置的新按钮上。
                  if (!('detail' in event) || Number(event.detail) < 2) void save()
                }}
              >
                {t('taskForm.save')}
              </Button>
            </>
          ) : (
            <>
              <Button onClick={onCancel}>{t('common.cancel')}</Button>
              <Button key="review" type="primary" disabled={!ready} onClick={() => setReview(true)}>
                {t('calendar.openEditor')}
              </Button>
            </>
          )}
        </div>
      }
    >
      <div className="bx-rule-trial">
        <header>
          <div className="bx-rule-name">{task.name}</div>
          <div className="bx-muted">
            {t('calendar.' + kind)} · {targetLabel(task, kind, t)} · {source.timeZone}
            {offset !== source.timeZone && ' (' + offset + ')'}
            {' · '}
            {source.dates[0]} – {source.dates[source.dates.length - 1]}
          </div>
          {kind === 'backup' && task.maintenanceWindows && (
            <div className="bx-muted">
              {t('backup.window')} · {task.maintenanceWindows}
            </div>
          )}
        </header>
        {failure ? (
          <Alert type="error" content={failure} />
        ) : review ? (
          <div>{t('calendar.saveScope')}</div>
        ) : (
          <div className="bx-rule-editor">
            <div className="bx-actions">
              <label htmlFor="bx-trial-cron">{label}</label>
              {value !== original && (
                <button type="button" className="bx-link" onClick={() => edit(original)}>
                  {t('calendar.revert')}
                </button>
              )}
            </div>
            <div className="bx-rule-input">
              <Input
                id="bx-trial-cron"
                aria-label={label}
                value={value}
                maxLength={64}
                onChange={edit}
              />
              <Button onClick={() => setCustom(true)}>{t('cron.custom')}</Button>
            </div>
            <div className="bx-actions">
              {[-15, -5, 5, 15].map((delta) => {
                const next = shiftRule(expr, delta)
                return (
                  next && (
                    <Button key={delta} size="small" onClick={() => edit(next)}>
                      {t('calendar.shift', { delta: (delta > 0 ? '+' : '') + delta })}
                    </Button>
                  )
                )
              })}
            </div>
            {parsed && <span className="bx-muted">{describeCron(parsed, t)}</span>}
            {custom && (
              <ScheduleEditor
                expr={expr}
                parsed={parsed}
                onCancel={() => setCustom(false)}
                onApply={(next) => {
                  edit(next)
                  setCustom(false)
                }}
              />
            )}
          </div>
        )}
        {expr.includes('@every') && <div className="bx-muted">{t('calendar.intervalHint')}</div>}
        {pending ? (
          <div role="status" className="bx-muted">
            {t('cron.pending')}
          </div>
        ) : outcome && 'stale' in outcome ? (
          <Alert type="warning" content={t('calendar.stale')} />
        ) : outcome && 'error' in outcome ? (
          <Alert
            type="error"
            content={outcome.error || t('cron.failed')}
            action={
              <Button size="small" onClick={recheck}>
                {t('common.retry')}
              </Button>
            }
          />
        ) : comparison ? (
          <RuleDiff
            single={trial.single}
            offset={offset}
            result={comparison}
            review={review}
            original={original}
            proposed={expr}
          />
        ) : (
          <div className="bx-muted">{t('calendar.editHint')}</div>
        )}
      </div>
    </Drawer>
  )
}
