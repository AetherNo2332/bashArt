import { lazy, Suspense } from 'react'
import { useLocation } from 'react-router-dom'

/** ecommerce 路由：单页创作流，只经 `@/features/ecommerce` 门面懒加载。 */
const EcommercePage = lazy(async () => {
  const module = await import('@/features/ecommerce')
  return { default: module.EcommercePage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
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