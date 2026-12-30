import { useEffect, type ReactNode } from 'react'
import { Navigate, useLocation, useMatches } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import type { PublicAuthSettings } from '@/capabilities/identity'
import type { PublicFeatures } from '@/capabilities/policysettings'
import { useAuthDialogStore } from '@/app/auth-scene'
import { useIdentitySession } from '../providers/identity-session'
import { usePublicFeatureState } from '../providers/public-settings-provider'
import { isGuestWorkspacePath, type RouteHandle } from './route-paths'

/**
 * 公开登录配置快照缓存键：与 profile 查询同属 React Query 单一真源；
 * 不另立 localStorage / cookie 第二真源。测试可经 `setQueryData` 预种。
 */
export const IDENTITY_PUBLIC_SETTINGS_QUERY_KEY = ['identity', 'public-settings'] as const

/** 缺省读取器：lazy 接入 identity 能力适配器，避免把适配器拖进入口壳。 */
async function defaultPublicSettingsLoader(): Promise<PublicAuthSettings> {
  const { appIdentityAdapter } = await import('../adapters/identity-runtime')
  return appIdentityAdapter.getPublicSettings()
}

/**
 * Route guard slots for the workspace route table.
 *
 * `RequireAuth` passes through the guest-workspace whitelist (`isGuestWorkspacePath`: `/` and
 * `/create`) before any gate — those pages scope to no account and render immediately, even
 * while the profile is pending, and never open the login dialog. Every other path is
 * fail-closed: pending renders nothing; no profile either opens the global login dialog
 * (`modal`, the default) or redirects to the standalone `/login` page (`page`), per the
 * server-published `loginMode` or the route handle's explicit `requirePageLogin` declaration
 * (currently `admin/*`). A missing / failed / unavailable settings snapshot falls back to
 * `modal` unless a matched route declares `requirePageLogin`; no second navigation mechanism
 * or local storage source is introduced.
 * `RequireFeature` is a fail-closed feature-flag gate mounted only on the opt-in routes;
 * `RequireRole` keeps the admin gate at the route layer.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { isAuthenticated, isLoading } = useIdentitySession()
  const location = useLocation()
  const openDialog = useAuthDialogStore((state) => state.openDialog)
  const dismissedNext = useAuthDialogStore((state) => state.dismissedNext)
  const clearDismissed = useAuthDialogStore((state) => state.clearDismissed)
  const next = location.pathname + location.search
  const guest = isGuestWorkspacePath(location.pathname)

  const settingsQuery = useQuery({
    queryKey: IDENTITY_PUBLIC_SETTINGS_QUERY_KEY,
    queryFn: defaultPublicSettingsLoader,
    retry: false,
    staleTime: Infinity,
  })
  // 路由表 handle 是「哪些页面强制独立登录页」的唯一声明，由 useMatches 从当前匹配链派生；
  // 命中即无视站点 loginMode 跳 /login?next=<当前路径+查询>；其余路径仍按服务端配置，
  // 缺省 / 失败 / 不可用 fail-closed 回落 modal。
  const requirePageLogin = useMatches().some(
    (match) => (match.handle as RouteHandle | undefined)?.requirePageLogin === true,
  )
  const loginMode =
    requirePageLogin || settingsQuery.data?.loginMode === 'page' ? 'page' : 'modal'

  const dismissed =
    !guest && !isLoading && !isAuthenticated && loginMode === 'modal' && dismissedNext === next

  // Dialog state is an effect: never call openDialog during render. Whitelist paths never
  // open the dialog and reset any prior dismissal so subsequent navigation prompts again.
  useEffect(() => {
    if (guest) {
      if (dismissedNext !== null) clearDismissed()
      return
    }
    if (isLoading || isAuthenticated || loginMode !== 'modal') return
    if (dismissedNext === next) return
    openDialog('login', next)
  }, [guest, isLoading, isAuthenticated, loginMode, dismissedNext, next, clearDismissed, openDialog])

  // Whitelist first: guests bypass the loading/auth gates entirely, no render-phase setState.
  if (guest) return <>{children}</>
  if (isLoading) return null
  if (!isAuthenticated) {
    if (loginMode === 'page') {
      return <Navigate to={`/login?next=${encodeURIComponent(next)}`} replace />
    }
    if (dismissed) {
      return <Navigate to="/" replace />
    }
    return null
  }
  return <>{children}</>
}

export function RequireFeature({
  feature,
  children,
}: {
  feature: keyof PublicFeatures
  children: ReactNode
}) {
  const { configured, flags, isLoading } = usePublicFeatureState()
  // 加载中渲染空：既不放行也不误跳转，避免未就绪时闪现或把用户踢离目标页。
  if (isLoading) return null
  // 严格 fail-closed：仅「已配置且该开关显式为 true」放行；未配置、读失败、未挂 Provider、
  // 未知 key（运行时索引得到 undefined）一律阻断并回首页，与 RequireRole 口径一致。
  if (!configured || flags[feature] !== true) return <Navigate to="/" replace />
  return <>{children}</>
}

/**
 * Role gate at the route layer. Reads the single identity profile view; while the profile
 * is still loading it renders nothing (fail-closed, no admin flash), and a missing or
 * mismatched role redirects home. The server keeps the authoritative 403 on the data itself.
 */
export function RequireRole({ role, children }: { role: string; children: ReactNode }) {
  const { role: currentRole, isLoading } = useIdentitySession()
  if (isLoading) return null
  if (currentRole !== role) return <Navigate to="/" replace />
  return <>{children}</>
}
