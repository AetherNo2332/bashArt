import { Suspense } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { SkillIdePage, SkillsPage } from './route-modules'

/** skills 路由：技能库 / 技能工作台 IDE，只经 `@/features/skills` 门面。 */

export function SkillsRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <SkillsPage onOpenWorkbench={(skillId) => navigate(`/skills/${encodeURIComponent(skillId)}/edit`)} />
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
