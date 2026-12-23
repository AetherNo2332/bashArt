import { useCallback } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { useRefreshIdentitySession } from '../../providers/identity-session'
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
 * 双栏认证场景：左品牌影片区 + 右表单区（max-w 460）；lg 以下纵向堆叠。
 * 配置快照经端口读取；读取失败给 amber + 重新读取；无验证码方式 / 首用户走对应通知。
 * 默认导航在登录 / 注册 / 找回密码间切换并保留 `next`；外部注入 onNavigate 时优先外部。
 */
export function AuthScene({ view, ports, onSuccess, onNavigate }: AuthSceneProps) {
  const t = useT()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const refreshIdentitySession = useRefreshIdentitySession()
  const { status, settings, error, reload } = useAuthSettings(ports)
  const safeNext = resolveSafeNext(searchParams.get('next'))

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
    <div className="grid h-dvh lg:grid-cols-[minmax(0,1.32fr)_minmax(520px,1fr)]">
      <div className="hidden h-full lg:block">
        <BrandStage variant="scene" />
      </div>

      <div className="flex min-h-0 flex-col bg-app">
        <header className="flex items-center justify-between gap-2 px-4 py-3 lg:px-8">
          <Button variant="ghost" size="sm" onClick={() => navigate('/')}>
            <ArrowLeft className="size-4" />
            {t('auth.common.backHome')}
          </Button>
          <LanguageMenu />
        </header>

        <main className="mx-auto flex w-full max-w-md flex-1 flex-col justify-center gap-5 px-4 py-6 lg:px-8">
          <SettingsNotices status={status} settings={settings} error={error} reload={reload} />
          <AuthPanel
            view={view}
            ports={ports}
            settings={settings}
            nextPath={safeNext}
            onSuccess={handleSuccess}
            onNavigate={handleNavigate}
          />
        </main>

        <footer className="px-4 py-3 text-caption leading-[var(--lh-body)] text-muted lg:px-8">
          {t('auth.common.footerPrefix')}
        </footer>
      </div>
    </div>
  )
}
