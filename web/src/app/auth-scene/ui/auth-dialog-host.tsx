import * as Dialog from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import { useCallback, useState } from 'react'
import { useT } from '@/i18n/react'
import { useRefreshIdentitySession } from '../../providers/identity-session'
import { createUnavailableAuthPorts } from '../api/unavailable'
import type { AuthPorts } from '../api/ports'
import { useAuthDialogStore } from '../hooks/use-auth-dialog'
import { useAuthSettings } from '../hooks/use-auth-settings'
import type { AuthView } from '../model/types'
import { AuthPanel } from './auth-panel'
import { SettingsNotices } from './settings-notices'

export interface AuthDialogHostProps {
  /** 认证端口；缺省用 unavailable 实现，表单只渲染外壳与占位。 */
  ports?: AuthPorts
}

/**
 * 全局登录弹窗宿主（OpenCode 极简居中单列风格）：
 * 去除吵闹的左侧点阵与彩色横幅，用克制的纯底窄容器让品牌徽标与表单本身说话。
 */
export function AuthDialogHost({ ports }: AuthDialogHostProps) {
  const t = useT()
  const [fallbackPorts] = useState(createUnavailableAuthPorts)
  const resolvedPorts = ports ?? fallbackPorts
  const { open, view, next, closeDialog, setView } = useAuthDialogStore()
  const { status, settings, error, reload } = useAuthSettings(resolvedPorts)
  const refreshIdentitySession = useRefreshIdentitySession()

  // next 是 RequireAuth 写入的当前业务页路径。弹窗覆盖在原页之上，成功后用户原地恢复：
  // profile 失效重取会让 RequireAuth 自动放行，无需（也无法，Router 之外）navigate。
  const nextPath = next ?? '/'
  const onSuccess = useCallback(() => {
    closeDialog('success')
    void refreshIdentitySession()
  }, [closeDialog, refreshIdentitySession])

  const onDismiss = useCallback(() => {
    closeDialog('dismiss')
  }, [closeDialog])

  // 弹窗内切换登录 / 注册 / 找回密码：只改视图，不改开合与 next。
  const onNavigate = useCallback((nextView: AuthView) => setView(nextView), [setView])

  return (
    <Dialog.Root open={open} onOpenChange={(nextOpen) => (!nextOpen ? onDismiss() : undefined)}>
      <Dialog.Portal>
        <Dialog.Overlay className="bc-dialog-overlay fixed inset-0 z-overlay bg-overlay backdrop-blur-md" />
        <Dialog.Content className="bc-dialog-content fixed left-1/2 top-1/2 z-modal w-[min(420px,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-2xl border border-line bg-app shadow-overlay">
          <Dialog.Title className="sr-only">{t('auth.dialog.title')}</Dialog.Title>
          <button
            type="button"
            aria-label={t('auth.dialog.close')}
            onClick={onDismiss}
            className="absolute right-3.5 top-3.5 z-10 inline-flex size-8 items-center justify-center rounded-md text-faint transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle hover:text-fg"
          >
            <X className="size-4" />
          </button>
          <div className="flex max-h-[calc(100dvh-2rem)] flex-col gap-5 overflow-y-auto px-8 pb-9 pt-11">
            <AuthPanel
              view={view}
              ports={resolvedPorts}
              settings={settings}
              nextPath={nextPath}
              onSuccess={onSuccess}
              onNavigate={onNavigate}
            />
          </div>
        </Dialog.Content>
        {open ? (
          <SettingsNotices status={status} settings={settings} error={error} reload={reload} />
        ) : null}
      </Dialog.Portal>
    </Dialog.Root>
  )
}
