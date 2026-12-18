import type { ReactNode } from 'react'

/**
 * Route guard slots for the workspace route table.
 *
 * Session enforcement (identity) and feature-flag gating (policysettings) are wired
 * by the integrator once the auth-scene domain is delivered; the route table already
 * places every protected route under these slots.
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