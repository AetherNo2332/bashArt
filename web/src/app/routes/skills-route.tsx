import { lazy, Suspense } from 'react'
import { useParams } from 'react-router-dom'

/** skills 路由：技能库 / 技能工作台 IDE / 插件中心，只经 `@/features/skills` 门面。 */
const SkillsPage = lazy(async () => {
  const module = await import('@/features/skills')
  return { default: module.SkillsPage }
})

const SkillIdePage = lazy(async () => {
  const module = await import('@/features/skills')
  return { default: module.SkillIdePage }
})

const PluginsPage = lazy(async () => {
  const module = await import('@/features/skills')
  return { default: module.PluginsPage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">skills</span>
    </div>
  )
}

export function SkillsRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <SkillsPage />
    </Suspense>
  )
}

export function SkillIdeRoute() {
  const params = useParams<{ skillId: string }>()
  return (
    <Suspense fallback={<RouteFallback />}>
      <SkillIdePage skillId={params.skillId ?? ''} />
    </Suspense>
  )
}

export function PluginsRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <PluginsPage />
    </Suspense>
  )
}