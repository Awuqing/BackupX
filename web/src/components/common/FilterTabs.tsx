import './filter-tabs.css'

interface FilterTabsProps {
  label: string
  value: string
  options: { label: string; value: string; count?: number }[]
  onChange: (value: string) => void
}

export function FilterTabs({ label, value, options, onChange }: FilterTabsProps) {
  return (
    <div role="group" aria-label={label} className="bx-filter-tabs">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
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
