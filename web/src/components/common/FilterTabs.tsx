import './filter-tabs.css'

interface FilterTabsProps {
  label: string
  value: string
  wrap?: boolean
  disabled?: boolean
  options: { label: string; value: string; count?: number }[]
  onChange: (value: string) => void
}

export function FilterTabs({ label, value, options, onChange, wrap, disabled }: FilterTabsProps) {
  return (
    <div
      role="group"
      aria-label={label}
      className={wrap ? 'bx-filter-tabs bx-filter-tabs-wrap' : 'bx-filter-tabs'}
    >
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          disabled={disabled}
          aria-pressed={option.value === value}
          onClick={() => onChange(option.value)}
        >
          {option.label}
          {option.count != null && <span>{option.count}</span>}
        </button>
      ))}
    </div>
  )
}
