import { type ReactNode, useState } from 'react'
import { IconDown } from '../icons'
import './task-protection.css'

interface Props {
  title: string
  summary: string
  initiallyOpen?: boolean
  children: ReactNode
}

export function PolicySection({ title, summary, initiallyOpen = false, children }: Props) {
  const [open, setOpen] = useState(initiallyOpen)
  return (
    <details
      className="bx-policy-section"
      open={open}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>
        <span>{title}</span>
        <span className="bx-policy-summary">{summary}</span>
        <IconDown aria-hidden />
      </summary>
      <div className="bx-policy-fields">{children}</div>
    </details>
  )
}
