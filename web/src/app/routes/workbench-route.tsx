import { lazy, Suspense } from 'react'

/** workbench 路由：单页双壳，`kind` 由路由决定。 */
const ImageWorkbenchPage = lazy(async () => {
  const module = await import('@/features/workbench')
  return { default: module.ImageWorkbenchPage }
})

const VideoWorkbenchPage = lazy(async () => {
  const module = await import('@/features/workbench')
  return { default: module.VideoWorkbenchPage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">workbench</span>
    </div>
  )
}

export function ImageWorkbenchRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <ImageWorkbenchPage />
    </Suspense>
  )
}

export function VideoWorkbenchRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <VideoWorkbenchPage />
    </Suspense>
  )
}