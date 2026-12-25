import { useEffect, useRef } from 'react'
import { useT } from '@/i18n/react'
import { useToast } from '@/shared/ui/toast'
import { deriveLoginMethods } from '../model/rules'
import type { AuthFailure, AuthSettings } from '../model/types'
import type { SettingsStatus } from '../hooks/use-auth-settings'

const TOAST_IDS = ['auth:configError', 'auth:firstUser', 'auth:noMethod'] as const

export interface SettingsNoticesProps {
  status: SettingsStatus
  settings: AuthSettings
  error: AuthFailure | null
  reload: () => void
}

/**
 * 场景级配置状态 Toast（经全局 `useToast()` 投递至应用根 ToastViewport）：
 * 保持认证主表单极简留白；以语义色（info / warning）区分提示等级，
 * 用户手动关闭后在当前挂载周期内不再重复弹出，组件卸载时自动清理。
 */
export function SettingsNotices({ status, settings, error, reload }: SettingsNoticesProps) {
  const t = useT()
  const { show, dismiss } = useToast()
  const dismissedRef = useRef<Set<string>>(new Set())
  const reloadRef = useRef(reload)
  reloadRef.current = reload

  const methods = deriveLoginMethods(settings)
  const showNoMethod = settings.available && methods.every((method) => method === 'password')
  const showConfigError = status === 'error'
  const showFirstUser = settings.firstUser
  const errorDetail = error?.detail

  useEffect(() => {
    const sync = (active: boolean, id: string, render: () => void) => {
      if (!active) {
        dismissedRef.current.delete(id)
        dismiss(id)
        return
      }
      if (!dismissedRef.current.has(id)) render()
    }
    const markDismissed = (id: string) => () => {
      dismissedRef.current.add(id)
    }

    sync(showConfigError, 'auth:configError', () => {
      show({
        id: 'auth:configError',
        tone: 'warning',
        title: t('auth.notice.configErrorTitle'),
        description: errorDetail ?? t('auth.notice.configErrorBody'),
        actionLabel: t('auth.notice.retryAction'),
        onAction: () => reloadRef.current(),
        closeLabel: t('auth.common.close'),
        onDismiss: markDismissed('auth:configError'),
      })
    })
    sync(showFirstUser, 'auth:firstUser', () => {
      show({
        id: 'auth:firstUser',
        tone: 'info',
        title: t('auth.notice.firstUserTitle'),
        description: t('auth.notice.firstUserBody'),
        closeLabel: t('auth.common.close'),
        onDismiss: markDismissed('auth:firstUser'),
      })
    })
    sync(showNoMethod, 'auth:noMethod', () => {
      show({
        id: 'auth:noMethod',
        tone: 'warning',
        title: t('auth.notice.noMethodTitle'),
        description: t('auth.notice.noMethodBody'),
        closeLabel: t('auth.common.close'),
        onDismiss: markDismissed('auth:noMethod'),
      })
    })
  }, [t, show, dismiss, showConfigError, showFirstUser, showNoMethod, errorDetail])

  useEffect(() => {
    return () => {
      for (const id of TOAST_IDS) dismiss(id)
    }
  }, [dismiss])

  return null
}
