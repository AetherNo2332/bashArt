import { useEffect, useState, type CSSProperties } from 'react'
import { useT } from '@/i18n/react'
import { loaderClock } from './loader-clock'
import { LOADING_PHASES, type StartupLoadingPhase } from './loading-phases'
import { LoadingSignal } from './loading-signal'

export interface FullScreenLoaderProps {
  /** 分层阶段：session（恢复工作区）/ workspace（准备创作环境）；文案来自 LOADING_PHASES 声明。 */
  phase: StartupLoadingPhase
}

/**
 * 全屏加载器（仅用于未来 identity 恢复门与独立场景的全屏等待；不挂在匿名首屏主路径）。
 * 时钟取 loaderClock：与 HTML 启动壳相位对齐；400ms 会话窗口内换 phase 不重播入场动画。
 */
export function FullScreenLoader({ phase }: FullScreenLoaderProps) {
  const t = useT()
  const copy = LOADING_PHASES[phase]
  const detail = copy.detail ? t(copy.detail) : undefined
  const [style] = useState<CSSProperties>(() => loaderClock.read() as CSSProperties)

  useEffect(() => {
    loaderClock.enter()
    return () => loaderClock.leave()
  }, [])

  return (
    <div
      data-full-screen-loader="true"
      data-loading-phase={phase}
      role="status"
      aria-live="polite"
      aria-label={detail ? t('app.loading.aria', { label: t(copy.label), detail }) : t(copy.label)}
      className="full-screen-loader"
      style={style}
    >
      <LoadingSignal />
      <div className="full-screen-loader-copy">
        <strong>{t(copy.label)}</strong>
        {detail ? <span>{detail}</span> : null}
      </div>
    </div>
  )
}