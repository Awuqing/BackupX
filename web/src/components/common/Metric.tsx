import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import './metrics.css'

export function Metric({
  label,
  value,
  detail,
  icon,
  to,
  alert,
}: {
  label: string
  value: string | number
  detail: string
  icon: ReactNode
  to?: string
  alert?: boolean
}) {
  const body = (
    <>
      <span>
        {icon}
        {label}
      </span>{' '}
      <span className={alert ? 'is-critical' : ''}>{value}</span>{' '}
      <span className="bx-muted">{detail}</span>
    </>
  )
  return to ? <Link to={to}>{body}</Link> : <div>{body}</div>
}
