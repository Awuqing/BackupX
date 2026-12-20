import ReactEChartsCore from 'echarts-for-react/lib/core'
import { GraphChart } from 'echarts/charts'
import * as echarts from 'echarts/core'
import { TooltipComponent } from 'echarts/components'
import { LabelLayout } from 'echarts/features'
import { CanvasRenderer } from 'echarts/renderers'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { dependencyLayout } from './dependency-layout'
import './task-dependency-graph.css'

echarts.use([GraphChart, TooltipComponent, CanvasRenderer, LabelLayout])

interface Props {
  tasks: BackupTaskSummary[]
  onSelect: (id: number) => void
}
const statuses = {
  success: { color: '#14835c', label: 'records.statusSuccess' },
  failed: { color: '#c84239', label: 'records.statusFailed' },
  running: { color: '#2167d5', label: 'records.statusRunning' },
  idle: { color: '#788499', label: 'backup.notRun' },
}

export function TaskDependencyGraph({ tasks, onSelect }: Props) {
  const { t } = useTranslation()
  const { taskMap, links, nodes } = useMemo(() => {
    const taskMap = new Map(tasks.map((task) => [task.id, task]))
    const links = tasks.flatMap((task) =>
      Array.from(new Set(task.dependsOnTaskIds ?? [])).map((source) => ({
        source: String(source),
        target: String(task.id),
      })),
    )
    const nodes = dependencyLayout(links).map(({ id, x, y }) => {
      const task = taskMap.get(Number(id))
      return {
        id,
        x,
        y,
        name: task?.name ?? '#' + id,
        itemStyle: { color: statuses[task?.lastStatus ?? 'idle']?.color ?? statuses.idle.color },
      }
    })
    return { taskMap, links, nodes }
  }, [tasks])

  const option = useMemo(
    () => ({
      tooltip: { trigger: 'item', renderMode: 'richText', confine: true, formatter: '{b}' },
      animation: false,
      series: [
        {
          type: 'graph',
          layout: 'none',
          preserveAspect: 'contain',
          left: 58,
          right: 58,
          top: 32,
          bottom: 56,
          roam: true,
          draggable: true,
          symbolSize: 24,
          labelLayout: { hideOverlap: true },
          label: {
            show: true,
            color: '#243754',
            position: 'bottom',
            distance: 9,
            fontSize: 12,
            width: 104,
            overflow: 'truncate',
          },
          emphasis: { focus: 'adjacency' },
          edgeSymbol: ['none', 'arrow'],
          edgeSymbolSize: [0, 9],
          lineStyle: { color: '#778ba9', opacity: 0.88, width: 1.5, curveness: 0.04 },
          data: nodes,
          links,
        },
      ],
    }),
    [links, nodes],
  )

  if (!links.length) return null

  function taskLink(id: number) {
    const task = taskMap.get(id)
    if (!task) return <span className="bx-muted">{t('backup.missingTask', { id })}</span>
    const status = statuses[task.lastStatus] ?? statuses.idle
    return (
      <div className="bx-edge-task">
        <button type="button" className="bx-link" onClick={() => onSelect(id)}>
          {task.name}
        </button>
        <small>
          <i style={{ backgroundColor: status.color }} />
          {t(status.label)}
          {!task.enabled && ' · ' + t('common.disabled')}
        </small>
      </div>
    )
  }

  return (
    <section className="bx-panel bx-task-graph">
      <div className="bx-panel-heading">
        <h2>{t('backup.graphTitle')}</h2>
        <span className="bx-muted">
          {t('backup.dependencyCount', { tasks: nodes.length, links: links.length })}
        </span>
      </div>
      <div className="bx-dependency-body">
        <div className="bx-dependency-chart" aria-hidden="true">
          <ReactEChartsCore
            echarts={echarts}
            option={option}
            style={{ height: '100%' }}
            onEvents={{
              click: ({ dataType, data }: { dataType: string; data?: { id?: string } }) => {
                const id = Number(data?.id)
                if (dataType === 'node' && taskMap.has(id)) onSelect(id)
              },
            }}
          />
        </div>
        <div className="bx-edges">
          <h3>{t('backup.relationships')}</h3>
          <ol>
            {links.map(({ source, target }) => (
              <li key={source + '-' + target}>
                {taskLink(Number(source))}
                <span aria-hidden="true">→</span>
                {taskLink(Number(target))}
              </li>
            ))}
          </ol>
        </div>
      </div>
      <p className="bx-muted">{t('backup.dependencyHelp')}</p>
    </section>
  )
}
