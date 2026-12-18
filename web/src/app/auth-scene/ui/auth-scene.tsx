import { useCallback } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { useRefreshIdentitySession } from '../../providers/identity-session'
import type { AuthPorts } from '../api/ports'
import { resolveSafeNext } from '../model/safe-next'
import type { AuthSession, AuthView } from '../model/types'
import { useAuthSettings } from '../hooks/use-auth-settings'
import { AuthPanel } from './auth-panel'
import { BrandStage } from './brand-stage'
import { LanguageMenu } from './language-menu'
import { SettingsNotices } from './settings-notices'

export interface AuthSceneProps {
  view: AuthView
  ports: AuthPorts
  onSuccess?: (session?: AuthSession) => void
  onNavigate?: (view: AuthView) => void
}

/**
 * 双栏认证场景：左品牌影片区 + 右表单区（max-w 460）；lg 以下纵向堆叠。
 * 配置快照经端口读取；读取失败给 amber + 重新读取；无验证码方式 / 首用户走对应通知。
 */
export function AuthScene({ view, ports, onSuccess, onNavigate }: AuthSceneProps) {
  const t = useT()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const refreshIdentitySession = useRefreshIdentitySession()
  const { status, settings, error, reload } = useAuthSettings(ports)
  const safeNext = resolveSafeNext(searchParams.get('next'))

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
      <div className="hidden lg:block">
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
          <AuthPanel view={view} ports={ports} settings={settings} onSuccess={handleSuccess} onNavigate={onNavigate} />
        </main>

        <footer className="px-4 py-3 text-caption leading-[var(--lh-body)] text-muted lg:px-8">
          {t('auth.common.footerPrefix')}
        </footer>
      </div>
    </div>
  )
}
