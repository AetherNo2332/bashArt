import { useT } from '@/i18n/react'
import { usePublicAppearance } from '../../providers/public-settings-provider'
import type { AuthPorts } from '../api/ports'
import type { AuthSession, AuthSettings, AuthView } from '../model/types'
import { AuthBrandMark } from './auth-brand-mark'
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

const SUBTITLE_KEY: Record<AuthView, string> = {
  login: 'auth.login.subtitle',
  register: 'auth.register.subtitle',
  recovery: 'auth.recovery.subtitle',
}

/**
 * 共用认证面板（OpenCode 极简居中单列风格）：
 * 顶部单色徽标 + 克制居中标题 + 极简表单；页面与弹窗共用同一份逻辑。
 */
export function AuthPanel({ view, ports, settings, nextPath, onSuccess, onNavigate }: AuthPanelProps) {
  const t = useT()
  const appearance = usePublicAppearance()
  const brandName = appearance.brandName.trim() || t('app.brand.name')

  const heading =
    view === 'login'
      ? t('auth.login.heading', { brand: brandName })
      : view === 'register'
        ? settings.firstUser
          ? t('auth.login.firstUserAction')
          : t('auth.register.title')
        : t('auth.recovery.title')

  const subtitle =
    settings.firstUser && (view === 'login' || view === 'register')
      ? t('auth.login.firstUserHint')
      : t(SUBTITLE_KEY[view] as Parameters<typeof t>[0])

  return (
    <div key={view} className="bc-pane-enter flex w-full flex-col gap-7">
      <header className="flex flex-col items-center gap-3 text-center">
        <AuthBrandMark />
        <div className="flex flex-col gap-1.5">
          <h2 className="text-title font-medium leading-[var(--lh-heading)] tracking-[var(--ls-title)] text-fg">
            {heading}
          </h2>
          <p className="text-caption leading-[var(--lh-body)] text-faint">
            {subtitle}
          </p>
        </div>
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
