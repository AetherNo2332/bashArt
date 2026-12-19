/**
 * 后台空闲预取的纯逻辑（无浏览器 API、无业务 import），供单测与 runtime 共用。
 */
import type { FeatureKey } from './route-paths'

/**
 * 首屏内容渲染完成后的后台预取顺序（当前路由域自动跳过）：
 * 先画布 / 短剧两个重域（用户最常切换），再其余侧栏出口；auth / agent 不在队列里
 * （前者是独立场景，后者随首屏后的延后挂载加载）。
 */
export const BACKGROUND_PREFETCH_ORDER: readonly FeatureKey[] = [
  'canvas',
  'drama',
  'creation',
  'assets',
  'tasks',
  'workbench',
  'skills',
  'ecommerce',
  'shortplay',
  'account',
  'affiliate',
  'admin',
]

export interface NetworkInformationLike {
  saveData?: boolean
  effectiveType?: string
}

/**
 * 只在「用户没有省流、网络不是慢网、在线」时做后台预取：
 * 慢网下后台下载会拖慢用户真正要打开的下一个页面，应把带宽留给前台。
 */
export function connectionAllowsPrefetch(
  connection: NetworkInformationLike | null | undefined,
  online = true,
): boolean {
  if (!online) return false
  if (connection?.saveData) return false
  const type = connection?.effectiveType
  if (type === 'slow-2g' || type === '2g' || type === '3g') return false
  return true
}

/**
 * 逐个执行预取任务：上一个 settle（成功或失败都继续）后，再等下一次空闲才发起下一个，
 * 避免一次性并发大量请求拖慢当前页面，也让主线程有机会处理用户输入。
 */
export function runIdlePrefetch(
  tasks: ReadonlyArray<() => Promise<unknown>>,
  idle: (callback: () => void) => void,
): void {
  const queue = [...tasks]
  let scheduled = false
  const next = (): void => {
    if (scheduled) return
    const task = queue.shift()
    if (!task) return
    scheduled = true
    void Promise.resolve()
      .then(task)
      .catch(() => undefined)
      .finally(() => {
        scheduled = false
        if (queue.length > 0) idle(next)
      })
  }
  if (queue.length > 0) idle(next)
}