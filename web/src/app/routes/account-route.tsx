import { Suspense } from 'react'
import { ReferralPage, SettingsPage } from './route-modules'

/** account 路由：只经 `@/features/account` 门面懒加载，页面装配只做编排。 */

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-muted"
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