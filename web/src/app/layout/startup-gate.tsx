import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import { FullScreenLoader } from './full-screen-loader'
import { startupStageView, type StartupStage } from './loading-phases'

export interface StartupGateProps {
  stage: StartupStage
  onRetry?: () => void
  children?: ReactNode
}

/**
 * 分层启动状态机的唯一呈现入口（docs §10.1）：
 * restoring-session / preparing-workspace → 全屏 loader；session-error / workspace-error → 标题 +
 * 「工作区已暂停，请重试。」+ 重试；ready → children。全部从 STARTUP_STAGE_VIEWS 派生。
 *
 * 当前不挂在匿名首屏（不阻塞首屏、不伪造会话恢复）；接入 identity 恢复时由 app/ 装配层
 * 把恢复状态映射为 `stage` 并传入 onRetry。
 */
export function StartupGate({ stage, onRetry, children }: StartupGateProps) {
  const t = useT()
  const view = startupStageView(stage)
  if (view.kind === 'ready') return <>{children}</>
  if (view.kind === 'loader') return <FullScreenLoader phase={view.phase} />
  return (
    <div className="full-screen-loader" role="alert" data-startup-error={stage}>
      <div className="full-screen-loader-copy">
        <strong>{t(view.title)}</strong>
        <span>{t(view.body)}</span>
      </div>
      {onRetry ? (
        <button type="button" className="startup-error-retry" onClick={onRetry}>
          {t('app.error.retry')}
        </button>
      ) : null}
    </div>
  )
}