import type { ReactNode } from 'react'

export interface AdminMetric {
  label: string
  value: ReactNode
  detail: string
  select: () => void
  active: boolean
}

interface AdminDataSectionProps {
  title: string
  actions?: ReactNode
  metrics: AdminMetric[]
  toolbar: ReactNode
  children: ReactNode
}

export function AdminDataSection({
  title,
  actions,
  metrics,
  toolbar,
  children,
}: AdminDataSectionProps) {
  return (
    <>
      {actions}
      <section className="admin-section" aria-label={title}>
        <div className="admin-summary" role="group" aria-label={title}>
          {metrics.map((metric) => {
            const content = (
              <>
                <span className="bx-muted">{metric.label}</span>{' '}
                <span className="admin-summary__value">{metric.value}</span>{' '}
                <span className="admin-summary__detail">{metric.detail}</span>
              </>
            )
            return (
              <button
                key={metric.label}
                type="button"
                className="admin-summary__item"
                onClick={metric.select}
                aria-pressed={metric.active}
              >
                {content}
              </button>
            )
          })}
        </div>

        <div className="admin-data-panel">
          {toolbar}
          {children}
        </div>
      </section>
    </>
  )
}
