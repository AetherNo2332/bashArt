import * as DropdownPrimitive from '@radix-ui/react-dropdown-menu'
import { Check, ChevronDown } from 'lucide-react'
import { useState } from 'react'
import type { Ref } from 'react'
import { cn } from './cn'

/**
 * 选择器：复用现有 `@radix-ui/react-dropdown-menu` 原语，不引入新依赖、不引 antd。
 *
 * 外观对齐老项目覆盖层：
 * 触发器与 Input 同族（单层 1px 细线 + 内高光、6%/10%/12% 状态底、字号 13），
 * 圆角 8；quiet 菜单对齐老 workspace 浮层，用 raised 实底、16px 圆角、
 * 4px 内边距、无边框无投影与短淡入；选项 radius 12、min-height 36，
 * hover/selected 分别取 menu-item token。
 */
export interface SelectOption {
  value: string
  label: string
  disabled?: boolean
}

export interface SelectProps {
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  options: readonly SelectOption[]
  placeholder?: string
  disabled?: boolean
  className?: string
  'aria-label'?: string
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLButtonElement>
}

export function Select({
  value,
  defaultValue,
  onValueChange,
  options,
  placeholder,
  disabled,
  className,
  ref,
  ...rest
}: SelectProps) {
  const [inner, setInner] = useState<string | undefined>(defaultValue)
  const current = value !== undefined ? value : inner
  const selected = options.find((option) => option.value === current)

  return (
    <DropdownPrimitive.Root>
      <DropdownPrimitive.Trigger asChild>
        <button
          ref={ref}
          type="button"
          disabled={disabled}
          className={cn(
            'inline-flex h-control w-full items-center justify-between gap-2 rounded-md bc-field border bg-control-surface px-3 text-ui text-fg',
            'hover:bg-control-surface-hover data-[state=open]:bg-control-surface-active',
            'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled',
            '[&>svg]:size-4 [&>svg]:shrink-0',
            className,
          )}
          {...rest}
        >
          <span className={cn('min-w-0 flex-1 truncate text-left', !selected && 'text-faint')}>
            {selected ? selected.label : (placeholder ?? '')}
          </span>
          <ChevronDown />
        </button>
      </DropdownPrimitive.Trigger>
      <DropdownPrimitive.Portal>
        <DropdownPrimitive.Content
          align="start"
          sideOffset={6}
          className={cn(
            'z-modal min-w-[var(--radix-dropdown-menu-trigger-width)] bc-quiet rounded-2xl bg-raised p-1 text-ui text-fg',
            'data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 duration-100',
          )}
        >
          {options.map((option) => {
            const isSelected = option.value === current
            return (
              <DropdownPrimitive.Item
                key={option.value}
                disabled={option.disabled}
                data-selected={isSelected ? 'true' : undefined}
                onSelect={() => {
                  if (value === undefined) setInner(option.value)
                  onValueChange?.(option.value)
                }}
                className={cn(
                  'flex min-h-9 cursor-default select-none items-center gap-2 rounded-xl px-3 py-2 text-ui text-fg outline-none',
                  'data-[highlighted]:bg-menu-item-hover data-[selected=true]:data-[highlighted]:bg-menu-item-selected data-[selected=true]:bg-menu-item-selected',
                  'data-[disabled]:cursor-not-allowed data-[disabled]:text-muted!',
                  '[&>svg]:size-4 [&>svg]:shrink-0',
                )}
              >
                <span className="min-w-0 flex-1 truncate">{option.label}</span>
                {isSelected ? <Check /> : null}
              </DropdownPrimitive.Item>
            )
          })}
        </DropdownPrimitive.Content>
      </DropdownPrimitive.Portal>
    </DropdownPrimitive.Root>
  )
}
