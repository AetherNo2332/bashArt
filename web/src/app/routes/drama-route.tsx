import { lazy, Suspense } from 'react'
import { useNavigate, useParams } from 'react-router-dom'

/** drama 路由：短剧/漫剧四层树页面，只经 `@/features/drama` 门面懒加载。 */
const ProjectsPage = lazy(async () => {
  const module = await import('@/features/drama')
  return { default: module.ProjectsPage }
})

const NewProjectPage = lazy(async () => {
  const module = await import('@/features/drama')
  return { default: module.NewProjectPage }
})

const ProjectWorkspacePage = lazy(async () => {
  const module = await import('@/features/drama')
  return { default: module.ProjectWorkspacePage }
})

const EpisodeWorkspacePage = lazy(async () => {
  const module = await import('@/features/drama')
  return { default: module.EpisodeWorkspacePage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">drama</span>
    </div>
  )
}

export function DramaListRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteFallback />}>
      <ProjectsPage onNavigate={(to) => navigate(to)} />
    </Suspense>
  )
}

export function DramaNewRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteFallback />}>
      <NewProjectPage onNavigate={(to) => navigate(to)} />
    </Suspense>
  )
}

export function DramaWorkspaceRoute() {
  const navigate = useNavigate()
  const params = useParams<{ projectId: string }>()
  return (
    <Suspense fallback={<RouteFallback />}>
      <ProjectWorkspacePage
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
    <Suspense fallback={<RouteFallback />}>
      <EpisodeWorkspacePage
        projectId={params.projectId ?? ''}
        episodeId={params.episodeId ?? ''}
        onNavigate={(to) => navigate(to)}
      />
    </Suspense>
  )
}