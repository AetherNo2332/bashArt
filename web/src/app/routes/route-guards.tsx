import { useEffect, type ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import type { PublicAuthSettings } from '@/capabilities/identity'
import { useAuthDialogStore } from '@/app/auth-scene'
import { useIdentitySession } from '../providers/identity-session'
import { isGuestWorkspacePath } from './route-paths'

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
 * server-published `loginMode`. A missing / failed / unavailable settings snapshot falls
 * back to `modal`; no second navigation mechanism or local storage source is introduced.
 * `RequireFeature` stays pass-through; `RequireRole` keeps the admin gate at the route layer.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { isAuthenticated, isLoading } = useIdentitySession()
  const location = useLocation()
  const openDialog = useAuthDialogStore((state) => state.openDialog)
  const next = location.pathname + location.search
  const guest = isGuestWorkspacePath(location.pathname)

  const settingsQuery = useQuery({
    queryKey: IDENTITY_PUBLIC_SETTINGS_QUERY_KEY,
    queryFn: defaultPublicSettingsLoader,
    retry: false,
    staleTime: Infinity,
  })
  // Fail-closed：仅明确 `page` 跳独立登录页；默认 / 失败 / 不可用 / 配置缺失一律 modal。
  const loginMode = settingsQuery.data?.loginMode === 'page' ? 'page' : 'modal'

  // Dialog state is an effect: never call openDialog during render. Whitelist paths never
  // open the dialog; the selector returns a stable store function and `next` is a primitive.
  useEffect(() => {
    if (guest || isLoading || isAuthenticated || loginMode !== 'modal') return
    openDialog('login', next)
  }, [guest, isLoading, isAuthenticated, loginMode, openDialog, next])

  // Whitelist first: guests bypass the loading/auth gates entirely, no render-phase setState.
  if (guest) return <>{children}</>
  if (isLoading) return null
  if (!isAuthenticated) {
    if (loginMode === 'page') {
      return <Navigate to={`/login?next=${encodeURIComponent(next)}`} replace />
    }
    return null
  }
  return <>{children}</>
}

export function RequireFeature({
  feature,
  children,
}: {
  feature: string
  children: ReactNode
}) {
  void feature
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
