import * as Dialog from '@radix-ui/react-dialog'
import type { ReactNode } from 'react'
import { Button } from './button'

/**
 * 二次确认对话框（Radix 原语）。冲突动作一律经它确认，避免误触改掉本地未保存内容。
 * 遮罩与内容都走 token：`--bc-overlay` / `--bc-surface` / `--bc-line` / `--bc-shadow-*`。
 */
export function ConfirmDialog(props: {
  open: boolean
  title: string
  description?: string
  confirmLabel: string
  cancelLabel: string
  danger?: boolean
  onConfirm: () => void
  onCancel: () => void
  children?: ReactNode
}) {
  const { open, title, description, confirmLabel, cancelLabel, danger, onConfirm, onCancel } = props
  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onCancel())}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay backdrop-blur-[1px]" />
        <Dialog.Content className="z-modal fixed left-1/2 top-1/2 w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 rounded-2xl border border-line bg-surface p-5 shadow-xl">
          <Dialog.Title className="text-heading font-semibold text-fg">{title}</Dialog.Title>
          {description ? (
            <Dialog.Description className="mt-2 text-caption leading-[var(--lh-body)] text-muted">
              {description}
            </Dialog.Description>
          ) : null}
          {props.children}
          <div className="mt-5 flex justify-end gap-2">
            <Button variant="ghost" size="sm" onClick={onCancel}>
              {cancelLabel}
            </Button>
            <Button variant={danger ? 'danger' : 'default'} size="sm" onClick={onConfirm}>
              {confirmLabel}
            </Button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}