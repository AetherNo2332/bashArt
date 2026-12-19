import * as DropdownPrimitive from '@radix-ui/react-dropdown-menu'
import { Check, ChevronDown } from 'lucide-react'
import { useState } from 'react'
import type { Ref } from 'react'
import { cn } from './cn'

/**
 * 选择器：复用现有 `@radix-ui/react-dropdown-menu` 原语，不引入新依赖、不引 antd。
 *
 * 外观对齐老项目覆盖层：
 * 触发器与 Input 同族（透明前景叠加 6%/10%/12%、border transparent、focus 无阴影无光圈、
 * 字号 13），radius 8（老 app-theme.ts Input/Select borderRadius 8）；面板实底 popover 色、radius 8、1px line、
 * 浮层阴影、无 backdrop-filter；菜单项 min-height 36 / padding 8px 12px / radius 8，
 * hover 前景 6%、selected 前景 12%。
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
            'inline-flex h-control w-full items-center justify-between gap-2 rounded-md bc-field border border-transparent bg-control-surface px-3 text-ui text-fg',
            'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft',
            'hover:bg-control-surface-hover data-[state=open]:bg-control-surface-active',
            'focus:shadow-none focus-visible:border-transparent',
            'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted',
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
            'z-modal min-w-[var(--radix-dropdown-menu-trigger-width)] bc-popup rounded-lg border border-line-subtle bg-elevated p-1.5 text-ui text-fg',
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
                  'flex min-h-9 cursor-default select-none items-center gap-2 rounded-md px-3 py-2 text-ui text-fg outline-none',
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
