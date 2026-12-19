import type { ReactNode } from 'react'

export interface AdminMetric {
  label: string
  value: ReactNode
  detail: string
  select?: () => void
  active?: boolean
}

interface AdminDataSectionProps {
  title: string
  description?: string
  actions?: ReactNode
  metrics: AdminMetric[]
  toolbar: ReactNode
  children: ReactNode
}

export function AdminDataSection({
  title,
  description,
  actions,
  metrics,
  toolbar,
  children,
}: AdminDataSectionProps) {
  return (
    <section className="admin-section" aria-labelledby="admin-section-title">
      <header className="admin-section__header">
        <div>
          <h2 id="admin-section-title" className="admin-section__title">
            {title}
          </h2>
          {description && <div className="bx-muted admin-section__description">{description}</div>}
        </div>
        {actions}
      </header>

      <div className="admin-summary" role="group" aria-label={title}>
        {metrics.map((metric) => {
          const content = (
            <>
              <span className="bx-muted">{metric.label}</span>
              <span className="admin-summary__value">{metric.value}</span>
              <span className="admin-summary__detail">{metric.detail}</span>
            </>
          )
          return metric.select ? (
            <button
              key={metric.label}
              type="button"
              className="admin-summary__item"
              onClick={metric.select}
              aria-pressed={metric.active}
            >
              {content}
            </button>
          ) : (
            <div key={metric.label} className="admin-summary__item">
              {content}
            </div>
          )
        })}
      </div>

      <div className="admin-data-panel">
        {toolbar}
        {children}
      </div>
    </section>
  )
}
