import { lazy, Suspense } from 'react'
import { createAccountCapabilityPorts } from '@/app/adapters/account-capability-ports'

/** account 路由：只经 `@/features/account` 门面懒加载，页面装配只做编排。 */
const SettingsPage = lazy(async () => {
  const [module, runtime] = await Promise.all([
    import('@/features/account'),
    import('@/app/adapters/identity-runtime'),
  ])
  const ports = createAccountCapabilityPorts(
    runtime.appIdentityAdapter,
    module.createUnavailableAccountPorts(),
  )
  return { default: () => <module.SettingsPage ports={ports} /> }
})

const ReferralPage = lazy(async () => {
  const [module, runtime] = await Promise.all([
    import('@/features/account'),
    import('@/app/adapters/identity-runtime'),
  ])
  const ports = createAccountCapabilityPorts(
    runtime.appIdentityAdapter,
    module.createUnavailableAccountPorts(),
  )
  return { default: () => <module.ReferralPage ports={ports} /> }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">account</span>
    </div>
  )
}

export function SettingsRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <SettingsPage />
    </Suspense>
  )
}

export function ReferralRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <ReferralPage />
    </Suspense>
  )
}