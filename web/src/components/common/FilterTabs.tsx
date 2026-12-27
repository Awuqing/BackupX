import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { IconDown } from '../icons'
import './filter-tabs.css'

interface FilterTabsProps {
  label: string
  value: string
  wrap?: boolean
  disabled?: boolean
  compactCounts?: boolean
  options: {
    label: string
    value: string
    count?: number
    icon?: ReactNode
    collapseIfAll?: boolean
  }[]
  onChange: (value: string) => void
}

export function FilterTabs({
  label,
  value,
  options,
  onChange,
  wrap,
  disabled,
  compactCounts,
}: FilterTabsProps) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  // 第一项是总数。已选条件即使暂时没有结果，也要保留在外面。
  const primary = compactCounts
    ? options.filter(
        (option, index) =>
          index === 0 ||
          option.value === value ||
          option.count == null ||
          (option.count > 0 && (!option.collapseIfAll || option.count !== options[0].count)),
      )
    : options
  const collapsible = options.length - primary.length > 1
  const visible = !collapsible || expanded ? options : primary
  const selected = useRef<HTMLButtonElement>(null)
  useLayoutEffect(() => {
    const button = selected.current
    const strip = button?.parentElement
    if (wrap || !button || !strip) return

    // 只横向移动筛选栏，避免深链接或异步计数更新把整个页面滚到表格。
    const reveal = () => {
      if (strip.scrollWidth <= strip.clientWidth) return
      const viewport = strip.getBoundingClientRect()
      const item = button.getBoundingClientRect()
      if (item.left < viewport.left) strip.scrollLeft += item.left - viewport.left - 12
      else if (item.right > viewport.right) strip.scrollLeft += item.right - viewport.right + 12
    }
    reveal()
    if (typeof ResizeObserver === 'undefined') return
    const sizes = new ResizeObserver(reveal)
    sizes.observe(strip)
    for (const tab of Array.from(strip.children)) sizes.observe(tab)
    return () => sizes.disconnect()
  }, [value, wrap, visible.length])

  return (
    <div
      role="group"
      aria-label={label}
      className={wrap ? 'bx-filter-tabs bx-filter-tabs-wrap' : 'bx-filter-tabs'}
    >
      {visible.map((option) => (
        <button
          key={option.value}
          ref={option.value === value ? selected : undefined}
          type="button"
          disabled={disabled}
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
        >
          {option.icon}
          {option.label}
          {option.count != null && <span>{option.count}</span>}
        </button>
      ))}
      {collapsible && (
        <button
          className="bx-filter-tabs-toggle"
          type="button"
          disabled={disabled}
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
        >
          {t(expanded ? 'common.fewerStatuses' : 'common.moreStatuses')}
          <IconDown aria-hidden="true" />
        </button>
      )}
    </div>
  )
}
