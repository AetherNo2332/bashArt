import { useT } from '@/i18n/react'
import { deriveLoginMethods } from '../model/rules'
import type { AuthFailure, AuthSettings } from '../model/types'
import type { SettingsStatus } from '../hooks/use-auth-settings'
import { AuthNotice } from './auth-notice'

export interface SettingsNoticesProps {
  status: SettingsStatus
  settings: AuthSettings
  error: AuthFailure | null
  reload: () => void
}

/** 配置快照派生的场景通知：读取失败 / 首用户 / 无验证码方式。 */
export function SettingsNotices({ status, settings, error, reload }: SettingsNoticesProps) {
  const t = useT()
  const methods = deriveLoginMethods(settings)
  const showNoMethod = settings.available && methods.every((method) => method === 'password')

  return (
    <>
      {status === 'error' ? (
        <AuthNotice
          tone="warning"
          title={t('auth.notice.configErrorTitle')}
          description={error?.detail ?? t('auth.notice.configErrorBody')}
          actionLabel={t('auth.notice.retryAction')}
          onAction={reload}
        />
      ) : null}
      {settings.firstUser ? (
        <AuthNotice tone="info" title={t('auth.notice.firstUserTitle')} description={t('auth.notice.firstUserBody')} />
      ) : null}
      {showNoMethod ? (
        <AuthNotice tone="warning" title={t('auth.notice.noMethodTitle')} description={t('auth.notice.noMethodBody')} />
      ) : null}
    </>
  )
}
