import { useQuery, useQueryClient } from '@tanstack/react-query'
import { createContext, useCallback, useContext, useMemo, type ReactNode } from 'react'
import type { IdentityProfile } from '@/capabilities/identity'
import { joinUrl } from '@/foundation/http'
import { createCapabilityRuntime } from '../adapters/capability-runtime'

/**
 * Single source of truth for the current session role.
 *
 * The role is never mirrored into a writable local store: it is a read-only view of the
 * server session profile returned by `GET /identity/profile` through the existing identity
 * capability adapter. TanStack Query owns the cache (key carries `identity/profile`), so the
 * admin gate and the sidebar read the same value without a second role declaration.
 *
 * Fail-closed: an unauthenticated (401), expired or unreachable profile resolves to `null`,
 * which makes `isAuthenticated` false and `isAdmin` false. `profile === null` is the single
 * declaration of "not logged in" — no localStorage / cookie read or other second source is
 * introduced. No username is special-cased here; the server `role` field is authoritative.
 */
export const ADMIN_ROLE = 'admin'
export const IDENTITY_PROFILE_QUERY_KEY = ['identity', 'profile'] as const

/** Read-only profile loader. Tests inject a fake of the same profile shape; production uses the adapter. */
export type ProfileLoader = () => Promise<IdentityProfile | null>

async function defaultProfileLoader(): Promise<IdentityProfile | null> {
  // Keep the identity adapter out of the entry shell: it was designed to live in a lazy chunk.
  const { appIdentityAdapter } = await import('../adapters/identity-runtime')
  try {
    return await appIdentityAdapter.getProfile()
  } catch {
    return null
  }
}

export function profileAvatarUrl(profile: IdentityProfile): string | undefined {
  if (profile.avatar_mode !== 'upload' || !profile.avatar_version) return undefined
  const url = joinUrl(createCapabilityRuntime().baseUrl, '/identity/avatar')
  return `${url}?user=${encodeURIComponent(profile.user_id)}&v=${profile.avatar_version}`
}

export interface IdentitySessionState {
  profile: IdentityProfile | null
  role: string | null
  /** Derived only from `profile !== null`; null covers logged-out, expired and unreachable sessions. */
  isAuthenticated: boolean
  isAdmin: boolean
  isLoading: boolean
}

const IdentitySessionContext = createContext<IdentitySessionState | null>(null)

export function IdentitySessionProvider({
  children,
  loadProfile = defaultProfileLoader,
}: {
  children: ReactNode
  loadProfile?: ProfileLoader
}) {
  const query = useQuery({
    queryKey: IDENTITY_PROFILE_QUERY_KEY,
    queryFn: loadProfile,
    // A missing/expired session is an expected state, not a transient failure worth retrying.
    retry: false,
  })
  const profile = query.data ?? null
  const role = profile?.role ?? null
  const value = useMemo<IdentitySessionState>(
    () => ({
      profile,
      role,
      isAuthenticated: profile !== null,
      isAdmin: role === ADMIN_ROLE,
      isLoading: query.isPending,
    }),
    [profile, role, query.isPending],
  )
  return <IdentitySessionContext.Provider value={value}>{children}</IdentitySessionContext.Provider>
}

export function useIdentitySession(): IdentitySessionState {
  const state = useContext(IdentitySessionContext)
  if (!state) throw new Error('IdentitySessionProvider is missing')
  return state
}

/**
 * 会话刷新的唯一入口：让 profile 查询失效，TanStack Query 立刻重取同一份单一真源。
 *
 * 弹窗宿主（Router 外）与登录页场景（Router 内）共用这一份 invalidate 逻辑，
 * 不各自写一份；只依赖 QueryClientProvider，因此两种场景都能调用。
 * admin 门禁 / sidebar 读的是同一个 profile key，失效后随之更新，不产生第二份角色声明。
 */
export function useRefreshIdentitySession(): () => Promise<void> {
  const queryClient = useQueryClient()
  return useCallback(
    () => queryClient.invalidateQueries({ queryKey: IDENTITY_PROFILE_QUERY_KEY }),
    [queryClient],
  )
}

/**
 * 「等待会话稳定」的唯一入口，与 `useIdentitySession` 的即时快照区分。
 *
 * `useIdentitySession().isAuthenticated` 是渲染期快照：profile 仍在加载时 fail-closed 为 false，
 * 极早点击发送会误判为未登录。本 gate 改为 await 同一 `IDENTITY_PROFILE_QUERY_KEY` 查询：
 * Provider 已用该 key 注册 `loadProfile`，`fetchQuery` 复用在途 promise / 缓存，不产生第二真源，
 * 也不引入 localStorage / cookie。拿到稳定结果后按 `profile !== null` 判定；
 * 若查询尚未注册（装配缺失）导致 fetchQuery 抛错，同样 fail-closed 为 false（等同未登录 → 弹框）。
 */
export function useIdentitySessionGate(): () => Promise<boolean> {
  const queryClient = useQueryClient()
  return useCallback(async () => {
    try {
      const profile = await queryClient.fetchQuery<IdentityProfile | null>({
        queryKey: IDENTITY_PROFILE_QUERY_KEY,
      })
      return profile !== null
    } catch {
      return false
    }
  }, [queryClient])
}
