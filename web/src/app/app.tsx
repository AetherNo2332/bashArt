import { lazy, Suspense } from 'react'
import { RouterProvider } from 'react-router-dom'
import { createAuthCapabilityPorts } from '@/app/adapters/identity-auth-ports'
import { AppProviders } from './providers/app-providers'
import { router } from './router'

const AuthDialogHost = lazy(async () => {
  const [module, runtime] = await Promise.all([
    import('@/app/auth-scene'),
    import('@/app/adapters/identity-runtime'),
  ])
  const ports = createAuthCapabilityPorts(
    runtime.appIdentityAdapter,
    module.createUnavailableAuthPorts(),
  )
  return { default: () => <module.AuthDialogHost ports={ports} /> }
})

export function App() {
  return (
    <AppProviders>
      <RouterProvider router={router} />
      <Suspense fallback={null}>
        <AuthDialogHost />
      </Suspense>
    </AppProviders>
  )
}