import type { ReactNode } from 'react'
import { Navigate } from 'react-router-dom'
import { useIdentitySession } from '../providers/identity-session'

/**
 * Route guard slots for the workspace route table.
 *
 * `RequireAuth` / `RequireFeature` remain pass-through: filling them would touch every
 * protected route and is out of scope here. Only the admin surface needs a role gate now;
 * it is enforced by `RequireRole` at the route layer so the page component never has to
 * intercept access itself.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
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
