import { Suspense } from 'react'
import { useLocation } from 'react-router-dom'
import { EcommercePage } from './route-modules'

/** ecommerce 路由：单页创作流，只经 `@/features/ecommerce` 门面懒加载。 */

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-muted"
      aria-busy="true"
    >
      <span className="font-mono">ecommerce</span>
    </div>
  )
}

export function EcommerceRoute() {
  const location = useLocation()
  return (
    <Suspense fallback={<RouteFallback />}>
      <EcommercePage initialSearch={location.search} />
    </Suspense>
  )
}