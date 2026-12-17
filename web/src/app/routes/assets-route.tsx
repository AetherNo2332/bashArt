import { Suspense } from 'react'
import { AssetsPage, EagleSourcePage } from './route-modules'

/** assets 路由：只经 `@/features/assets` 门面懒加载。 */

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-muted"
      aria-busy="true"
    >
      <span className="font-mono">assets</span>
    </div>
  )
}

export function AssetsRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <AssetsPage />
    </Suspense>
  )
}

export function EagleSourceRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <EagleSourcePage />
    </Suspense>
  )
}