import { useLocation } from 'react-router-dom'
import { resolveAdminRoute } from '../model/route'

/**
 * 当前后台路由解析：读 location.pathname，经注册表匹配到配置对象。
 * 不在 feature 内建嵌套路由或路由守卫；未命中由页面层落占位。
 */
export function useAdminRoute() {
  const location = useLocation()
  return { ...resolveAdminRoute(location.pathname), search: location.search }
}
