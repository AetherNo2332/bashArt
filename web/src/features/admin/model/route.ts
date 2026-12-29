import { ADMIN_CONFIGS } from './configs/registry'
import type { AdminConfig, GroupId } from './types'

/**
 * 路由段解析与配置对象匹配（纯函数，不碰 React / 路由库）。
 *
 * 约定：pathname 以 `/admin` 起头；注册表路由模板的参数段写作 `:param`。
 * 匹配按注册表顺序进行，先静态后参数；未命中返回 matched=false，由页面层落占位。
 */

export interface ResolvedRoute {
  config: AdminConfig | null
  params: Record<string, string>
  matched: boolean
  search?: string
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

/** 解码单个路径段；非法转义保留原文本。 */
function decodeSegment(raw: string): string {
  try {
    return decodeURIComponent(raw)
  } catch {
    return raw
  }
}

/** 按注册表解析当前 pathname；静态段大小写无关匹配，`:param` 段保留原始大小写并解码。 */
export function resolveAdminRoute(pathname: string): ResolvedRoute {
  const rawSegments = pathname
    .split('/')
    .map((segment) => segment.trim())
    .filter((segment) => segment.length > 0)
  const segments = rawSegments.map((segment) => segment.toLowerCase())
  if (segments.length === 0 || segments[0] !== 'admin') {
    return { config: null, params: {}, matched: false }
  }

  for (const config of ADMIN_CONFIGS) {
    const matched = matchRoute(config.route, segments)
    if (matched === null) continue
    const templateSegments = config.route
      .split('/')
      .map((segment) => segment.trim())
      .filter((segment) => segment.length > 0)
    const params: Record<string, string> = {}
    for (let index = 0; index < templateSegments.length; index += 1) {
      const templateSegment = templateSegments[index]
      const rawSegment = rawSegments[index]
      if (templateSegment?.startsWith(':') && rawSegment !== undefined) {
        params[templateSegment.slice(1)] = decodeSegment(rawSegment)
      }
    }
    return { config, params, matched: true }
  }
  return { config: null, params: {}, matched: false }
}

export function configById(id: string): AdminConfig | undefined {
  return ADMIN_CONFIGS.find((config) => config.id === id)
}

/** 后台首页路由（运行总览）；品牌/返回入口统一从这里取，不在各组件重复回退。 */
export function adminHomeRoute(): string {
  return configById('overview')?.route ?? '/admin'
}

export function configsByGroup(group: GroupId): AdminConfig[] {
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

/** 每条配置对象的组是否在已登记分组内（A–H 去掉已退役的 E）。 */
export function allGroupsKnown(): boolean {
  const known: readonly string[] = ['A', 'B', 'C', 'D', 'F', 'G', 'H']
  return ADMIN_CONFIGS.every((config) => known.includes(config.group))
}
