import { Select as SelectPrimitive } from 'radix-ui'
import { Check, ChevronDown } from 'lucide-react'
import { useState } from 'react'
import type { Ref } from 'react'
import { cn } from './cn'

/**
 * 选择器：使用已装 `radix-ui@1.9.1` 的真实 Select 原语（listbox / typeahead / 方向键漫游），
 * 不引 AntD、不再用 DropdownMenu 冒充 Select。
 *
 * 外观对齐老项目 quiet 覆盖层：触发器与 Input 同族（单层 1px 细线 + 内高光、6%/10%/12% 状态底、字号 13），
 * 圆角 8；菜单 raised 实底、16px 圆角、4px 内边距、无边框无投影与短淡入；选项 radius 12、min-height 36。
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
  /** 关联 label 的 id（透传到 Trigger）。 */
  id?: string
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
  id,
  ref,
  ...rest
}: SelectProps) {
  const [inner, setInner] = useState<string | undefined>(defaultValue)
  const current = value !== undefined ? value : inner

  return (
    <SelectPrimitive.Root
      value={current}
      disabled={disabled}
      onValueChange={(next) => {
        if (value === undefined) setInner(next)
        onValueChange?.(next)
      }}
    >
      <SelectPrimitive.Trigger
        ref={ref}
        id={id}
        className={cn(
          'inline-flex h-control w-full items-center justify-between gap-2 rounded-md bc-field border bg-control-surface px-3 text-ui text-fg',
          'hover:bg-control-surface-hover data-[state=open]:bg-control-surface-active',
          'disabled:cursor-not-allowed disabled:bg-control-surface-disabled disabled:text-muted disabled:hover:bg-control-surface-disabled',
          'data-[placeholder]:text-faint [&>svg]:size-4 [&>svg]:shrink-0',
          className,
        )}
        {...rest}
      >
        <span className="min-w-0 flex-1 truncate text-left">
          <SelectPrimitive.Value placeholder={placeholder ?? ''} />
        </span>
        <SelectPrimitive.Icon asChild>
          <ChevronDown />
        </SelectPrimitive.Icon>
      </SelectPrimitive.Trigger>
      <SelectPrimitive.Portal>
        <SelectPrimitive.Content
          position="popper"
          sideOffset={6}
          align="start"
          className={cn(
            'z-modal min-w-[var(--radix-select-trigger-width)] bc-quiet overflow-hidden rounded-2xl bg-raised p-1 text-ui text-fg',
            'data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 duration-100',
          )}
        >
          <SelectPrimitive.Viewport className="p-0">
            {options.map((option) => (
              <SelectPrimitive.Item
                key={option.value}
                value={option.value}
                disabled={option.disabled}
                className={cn(
                  'relative flex min-h-9 cursor-default select-none items-center gap-2 rounded-xl px-3 py-2 text-ui text-fg outline-none',
                  'data-[highlighted]:bg-menu-item-hover data-[state=checked]:bg-menu-item-selected data-[state=checked]:data-[highlighted]:bg-menu-item-selected',
                  'data-[disabled]:cursor-not-allowed data-[disabled]:text-muted!',
                  '[&>svg]:size-4 [&>svg]:shrink-0',
                )}
              >
                <SelectPrimitive.ItemText className="min-w-0 flex-1 truncate">
                  {option.label}
                </SelectPrimitive.ItemText>
                <SelectPrimitive.ItemIndicator className="ml-auto inline-flex shrink-0">
                  <Check className="size-4" />
                </SelectPrimitive.ItemIndicator>
              </SelectPrimitive.Item>
            ))}
          </SelectPrimitive.Viewport>
        </SelectPrimitive.Content>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  )
}
