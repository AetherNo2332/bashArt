import * as Dialog from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import type { ReactNode } from 'react'
import { useT } from '@/i18n/react'
import { Button } from '@/shared/ui/button'
import { ConfirmDialog } from '@/shared/ui/dialog'
import type { AdminActionResult } from '../../model/ports'
import { failureKey } from '../../model/channel-workspace-labels'

/**
 * 渠道工作区通用模态容器（Radix Dialog 自带外部点击与 Escape 关闭，不二次挂监听）。
 * `busy` 时禁用默认关闭，避免写操作进行中丢状态。
 */
export function WorkspaceDialog(props: {
  open: boolean
  title: string
  description?: string
  wide?: boolean
  busy?: boolean
  onClose: () => void
  footer?: ReactNode
  children: ReactNode
}) {
  const t = useT()
  const close = () => {
    if (!props.busy) props.onClose()
  }
  return (
    <Dialog.Root open={props.open} onOpenChange={(next) => (next ? undefined : close())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content
          className={
            props.wide
              ? 'fixed left-1/2 top-1/2 z-modal flex max-h-[min(88vh,900px)] w-[min(var(--modal-width-wide),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col rounded-2xl border border-line bg-raised'
              : 'fixed left-1/2 top-1/2 z-modal flex max-h-[min(88vh,900px)] w-[min(var(--modal-width-standard),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 flex-col rounded-2xl border border-line bg-raised'
          }
        >
          <div className="flex items-start justify-between gap-3 border-b border-line px-4 py-3">
            <div className="min-w-0">
              <Dialog.Title className="text-heading font-semibold text-fg">{props.title}</Dialog.Title>
              {props.description ? (
                <Dialog.Description className="mt-1 text-caption text-muted">
                  {props.description}
                </Dialog.Description>
              ) : null}
            </div>
            <Dialog.Close asChild>
              <Button variant="ghost" size="icon-sm" disabled={props.busy} aria-label={t('admin.common.close')}>
                <X className="size-4" />
              </Button>
            </Dialog.Close>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">{props.children}</div>
          {props.footer ? (
            <div className="flex flex-wrap justify-end gap-2 border-t border-line px-4 py-3">
              {props.footer}
            </div>
          ) : null}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/** 分类化失败提示：机器可读 kind 译为主文案，后端 message 原样补充，不吞失败。 */
export function ResultFailureNotice(props: {
  result: { ok: boolean; kind: string; message: string }
}) {
  const t = useT()
  const text = [t(failureKey(props.result.kind)), props.result.message].filter(Boolean).join(': ')
  return (
    <p role="alert" className="rounded-md border border-danger-soft bg-danger-soft px-3 py-2 text-caption text-danger">
      {text}
    </p>
  )
}

/** 危险操作的二次确认（复用 shared/ui/dialog 的 ConfirmDialog）。 */
export function WorkspaceConfirm(props: {
  open: boolean
  title: string
  description?: string
  confirmLabel: string
  danger?: boolean
  busy?: boolean
  onConfirm: () => void
  onCancel: () => void
}) {
  const t = useT()
  return (
    <ConfirmDialog
      open={props.open}
      title={props.title}
      description={props.description}
      confirmLabel={props.confirmLabel}
      cancelLabel={t('admin.common.cancel')}
      danger={props.danger}
      onConfirm={props.onConfirm}
      onCancel={props.onCancel}
    />
  )
}

export function isFailure(result: AdminActionResult): result is { ok: false; kind: string; message: string } {
  return !result.ok
}
