import { Suspense } from 'react'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { ReferralPage } from './route-modules'

/** affiliate 路由：只经 `@/features/affiliate` 门面懒加载，页面装配只做编排。 */

export function ReferralRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <ReferralPage />
    </Suspense>
  )
}