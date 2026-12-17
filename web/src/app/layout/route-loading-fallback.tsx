import { useEffect, useState, type CSSProperties } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { loaderClock } from './loader-clock'
import { LOADING_PHASES } from './loading-phases'
import { LoadingSignal } from './loading-signal'

/** 路由 fallback 挂载后延迟显示；避免快路由闪一下加载态。 */
export const ROUTE_FALLBACK_DELAY_MS = 140

export interface RouteLoadingFallbackProps {
  /** `content`：绝对定位在侧栏右侧内容区（AppShell / 画布壳）；`page`：独立场景页整屏（auth-scene / welcome）。 */
  variant?: 'content' | 'page'
  className?: string
}

/**
 * 路由级内容区 fallback（docs §10.1）：
 * - 挂载先渲染透明空占位（无文案、无 aria-label），140ms 后才显示「正在打开页面」+ 信号条；
 * - `position:absolute; inset:0` 只覆盖内容区，不遮 AppShell 侧栏；
 * - 与 loaderClock 共用会话时钟：慢路由 fallback 出现时沿用同一扫光相位与入场延迟。
 */
export function RouteLoadingFallback({ variant = 'content', className }: RouteLoadingFallbackProps) {
  const t = useT()
  const [visible, setVisible] = useState(false)
  const [style] = useState<CSSProperties>(() => loaderClock.read() as CSSProperties)

  useEffect(() => {
    loaderClock.enter()
    return () => loaderClock.leave()
  }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => setVisible(true), ROUTE_FALLBACK_DELAY_MS)
    return () => window.clearTimeout(timer)
  }, [])

  const copy = LOADING_PHASES.route

  return (
    <div
      data-route-loading-fallback={visible ? 'visible' : 'pending'}
      className={cn(
        'route-loading-fallback',
        variant === 'page' && 'route-loading-fallback-page',
        visible && 'is-visible',
        className,
      )}
      role="status"
      aria-live="polite"
      aria-label={visible ? t(copy.label) : undefined}
      style={style}
    >
      {visible ? (
        <div className="route-loading-fallback-content">
          <LoadingSignal className="route-loading-fallback-signal" />
          <span>{t(copy.label)}</span>
        </div>
      ) : null}
    </div>
  )
}