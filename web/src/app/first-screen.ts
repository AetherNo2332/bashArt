import { useSyncExternalStore } from 'react'

/**
 * 首屏内容已渲染的单一信号源（装配层运行时状态）。
 *
 * 路由页面组件第一次真正提交（不是壳、不是 Suspense fallback）时由 route-lazy 标记；
 * 标记之后才允许：
 *   1. 启动其他域的后台空闲预取（不与当前路由抢带宽）；
 *   2. 挂载非首屏必须的全局 chunk（agent 面板宿主、登录弹窗宿主）。
 * 幂等：只翻转一次。
 */
let ready = false
const listeners = new Set<() => void>()

export function markFirstScreenReady(): void {
  if (ready) return
  ready = true
  for (const listener of [...listeners]) listener()
}

export function isFirstScreenReady(): boolean {
  return ready
}

export function subscribeFirstScreenReady(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useFirstScreenReady(): boolean {
  return useSyncExternalStore(subscribeFirstScreenReady, isFirstScreenReady, isFirstScreenReady)
}