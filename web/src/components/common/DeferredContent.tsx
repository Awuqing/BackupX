import { Alert, Button, Spin } from '@arco-design/web-react'
import { Component, Suspense, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

function LoadingError() {
  const { t } = useTranslation()
  return (
    <Alert
      type="error"
      content={t('common.failedToLoad')}
      action={<Button onClick={() => window.location.reload()}>{t('common.reloadPage')}</Button>}
    />
  )
}

function Loading() {
  const { t } = useTranslation()
  return (
    <div role="status" style={{ padding: 32, textAlign: 'center' }}>
      <Spin size={22} tip={t('common.loading')} />
    </div>
  )
}

// 部署后旧页面引用的文件可能已更新，只在当前内容区提示，保留导航和其他操作。
export class DeferredContent extends Component<{ children: ReactNode }> {
  state = { failed: false }

  static getDerivedStateFromError() {
    return { failed: true }
  }

  render() {
    if (this.state.failed) return <LoadingError />
    return <Suspense fallback={<Loading />}>{this.props.children}</Suspense>
  }
}
