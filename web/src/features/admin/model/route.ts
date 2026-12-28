import { ADMIN_CONFIGS, EMBEDDED_CONFIGS } from './configs/registry'
import type { AdminConfig, AdminNavConfig, GroupId } from './types'

/**
 * 路由段解析与配置对象匹配（纯函数，不碰 React / 路由库）。
 *
 * 约定：pathname 以 `/admin` 起头；注册表路由模板的参数段写作 `:param`。
 * 匹配按注册表顺序进行，先静态后参数；未命中返回 matched=false，由页面层落占位。
 */

export interface ResolvedRoute {
  config: AdminNavConfig | null
  params: Record<string, string>
  matched: boolean
}

/** 把 pathname 拆成去空段（小写、去首尾斜杠）。 */
export function splitPath(pathname: string): string[] {
  return pathname
    .split('/')
    .map((segment) => segment.trim().toLowerCase())
    .filter((segment) => segment.length > 0)
}

/** 单条模板与段序列匹配；参数段捕获到 params。段数不等或静态段不符返回 null。 */
export function matchRoute(
  template: string,
  segments: readonly string[],
): Record<string, string> | null {
  const templateSegments = template
    .split('/')
    .map((segment) => segment.trim())
    .filter((segment) => segment.length > 0)
  if (templateSegments.length !== segments.length) return null

  const params: Record<string, string> = {}
  for (let index = 0; index < templateSegments.length; index += 1) {
    const templateSegment = templateSegments[index]
    const actualSegment = segments[index]
    if (templateSegment === undefined || actualSegment === undefined) return null
    if (templateSegment.startsWith(':')) {
      params[templateSegment.slice(1)] = actualSegment
      continue
    }
    if (templateSegment.toLowerCase() !== actualSegment) return null
  }
  return params
}

/** 按注册表解析当前 pathname；未命中时 config=null、matched=false。 */
export function resolveAdminRoute(pathname: string): ResolvedRoute {
  const segments = splitPath(pathname)
  if (segments.length === 0 || segments[0] !== 'admin') {
    return { config: null, params: {}, matched: false }
  }

  for (const config of ADMIN_CONFIGS) {
    const params = matchRoute(config.route, segments)
    if (params !== null) return { config, params, matched: true }
  }
  return { config: null, params: {}, matched: false }
}

/** 按 id 回查全量声明（含已收进工作区的配置对象）。 */
export function configById(id: string): AdminConfig | undefined {
  return [...ADMIN_CONFIGS, ...EMBEDDED_CONFIGS].find((config) => config.id === id)
}

export function configsByGroup(group: GroupId): AdminNavConfig[] {
  return ADMIN_CONFIGS.filter((config) => config.group === group)
}

/** 路由模板是否全局唯一（声明完整性校验用）。 */
export function routeTemplatesUnique(): boolean {
  const seen = new Set<string>()
  for (const config of ADMIN_CONFIGS) {
    if (seen.has(config.route)) return false
    seen.add(config.route)
  }
  return true
}

/** 每条配置对象的组是否在已登记分组内（A–H 去掉已退役的 E，另含 M 邮件服务）。 */
export function allGroupsKnown(): boolean {
  const known: readonly string[] = ['A', 'B', 'C', 'D', 'F', 'G', 'H', 'M']
  return ADMIN_CONFIGS.every((config) => known.includes(config.group))
}
