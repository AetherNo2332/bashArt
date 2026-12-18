import { Suspense } from 'react'
import { RouterProvider } from 'react-router-dom'
import { useFirstScreenReady } from './first-screen'
import { AppProviders } from './providers/app-providers'
import { AuthDialogHost } from './routes/route-modules'
import { router } from './router'

export function App() {
  const firstScreenReady = useFirstScreenReady()
  return (
    <AppProviders>
      <RouterProvider router={router} />
      {/* 登录弹窗宿主不是首屏必需：等当前路由内容渲染完再挂载，避免和当前页抢首屏带宽。 */}
      {firstScreenReady ? (
        <Suspense fallback={null}>
          <AuthDialogHost />
        </Suspense>
      ) : null}
    </AppProviders>
  )
}