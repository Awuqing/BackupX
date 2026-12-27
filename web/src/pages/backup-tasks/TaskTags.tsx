import { useState } from 'react'
import { useTranslation } from 'react-i18next'

interface Props {
  tags: string[]
  selected: string[]
  onChange: (values: string[]) => void
}

export function TaskTags({ tags, selected, onChange }: Props) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  if (!tags.length) return null
  const active = new Set(selected)
  const sorted = Array.from(new Set(tags)).sort(
    (a, b) => Number(active.has(b)) - Number(active.has(a)),
  )
  const limit = Math.max(2, sorted.filter((tag) => active.has(tag)).length)
  return (
    <div className="bx-task-tags">
      {(expanded ? sorted : sorted.slice(0, limit)).map((tag) => (
        <button
          key={tag}
          type="button"
          aria-label={t('taskList.toggleTag', { tag })}
          aria-pressed={active.has(tag)}
          onClick={() =>
            onChange(
              active.has(tag) ? selected.filter((value) => value !== tag) : [...selected, tag],
            )
          }
        >
          {tag}
        </button>
      ))}
      {sorted.length > limit && (
        <button
          type="button"
          className="bx-task-more-tags"
          aria-label={t('backup.tags')}
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
        >
          {expanded ? t('dashboard.less') : '+' + (sorted.length - limit)}
        </button>
      )}
    </div>
  )
}
