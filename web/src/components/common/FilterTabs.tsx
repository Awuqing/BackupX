import { useLayoutEffect, useRef, type ReactNode } from 'react'
import './filter-tabs.css'

interface FilterTabsProps {
  label: string
  value: string
  wrap?: boolean
  disabled?: boolean
  options: { label: string; value: string; count?: number; icon?: ReactNode }[]
  onChange: (value: string) => void
}

export function FilterTabs({ label, value, options, onChange, wrap, disabled }: FilterTabsProps) {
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
  }, [value, wrap, options.length])

  return (
    <div
      role="group"
      aria-label={label}
      className={wrap ? 'bx-filter-tabs bx-filter-tabs-wrap' : 'bx-filter-tabs'}
    >
      {options.map((option) => (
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
    </div>
  )
}
