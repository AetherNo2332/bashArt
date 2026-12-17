import { Suspense } from 'react'
import { useLocation } from 'react-router-dom'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { EcommercePage } from './route-modules'

/** ecommerce 路由：单页创作流，只经 `@/features/ecommerce` 门面懒加载。 */

export function EcommerceRoute() {
  const location = useLocation()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <EcommercePage initialSearch={location.search} />
    </Suspense>
  )
}
