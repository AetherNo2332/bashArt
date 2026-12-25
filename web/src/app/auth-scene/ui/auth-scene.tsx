import { useCallback } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { cn } from '@/shared/ui/cn'
import { useRefreshIdentitySession } from '../../providers/identity-session'
import { usePublicAppearance } from '../../providers/public-settings-provider'
import type { AuthPorts } from '../api/ports'
import { resolveSafeNext } from '../model/safe-next'
import type { AuthSession, AuthView } from '../model/types'
import { useAuthSettings, useReferralEntry } from '../hooks'
import { AuthPanel } from './auth-panel'
import { BrandStage } from './brand-stage'
import { LanguageMenu } from './language-menu'
import { SettingsNotices } from './settings-notices'

/** 视图 → 独立页路径；页内切换保留 `next` 回跳参数。 */
const VIEW_PATH: Record<AuthView, string> = {
  login: '/login',
  register: '/register',
  recovery: '/forgot-password',
}

export interface AuthSceneProps {
  view: AuthView
  ports: AuthPorts
  onSuccess?: (session?: AuthSession) => void
  onNavigate?: (view: AuthView) => void
}

/**
 * 认证独立页场景：
 * - 默认采用 OpenCode 式全屏极简留白 + 居中窄列（无噪点 ASCII 装饰）；
 * - 若站点外观显式配置了登录影片或海报，则自动切换为双栏媒体展示。
 */
export function AuthScene({ view, ports, onSuccess, onNavigate }: AuthSceneProps) {
  const t = useT()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const refreshIdentitySession = useRefreshIdentitySession()
  const appearance = usePublicAppearance()
  const { status, settings, error, reload } = useAuthSettings(ports)
  const safeNext = resolveSafeNext(searchParams.get('next'))
  const hasCustomMedia = Boolean(appearance.loginVideo || appearance.loginPoster)

  // URL 上的 ?ref= 会话级记住，登录 / 注册切换不丢；注册成功后由表单清除。
  useReferralEntry(searchParams.get('ref'))

  const defaultNavigate = useCallback(
    (nextView: AuthView) => {
      const target = VIEW_PATH[nextView]
      const next = searchParams.get('next')
      navigate(next ? `${target}?next=${encodeURIComponent(next)}` : target)
    },
    [navigate, searchParams],
  )
  const handleNavigate = onNavigate ?? defaultNavigate

  // 外部（装配层）已接管成功行为时用外部的；否则页面级默认闭环：刷新单一真源 +
  // replace 回跳安全站内路径。replace 避免成功后浏览器「返回」又落回 /login。
  const handleSuccess = useCallback(
    (session?: AuthSession) => {
      if (onSuccess) {
        onSuccess(session)
        return
      }
      void refreshIdentitySession()
      navigate(safeNext, { replace: true })
    },
    [onSuccess, refreshIdentitySession, navigate, safeNext],
  )

  return (
    <div
      className={cn(
        'min-h-dvh bg-app',
        hasCustomMedia && 'grid h-dvh lg:grid-cols-[minmax(0,1.32fr)_minmax(520px,1fr)]',
      )}
    >
      {hasCustomMedia ? (
        <div className="hidden h-full lg:block">
          <BrandStage variant="scene" />
        </div>
      ) : null}

      <div className="flex min-h-dvh flex-col bg-app">
        <header className="flex items-center justify-between gap-2 px-5 py-4 lg:px-8">
          <Button
            variant="ghost"
            size="sm"
            onClick={() => navigate('/')}
            className="text-faint hover:text-fg"
          >
            <ArrowLeft className="size-4" />
            {t('auth.common.backHome')}
          </Button>
          <LanguageMenu />
        </header>

        <main className="bc-page-enter mx-auto flex w-full max-w-[360px] flex-1 flex-col justify-center gap-5 px-5 pb-12 pt-4">
          <AuthPanel
            view={view}
            ports={ports}
            settings={settings}
            nextPath={safeNext}
            onSuccess={handleSuccess}
            onNavigate={handleNavigate}
          />
        </main>

        <SettingsNotices status={status} settings={settings} error={error} reload={reload} />

        {hasCustomMedia ? (
          <footer className="px-5 py-4 text-center text-caption text-faint lg:px-8">
            {t('auth.common.footerPrefix')}
          </footer>
        ) : null}
      </div>
    </div>
  )
}
