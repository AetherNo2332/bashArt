import { lazy, Suspense } from 'react'
import { useNavigate, useParams } from 'react-router-dom'

/** shortplay 路由：两层切片页面，只经 `@/features/shortplay` 门面懒加载。 */
const ShortplaysPage = lazy(async () => {
  const module = await import('@/features/shortplay')
  return { default: module.ShortplaysPage }
})

const NewShortplayPage = lazy(async () => {
  const module = await import('@/features/shortplay')
  return { default: module.NewShortplayPage }
})

const ShortplayDetailPage = lazy(async () => {
  const module = await import('@/features/shortplay')
  return { default: module.ShortplayDetailPage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">shortplay</span>
    </div>
  )
}

export function ShortplayListRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteFallback />}>
      <ShortplaysPage
        onOpen={(projectId) => navigate(`/shortplays/${projectId}`)}
        onNew={() => navigate('/shortplays/new')}
      />
    </Suspense>
  )
}

export function ShortplayNewRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <NewShortplayPage />
    </Suspense>
  )
}

export function ShortplayDetailRoute() {
  const params = useParams<{ projectId: string }>()
  return (
    <Suspense fallback={<RouteFallback />}>
      <ShortplayDetailPage projectId={params.projectId ?? ''} />
    </Suspense>
  )
}