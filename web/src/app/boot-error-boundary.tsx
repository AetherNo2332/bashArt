import { Component, type ErrorInfo, type ReactNode } from 'react'
import { t } from '@/i18n'
import { Button } from '@/shared/ui/button'

interface BootErrorBoundaryProps {
  children: ReactNode
}

interface BootErrorBoundaryState {
  error: Error | null
}

/**
 * 渲染错误兜底边界：捕获 RouterProvider / 首屏子树在渲染期抛出的错误，给出居中告警卡片。
 *
 * class 组件不能用 `useT`；直接读内核运行时 `t`，在 render 期求值（非模块级常量），
 * 与函数组件渲染期取译文口径一致。
 */
export class BootErrorBoundary extends Component<BootErrorBoundaryProps, BootErrorBoundaryState> {
  override state: BootErrorBoundaryState = { error: null }

  static getDerivedStateFromError(error: unknown): BootErrorBoundaryState {
    return { error: error instanceof Error ? error : new Error(String(error)) }
  }

  override componentDidCatch(error: unknown, info: ErrorInfo): void {
    console.error('[boot-error-boundary]', error, info.componentStack)
  }

  private reset = (): void => {
    this.setState({ error: null })
  }

  override render(): ReactNode {
    const { error } = this.state
    if (!error) return this.props.children

    return (
      <div className="grid h-full place-items-center p-6">
        <div
          role="alert"
          data-boot-error-boundary="true"
          className="max-w-md rounded-lg border border-line bg-danger-soft p-4"
        >
          <p className="text-ui font-medium text-danger">{t('app.error.boundaryTitle')}</p>
          <p className="mt-1 text-caption text-muted">{t('app.error.boundaryBody')}</p>
          <p className="mt-2 break-words font-mono text-label text-danger">{error.message}</p>
          <div className="mt-3 flex gap-3">
            <Button type="button" variant="default" onClick={this.reset}>
              {t('app.error.retry')}
            </Button>
            <Button type="button" variant="outline" onClick={() => window.location.reload()}>
              {t('app.error.reload')}
            </Button>
          </div>
        </div>
      </div>
    )
  }
}
