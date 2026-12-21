import { Suspense } from 'react'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { AssetsPage } from './route-modules'

/** assets 路由：只经 `@/features/assets` 门面懒加载。 */

export function AssetsRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <AssetsPage />
    </Suspense>
  )
}
