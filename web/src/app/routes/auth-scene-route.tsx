import { Suspense } from 'react'
import { useParams } from 'react-router-dom'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import {
  ForgotPasswordPage,
  LoginPage,
  OAuthCallbackPage,
  RegisterPage,
  ShareCanvasScene,
} from './route-modules'

/** auth-scene 场景路由：只经 `@/app/auth-scene` 门面懒加载，深链只拉当前路由。独立场景整屏覆盖。 */

export function LoginRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <LoginPage />
    </Suspense>
  )
}

export function RegisterRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <RegisterPage />
    </Suspense>
  )
}

export function ForgotPasswordRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <ForgotPasswordPage />
    </Suspense>
  )
}

export function OAuthCallbackRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <OAuthCallbackPage />
    </Suspense>
  )
}

export function ShareCanvasRoute() {
  const params = useParams<{ token: string }>()
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <ShareCanvasScene token={params.token ?? ''} />
    </Suspense>
  )
}
