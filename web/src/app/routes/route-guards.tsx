import { useEffect, type ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useAuthDialogStore } from '@/app/auth-scene'
import { useIdentitySession } from '../providers/identity-session'
import { isGuestWorkspacePath } from './route-paths'

/**
 * Route guard slots for the workspace route table.
 *
 * `RequireAuth` passes through the guest-workspace whitelist (`isGuestWorkspacePath`: `/` and
 * `/create`) before any gate — those pages scope to no account and render immediately, even
 * while the profile is pending, and never open the login dialog. Every other path is
 * fail-closed in dialog mode: pending renders nothing, no profile opens the global login
 * dialog (no /login redirect, no second navigation mechanism) and renders no text placeholder.
 * `RequireFeature` stays pass-through; `RequireRole` keeps the admin gate at the route layer.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { isAuthenticated, isLoading } = useIdentitySession()
  const location = useLocation()
  const openDialog = useAuthDialogStore((state) => state.openDialog)
  const next = location.pathname + location.search
  const guest = isGuestWorkspacePath(location.pathname)

  // Dialog state is an effect: never call openDialog during render. Whitelist paths never
  // open the dialog; the selector returns a stable store function and `next` is a primitive.
  useEffect(() => {
    if (!guest && !isLoading && !isAuthenticated) openDialog('login', next)
  }, [guest, isLoading, isAuthenticated, openDialog, next])

  // Whitelist first: guests bypass the loading/auth gates entirely, no render-phase setState.
  if (guest) return <>{children}</>
  if (isLoading) return null
  if (!isAuthenticated) return null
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
