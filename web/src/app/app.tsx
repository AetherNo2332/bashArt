import { RouterProvider } from 'react-router-dom'
import { AfterFirstScreen } from './after-first-screen'
import { DeferredThirdPartyScriptsHost } from './deferred-third-party-scripts-host'
import { BootErrorBoundary } from './boot-error-boundary'
import { AppProviders } from './providers/app-providers'
import { AuthDialogHost } from './routes/route-modules'
import { router } from './router'

export function App() {
  return (
    <AppProviders>
      <BootErrorBoundary>
        <RouterProvider router={router} />
        {/* 登录弹窗宿主不是首屏必需：等当前路由内容渲染完再挂载，避免和当前页抢首屏带宽。 */}
        <AfterFirstScreen>
          <AuthDialogHost />
        </AfterFirstScreen>
        {/* 第三方脚本只在此宿主于首屏信号后注入；当前清单为空，不产生任何请求。 */}
        <DeferredThirdPartyScriptsHost />
      </BootErrorBoundary>
    </AppProviders>
  )
}
