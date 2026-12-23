import { Suspense } from 'react'
import { useNavigate } from 'react-router-dom'
import { RouteLoadingFallback } from '../layout/route-loading-fallback'
import { TopNavAccount } from '../layout/top-nav-account'
import { AdminPage } from './route-modules'

/** admin 路由：`/admin/*` 全部配置对象由域内声明解析，路由层只做懒加载。 */

export function AdminRoute() {
  const navigate = useNavigate()
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <AdminPage
        headerAccount={<TopNavAccount variant="sidebar" />}
        onNavigate={navigate}
        onOpenWorkspace={() => navigate('/')}
        onOpenSettings={() => navigate('/settings')}
      />
    </Suspense>
  )
}
