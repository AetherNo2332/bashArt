import * as DropdownPrimitive from '@radix-ui/react-dropdown-menu'
import type { ReactNode } from 'react'
import { cn } from './cn'

/**
 * 下拉菜单（Radix 原语）：触发器由调用方给，菜单项走 token。
 * 不在这里塞业务动作——菜单内容一律由调用方声明。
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
            'z-modal min-w-44 rounded-lg border border-line bg-raised p-1 text-ui shadow-lg',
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
  shortcut?: string
  /** 原生 title：用于"为什么禁用"这类解释文案（不做浮层，避免嵌套 Trigger）。 */
  title?: string
}) {
  return (
    <DropdownPrimitive.Item
      disabled={props.disabled}
      title={props.title}
      onSelect={() => props.onSelect?.()}
      className={cn(
        'flex cursor-default select-none items-center gap-2 rounded-md px-2 py-1.5 text-ui outline-none',
        'data-[highlighted]:bg-line-subtle data-[disabled]:cursor-not-allowed data-[disabled]:opacity-50',
        props.destructive ? 'text-danger' : 'text-fg',
      )}
    >
      <span className="min-w-0 flex-1 truncate">{props.children}</span>
      {props.shortcut ? (
        <span className="shrink-0 font-mono text-label text-faint">{props.shortcut}</span>
      ) : null}
    </DropdownPrimitive.Item>
  )
}

export function DropdownLabel({ children }: { children: ReactNode }) {
  return (
    <DropdownPrimitive.Label className="px-2 py-1 text-label uppercase tracking-[var(--ls-caps)] text-faint">
      {children}
    </DropdownPrimitive.Label>
  )
}

export function DropdownSeparator() {
  return <DropdownPrimitive.Separator className="my-1 h-px bg-line-subtle" />
}