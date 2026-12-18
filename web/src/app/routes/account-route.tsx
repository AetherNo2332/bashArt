import { Suspense } from 'react'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { ReferralPage, SettingsPage } from './route-modules'

/** account 路由：只经 `@/features/account` 门面懒加载，页面装配只做编排。 */

export function SettingsRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <SettingsPage />
    </Suspense>
  )
}

export function ReferralRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <ReferralPage />
    </Suspense>
  )
}
