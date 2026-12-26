import { Suspense, useCallback, useMemo } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useCanvasPorts } from '@/features/canvas'
import type { HomeAgentStartOptions, InspirationPorts } from '@/features/creation'
import { useT } from '@/i18n/react'
import { useDevice } from '@/shared/device/device-context'
import { useToast } from '@/shared/ui/toast'
import {
  loadStaticInspirationCatalog,
  readStoredInspirationFavorites,
  writeStoredInspirationFavorites,
} from '../adapters/inspirations-loader'
import { useAuthDialogStore } from '../auth-scene'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { useIdentitySession, useIdentitySessionGate } from '../providers/identity-session'
import { usePublicAppearance } from '../providers/public-settings-provider'
import { createAgentStart } from './agent-start-state'
import { RequireFeature } from './route-guards'
import {
  CreationHomePage,
  CreationSessionPage,
  WelcomePage,
} from './route-modules'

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
  const device = useDevice()
  const toast = useToast()
  const t = useT()
  const { profile } = useIdentitySession()
  const accountScope = profile?.user_id ?? ''

  const inspirations = useMemo<InspirationPorts>(
    () => ({
      loadCatalog: loadStaticInspirationCatalog,
      readFavorites: readStoredInspirationFavorites,
      writeFavorites: writeStoredInspirationFavorites,
      copyText: async (text) => {
        try {
          await device.clipboard.writeText(text)
          return true
        } catch {
          return false
        }
      },
    }),
    [device],
  )

  const onNotify = useCallback(
    (notice: { tone: 'success' | 'warning'; title: string }) => {
      toast.show({
        id: 'creation:inspiration-notice',
        tone: notice.tone,
        title: notice.title,
        closeLabel: t('creation.inspiration.close'),
        durationMs: 2400,
      })
    },
    [toast, t],
  )

  const onStartAgentConversation = useCallback(
    (prompt: string, options?: HomeAgentStartOptions) => {
      navigate('/agent/new', {
        state: createAgentStart(prompt, accountScope, undefined, options),
      })
    },
    [navigate, accountScope],
  )

  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <CreationHomePage
        onRequireAuth={onRequireAuth}
        onStartAgentConversation={onStartAgentConversation}
        appearance={appearance}
        canvasLibrary={canvasPorts.library}
        onOpenCanvas={(canvasId) => navigate(`/canvas/${encodeURIComponent(canvasId)}`)}
        onBrowseCanvases={() => navigate('/canvas')}
        inspirations={inspirations}
        onNotify={onNotify}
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

/**
 * `/welcome` 是工作区外壳之外的公开独立页，页面自带整页布局，fallback 整屏覆盖。
 * 门禁复用 PublicSettingsProvider 的公开特性投影（不另发 `/public/welcome` 请求）；
 * 未配置 / 读取失败 / 开关未开一律 fail-closed 重定向回首页。
 */
export function WelcomeRoute() {
  return (
    <RequireFeature feature="welcomeEnabled">
      <Suspense fallback={<RouteLoadingFallback variant="page" />}>
        <WelcomePage />
      </Suspense>
    </RequireFeature>
  )
}
