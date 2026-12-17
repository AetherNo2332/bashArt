import { lazy, Suspense } from 'react'

/** admin 路由：`/admin/*` 全部配置对象由域内声明解析，路由层只做懒加载。 */
const AdminPage = lazy(async () => {
  const module = await import('@/features/admin')
  return { default: module.AdminPage }
})

function RouteFallback() {
  return (
    <div
      className="grid h-full min-h-64 place-items-center text-caption text-faint"
      aria-busy="true"
    >
      <span className="font-mono">admin</span>
    </div>
  )
}

export function AdminRoute() {
  return (
    <Suspense fallback={<RouteFallback />}>
      <AdminPage />
    </Suspense>
  )
}