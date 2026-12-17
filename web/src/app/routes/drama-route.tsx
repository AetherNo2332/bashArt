import { Suspense } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import {
  DramaEpisodeWorkspacePage,
  DramaNewProjectPage,
  DramaProjectWorkspacePage,
  DramaProjectsPage,
} from './route-modules'

/** drama 路由：短剧/漫剧四层树页面，只经 `@/features/drama` 门面懒加载。 */

export function DramaListRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <DramaProjectsPage onNavigate={(to) => navigate(to)} />
    </Suspense>
  )
}

export function DramaNewRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <DramaNewProjectPage onNavigate={(to) => navigate(to)} />
    </Suspense>
  )
}

export function DramaWorkspaceRoute() {
  const navigate = useNavigate()
  const params = useParams<{ projectId: string }>()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <DramaProjectWorkspacePage
        projectId={params.projectId ?? ''}
        onNavigate={(to) => navigate(to)}
      />
    </Suspense>
  )
}

export function DramaEpisodeRoute() {
  const navigate = useNavigate()
  const params = useParams<{ projectId: string; episodeId: string }>()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <DramaEpisodeWorkspacePage
        projectId={params.projectId ?? ''}
        episodeId={params.episodeId ?? ''}
        onNavigate={(to) => navigate(to)}
      />
    </Suspense>
  )
}
