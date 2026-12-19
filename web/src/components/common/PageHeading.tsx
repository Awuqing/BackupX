import type { ReactNode } from 'react'
import './console.css'

interface PageHeadingProps {
  title: string
  description?: ReactNode
  children?: ReactNode
}

export function PageHeading({ title, description, children }: PageHeadingProps) {
  return (
    <header className="bx-page-heading">
      <div>
        <h1>{title}</h1>
        {description && <div className="bx-muted">{description}</div>}
      </div>
      {children && <div className="bx-actions">{children}</div>}
    </header>
  )
}
