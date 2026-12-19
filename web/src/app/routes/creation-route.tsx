import { Suspense, useCallback } from 'react'
import { useLocation } from 'react-router-dom'
import { useAuthDialogStore } from '../auth-scene'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { useIdentitySessionGate } from '../providers/identity-session'
import { CreationHomePage, CreationSessionPage, WelcomePage } from './route-modules'

/** creation 路由：只经 `@/features/creation` 门面懒加载。 */

/**
 * 游客起草的发送门禁：/ 与 /create 是路由白名单页，不拦截渲染；门禁只落在「发送」动作上。
 * 未登录时打开全局登录弹窗并中止本次提交；弹窗成功后原地恢复，草稿作为页面 state 保留。
 * 回调是装配层注入给 feature 的，feature 不反向依赖 app / auth-scene。
 */
function useCreationSubmitGate(): () => Promise<boolean> {
  const ensureSession = useIdentitySessionGate()
  const openDialog = useAuthDialogStore((state) => state.openDialog)
  const location = useLocation()
  const next = location.pathname + location.search

  return useCallback(async () => {
    if (await ensureSession()) return true
    openDialog('login', next)
    return false
  }, [ensureSession, openDialog, next])
}

export function CreationHomeRoute() {
  const onRequireAuth = useCreationSubmitGate()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <CreationHomePage onRequireAuth={onRequireAuth} />
    </Suspense>
  )
}

export function CreationSessionRoute() {
  const onRequireAuth = useCreationSubmitGate()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <CreationSessionPage onRequireAuth={onRequireAuth} />
    </Suspense>
  )
}

/** `/welcome` 是工作区外壳之外的公开独立页，页面自带整页布局，fallback 整屏覆盖。 */
export function WelcomeRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <WelcomePage />
    </Suspense>
  )
}
