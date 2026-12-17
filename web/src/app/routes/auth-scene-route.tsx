import { lazy, Suspense } from 'react'
import { useParams } from 'react-router-dom'
import { createAuthCapabilityPorts } from '@/app/adapters/identity-auth-ports'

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

async function loadAuthPage() {
  const [module, runtime] = await Promise.all([
    import('@/app/auth-scene'),
    import('@/app/adapters/identity-runtime'),
  ])
  const ports = createAuthCapabilityPorts(
    runtime.appIdentityAdapter,
    module.createUnavailableAuthPorts(),
  )
  return { module, ports }
}

const LoginPage = lazy(async () => {
  const { module, ports } = await loadAuthPage()
  return { default: () => <module.LoginPage ports={ports} /> }
})

const RegisterPage = lazy(async () => {
  const { module, ports } = await loadAuthPage()
  return { default: () => <module.RegisterPage ports={ports} /> }
})

const ForgotPasswordPage = lazy(async () => {
  const { module, ports } = await loadAuthPage()
  return { default: () => <module.ForgotPasswordPage ports={ports} /> }
})

const ShareCanvasScene = lazy(async () => {
  const { module, ports } = await loadAuthPage()
  return {
    default: (props: { token: string }) => <module.ShareCanvasScene token={props.token} ports={ports} />,
  }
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