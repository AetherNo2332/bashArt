import * as DropdownPrimitive from '@radix-ui/react-dropdown-menu'
import type { ReactNode } from 'react'
import { cn } from './cn'

/**
 * 下拉菜单（Radix 原语）：触发器由调用方给，菜单项走 token。
 * 不在这里塞业务动作——菜单内容一律由调用方声明。
 *
 * 外观对齐老项目 quiet 菜单：raised 实底、16px 圆角、4px 内边距、短淡入、无边框无投影；
 * 菜单项 min-height 36 / padding 8px 12px / radius 12，
 * hover 与 selected 分别取 muted / hover 语义面。
 */
export function Dropdown(props: {
  trigger: ReactNode
  children: ReactNode
  align?: 'start' | 'center' | 'end'
  side?: 'top' | 'right' | 'bottom' | 'left'
  className?: string
}) {
  return (
    <DropdownPrimitive.Root>
      <DropdownPrimitive.Trigger asChild>{props.trigger}</DropdownPrimitive.Trigger>
      <DropdownPrimitive.Portal>
        <DropdownPrimitive.Content
          align={props.align ?? 'start'}
          side={props.side ?? 'bottom'}
          sideOffset={6}
          className={cn(
            'z-modal min-w-44 bc-quiet rounded-2xl bg-raised p-1 text-ui text-fg',
            'data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 duration-100',
            props.className,
          )}
        >
          {props.children}
        </DropdownPrimitive.Content>
      </DropdownPrimitive.Portal>
    </DropdownPrimitive.Root>
  )
}

export function DropdownItem(props: {
  children: ReactNode
  onSelect?: () => void
  disabled?: boolean
  destructive?: boolean
  /** 选中态：透出 data-selected，样式走 `--bc-control-selected` 前景叠加。 */
  selected?: boolean
  shortcut?: string
  /** 原生 title：用于"为什么禁用"这类解释文案（不做浮层，避免嵌套 Trigger）。 */
  title?: string
}) {
  return (
    <DropdownPrimitive.Item
      disabled={props.disabled}
      title={props.title}
      data-selected={props.selected ? 'true' : undefined}
      onSelect={() => props.onSelect?.()}
      className={cn(
        'flex min-h-9 cursor-default select-none items-center gap-2 rounded-xl px-3 py-2 text-ui outline-none',
        'data-[highlighted]:bg-menu-item-hover data-[selected=true]:data-[highlighted]:bg-menu-item-selected data-[selected=true]:bg-menu-item-selected',
        'data-[disabled]:cursor-not-allowed data-[disabled]:text-muted!',
        props.destructive ? 'text-danger' : 'text-fg',
      )}
    >
      <span className="flex min-w-0 flex-1 items-center gap-2 truncate">{props.children}</span>
      {props.shortcut ? <span className="shrink-0 font-mono text-caption text-faint">{props.shortcut}</span> : null}
    </DropdownPrimitive.Item>
  )
}

export function DropdownLabel({ children }: { children: ReactNode }) {
  return (
    <DropdownPrimitive.Label className="px-3 py-2 text-label uppercase tracking-[var(--ls-caps)] text-muted">
      {children}
    </DropdownPrimitive.Label>
  )
}

export function DropdownSeparator() {
  return <DropdownPrimitive.Separator className="my-1 h-px bg-line-subtle" />
}
