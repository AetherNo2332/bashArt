import { Suspense } from 'react'
import { ImageWorkbenchPage, VideoWorkbenchPage } from './route-modules'

/** workbench 路由：单页双壳，`kind` 由路由决定。 */

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-muted"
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