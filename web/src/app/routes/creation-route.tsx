import { Suspense } from 'react'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { CreationHomePage, CreationSessionPage, WelcomePage } from './route-modules'

/** creation 路由：只经 `@/features/creation` 门面懒加载。 */

export function CreationHomeRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <CreationHomePage />
    </Suspense>
  )
}

export function CreationSessionRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <CreationSessionPage />
    </Suspense>
  )
}

/** `/welcome` 是工作区外壳之外的公开独立页，页面自带整页布局，fallback 整屏覆盖。 */
export function WelcomeRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback variant="page" />}>
      <WelcomePage />
    </Suspense>
  )
}
