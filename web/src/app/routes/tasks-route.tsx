import { Suspense } from 'react'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { TasksPage } from './route-modules'

/** tasks 路由：任务中心，只经 `@/features/tasks` 门面懒加载。 */

export function TasksRoute() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <TasksPage />
    </Suspense>
  )
}
