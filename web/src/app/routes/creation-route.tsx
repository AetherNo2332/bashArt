import { Suspense, useCallback, useEffect, useState } from 'react'
import { Navigate, useLocation, useNavigate } from 'react-router-dom'
import { createUnavailableCreationPorts } from '@/features/creation'
import { useCanvasPorts } from '@/features/canvas'
import { useAuthDialogStore } from '../auth-scene'
import { createCreationCapabilityPorts } from '../adapters/creation-capability-ports'
import { appPolicySettingsAdapter } from '../adapters/policysettings-runtime'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { useIdentitySessionGate } from '../providers/identity-session'
import { usePublicAppearance } from '../providers/public-settings-provider'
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
  const appearance = usePublicAppearance()
  const navigate = useNavigate()
  const canvasPorts = useCanvasPorts()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <CreationHomePage
        onRequireAuth={onRequireAuth}
        appearance={appearance}
        canvasLibrary={canvasPorts.library}
        onOpenCanvas={(canvasId) => navigate(`/canvas/${encodeURIComponent(canvasId)}`)}
        onBrowseCanvases={() => navigate('/canvas')}
      />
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

type WelcomeGateState = 'loading' | 'open' | 'closed'

/**
 * 欢迎页门禁：经 creation 端口读 `/public/welcome` 投影；未接通 / 失败 / 缺行一律
 * fail-closed 为 closed（重定向回首页），不保留“未接通先按可渲染”的回退。
 */
function useWelcomeGate(): WelcomeGateState {
  const [state, setState] = useState<WelcomeGateState>('loading')

  useEffect(() => {
    let alive = true
    const ports = createCreationCapabilityPorts(appPolicySettingsAdapter, createUnavailableCreationPorts())
    void ports
      .welcomeEnabled()
      .then((enabled) => {
        if (alive) setState(enabled ? 'open' : 'closed')
      })
      .catch(() => {
        if (alive) setState('closed')
      })
    return () => {
      alive = false
    }
  }, [])

  return state
}

/** `/welcome` 是工作区外壳之外的公开独立页，页面自带整页布局，fallback 整屏覆盖。 */
export function WelcomeRoute() {
  const gate = useWelcomeGate()
  if (gate === 'closed') return <Navigate to="/" replace />
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <WelcomePage />
    </Suspense>
  )
}
