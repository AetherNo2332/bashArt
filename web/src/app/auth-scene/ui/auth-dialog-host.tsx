import * as Dialog from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import { useState } from 'react'
import { useT } from '@/i18n/react'
import { createUnavailableAuthPorts } from '../api/unavailable'
import type { AuthPorts } from '../api/ports'
import { useAuthDialogStore } from '../hooks/use-auth-dialog'
import { useAuthSettings } from '../hooks/use-auth-settings'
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
  const { open, view, closeDialog } = useAuthDialogStore()
  const { status, settings, error, reload } = useAuthSettings(resolvedPorts)

  return (
    <Dialog.Root open={open} onOpenChange={(next) => (!next ? closeDialog() : undefined)}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-2xl border border-line bg-elevated shadow-xl">
          <Dialog.Title className="sr-only">{t('auth.dialog.title')}</Dialog.Title>
          <button
            type="button"
            aria-label={t('auth.dialog.close')}
            onClick={closeDialog}
            className="absolute right-3 top-3 inline-flex size-8 items-center justify-center rounded-md text-muted transition-colors duration-[var(--motion-dur-fast)] hover:bg-line-subtle hover:text-fg"
          >
            <X className="size-4" />
          </button>
          <div className="grid md:grid-cols-[minmax(0,1fr)_minmax(420px,1fr)]">
            <BrandStage variant="dialog" />
            <div className="flex min-h-0 flex-col gap-5 p-6">
              <SettingsNotices status={status} settings={settings} error={error} reload={reload} />
              <AuthPanel view={view} ports={resolvedPorts} settings={settings} onClose={closeDialog} />
            </div>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
