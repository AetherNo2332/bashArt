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
import { BrandStage } from './brand-stage'
import { SettingsNotices } from './settings-notices'

export interface AuthDialogHostProps {
  /** 认证端口；缺省用 unavailable 实现，表单只渲染外壳与占位。 */
  ports?: AuthPorts
}

/**
 * 全局登录弹窗宿主：左侧品牌舞台（4 项能力）+ 右侧共用 AuthPanel。
 * 弹窗开合 / 视图 / 回跳 next 归 zustand 跨 feature UI 态；不复制页面表单。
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
        <Dialog.Overlay className="bc-dialog-overlay fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="bc-dialog-content fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-wide),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="sr-only">{t('auth.dialog.title')}</Dialog.Title>
          <button
            type="button"
            aria-label={t('auth.dialog.close')}
            onClick={onDismiss}
            className="absolute right-4 top-4 z-10 inline-flex size-8 items-center justify-center rounded-md text-muted transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle hover:text-fg"
          >
            <X className="size-4" />
          </button>
          <div className="grid max-h-[calc(100dvh-2rem)] overflow-y-auto md:grid-cols-[minmax(0,1.08fr)_minmax(0,1fr)]">
            <BrandStage variant="dialog" />
            <div className="flex min-h-0 flex-col justify-center gap-5 p-6 pt-12 sm:p-8 sm:pt-12">
              <SettingsNotices status={status} settings={settings} error={error} reload={reload} />
              <AuthPanel
                view={view}
                ports={resolvedPorts}
                settings={settings}
                nextPath={nextPath}
                onSuccess={onSuccess}
                onNavigate={onNavigate}
              />
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
