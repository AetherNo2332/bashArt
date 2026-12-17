import { Suspense } from 'react'
import { TasksPage } from './route-modules'

/** tasks 路由：任务中心，只经 `@/features/tasks` 门面懒加载。 */

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-muted"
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