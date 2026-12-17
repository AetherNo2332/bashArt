import { lazy, Suspense } from 'react'

/** assets 路由：只经 `@/features/assets` 门面懒加载。 */
const AssetsPage = lazy(async () => {
  const module = await import('@/features/assets')
  return { default: module.AssetsPage }
})

const EagleSourcePage = lazy(async () => {
  const module = await import('@/features/assets')
  return { default: module.EagleSourcePage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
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