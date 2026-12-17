import { lazy, Suspense } from 'react'
import { createAssetsCapabilityPorts } from '@/app/adapters/assets-capability-ports'

/** assets 路由：只经 `@/features/assets` 门面懒加载。 */
const AssetsPage = lazy(async () => {
  const [module, runtime] = await Promise.all([
    import('@/features/assets'),
    import('@/app/adapters/assets-runtime'),
  ])
  const ports = createAssetsCapabilityPorts(runtime.appAssetsAdapter, module.createUnavailableAssetsPorts())
  return { default: () => <module.AssetsPage ports={ports} /> }
})

const EagleSourcePage = lazy(async () => {
  const [module, runtime] = await Promise.all([
    import('@/features/assets'),
    import('@/app/adapters/assets-runtime'),
  ])
  const ports = createAssetsCapabilityPorts(runtime.appAssetsAdapter, module.createUnavailableAssetsPorts())
  return { default: () => <module.EagleSourcePage ports={ports} /> }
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