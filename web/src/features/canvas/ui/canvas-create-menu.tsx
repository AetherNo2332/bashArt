import * as DropdownPrimitive from '@radix-ui/react-dropdown-menu'
import type { ReactElement, ReactNode } from 'react'
import { useT } from '@/i18n/react'
import {
  DropdownItem,
  DropdownLabel,
  DropdownSeparator,
} from '@/shared/ui/dropdown'
import { CREATABLE_NODE_TYPES, iconFor, labelKeyFor } from '../model/registry'
import type { KnownNodeType } from '../model/types'
import { nodeIcon } from './node-icon'

/**
 * 420px 添加节点菜单：条目顺序与图标只来自节点注册表，
 * 未注册类型不出现；选中后由根组件关闭。
 */

export function CanvasCreateMenu(props: {
  open: boolean
  onOpenChange(open: boolean): void
  /** 触发按钮（页面给的是 dock 里的 + 按钮）。 */
  trigger: ReactNode
  onPick(type: KnownNodeType): void
}): ReactElement {
  const t = useT()

  return (
    <DropdownPrimitive.Root open={props.open} onOpenChange={props.onOpenChange}>
      <DropdownPrimitive.Trigger asChild>{props.trigger}</DropdownPrimitive.Trigger>
      <DropdownPrimitive.Portal>
        <DropdownPrimitive.Content
          align="start"
          side="top"
          sideOffset={6}
          className="z-modal w-[420px] min-w-44 rounded-lg border border-line bg-elevated p-1 text-ui shadow-lg"
        >
          <DropdownLabel>{t('canvas.create.node')}</DropdownLabel>
          {CREATABLE_NODE_TYPES.map((type) => {
            const Icon = nodeIcon(iconFor(type))
            return (
              <DropdownItem key={type} onSelect={() => props.onPick(type)}>
                <Icon size={15} aria-hidden className="text-muted" />
                <span>{t(labelKeyFor(type))}</span>
              </DropdownItem>
            )
          })}
          <DropdownSeparator />
          <p className="px-2 py-1.5 text-caption text-faint">{t('canvas.create.gap')}</p>
        </DropdownPrimitive.Content>
      </DropdownPrimitive.Portal>
    </DropdownPrimitive.Root>
  )
}
