import { useEffect, type ReactNode } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useAuthDialogStore } from '@/app/auth-scene'
import { useT } from '@/i18n/react'
import { useIdentitySession } from '../providers/identity-session'

/**
 * Route guard slots for the workspace route table.
 *
 * `RequireAuth` is implemented in dialog mode (fail-closed): while the session profile is
 * pending it renders nothing; when the single identity session reports no profile it opens
 * the global login dialog (no /login redirect and no second navigation mechanism) and renders
 * a lightweight in-place placeholder. `RequireFeature` stays pass-through: enabling it is an
 * independent decision, not a side effect of the auth gate. `RequireRole` keeps the admin gate
 * at the route layer so the page component never has to intercept access itself.
 */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { isAuthenticated, isLoading } = useIdentitySession()
  const t = useT()
  const location = useLocation()
  const openDialog = useAuthDialogStore((state) => state.openDialog)
  const next = location.pathname + location.search

  // Dialog state is an effect: never call openDialog during render. The selector returns a
  // stable store function, so the primitive `next` string keeps the dependency list stable.
  useEffect(() => {
    if (!isLoading && !isAuthenticated) openDialog('login', next)
  }, [isLoading, isAuthenticated, openDialog, next])

  if (isLoading) return null
  if (!isAuthenticated) {
    return (
      <div className="grid h-full place-items-center p-6" data-auth-required="true">
        <p className="text-body text-muted">{t('auth.login.subtitle')}</p>
      </div>
    )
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
