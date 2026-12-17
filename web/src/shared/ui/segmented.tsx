import { useState } from 'react'
import type { ReactNode, Ref } from 'react'
import { cn } from './cn'

/**
 * 分段控制器：无对应 Radix 原语，用一组 `aria-pressed` 按钮自建；不引入额外运行时。
 *
 * 外观对齐老项目 antd Segmented 覆盖层：
 * 容器 trackBg 前景 3.5%（dark 5.5%）、padding 2、radius 8；
 * 选中块 bg 前景 9%（selectedBg）、前景主色；item 高继承控件高（容器 36 / p 2 → item 32）。
 */
export interface SegmentedOption<T extends string = string> {
  value: T
  label: ReactNode
  disabled?: boolean
}

export interface SegmentedProps<T extends string = string> {
  options: readonly SegmentedOption<T>[]
  /** 受控值；传了就以它为准。 */
  value?: T
  /** 非受控初始值。 */
  defaultValue?: T
  onValueChange?: (value: T) => void
  className?: string
  'aria-label'?: string
  /** React 19 ref 作为普通 prop。 */
  ref?: Ref<HTMLDivElement>
}

export function Segmented<T extends string = string>({
  options,
  value,
  defaultValue,
  onValueChange,
  className,
  ref,
  ...rest
}: SegmentedProps<T>) {
  const [inner, setInner] = useState<T | undefined>(defaultValue)
  const active = value !== undefined ? value : inner

  return (
    <div
      ref={ref}
      role="group"
      className={cn('inline-flex h-9 items-center gap-0 rounded-md bg-control-track p-0.5', className)}
      {...rest}
    >
      {options.map((option) => {
        const selected = option.value === active
        return (
          <button
            key={option.value}
            type="button"
            aria-pressed={selected}
            data-selected={selected ? 'true' : undefined}
            disabled={option.disabled}
            onClick={() => {
              if (option.disabled || selected) return
              if (value === undefined) setInner(option.value)
              onValueChange?.(option.value)
            }}
            className={cn(
              'inline-flex h-full select-none items-center justify-center whitespace-nowrap rounded-md px-3 text-ui text-muted',
              'transition-colors duration-[var(--motion-dur-fast)] ease-out-soft hover:text-fg',
              'data-[selected=true]:bg-control-selected-bg data-[selected=true]:text-fg',
              'disabled:cursor-not-allowed disabled:text-muted disabled:hover:text-muted',
            )}
          >
            {option.label}
          </button>
        )
      })}
    </div>
  )
}
