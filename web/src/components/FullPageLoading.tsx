import { Space, Spin, Typography } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'

export function FullPageLoading() {
  const { t } = useTranslation()
  return (
    <div className="full-page-shell" role="status">
      <Space direction="vertical" size="large" align="center">
        <Spin size={32} />
        <Typography.Text>{t('auth.checkingSession')}</Typography.Text>
      </Space>
    </div>
  )
}
