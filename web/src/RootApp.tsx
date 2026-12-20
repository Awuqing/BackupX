import { ConfigProvider } from '@arco-design/web-react'
import enUS from '@arco-design/web-react/es/locale/en-US'
import zhCN from '@arco-design/web-react/es/locale/zh-CN'
import { useTranslation } from 'react-i18next'
import { BrowserRouter } from 'react-router-dom'
import { RouterView } from './router'
import { AuthBootstrap } from './components/AuthBootstrap'
import { normalizeLanguage } from './i18n'

export function RootApp() {
  const { i18n } = useTranslation()
  const locale = normalizeLanguage(i18n.resolvedLanguage) === 'en-US' ? enUS : zhCN
  return (
    // 多个列表的受控输入直接读取 URL。延迟提交导航会让紧接着的输入覆盖刚选中的筛选项。
    <BrowserRouter useTransitions={false}>
      <ConfigProvider locale={locale}>
        <AuthBootstrap>
          <RouterView />
        </AuthBootstrap>
      </ConfigProvider>
    </BrowserRouter>
  )
}
