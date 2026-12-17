import type { ReactNode } from 'react'
import { Suspense } from 'react'
import { useFirstScreenReady } from './first-screen'

/**
 * 非首屏全局 UI 的唯一挂载门（设计 §9.3）。
 *
 * 首屏内容提交信号到达前不渲染子树：既不触发其 Suspense 懒 chunk 下载，也不与当前页抢首屏带宽；
 * 就绪后用 Suspense 包住子树，懒组件挂起时显示 fallback。feature 域不感知加载策略。
 */
export function AfterFirstScreen({
  children,
  fallback = null,
}: {
  children: ReactNode
  fallback?: ReactNode
}) {
  const ready = useFirstScreenReady()
  if (!ready) return null
  return <Suspense fallback={fallback}>{children}</Suspense>
}
