import { useTranslation } from 'react-i18next'

function dictionary(labels: Record<string, string>) {
  return {
    options: Object.entries(labels).map(([value, label]) => ({ value, label })),
    label: (key: string) => (Object.prototype.hasOwnProperty.call(labels, key) ? labels[key] : key),
  }
}

export function useAuditLabels() {
  const { t } = useTranslation()
  return {
    category: dictionary(t('auditCategory', { returnObjects: true }) as Record<string, string>),
    action: dictionary(t('auditAction', { returnObjects: true }) as Record<string, string>),
  }
}
