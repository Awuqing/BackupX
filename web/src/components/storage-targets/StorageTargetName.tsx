import { useTranslation } from 'react-i18next'
import { IconStarFill } from '../icons'

interface StorageTargetNameProps {
  name: string
  starred?: boolean
}

export function StorageTargetName({ name, starred = false }: StorageTargetNameProps) {
  const { t } = useTranslation()
  return (
    <span
      aria-label={starred ? t('storage.starredName', { name }) : undefined}
      style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}
    >
      {starred ? <IconStarFill /> : null}
      <span>{name}</span>
    </span>
  )
}
