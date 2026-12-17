import { lazy, Suspense } from 'react'

/** account 路由：只经 `@/features/account` 门面懒加载，页面装配只做编排。 */
const SettingsPage = lazy(async () => {
  const module = await import('@/features/account')
  return { default: module.SettingsPage }
})

const ReferralPage = lazy(async () => {
  const module = await import('@/features/account')
  return { default: module.ReferralPage }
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