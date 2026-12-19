import { BrowserRouter } from 'react-router-dom'
import { RouterView } from './router'
import { AuthBootstrap } from './components/AuthBootstrap'

export function RootApp() {
  return (
    // 多个列表的受控输入直接读取 URL。延迟提交导航会让紧接着的输入覆盖刚选中的筛选项。
    <BrowserRouter useTransitions={false}>
      <AuthBootstrap>
        <RouterView />
      </AuthBootstrap>
    </BrowserRouter>
  )
}
