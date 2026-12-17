import { lazy, Suspense } from 'react'

/** tasks 路由：任务中心，只经 `@/features/tasks` 门面懒加载。 */
const TasksPage = lazy(async () => {
  const module = await import('@/features/tasks')
  return { default: module.TasksPage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">tasks</span>
    </div>
  )
}

export function TasksRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <TasksPage />
    </Suspense>
  )
}