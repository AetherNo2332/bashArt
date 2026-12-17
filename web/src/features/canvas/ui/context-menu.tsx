import type { ReactElement, ReactNode } from 'react'
import { m } from 'motion/react'
import { ClipboardCopy, Copy, Trash2 } from 'lucide-react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import { CREATABLE_NODE_TYPES, iconFor, labelKeyFor } from '../model/registry'
import { useCanvasStore } from '../model/store'
import type { KnownNodeType } from '../model/types'
import { nodeIcon } from './node-icon'

export interface CanvasContextMenuTarget {
  kind: 'node' | 'canvas'
  nodeId?: string
  world: { x: number; y: number }
  client: { x: number; y: number }
}

interface MenuItemProps {
  icon: ReactNode
  label: string
  badge?: string
  danger?: boolean
  disabled?: boolean
  onClick(): void
}

function MenuItem({ icon, label, badge, danger, disabled, onClick }: MenuItemProps) {
  return (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'flex h-8 w-full items-center gap-2 rounded-md px-2 text-left text-ui transition-colors duration-[var(--motion-dur-fast)]',
        'enabled:hover:bg-line-subtle disabled:cursor-not-allowed disabled:text-muted',
        danger ? 'text-danger' : 'text-fg',
      )}
    >
      <span className="grid shrink-0 place-items-center text-muted">{icon}</span>
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {badge ? <span className="shrink-0 text-label text-muted">{badge}</span> : null}
    </button>
  )
}

/**
 * 右键菜单展示层（224px）：节点目标给副本 / 复制文本 / 删除，画布目标按注册表列出可新建类型。
 * 关闭监听在父层 hook；本组件只渲染与回调，容器阻止指针冒泡避免触发背板选区。
 */
export function CanvasContextMenu(props: {
  target: CanvasContextMenuTarget | null
  onClose(): void
  onDuplicate(nodeId: string): void
  onDelete(): void
  onCopyText?(nodeId: string): void
  onCreateAt(type: KnownNodeType, world: { x: number; y: number }): void
}): ReactElement | null {
  const t = useT()
  const selectionCount = useCanvasStore((state) => state.selection.length)
  const { target } = props
  if (target === null) return null

  const nodeId = target.nodeId
  const run = (action: () => void) => () => {
    action()
    props.onClose()
  }

  return (
    <m.div
      role="menu"
      aria-label={t('canvas.a11y.contextMenu')}
      data-canvas-context-menu
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      transition={{ duration: 0.1, ease: 'easeOut' }}
      onPointerDown={(event) => event.stopPropagation()}
      className="surface-float z-modal w-56 rounded-lg border border-line p-1.5"
      style={{ position: 'fixed', left: target.client.x, top: target.client.y }}
    >
      {target.kind === 'node' ? (
        <>
          <MenuItem
            icon={<Copy size={14} aria-hidden />}
            label={t('canvas.menu.duplicate')}
            onClick={run(() => {
              if (nodeId !== undefined) props.onDuplicate(nodeId)
            })}
          />
          <MenuItem
            icon={<ClipboardCopy size={14} aria-hidden />}
            label={t('canvas.menu.copyText')}
            disabled={props.onCopyText === undefined}
            onClick={run(() => {
              if (nodeId !== undefined) props.onCopyText?.(nodeId)
            })}
          />
          <MenuItem
            icon={<Trash2 size={14} aria-hidden />}
            label={t('canvas.menu.delete')}
            danger
            badge={t('canvas.selection.count', { count: selectionCount })}
            onClick={run(props.onDelete)}
          />
        </>
      ) : (
        <>
          <span className="px-2 py-1 text-caption text-faint">{t('canvas.create.atPointer')}</span>
          {CREATABLE_NODE_TYPES.map((type) => {
            const Icon = nodeIcon(iconFor(type))
            return (
              <MenuItem
                key={type}
                icon={<Icon size={14} aria-hidden />}
                label={t(labelKeyFor(type))}
                onClick={run(() => props.onCreateAt(type, target.world))}
              />
            )
          })}
        </>
      )}
    </m.div>
  )
}
