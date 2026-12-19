/**
 * 路由路径 → 业务域（纯函数，不依赖 React / react-router / 业务模块）。
 *
 * 启动入口在 T1 就要按当前 URL 并行预热当前路由域模块与文案，
 * 不能等到 router chunk 求值完再决定，所以这里保持零依赖。
 * 与 `router.tsx` 的 `handle.feature` 一致性由 `route-paths.test.ts` 守住。
 *
 * 这里也是「哪些路径无需账号 scope、游客可直接访问」的唯一声明：
 * `RequireAuth` 从 `isGuestWorkspacePath` 派生放行语义，不在守卫里另写一份路径清单。
 */
export type FeatureKey =
  | 'creation'
  | 'canvas'
  | 'drama'
  | 'assets'
  | 'tasks'
  | 'workbench'
  | 'skills'
  | 'ecommerce'
  | 'shortplay'
  | 'account'
  | 'affiliate'
  | 'admin'
  | 'agent'
  | 'auth'

const EXACT: Readonly<Record<string, FeatureKey>> = {
  '/': 'creation',
  '/create': 'creation',
  '/welcome': 'creation',
  '/canvas': 'canvas',
  '/assets': 'assets',
  '/plugins/eagle': 'assets',
  '/tasks': 'tasks',
  '/toolbox/image': 'workbench',
  '/toolbox/video': 'workbench',
  '/skills': 'skills',
  '/plugins': 'skills',
  '/settings': 'account',
  '/referral': 'affiliate',
  '/projects': 'drama',
  '/shortplays': 'shortplay',
  '/ecommerce': 'ecommerce',
  '/admin': 'admin',
  '/login': 'auth',
  '/register': 'auth',
  '/forgot-password': 'auth',
}

const PREFIX: ReadonlyArray<readonly [string, FeatureKey]> = [
  ['/canvas/', 'canvas'],
  ['/plugins/eagle/', 'assets'],
  ['/skills/', 'skills'],
  ['/settings/', 'account'],
  ['/projects/', 'drama'],
  ['/shortplays/', 'shortplay'],
  ['/admin/', 'admin'],
  ['/share/canvas/', 'auth'],
]

/** 解析当前路径所属的域；未匹配（404 / 未知路径）返回 null。 */
export function resolveRouteFeature(pathname: string): FeatureKey | null {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, '') || '/' : pathname
  const exact = EXACT[path]
  if (exact) return exact
  for (const [prefix, feature] of PREFIX) {
    if (path.startsWith(prefix)) return feature
  }
  return null
}

/**
 * 游客可匿名访问的「工作区落地 / 创作入口」白名单：去尾斜杠后精确匹配，不用前缀匹配，
 * 避免 `/create/xxx` 被误放行。登录守卫从本函数派生放行语义。
 */
const GUEST_WORKSPACE_PATHS: ReadonlySet<string> = new Set(['/', '/create'])

export function isGuestWorkspacePath(pathname: string): boolean {
  const path = pathname.length > 1 ? pathname.replace(/\/+$/, '') || '/' : pathname
  return GUEST_WORKSPACE_PATHS.has(path)
}