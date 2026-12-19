import { Alert, Button, Checkbox, Input, Message, Progress } from '@arco-design/web-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { LogStreamHandlers } from '../../services/log-stream'
import type { BackupLogEvent, BackupRecordStatus } from '../../types/backup-records'
import { formatBytes, formatUtcTime } from '../../utils/format'
import { IconCopy, IconDown, IconSearch } from '../icons'
import './record-log.css'

interface Props {
  record: {
    id: number
    status: BackupRecordStatus
    logContent: string
    logEvents?: BackupLogEvent[]
  }
  subscribe: (id: number, handlers: LogStreamHandlers<BackupLogEvent>) => () => void
  refresh: () => void
}

const attention =
  /\b(?:warn(?:ing)?|error|fail(?:ed|ure)?|fatal|timeout)\b|警告|告警|失败|错误|异常|超时/i
const historyLimit = 2048

export function RecordLogViewer({ record, subscribe, refresh }: Props) {
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  const [warnings, setWarnings] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [disconnected, setDisconnected] = useState(false)
  const [live, setLive] = useState<BackupLogEvent[]>([])
  const viewer = useRef<HTMLPreElement>(null)
  const id = record.status === 'running' ? record.id : undefined

  useEffect(() => {
    if (!id) return
    let active = true
    let timer: number | undefined
    let latest = 0
    let completed = false
    const buffer: BackupLogEvent[] = []
    setLive([])
    setDisconnected(false)
    const stop = subscribe(id, {
      onEvent(event) {
        if (!active || event.recordId !== id) return
        if (event.completed) {
          completed = true
          return
        }
        if (event.sequence <= latest) return
        latest = event.sequence
        buffer.push(event)
        if (buffer.length > historyLimit) buffer.splice(0, historyLimit / 4)
        // 一次回放可能包含数千条事件，按批渲染。
        timer ??= window.setTimeout(() => {
          if (active) setLive(buffer.slice())
          timer = undefined
        }, 80)
      },
      onDone() {
        if (!active) return
        setDisconnected(!completed)
        refresh()
      },
      onError() {
        if (active) setDisconnected(true)
      },
    })
    return () => {
      active = false
      window.clearTimeout(timer)
      stop()
    }
  }, [id, subscribe, refresh, attempt])

  const { lines, uploads, clipped } = useMemo(() => {
    const bySequence = new Map<number, BackupLogEvent>()
    if (id) {
      for (const group of [record.logEvents ?? [], live]) {
        for (const event of group)
          if (event.recordId === id && !event.completed) bySequence.set(event.sequence, event)
      }
    }
    const events = Array.from(bySequence.values())
      .sort((a, b) => a.sequence - b.sequence)
      .slice(-historyLimit)
    const progress = new Map<string, NonNullable<BackupLogEvent['progress']>>()
    const text: string[] = []
    for (const event of events) {
      if (event.progress) {
        progress.set(event.progress.targetName, event.progress)
      } else {
        text.push(
          '[' +
            formatUtcTime(event.timestamp) +
            '] [' +
            event.level.toUpperCase() +
            '] ' +
            event.message,
        )
      }
    }
    const content = events.length ? text.join('\n') : record.logContent
    return {
      lines: content ? content.split(/\r?\n/) : [],
      uploads: Array.from(progress.values()),
      clipped: (events[0]?.sequence ?? 0) > 1,
    }
  }, [id, live, record.logEvents, record.logContent])

  const matches = useMemo(() => {
    const term = query.trim().toLowerCase()
    return lines.filter(
      (line) => (!warnings || attention.test(line)) && (!term || line.toLowerCase().includes(term)),
    )
  }, [lines, query, warnings])

  async function copy() {
    try {
      await navigator.clipboard.writeText(matches.join('\n'))
      Message.success(t('logs.copied'))
    } catch {
      Message.error(t('logs.cannotCopy'))
    }
  }
  return (
    <section className="bx-record-log">
      {uploads.length > 0 && (
        <>
          <h3>{t('logs.upload')}</h3>
          {uploads.map((item) => {
            const percent = Math.min(100, Math.max(0, item.percent))
            return (
              <div className="bx-upload-progress" key={item.targetName}>
                <div className="bx-panel-heading">
                  <strong>{item.targetName}</strong>
                  <span>{percent.toFixed(1)}%</span>
                </div>
                <Progress percent={percent} size="small" showText={false} />
                <span className="bx-muted">
                  {t('logs.transfer', {
                    sent: formatBytes(item.bytesSent),
                    total: formatBytes(item.totalBytes),
                    speed: formatBytes(item.speedBps),
                  })}
                </span>
              </div>
            )
          })}
        </>
      )}
      <h3>{t('logs.title')}</h3>
      {id && disconnected && (
        <Alert
          type="warning"
          content={t('logs.streamStopped')}
          action={<Button onClick={() => setAttempt((v) => v + 1)}>{t('logs.reconnect')}</Button>}
        />
      )}
      {clipped && <p className="bx-muted">{t('logs.recent')}</p>}
      <div className="bx-actions bx-log-search">
        <Input
          allowClear
          prefix={<IconSearch />}
          aria-label={t('logs.search')}
          placeholder={t('logs.search')}
          value={query}
          onChange={setQuery}
        />
        <Checkbox checked={warnings} onChange={setWarnings}>
          {t('logs.warn')}
        </Checkbox>
      </div>
      <div className="bx-panel-heading bx-log-tools">
        <span className="bx-muted">
          {t('logs.matching', { count: matches.length, total: lines.length })}
        </span>
        <div className="bx-actions">
          <Button
            size="small"
            icon={<IconCopy />}
            disabled={!matches.length}
            onClick={() => void copy()}
          >
            {t('logs.copy')}
          </Button>
          <Button
            size="small"
            aria-label={t('logs.last')}
            title={t('logs.last')}
            icon={<IconDown />}
            disabled={!matches.length}
            onClick={() => {
              if (viewer.current) viewer.current.scrollTop = viewer.current.scrollHeight
            }}
          />
        </div>
      </div>
      <pre className="log-viewer" aria-label={t('logs.title')} tabIndex={0} ref={viewer}>
        {matches.length ? matches.join('\n') : t(lines.length ? 'logs.none' : 'logs.empty')}
      </pre>
      {id && <span className="bx-muted">{t('logs.utc')}</span>}
    </section>
  )
}
