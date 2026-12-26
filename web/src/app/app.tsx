import { Suspense, useEffect, useState } from 'react'
import { RouterProvider } from 'react-router-dom'
import { useAuthDialogStore } from '@/app/auth-scene'
import { DeferredThirdPartyScriptsHost } from './deferred-third-party-scripts-host'
import { BootErrorBoundary } from './boot-error-boundary'
import { useFirstScreenReady } from './first-screen'
import { AppProviders } from './providers/app-providers'
import { AuthDialogHost } from './routes/route-modules'
import { router } from './router'

/**
 * 登录弹窗宿主挂载门：常规页面等首屏信号到达后再挂载（不抢首屏带宽）；
 * 但未登录冷开受保护路由（如 /agent/:id）时 RequireAuth 会返回 null 并直接 openDialog，
 * 此时路由组件尚未提交、首屏信号永远不会到来，必须立刻放行弹窗宿主避免白屏死锁。
 */
export function AuthDialogMount({ children }: { children?: React.ReactNode }) {
  const firstScreenReady = useFirstScreenReady()
  const dialogOpen = useAuthDialogStore((state) => state.open)
  const [latched, setLatched] = useState(false)

  useEffect(() => {
    if (dialogOpen) setLatched(true)
  }, [dialogOpen])

  if (!firstScreenReady && !dialogOpen && !latched) return null
  return <Suspense fallback={null}>{children ?? <AuthDialogHost />}</Suspense>
}

export function App() {
  return (
    <AppProviders>
      <BootErrorBoundary>
        <RouterProvider router={router} />
        <AuthDialogMount />
        {/* 第三方脚本只在此宿主于首屏信号后注入；当前清单为空，不产生任何请求。 */}
        <DeferredThirdPartyScriptsHost />
      </BootErrorBoundary>
    </AppProviders>
  )
}
