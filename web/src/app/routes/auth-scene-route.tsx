import { lazy, Suspense } from 'react'
import { useParams } from 'react-router-dom'

/** auth-scene 场景路由：只经 `@/app/auth-scene` 门面懒加载，深链只拉当前路由。 */
function RouteFallback() {
  return (
    <div
      className="grid h-dvh place-items-center bg-app text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">auth</span>
    </div>
  )
}

const LoginPage = lazy(async () => {
  const module = await import('@/app/auth-scene')
  return { default: module.LoginPage }
})

const RegisterPage = lazy(async () => {
  const module = await import('@/app/auth-scene')
  return { default: module.RegisterPage }
})

const ForgotPasswordPage = lazy(async () => {
  const module = await import('@/app/auth-scene')
  return { default: module.ForgotPasswordPage }
})

const ShareCanvasScene = lazy(async () => {
  const module = await import('@/app/auth-scene')
  return { default: module.ShareCanvasScene }
})

export function LoginRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <LoginPage />
    </Suspense>
  )
}

export function RegisterRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <RegisterPage />
    </Suspense>
  )
}

export function ForgotPasswordRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <ForgotPasswordPage />
    </Suspense>
  )
}

export function ShareCanvasRoute() {
  const params = useParams<{ token: string }>()
  return (
    <Suspense fallback={<RouteFallback />}>
      <ShareCanvasScene token={params.token ?? ''} />
    </Suspense>
  )
}