import { Suspense } from 'react'
import { useParams } from 'react-router-dom'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { PluginsPage, SkillIdePage, SkillsPage } from './route-modules'

/** skills 路由：技能库 / 技能工作台 IDE / 插件中心，只经 `@/features/skills` 门面。 */

export function SkillsRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <SkillsPage />
    </Suspense>
  )
}

export function SkillIdeRoute() {
  const params = useParams<{ skillId: string }>()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <SkillIdePage skillId={params.skillId ?? ''} />
    </Suspense>
  )
}

export function PluginsRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <PluginsPage />
    </Suspense>
  )
}
