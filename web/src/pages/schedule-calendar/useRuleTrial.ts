import { useEffect, useState } from 'react'
import { previewCalendarRule } from '../../services/schedule-calendar'
import type { ScheduleCalendar } from '../../types/schedule-calendar'
import { resolveErrorMessage } from '../../utils/error'
import type { CalendarRow } from './calendar'
import { rule } from './calendar-labels'
import { compareRule, type RuleComparison } from './rule-comparison'

export interface RuleTrial {
  source: ScheduleCalendar
  row: CalendarRow
  offset: number
  single: boolean
}

type Outcome = { comparison: RuleComparison } | { error: string } | { stale: true }

export function useRuleTrial({ source, row, offset }: RuleTrial) {
  const original = rule(row.task, row.kind)
  const [value, setValue] = useState(original)
  const [outcome, setOutcome] = useState<Outcome>()
  const [retry, setRetry] = useState(0)
  const expr = value.trim()
  const changed = expr !== original.trim() && !!expr
  useEffect(() => {
    if (!changed) return
    const controller = new AbortController()
    const { signal } = controller
    const timer = window.setTimeout(() => {
      void previewCalendarRule(
        { offset, days: source.dates.length, taskId: row.taskId, kind: row.kind, cronExpr: expr },
        signal,
      )
        .then((preview) => {
          if (signal.aborted) return
          const comparison = compareRule(source, preview, row, expr)
          setOutcome(comparison ? { comparison } : { stale: true })
        })
        .catch((reason) => {
          if (!signal.aborted) setOutcome({ error: resolveErrorMessage(reason, '') })
        })
    }, 300)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [source, row, offset, expr, changed, retry])

  function edit(next: string) {
    if (next.trim() !== expr) setOutcome(undefined)
    setValue(next)
  }
  function recheck() {
    setOutcome(undefined)
    setRetry((n) => n + 1)
  }
  return { value, expr, original, edit, outcome, recheck, pending: changed && !outcome }
}
