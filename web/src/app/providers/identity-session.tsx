import { useQuery } from '@tanstack/react-query'
import { createContext, useContext, useMemo, type ReactNode } from 'react'
import type { IdentityProfile } from '@/capabilities/identity'

/**
 * Single source of truth for the current session role.
 *
 * The role is never mirrored into a writable local store: it is a read-only view of the
 * server session profile returned by `GET /identity/profile` through the existing identity
 * capability adapter. TanStack Query owns the cache (key carries `identity/profile`), so the
 * admin gate and the sidebar read the same value without a second role declaration.
 *
 * Fail-closed: an unauthenticated (401) or unreachable profile resolves to `null`, which makes
 * `isAdmin` false. No username is special-cased here — the server `role` field is authoritative.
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

export interface IdentitySessionState {
  profile: IdentityProfile | null
  role: string | null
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
    () => ({ profile, role, isAdmin: role === ADMIN_ROLE, isLoading: query.isPending }),
    [profile, role, query.isPending],
  )
  return <IdentitySessionContext.Provider value={value}>{children}</IdentitySessionContext.Provider>
}

export function useIdentitySession(): IdentitySessionState {
  const state = useContext(IdentitySessionContext)
  if (!state) throw new Error('IdentitySessionProvider is missing')
  return state
}
