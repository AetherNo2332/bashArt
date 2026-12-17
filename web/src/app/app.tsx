import { lazy, Suspense } from 'react'
import { RouterProvider } from 'react-router-dom'
import { AppProviders } from './providers/app-providers'
import { router } from './router'

const AuthDialogHost = lazy(async () => {
  const module = await import('@/app/auth-scene')
  return { default: module.AuthDialogHost }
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