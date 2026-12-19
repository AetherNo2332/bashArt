import * as Dialog from '@radix-ui/react-dialog'
import type { ReactNode } from 'react'
import { Button } from './button'

/**
 * 二次确认对话框（Radix 原语）。冲突动作一律经它确认，避免误触改掉本地未保存内容。
 *
 * 外观对齐老项目 Modal 覆盖层：radius 16（--r-2xl）、raised 实底、1px 细线描边、
 * 顶部内高光与 64px 大范围柔和阴影；header 12px 16 / body 16 / footer 8px 16、title 16px。
 * z 序沿用新架构 `z-overlay`(100) / `z-modal`(110)，overlay 在下、content 在上。
 * 遮罩不加 backdrop-filter（老项目浮层为不透明实底，无需模糊）。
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
        <Dialog.Overlay className="fixed inset-0 z-overlay bg-overlay" />
        <Dialog.Content className="fixed left-1/2 top-1/2 z-modal w-[min(var(--modal-width-compact),calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 bc-dialog rounded-2xl border border-line bg-raised">
          <Dialog.Title className="px-4 pt-3 text-heading font-semibold text-fg">{title}</Dialog.Title>
          {description ? (
            <Dialog.Description className="px-4 pb-4 pt-2 text-caption leading-[var(--lh-body)] text-muted">
              {description}
            </Dialog.Description>
          ) : null}
          {props.children}
          <div className="flex justify-end gap-2 border-t border-line-subtle px-4 pb-4 pt-3">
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
