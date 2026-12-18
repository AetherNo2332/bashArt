import { Suspense } from 'react'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { ImageWorkbenchPage, VideoWorkbenchPage } from './route-modules'

/** workbench 路由：单页双壳，`kind` 由路由决定。 */

export function ImageWorkbenchRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <ImageWorkbenchPage />
    </Suspense>
  )
}

export function VideoWorkbenchRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <VideoWorkbenchPage />
    </Suspense>
  )
}
