import { Suspense } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { NewShortplayPage, ShortplayDetailPage, ShortplaysPage } from './route-modules'

/** shortplay 路由：两层切片页面，只经 `@/features/shortplay` 门面懒加载。 */

export function ShortplayListRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <ShortplaysPage
        onOpen={(projectId) => navigate(`/shortplays/${projectId}`)}
        onNew={() => navigate('/shortplays/new')}
      />
    </Suspense>
  )
}

export function ShortplayNewRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <NewShortplayPage />
    </Suspense>
  )
}

export function ShortplayDetailRoute() {
  const params = useParams<{ projectId: string }>()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <ShortplayDetailPage projectId={params.projectId ?? ''} />
    </Suspense>
  )
}
