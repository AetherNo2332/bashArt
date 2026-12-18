import { Suspense } from 'react'
import { CreationHomePage, CreationSessionPage, WelcomePage } from './route-modules'

/** creation 路由：只经 `@/features/creation` 门面懒加载。 */

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-muted"
      aria-busy="true"
    >
      <span className="font-mono">creation</span>
    </div>
  )
}

export function CreationHomeRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <CreationHomePage />
    </Suspense>
  )
}

export function CreationSessionRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <CreationSessionPage />
    </Suspense>
  )
}

/** `/welcome` 是工作区外壳之外的公开独立页，页面自带整页布局。 */
export function WelcomeRoute() {
  return (
    <Suspense
      fallback={
        <div
          className="grid min-h-dvh place-items-center bg-app text-caption text-muted"
          aria-busy="true"
        >
          <span className="font-mono">welcome</span>
        </div>
      }
    >
      <WelcomePage />
    </Suspense>
  )
}