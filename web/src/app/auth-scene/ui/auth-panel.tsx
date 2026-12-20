import { useT } from '@/i18n/react'
import type { AuthPorts } from '../api/ports'
import type { AuthSession, AuthSettings, AuthView } from '../model/types'
import { AuthLoginForm } from './auth-login-form'
import { AuthRecoveryForm } from './auth-recovery-form'
import { AuthRegisterForm } from './auth-register-form'

export interface AuthPanelProps {
  view: AuthView
  ports: AuthPorts
  settings: AuthSettings
  /** 登录成功后的安全回跳路径；第三方 begin 透传。 */
  nextPath: string
  onSuccess?: (session?: AuthSession) => void
  onNavigate?: (view: AuthView) => void
}

const TITLE_KEY: Record<AuthView, string> = {
  login: 'auth.login.title',
  register: 'auth.register.title',
  recovery: 'auth.recovery.title',
}

const SUBTITLE_KEY: Record<AuthView, string> = {
  login: 'auth.login.subtitle',
  register: 'auth.register.subtitle',
  recovery: 'auth.recovery.subtitle',
}

/**
 * 共用认证面板：页面双栏与登录弹窗只换外壳，表单 / 协议 / 验证码逻辑只此一份。
 */
export function AuthPanel({ view, ports, settings, nextPath, onSuccess, onNavigate }: AuthPanelProps) {
  const t = useT()

  return (
    <div className="flex h-full flex-col gap-5">
      <header className="flex flex-col gap-1">
        <h2 className="text-title font-semibold leading-[var(--lh-heading)] text-fg">
          {t(TITLE_KEY[view] as Parameters<typeof t>[0])}
        </h2>
        <p className="text-ui leading-[var(--lh-body)] text-muted">
          {t(SUBTITLE_KEY[view] as Parameters<typeof t>[0])}
        </p>
      </header>

      {view === 'recovery' ? (
        <AuthRecoveryForm ports={ports} settings={settings} onSuccess={onSuccess} onNavigate={onNavigate} />
      ) : view === 'register' ? (
        <AuthRegisterForm
          ports={ports}
          settings={settings}
          nextPath={nextPath}
          onSuccess={onSuccess}
          onNavigate={onNavigate}
        />
      ) : (
        <AuthLoginForm
          ports={ports}
          settings={settings}
          nextPath={nextPath}
          onSuccess={onSuccess}
          onNavigate={onNavigate}
        />
      )}
    </div>
  )
}
