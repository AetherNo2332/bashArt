/**
 * 路由渲染错误分类（纯逻辑，无 React）。
 *
 * 离线 / 资源加载失败 / 通用三分类；资源失败覆盖 chunk、module、script、CSS
 * 加载错误与 404/410 响应状态。分类规则归此模块，页面只负责呈现。
 */

export type RouteErrorKind = 'offline' | 'resource' | 'generic'

/** chunk / module / script / CSS 加载失败的 message 片段（大小写不敏感）。 */
const RESOURCE_MESSAGE_PATTERNS = [
  /failed to fetch dynamically imported module/i,
  /importing a module script failed/i,
  /error loading dynamically imported module/i,
  /loading chunk/i,
  /chunkloaderror/i,
  /unable to preload css/i,
  /loading css chunk/i,
  /failed to fetch/i,
]

function statusOf(error: unknown): number | undefined {
  if (error instanceof Response) return error.status
  if (typeof error === 'object' && error !== null) {
    const record = error as Record<string, unknown>
    for (const field of ['status', 'statusCode', 'code'] as const) {
      const value = record[field]
      if (typeof value === 'number') return value
    }
  }
  return undefined
}

/**
 * 路由渲染错误分类：
 * - `offline`：当前判为离线（online === false）；
 * - `resource`：chunk/module/script/CSS 加载失败，或响应状态 404/410；
 * - `generic`：其余运行期错误。
 */
export function classifyRouteError(error: unknown, online: boolean): RouteErrorKind {
  if (online === false) return 'offline'
  const status = statusOf(error)
  if (status === 404 || status === 410) return 'resource'
  const message = error instanceof Error ? error.message : String(error)
  if (RESOURCE_MESSAGE_PATTERNS.some((pattern) => pattern.test(message))) return 'resource'
  return 'generic'
}

/** 当前是否在线；环境缺少 navigator 时按在线处理。 */
export function currentOnline(): boolean {
  return typeof navigator === 'undefined' ? true : navigator.onLine !== false
}
