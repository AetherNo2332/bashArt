import { useEffect, useRef } from 'react'
import { LockKeyhole } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { useIdentitySession } from '../../providers/identity-session'
import { createUnavailableAuthPorts } from '../api/unavailable'
import type { AuthPorts } from '../api/ports'
import { useSharedCanvas } from '../hooks/use-shared-canvas'
import { useAuthDialogStore } from '../hooks/use-auth-dialog'
import { AuthNotice } from './auth-notice'

export interface ShareCanvasSceneProps {
  token: string
  ports?: AuthPorts
}

/**
 * 公开分享场景壳：顶栏「只读分享」角标 + 登录入口；画布只读视图与分享数据合同
 * （B-01/B-02）未对齐前，正文给占位空态，不造分享数据、不写编辑动作。
 */
export function ShareCanvasScene({ token, ports }: ShareCanvasSceneProps) {
  const t = useT()
  const resolvedPorts = ports ?? createUnavailableAuthPorts()
  const { status, share, error, reload } = useSharedCanvas(resolvedPorts, token)
  const openDialog = useAuthDialogStore((state) => state.openDialog)
  const { isAuthenticated } = useIdentitySession()

  // 登录弹窗成功后会话原地刷新（批次 B），此处只在 false→true 的跳变点补拉一次分享数据；
  // 初始已登录由 useSharedCanvas 的挂载加载覆盖，不重复请求。
  const wasAuthenticated = useRef(isAuthenticated)
  useEffect(() => {
    const previous = wasAuthenticated.current
    wasAuthenticated.current = isAuthenticated
    if (!previous && isAuthenticated) reload()
  }, [isAuthenticated, reload])

  return (
    <div className="flex h-dvh flex-col bg-app">
      <header className="flex items-center justify-between gap-2 border-b border-line-subtle px-4 py-3 lg:px-8">
        <div className="flex items-center gap-2">
          <LockKeyhole className="size-4 text-muted" />
          <span className="text-body font-semibold text-fg">{t('auth.share.badge')}</span>
        </div>
        <Button variant="outline" size="sm" onClick={() => openDialog('login', null)}>
          {t('auth.share.loginEntry')}
        </Button>
      </header>

      <main className="flex min-h-0 flex-1 flex-col items-center justify-center gap-4 p-6">
        {status === 'loading' ? (
          <p className="text-body text-muted" aria-busy="true">
            {t('auth.share.loading')}
          </p>
        ) : null}

        {status === 'error' ? (
          <AuthNotice
            tone={error?.kind === 'unavailable' ? 'warning' : 'danger'}
            title={error?.kind === 'unavailable' ? t('auth.share.unavailableTitle') : t('auth.share.errorTitle')}
            description={error?.detail ?? t('auth.share.errorBody')}
            actionLabel={error?.kind === 'unavailable' ? undefined : t('auth.notice.retryAction')}
            onAction={error?.kind === 'unavailable' ? undefined : reload}
          />
        ) : null}

        {status === 'ready' ? (
          <div className="flex w-full max-w-3xl flex-col items-center gap-3 rounded-lg border border-dashed border-line-subtle bg-sunken p-10">
            <p className="text-heading font-semibold text-fg">{share?.title ?? t('auth.share.canvasPlaceholder')}</p>
            <p className="text-body text-muted">{t('auth.share.canvasPlaceholder')}</p>
          </div>
        ) : null}
      </main>
    </div>
  )
}
